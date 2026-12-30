// Command opentodo-server runs the sync service.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"syscall"
	"time"

	"opentodo/server/internal/ai"
	"opentodo/server/internal/api"
	"opentodo/server/internal/store"
)

func main() {
	addr := flag.String("addr", envOr("OPENTODO_ADDR", "127.0.0.1:8686"), "listen address")
	dbPath := flag.String("db", envOr("OPENTODO_DB", "data/opentodo.db"), "SQLite database file")
	attachmentsDir := flag.String("attachments-dir", os.Getenv("OPENTODO_ATTACHMENTS_DIR"), "folder for attachment files (default: attachments beside the database)")
	backupDir := flag.String("backup-dir", "", "write a backup of the database into this folder and exit")
	keep := flag.Int("keep", 14, "with -backup-dir: how many backups to keep")
	flag.IntVar(&api.AuthPerMinute, "auth-per-minute", api.AuthPerMinute,
		"sign-in and sign-up attempts allowed per client IP per minute")
	flag.IntVar(&api.AIPerMinute, "ai-per-minute", api.AIPerMinute,
		"AI requests allowed per user per minute")
	flag.IntVar(&api.AIConcurrent, "ai-concurrent", api.AIConcurrent,
		"AI requests one user may have running at once")
	flag.IntVar(&api.UploadConcurrent, "upload-concurrent", api.UploadConcurrent,
		"attachment uploads one user may have running at once")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if *backupDir != "" {
		if err := backup(*dbPath, *backupDir, *keep); err != nil {
			log.Error("backup", "err", err)
			os.Exit(1)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(*dbPath), 0o750); err != nil {
		log.Error("create data dir", "err", err)
		os.Exit(1)
	}
	st, err := store.Open(*dbPath)
	if err != nil {
		log.Error("open database", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	// The AI relay is configured only through OPENTODO_AI_* variables (see
	// docs/architecture.md), so the key never shows up in a process list.
	aiConf, err := ai.FromEnv(os.Getenv)
	if err != nil {
		log.Error("ai config", "err", err)
		os.Exit(1)
	}
	if aiConf.Enabled() {
		log.Info("ai relay on", "base", aiConf.BaseURL, "fast", aiConf.ModelFast, "smart", aiConf.ModelSmart,
			"daily_limit", aiConf.DailyLimit, "global_daily_limit", aiConf.GlobalDailyLimit, "tz", aiConf.Location.String(),
			"fast_extra", aiConf.FastExtra, "smart_extra", aiConf.SmartExtra)
	} else {
		log.Info("ai relay off (OPENTODO_AI_KEY not set)")
	}

	attachConf, err := api.AttachmentConfigFromEnv(os.Getenv)
	if err != nil {
		log.Error("attachments config", "err", err)
		os.Exit(1)
	}
	blobDir := *attachmentsDir
	if blobDir == "" {
		blobDir = filepath.Join(filepath.Dir(*dbPath), "attachments")
	}
	blobStore, err := store.NewLocalBlobStore(blobDir)
	if err != nil {
		log.Error("open attachments dir", "dir", blobDir, "err", err)
		os.Exit(1)
	}
	if err := blobStore.CleanTempFiles(time.Hour); err != nil {
		log.Warn("clean attachment temp files", "err", err)
	}
	if attachConf.Enabled {
		log.Info("attachments on", "dir", blobDir,
			"max_file_bytes", attachConf.MaxFileBytes,
			"account_quota_bytes", attachConf.AccountQuotaBytes,
			"global_quota_bytes", attachConf.GlobalQuotaBytes,
			"orphan_days", int(attachConf.OrphanRetention/(24*time.Hour)))
	} else {
		log.Info("attachments off (OPENTODO_ATTACHMENTS_ENABLED=false)")
	}

	// Reverse proxies on other addresses than this machine's (a container
	// beside this one): the sign-in limit counts the client they name.
	trusted, err := api.ParseTrustedProxies(os.Getenv("OPENTODO_TRUSTED_PROXIES"))
	if err != nil {
		log.Error("trusted proxies config", "err", err)
		os.Exit(1)
	}

	srv := &http.Server{
		Addr: *addr,
		Handler: api.NewWithOptions(st, log, api.Options{
			AI:             aiConf,
			Attachments:    attachConf,
			Blobs:          blobStore,
			TrustedProxies: trusted,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if rep, err := st.SweepOrphanedBlobs(ctx, blobStore, attachConf.OrphanRetention, time.Hour); err != nil {
					if ctx.Err() == nil {
						log.Warn("sweep orphaned blobs", "err", err)
					}
				} else if rep.MarkedOrphaned > 0 || rep.Deleted > 0 || rep.Unorphaned > 0 {
					log.Info("swept orphaned blobs", "marked", rep.MarkedOrphaned, "unorphaned", rep.Unorphaned, "deleted", rep.Deleted)
				}
				_ = blobStore.CleanTempFiles(time.Hour)
			}
		}
	}()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	log.Info("listening", "addr", *addr, "db", *dbPath)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("serve", "err", err)
		os.Exit(1)
	}
}

// backup copies the database into dir as opentodo-<time>.db and removes all
// but the newest keep copies.
func backup(dbPath, dir string, keep int) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	out := filepath.Join(dir, "opentodo-"+time.Now().UTC().Format("20060102-150405")+".db")
	if err := st.BackupTo(context.Background(), out); err != nil {
		return err
	}
	old, err := filepath.Glob(filepath.Join(dir, "opentodo-*.db"))
	if err != nil {
		return err
	}
	sort.Strings(old) // names sort by time
	for len(old) > keep {
		if err := os.Remove(old[0]); err != nil {
			return err
		}
		old = old[1:]
	}
	return nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
