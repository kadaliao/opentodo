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
	backupDir := flag.String("backup-dir", "", "write a backup of the database into this folder and exit")
	keep := flag.Int("keep", 14, "with -backup-dir: how many backups to keep")
	flag.IntVar(&api.AuthPerMinute, "auth-per-minute", api.AuthPerMinute,
		"sign-in and sign-up attempts allowed per client IP per minute")
	flag.IntVar(&api.AIPerMinute, "ai-per-minute", api.AIPerMinute,
		"AI requests allowed per user per minute")
	flag.IntVar(&api.AIConcurrent, "ai-concurrent", api.AIConcurrent,
		"AI requests one user may have running at once")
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

	srv := &http.Server{
		Addr:              *addr,
		Handler:           api.NewWithOptions(st, log, api.Options{AI: aiConf}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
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
