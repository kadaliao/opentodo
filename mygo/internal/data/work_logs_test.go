// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/WorkLogTests.swift,
// case for case. Work logs (schema 10): the wire format, the writes in
// TaskRepo, and syncing them — with the real Go server, and past a server
// too old to know them.

package data

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

var workLogMonday = domain.NewDay(2026, 12, 28)

func workLogsOf(t *testing.T, db *DB) []domain.WorkLog {
	t.Helper()
	return read(t, db, func(tx Tx) ([]domain.WorkLog, error) { return ReadWorkLogs(ctx, tx) })
}

func logContents(logs []domain.WorkLog) []string {
	return mapOf(logs, func(l domain.WorkLog) string { return l.Content })
}

func addWorkLog(t *testing.T, r *TaskRepo, day domain.Day, content string, taskID ...string) string {
	t.Helper()
	a := AddWorkLogArgs{Day: day, Content: content}
	if len(taskID) > 0 {
		a.TaskID = domain.Some(taskID[0])
	}
	id, err := r.AddWorkLog(ctx, a)
	must(t, err)
	if !id.OK {
		t.Fatalf("%q wrote nothing", content)
	}
	return id.V
}

// workLogServer takes every entity in entities, rejects a push with any
// other whole (as the real one does), and answers /v1/sync/entities only
// when listsEntities.
type workLogServer struct {
	*httptest.Server
	mu            sync.Mutex
	entities      []string
	listsEntities bool
	pushed        []string
	asked         int
}

func newWorkLogServer(t *testing.T, entities ...string) *workLogServer {
	t.Helper()
	s := &workLogServer{entities: entities}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *workLogServer) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.URL.Path {
	case "/v1/sync/entities":
		s.asked++
		if !s.listsEntities {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"entities": s.entities})
	case "/v1/sync":
		var req struct {
			Changes []struct{ Entity, ID string }
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		accepted := []map[string]any{}
		for _, c := range req.Changes {
			if !slices.Contains(s.entities, c.Entity) {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":{"code":"invalid_change","message":"unknown entity"}}`))
				return
			}
			accepted = append(accepted, map[string]any{"entity": c.Entity, "id": c.ID, "version": 1})
		}
		for _, c := range req.Changes {
			s.pushed = append(s.pushed, c.Entity)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"accepted": accepted, "changes": []any{}, "cursor": 1, "hasMore": false})
	default:
		http.NotFound(w, r)
	}
}

func (s *workLogServer) set(listsEntities bool, entities ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listsEntities, s.entities = listsEntities, entities
}

func (s *workLogServer) seen() (pushed []string, asked int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.pushed), s.asked
}

// MARK: Wire

// WorkLogTests: "the wire format, both ways; missing fields read as defaults"
func TestWorkLogCodec(t *testing.T) {
	log := domain.WorkLog{ID: "w", Day: workLogMonday, Content: "联调完了\n剩支付", TaskID: domain.Some("t"), CreatedAt: 100, UpdatedAt: 200, Dirty: true}
	expectEqual(t, string(WorkLogToWire(log).JSON().EncodedBytes()),
		`{"entity":"worklog","id":"w","updatedAt":200,"deletedAt":null,"data":{"day":"2026-12-28","content":"联调完了\n剩支付","taskId":"t","createdAt":100}}`)
	back := WorkLogFromWire(WorkLogToWire(log))
	expectTrue(t, !back.Dirty, "clean")
	back.Dirty = true
	expectEqual(t, back, log)

	own := domain.WorkLog{ID: "o", Day: workLogMonday, Content: "开会", CreatedAt: 1, UpdatedAt: 1}
	expectTrue(t, WorkLogToWire(own).Field("taskId").OK, "taskId written as null")
	expectEqual(t, WorkLogFromWire(WorkLogToWire(own)).TaskID, domain.None[string]())

	// Written by something that left everything out: the day it was written.
	const written = 1_798_000_000_000
	bare := WorkLogFromWire(WireRecord{Entity: EntityWorkLog, ID: "b", UpdatedAt: written, Version: 7})
	expectEqual(t, bare.Day, domain.DayIn(time.UnixMilli(written), time.Local))
	expectTrue(t, bare.Content == "" && !bare.TaskID.OK && bare.CreatedAt == written && bare.ServerVersion == 7, "the defaults")
}

// MARK: Writes

// WorkLogTests: "add, edit, list by days, delete and undo"
func TestWorkLogWrites(t *testing.T) {
	f := newRepoFixture(t, newTestClock(), nil)
	db, repo := f.db, f.repo
	a := addWorkLog(t, repo, workLogMonday, "  联调  \n", "t")
	b := addWorkLog(t, repo, workLogMonday.AddDays(-2), "补前天的")
	blank, err := repo.AddWorkLog(ctx, AddWorkLogArgs{Day: workLogMonday, Content: " \n "})
	must(t, err)
	expectTrue(t, !blank.OK, "blank text writes nothing")
	expectSlice(t, mapOf(workLogsOf(t, db), func(l domain.WorkLog) string { return l.ID }), []string{b, a})
	between, err := repo.WorkLogs(ctx, workLogMonday.AddDays(-1), workLogMonday)
	must(t, err)
	expectSlice(t, logContents(between), []string{"联调"})
	between, err = repo.WorkLogs(ctx, workLogMonday.AddDays(-2), workLogMonday.AddDays(-2))
	must(t, err)
	expectSlice(t, logContents(between), []string{"补前天的"})

	write(t, db, func(tx Tx) error { return exec(ctx, tx, "UPDATE work_logs SET dirty = 0, server_version = 5") })
	must(t, repo.UpdateWorkLog(ctx, a, some(workLogMonday), some("联调")))       // the same: nothing to push
	must(t, repo.UpdateWorkLog(ctx, a, domain.None[domain.Day](), some("  "))) // blank: left alone
	expectEqual(t, dirtyCountOf(t, db), 0)
	must(t, repo.UpdateWorkLog(ctx, a, some(workLogMonday.AddDays(-1)), some("联调完了")))
	edited, ok := find(workLogsOf(t, db), func(l domain.WorkLog) bool { return l.ID == a })
	expectTrue(t, ok && edited.Day == workLogMonday.AddDays(-1) && edited.Content == "联调完了" && edited.TaskID == some("t") &&
		edited.Dirty && edited.ServerVersion == 5, "the edit")

	must(t, repo.DeleteWorkLog(ctx, a))
	expectSlice(t, logContents(workLogsOf(t, db)), []string{"补前天的"})
	tombstone := read(t, db, func(tx Tx) (domain.Opt[domain.WorkLog], error) { return WorkLogTable.Get(ctx, tx, a) })
	expectTrue(t, tombstone.OK && tombstone.V.DeletedAt.OK && tombstone.V.Dirty, "a tombstone")
	// Undone after the tombstone was synced and dropped.
	write(t, db, func(tx Tx) error { return exec(ctx, tx, "DELETE FROM work_logs WHERE id = ?", a) })
	must(t, repo.RestoreWorkLog(ctx, edited))
	back := read(t, db, func(tx Tx) (domain.Opt[domain.WorkLog], error) { return WorkLogTable.Get(ctx, tx, a) }).V
	expectTrue(t, back.Content == "联调完了" && !back.DeletedAt.OK && back.Dirty && back.ServerVersion == 5, "back as it was")
}

// WorkLogTests: "logs outlive their task: in the trash, deleted for good,
// the trash emptied"
func TestWorkLogOutlivesTheTask(t *testing.T) {
	f := newRepoFixture(t, newTestClock(), nil)
	one, two := addTask(t, f.repo, AddTaskArgs{Title: "长期任务"}), addTask(t, f.repo, AddTaskArgs{Title: "另一个"})
	addWorkLog(t, f.repo, workLogMonday, "进展一", one)
	addWorkLog(t, f.repo, workLogMonday, "进展二", two)
	must(t, f.repo.TrashTask(ctx, one))
	must(t, f.repo.PurgeTask(ctx, one))
	must(t, f.repo.TrashTask(ctx, two))
	must(t, f.repo.EmptyTrash(ctx))
	expectEqual(t, len(f.tasks(t)), 0)
	of := map[string]string{}
	for _, l := range workLogsOf(t, f.db) {
		of[l.Content] = l.TaskID.Or("")
	}
	expectTrue(t, len(of) == 2 && of["进展一"] == one && of["进展二"] == two, "both logs, still with their tasks' ids")
}

// WorkLogTests: "a repeating task keeps its logs when an occurrence is
// finished; the copy gets none"
func TestWorkLogRepeatingTask(t *testing.T) {
	f := newRepoFixture(t, newTestClock(), nil)
	id := addTask(t, f.repo, AddTaskArgs{Title: "周报", DueDate: some(workLogMonday), RepeatRule: some("FREQ=WEEKLY")})
	addWorkLog(t, f.repo, workLogMonday, "写了一半", id)
	done := requireCompletion(t, f.repo, id)
	expectTrue(t, done.CopyID != id, "a copy")
	logs := workLogsOf(t, f.db)
	expectTrue(t, len(logs) == 1 && logs[0].TaskID == some(id), "one log, the task's")
}

// MARK: Servers that don't know them

// WorkLogTests: "a server too old for work logs: they wait here, everything
// else syncs; upgraded, they go out"
func TestWorkLogOldServer(t *testing.T) {
	server := newWorkLogServer(t, "task")
	db := newDB(t)
	tokens := NewKeyValueTokenStore(db)
	must(t, CompleteSignIn(ctx, db, Account{ServerURL: server.URL, Token: "tok", Email: "a@b.c", UserID: "u1"}, tokens))
	repo := NewTaskRepo(db, TaskRepoOptions{Tokens: tokens})
	engine := NewSyncEngine(db, tokens)
	sync := func() int {
		t.Helper()
		r, err := engine.Sync(ctx, nil)
		must(t, err)
		return r.Pushed
	}

	// None waiting: the server isn't asked.
	addTask(t, repo, AddTaskArgs{Title: "任务"})
	expectEqual(t, sync(), 1)
	_, asked := server.seen()
	expectEqual(t, asked, 0)
	expectEqual(t, engine.WorkLogsSupported(server.URL), domain.None[bool]())

	addTask(t, repo, AddTaskArgs{Title: "又一个"})
	log := addWorkLog(t, repo, workLogMonday, "联调")
	expectEqual(t, sync(), 1)
	pushed, _ := server.seen()
	expectSlice(t, pushed, []string{"task", "task"})
	expectEqual(t, engine.WorkLogsSupported(server.URL), some(false))
	expectTrue(t, workLogsOf(t, db)[0].Dirty, "still waiting")

	// It lists its entities, but not this one.
	server.set(true, "task")
	expectEqual(t, sync(), 0)
	expectEqual(t, engine.WorkLogsSupported(server.URL), some(false))

	// Upgraded: the next pass pushes them, without a restart, and having
	// said yes it isn't asked again.
	server.set(true, "task", "worklog")
	expectEqual(t, sync(), 1)
	expectTrue(t, !workLogsOf(t, db)[0].Dirty, "pushed")
	_, asked = server.seen()
	must(t, repo.UpdateWorkLog(ctx, log, domain.None[domain.Day](), some("联调完了")))
	expectEqual(t, sync(), 1)
	_, again := server.seen()
	expectEqual(t, again, asked)
}

// WorkLogTests: "the controller says when the server can't take them"
func TestWorkLogControllerSaysSo(t *testing.T) {
	server := newWorkLogServer(t, "task")
	d := newCtlDevice(t)
	must(t, CompleteSignIn(ctx, d.db, Account{ServerURL: server.URL, Token: "tok", Email: "a@b.c", UserID: "u1"}, d.tokens))
	addWorkLog(t, NewTaskRepo(d.db, TaskRepoOptions{Tokens: d.tokens}), workLogMonday, "联调")
	c := d.controller(t, newStepClock())
	must(t, c.Start(ctx))
	waitUntil(t, "the server's no", func() bool { return c.State().WorkLogsUnsupported }, c.Subscribe)
	s := c.State()
	expectTrue(t, s.Status.Phase == SyncPhaseIdle && s.PendingChanges == 1, "synced, the log waiting")

	server.set(true, "task", "worklog")
	c.SyncNow()
	waitUntil(t, "the log pushed", func() bool { return !c.State().WorkLogsUnsupported && syncedOnce(c)() }, c.Subscribe)
	expectTrue(t, !workLogsOf(t, d.db)[0].Dirty, "pushed")
	c.SignOut(ctx)
	expectEqual(t, len(workLogsOf(t, d.db)), 0)
}

// SyncIntegrationTests: "work logs sync: create, edit, delete; they stay
// when their task is deleted for good"
func TestSyncIntegrationWorkLogs(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	mac.signIn(t, email, false)
	task := addTask(t, phone.repo, AddTaskArgs{Title: "长期任务"})
	log := addWorkLog(t, phone.repo, workLogMonday, "开了头", task)
	addWorkLog(t, phone.repo, workLogMonday.AddDays(-1), "开会")
	phone.sync(t)
	mac.sync(t)
	onMac := workLogsOf(t, mac.db)
	expectSlice(t, logContents(onMac), []string{"开会", "开了头"})
	expectEqual(t, onMac[1].TaskID, some(task))

	mac.advance(1)
	must(t, mac.repo.UpdateWorkLog(ctx, log, some(workLogMonday.AddDays(1)), some("做完一半")))
	must(t, mac.repo.PurgeTask(ctx, task))
	mac.sync(t)
	phone.sync(t)
	onPhone := workLogsOf(t, phone.db)
	expectSlice(t, logContents(onPhone), []string{"开会", "做完一半"})
	expectEqual(t, onPhone[1].Day, workLogMonday.AddDays(1))
	if _, ok := phone.task(t, task); ok {
		t.Error("the task is still on the phone")
	}

	phone.advance(2)
	must(t, phone.repo.DeleteWorkLog(ctx, log))
	phone.sync(t)
	mac.sync(t)
	expectSlice(t, logContents(workLogsOf(t, mac.db)), []string{"开会"})
	expectEqual(t, dirtyCountOf(t, phone.db), 0)
}
