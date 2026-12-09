// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/SyncIntegrationTests.swift
// (itself a port of app/test/sync_integration_test.dart): two simulated
// devices sync through the real Go server, built from server/ and started
// once for the package's tests (temporary database, a free port,
// `-auth-per-minute 1000`). Skipped when Go isn't installed or the server
// can't be built.
//
// Each device makes its changes with its own TaskRepo and EfficiencyRepo, as
// in Swift, on the device's clock; finishing a repeating task works out the
// next date with the real recurrence rules.

package data

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: - The server

// goServer is the server the integration tests share, started by the first
// one that needs it and stopped by TestMain.
var goServer struct {
	once sync.Once
	url  string
	// skip says why the tests can't run, when they can't.
	skip string
	cmd  *osexec.Cmd
	dir  string
}

func TestMain(m *testing.M) {
	code := m.Run()
	stopGoServer()
	os.Exit(code)
}

// requireServer returns the server's URL, starting it on first use; it
// skips the test when the server can't be built or started.
func requireServer(t *testing.T) string {
	t.Helper()
	goServer.once.Do(startGoServer)
	if goServer.skip != "" {
		t.Skip(goServer.skip)
	}
	return goServer.url
}

func startGoServer() {
	goBin, err := osexec.LookPath("go")
	if err != nil {
		goServer.skip = "Go is not installed"
		return
	}
	serverDir, err := filepath.Abs(filepath.Join("..", "..", "..", "server"))
	if err == nil {
		_, err = os.Stat(filepath.Join(serverDir, "cmd", "opentodo-server"))
	}
	if err != nil {
		goServer.skip = "server/ not found: " + err.Error()
		return
	}
	dir, err := os.MkdirTemp("", "opentodo-sync-test-")
	if err != nil {
		goServer.skip = err.Error()
		return
	}
	goServer.dir = dir
	bin := filepath.Join(dir, "opentodo-server")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := osexec.Command(goBin, "build", "-o", bin, "./cmd/opentodo-server")
	build.Dir = serverDir
	if out, err := build.CombinedOutput(); err != nil {
		goServer.skip = "go build failed:\n" + string(out)
		return
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		goServer.skip = "no free port: " + err.Error()
		return
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	// Every test signs devices in afresh; more than the default limit allows.
	cmd := osexec.Command(bin, "-addr", fmt.Sprintf("127.0.0.1:%d", port), "-db", filepath.Join(dir, "test.db"),
		"-auth-per-minute", "1000")
	// The server's own settings from this machine's environment stay out.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "OPENTODO_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	if err := cmd.Start(); err != nil {
		goServer.skip = "the server did not start: " + err.Error()
		return
	}
	goServer.cmd = cmd
	url := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := &http.Client{Timeout: time.Second}
	for range 100 {
		if res, err := client.Get(url + "/v1/health"); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				goServer.url = url
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	goServer.skip = "the server did not start"
}

func stopGoServer() {
	if goServer.cmd != nil {
		goServer.cmd.Process.Kill()
		goServer.cmd.Wait()
	}
	if goServer.dir != "" {
		os.RemoveAll(goServer.dir)
	}
}

// MARK: - Devices

// device is one simulated install: its own database, token store, HTTP
// client, clock (starting at 10:00 on 2026-11-15) and repositories.
type device struct {
	db     *DB
	tokens *KeyValueTokenStore
	client *http.Client
	now    time.Time
	repo   *TaskRepo
	eff    *EfficiencyRepo
	engine *SyncEngine
}

func newDevice(t *testing.T) *device {
	t.Helper()
	db := newDB(t)
	tokens := NewKeyValueTokenStore(db)
	client := &http.Client{Transport: &http.Transport{}}
	t.Cleanup(client.CloseIdleConnections)
	d := &device{
		db: db, tokens: tokens, client: client, now: testStart(),
		engine: &SyncEngine{DB: db, Client: client, Tokens: tokens, PageSize: DefaultPageSize},
	}
	d.repo = NewTaskRepo(db, TaskRepoOptions{Now: func() time.Time { return d.now }, Tokens: tokens})
	d.eff = NewEfficiencyRepo(db, EfficiencyRepoOptions{Now: func() time.Time { return d.now }})
	return d
}

// twoDevices is the suite's phone and Mac, once the server is up.
func twoDevices(t *testing.T) (phone, mac *device) {
	t.Helper()
	requireServer(t)
	return newDevice(t), newDevice(t)
}

func (d *device) advance(minutes int) { d.now = d.now.Add(time.Duration(minutes) * time.Minute) }

func (d *device) trySignIn(t *testing.T, email string, register bool) error {
	t.Helper()
	account, err := AuthAPI{Client: d.client}.SignIn(ctx, requireServer(t), email, "correct horse", register)
	if err != nil {
		return err
	}
	return CompleteSignIn(ctx, d.db, account, d.tokens)
}

func (d *device) signIn(t *testing.T, email string, register bool) {
	t.Helper()
	must(t, d.trySignIn(t, email, register))
}

func (d *device) sync(t *testing.T) SyncReport {
	t.Helper()
	r, err := d.engine.Sync(ctx, nil)
	must(t, err)
	return r
}

func (d *device) tasks(t *testing.T) []domain.Task { t.Helper(); return tasksOf(t, d.db) }

func (d *device) task(t *testing.T, id string) (domain.Task, bool) {
	t.Helper()
	return find(d.tasks(t), func(x domain.Task) bool { return x.ID == id })
}

func newEmail() string { return "user-" + NewID(time.Now()) + "@example.com" }

// syncErrorOf is the SyncError err is, or the zero value.
func syncErrorOf(err error) SyncError {
	var se SyncError
	errors.As(err, &se)
	return se
}

func titles(tasks []domain.Task) []string {
	return mapOf(tasks, func(x domain.Task) string { return x.Title })
}

// MARK: - Tests

// SyncIntegrationTests: "two devices converge: create, edit, delete"
func TestSyncIntegrationConverge(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	mac.signIn(t, email, false)

	listID := addList(t, phone.repo, "工作", domain.Some("💼"), domain.None[int64]())
	taskID := addTask(t, phone.repo, AddTaskArgs{Title: "写周报", ListID: listID})
	addChecklistItem(t, phone.repo, taskID, "整理数据")
	expectEqual(t, phone.sync(t).Pushed, 3)

	mac.sync(t)
	expectSlice(t, mapOf(listsOf(t, mac.db), func(l domain.TaskList) string { return l.Name }), []string{"工作"})
	onMac, _ := mac.task(t, taskID)
	expectEqual(t, onMac.Title, "写周报")
	expectSlice(t, mapOf(checklistOf(t, mac.db, taskID), func(c domain.ChecklistItem) string { return c.Title }), []string{"整理数据"})

	// Everything the Mac received is clean; nothing to push back.
	expectEqual(t, dirtyCountOf(t, mac.db), 0)

	mac.advance(1)
	must(t, mac.repo.SetTitle(ctx, taskID, "写周报（周五前）"))
	setCompleted(t, mac.repo, taskID, true)
	mac.sync(t)
	phone.sync(t)
	onPhone, ok := phone.task(t, taskID)
	expectTrue(t, ok, "the task is on the phone")
	expectEqual(t, onPhone.Title, "写周报（周五前）")
	expectEqual(t, onPhone.Status, domain.TaskStatusDone)

	phone.advance(1)
	must(t, phone.repo.TrashTask(ctx, taskID))
	must(t, phone.repo.EmptyTrash(ctx))
	phone.sync(t)
	mac.sync(t)
	_, ok = mac.task(t, taskID)
	expectTrue(t, !ok, "the task is gone from the Mac")
	expectTrue(t, len(checklistOf(t, mac.db, taskID)) == 0, "its checklist is gone")
	// Tombstones the server has are purged locally.
	expectTrue(t, !getTask(t, mac.repo, taskID).OK, "the tombstone is purged")
}

// SyncIntegrationTests: "the newer edit wins a conflict"
func TestSyncIntegrationNewerWins(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	mac.signIn(t, email, false)
	id := addTask(t, phone.repo, AddTaskArgs{Title: "原标题"})
	phone.sync(t)
	mac.sync(t)

	// Both edit offline; the Mac's edit is later but the phone syncs first.
	phone.advance(1)
	must(t, phone.repo.SetTitle(ctx, id, "手机改的"))
	mac.advance(2)
	must(t, mac.repo.SetTitle(ctx, id, "电脑改的"))

	phone.sync(t)
	mac.sync(t)   // later edit: accepted
	phone.sync(t) // phone takes it
	p, _ := phone.task(t, id)
	m, _ := mac.task(t, id)
	expectEqual(t, p.Title, "电脑改的")
	expectEqual(t, m.Title, "电脑改的")

	// Now the reverse: the phone's stale edit is pushed after a newer one.
	mac.advance(5)
	must(t, mac.repo.SetPriority(ctx, id, domain.PriorityHigh))
	mac.sync(t)
	must(t, phone.repo.SetPriority(ctx, id, domain.PriorityLow)) // phone clock is behind
	phone.sync(t)
	p, _ = phone.task(t, id)
	expectEqual(t, p.Priority, domain.PriorityHigh)
	expectTrue(t, !p.Dirty, "the phone's copy is clean")
}

// SyncIntegrationTests: "signing in drops untouched welcome items but keeps real work"
func TestSyncIntegrationWelcomeDropped(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	mac.signIn(t, email, true)
	addTask(t, mac.repo, AddTaskArgs{Title: "已有的任务"})
	mac.sync(t)

	// A fresh install: welcome items, plus one the person ticked off and
	// one they wrote themselves.
	must(t, phone.repo.SeedIfEmpty(ctx))
	seeded := phone.tasks(t)
	if len(seeded) == 0 {
		t.Fatal("nothing seeded")
	}
	first := seeded[0]
	phone.advance(1)
	setCompleted(t, phone.repo, first.ID, true)
	addTask(t, phone.repo, AddTaskArgs{Title: "离线时记的"})

	phone.signIn(t, email, false)
	phone.sync(t)
	got := titles(phone.tasks(t))
	for _, want := range []string{"已有的任务", "离线时记的", first.Title} {
		expectTrue(t, slices.Contains(got, want), "the phone has "+want)
	}
	expectEqual(t, len(got), 3)

	mac.sync(t)
	expectEqual(t, len(mac.tasks(t)), 3)
}

// SyncIntegrationTests: "two installs that both kept the welcome items share one copy"
func TestSyncIntegrationWelcomeShared(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	must(t, phone.repo.SeedIfEmpty(ctx))
	must(t, mac.repo.SeedIfEmpty(ctx))
	// Both tick off the same welcome task, so neither drops it on sign-in.
	phone.advance(1)
	mac.advance(2)
	setCompleted(t, phone.repo, "seed-today", true)
	setCompleted(t, mac.repo, "seed-today", true)

	phone.signIn(t, email, true)
	phone.sync(t)
	mac.signIn(t, email, false)
	mac.sync(t)
	phone.sync(t)
	for _, d := range []*device{phone, mac} {
		expectSlice(t, titles(d.tasks(t)), []string{"看看“今天”和“最近7天”"})
	}
}

// SyncIntegrationTests: "a repeating task: reminders and repeat travel,
// finishing it moves it on everywhere"
func TestSyncIntegrationRepeating(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	mac.signIn(t, email, false)
	id := addTask(t, phone.repo, AddTaskArgs{
		Title:      "吃药",
		DueDate:    domain.Some(domain.NewDay(2026, 11, 15)),
		DueTime:    domain.Some(8 * 60),
		Reminders:  []int{0, -10},
		RepeatRule: domain.Some("FREQ=DAILY;INTERVAL=2"),
		RepeatFrom: domain.RepeatFromCompletion,
	})
	phone.sync(t)
	mac.sync(t)
	task, _ := mac.task(t, id)
	expectSlice(t, task.Reminders, []int{0, -10})
	expectEqual(t, task.RepeatRule, domain.Some("FREQ=DAILY;INTERVAL=2"))
	expectEqual(t, task.RepeatFrom, domain.RepeatFromCompletion)

	mac.advance(1)
	// Every 2 days from completion, done on the 15th: next on the 17th.
	copyID := requireCompletion(t, mac.repo, id).CopyID
	mac.sync(t)
	phone.sync(t)
	task, _ = phone.task(t, id)
	expectEqual(t, task.DueDate, domain.Some(domain.NewDay(2026, 11, 17)))
	expectEqual(t, task.Status, domain.TaskStatusOpen)
	finished, ok := phone.task(t, copyID)
	expectTrue(t, ok, "the finished copy is on the phone")
	expectEqual(t, finished.Status, domain.TaskStatusDone)
	expectEqual(t, finished.DueDate, domain.Some(domain.NewDay(2026, 11, 15)))
}

// SyncIntegrationTests: "both devices finishing the same occurrence offline leave one copy"
func TestSyncIntegrationSameOccurrence(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	mac.signIn(t, email, false)
	id := addTask(t, phone.repo, AddTaskArgs{Title: "打卡", DueDate: domain.Some(domain.NewDay(2026, 11, 15)), RepeatRule: domain.Some("FREQ=DAILY")})
	phone.sync(t)
	mac.sync(t)

	phone.advance(1)
	mac.advance(2)
	// Daily, done on the 15th: next on the 16th.
	setCompleted(t, phone.repo, id, true)
	setCompleted(t, mac.repo, id, true)
	phone.sync(t)
	mac.sync(t)
	phone.sync(t)

	for _, d := range []*device{phone, mac} {
		tasks := d.tasks(t)
		expectEqual(t, len(tasks), 2) // the task and one finished copy
		task, _ := d.task(t, id)
		expectEqual(t, task.DueDate, domain.Some(domain.NewDay(2026, 11, 16)))
		done := 0
		for _, x := range tasks {
			if x.Status == domain.TaskStatusDone {
				done++
			}
		}
		expectEqual(t, done, 1)
	}
}

// SyncIntegrationTests: "filters sync: create, edit, delete"
func TestSyncIntegrationFilters(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	mac.signIn(t, email, false)

	id := addFilter(t, phone.repo, "本周重要", `{"match":"all","conditions":[{"field":"date","values":["thisWeek"]}]}`)
	expectEqual(t, dirtyCountOf(t, phone.db), 1)
	phone.sync(t)
	mac.sync(t)
	onMac := filtersOf(t, mac.db)
	if len(onMac) == 0 {
		t.Fatal("the filter didn't reach the Mac")
	}
	expectEqual(t, onMac[0].Name, "本周重要")
	expectTrue(t, strings.Contains(onMac[0].Rule, "thisWeek"), "the rule came along")
	expectEqual(t, dirtyCountOf(t, mac.db), 0)

	mac.advance(1)
	must(t, mac.repo.UpdateFilter(ctx, id, FilterPatch{Name: domain.Some("本周"), Rule: domain.Some(`{"match":"any","conditions":[]}`)}))
	mac.sync(t)
	phone.sync(t)
	onPhone := filtersOf(t, phone.db)[0]
	expectEqual(t, onPhone.Name, "本周")
	expectEqual(t, onPhone.Rule, `{"match":"any","conditions":[]}`)

	phone.advance(1)
	must(t, phone.repo.DeleteFilter(ctx, id))
	phone.sync(t)
	mac.sync(t)
	expectTrue(t, len(filtersOf(t, mac.db)) == 0, "the filter is gone from the Mac")
	// Tombstone purged.
	expectEqual(t, count(t, mac.db, TaskFilterTable), 0)
}

// SyncIntegrationTests: "sections and the order of tasks sync"
func TestSyncIntegrationSections(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	mac.signIn(t, email, false)

	listID := addList(t, phone.repo, "工作", domain.None[string](), domain.None[int64]())
	doing := addSection(t, phone.repo, listID, "进行中")
	taskID := addTask(t, phone.repo, AddTaskArgs{Title: "写周报", ListID: listID})
	phone.advance(1)
	must(t, phone.repo.PlaceTask(ctx, taskID, domain.Some(doing), map[string]float64{taskID: 512}))
	phone.sync(t)
	mac.sync(t)
	expectSlice(t, mapOf(sectionsOf(t, mac.db), func(s domain.ListSection) string { return s.Name }), []string{"进行中"})
	onMac, _ := mac.task(t, taskID)
	expectEqual(t, onMac.SectionID, domain.Some(doing))
	expectEqual(t, onMac.SortOrder, 512.0)
	expectEqual(t, dirtyCountOf(t, mac.db), 0)

	mac.advance(1)
	must(t, mac.repo.DeleteSection(ctx, doing))
	mac.sync(t)
	phone.sync(t)
	expectTrue(t, len(sectionsOf(t, phone.db)) == 0, "the section is gone from the phone")
	onPhone, _ := phone.task(t, taskID)
	expectEqual(t, onPhone.SectionID, domain.None[string]())
	// Tombstone purged.
	expectEqual(t, count(t, phone.db, ListSectionTable), 0)
}

// SyncIntegrationTests: "a bad token reports that sign-in is needed"
func TestSyncIntegrationBadToken(t *testing.T) {
	phone, _ := twoDevices(t)
	phone.signIn(t, newEmail(), true)
	setToken(t, phone.tokens, domain.Some("expired"))
	_, err := phone.engine.Sync(ctx, nil)
	expectTrue(t, syncErrorOf(err).IsAuth(), fmt.Sprintf("an auth error, not %v", err))
}

// SyncIntegrationTests: "signing in with the wrong password, or to a server
// that isn't there" (Swift version only)
func TestSyncIntegrationSignInErrors(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	_, err := AuthAPI{Client: mac.client}.SignIn(ctx, requireServer(t), email, "wrong password", false)
	expectEqual(t, syncErrorOf(err), NewSyncError("invalid_credentials", "邮箱或密码不正确"))
	expectEqual(t, syncErrorOf(mac.trySignIn(t, email, true)), NewSyncError("email_taken", "这个邮箱已经注册过，请直接登录"))
	_, err = AuthAPI{Client: mac.client}.SignIn(ctx, "http://127.0.0.1:1", email, "x", false)
	expectEqual(t, syncErrorOf(err).Code, "network")
	_, err = mac.engine.Sync(ctx, nil)
	expectEqual(t, syncErrorOf(err), NewSyncError("signed_out", "还没有登录"))
}

// SyncIntegrationTests: "pages: more than one request's worth goes out and
// comes back" (Swift version only)
func TestSyncIntegrationPaging(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	mac.signIn(t, email, false)
	small := &SyncEngine{DB: phone.db, Client: phone.client, Tokens: phone.tokens, PageSize: 3}
	for i := range 7 {
		addTask(t, phone.repo, AddTaskArgs{ID: domain.Some(fmt.Sprintf("t%d", i)), Title: fmt.Sprintf("任务%d", i)})
	}
	report, err := small.Sync(ctx, nil)
	must(t, err)
	expectEqual(t, report.Pushed, 7)
	expectEqual(t, dirtyCountOf(t, phone.db), 0)
	var pages []SyncReport
	report, err = (&SyncEngine{DB: mac.db, Client: mac.client, Tokens: mac.tokens, PageSize: 2}).Sync(ctx,
		func(r SyncReport) { pages = append(pages, r) })
	must(t, err)
	expectEqual(t, report.Pulled, 7)
	expectEqual(t, len(mac.tasks(t)), 7)
	expectTrue(t, mustValue(t, mac.db, KeyLastSyncedAt).OK, "the time of the sync is kept")
	// Not in Swift's test: progress hears the running totals, page by page.
	expectTrue(t, len(pages) >= 4 && pages[len(pages)-1] == report, fmt.Sprintf("progress %v", pages))
}

// SyncIntegrationTests: "signing out clears the device" (Swift version only)
func TestSyncIntegrationSignOut(t *testing.T) {
	phone, _ := twoDevices(t)
	phone.signIn(t, newEmail(), true)
	addTask(t, phone.repo, AddTaskArgs{Title: "x"})
	phone.sync(t)
	account := loadAccount(t, phone.db, phone.tokens)
	if !account.OK {
		t.Fatal("not signed in")
	}
	AuthAPI{Client: phone.client}.SignOut(ctx, account.V)
	must(t, ClearLocalData(ctx, phone.db, phone.tokens))
	expectTrue(t, len(phone.tasks(t)) == 0, "no tasks left")
	expectEqual(t, loadAccount(t, phone.db, phone.tokens), domain.None[Account]())
}
