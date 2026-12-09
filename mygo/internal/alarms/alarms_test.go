package alarms

// The hand-over to Kotlin, without a phone: a stand-in for the plugin that
// records what crosses as JSON and answers as Android.kt does.

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

type fakeNative struct {
	mu      sync.Mutex
	calls   []string // method + " " + args JSON
	answers map[string]string
	events  map[string]func([]byte)
}

func newFake() *fakeNative {
	return &fakeNative{answers: map[string]string{}, events: map[string]func([]byte){}}
}

func (f *fakeNative) Call(_ context.Context, method string, args, reply any) error {
	raw := "{}"
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			return err
		}
		raw = string(b)
	}
	f.mu.Lock()
	f.calls = append(f.calls, method+" "+raw)
	answer, ok := f.answers[method]
	if method == "takeActions" {
		delete(f.answers, method)
	}
	f.mu.Unlock()
	if !ok {
		answer = "null"
	}
	if reply != nil && answer != "null" {
		return json.Unmarshal([]byte(answer), reply)
	}
	return nil
}

func (f *fakeNative) On(name string, fn func([]byte)) func() {
	f.mu.Lock()
	f.events[name] = fn
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		delete(f.events, name)
		f.mu.Unlock()
	}
}

func (f *fakeNative) log() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func TestAlarmFormat(t *testing.T) {
	task := data.ScheduledReminder{ID: 123456, TaskID: "t1", At: 1765000000000, Title: "买牛奶", Body: "今天 09:00", Kind: domain.ReminderKindTask}
	if got, want := Encode(AlarmFor(task)), `{"id":123456,"taskId":"t1","at":1765000000000,"title":"买牛奶","body":"今天 09:00","kind":"task","group":"reminders","notification":"123456/task/t1","buttons":true}`; got != want {
		t.Errorf("task alarm\n got %s\nwant %s", got, want)
	}
	habit := data.ScheduledReminder{ID: 7, TaskID: "h1", At: 1, Title: "跑步", Body: "", Kind: domain.ReminderKindHabit}
	if got, want := Encode(AlarmFor(habit)), `{"id":7,"taskId":"h1","at":1,"title":"跑步","body":"","kind":"habit","group":"reminders.habit","notification":"7/habit/h1","buttons":false}`; got != want {
		t.Errorf("habit alarm\n got %s\nwant %s", got, want)
	}
	// A click on the notification comes back as its ID and opens the task.
	r, ok := data.ReminderResponseForNotification(AlarmFor(task).Notification).Get()
	if !ok || r != data.NewReminderResponse("t1", data.ReminderActionOpen) {
		t.Errorf("click = %v %v", r, ok)
	}
}

func TestConfigFormat(t *testing.T) {
	b := New(nil, Options{Native: newFake(), Settings: func() data.AppSettings {
		s := data.NewAppSettings()
		s.SnoozeMinutes = 30
		return s
	}})
	if got, want := Encode(b.ConfigNow()), `{"doneTitle":"完成","snoozeTitle":"稍后提醒","snoozeMinutes":30,"graceMs":43200000,"channel":"提醒"}`; got != want {
		t.Errorf("config\n got %s\nwant %s", got, want)
	}
}

func TestPendingAndPermission(t *testing.T) {
	f := newFake()
	f.answers["pending"] = `{"pending":[{"id":3,"title":"a","body":"b"},{"id":9,"title":"c","body":""}]}`
	f.answers["permission"] = `{"permission":"denied"}`
	f.answers["requestPermission"] = `{"allowed":true}`
	b := New(nil, Options{Native: f})
	ctx := context.Background()
	want := []data.PendingReminder{
		{ID: 3, Title: domain.Some("a"), Body: domain.Some("b")},
		{ID: 9, Title: domain.Some("c"), Body: domain.Some("")},
	}
	if got := b.Pending(ctx); !slices.Equal(got, want) {
		t.Errorf("pending = %v", got)
	}
	if got := b.Permission(ctx); got != data.ReminderPermissionDenied {
		t.Errorf("permission = %v", got)
	}
	if !b.RequestPermission(ctx) {
		t.Error("request = false")
	}
	for s, p := range map[string]data.ReminderPermission{
		"allowed": data.ReminderPermissionAllowed, "denied": data.ReminderPermissionDenied,
		"notDetermined": data.ReminderPermissionNotDetermined, "": data.ReminderPermissionNotDetermined,
	} {
		if PermissionOf(s) != p || (s != "" && p.String() != s) {
			t.Errorf("PermissionOf(%q) = %v", s, PermissionOf(s))
		}
	}
	b.Cancel(ctx, 3)
	_ = b.Schedule(ctx, data.ScheduledReminder{ID: 4, TaskID: "x", At: 5, Title: "t", Kind: domain.ReminderKindCountdown})
	log := f.log()
	if got := log[len(log)-2:]; !slices.Equal(got, []string{
		`cancel {"id":3}`,
		`schedule {"id":4,"taskId":"x","at":5,"title":"t","body":"","kind":"countdown","group":"reminders.countdown","notification":"4/countdown/x","buttons":false}`,
	}) {
		t.Errorf("calls = %q", got)
	}
}

// Buttons pressed while no Go ran: Start takes them before it returns, the
// snooze stored at Kotlin's moment, 完成 handed to the controller.
func TestStartTakesActions(t *testing.T) {
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	f := newFake()
	snoozeAt := time.Date(2026, 12, 9, 9, 10, 0, 0, time.UTC).UnixMilli()
	f.answers["takeActions"] = `{"actions":[` +
		`{"action":"snooze","taskId":"t1","kind":"task","at":1,"snoozeAt":` + itoa(snoozeAt) + `},` +
		`{"action":"done","taskId":"t2","kind":"task","at":2},` +
		`{"action":"snooze","taskId":"","kind":"task","at":3,"snoozeAt":4}]}`
	b := New(db, Options{Native: f})
	var responses []data.ReminderResponse
	changed := 0
	b.SetChanged(func() { changed++ })
	b.Start(ctx, func(r data.ReminderResponse) { responses = append(responses, r) })

	if got := f.log(); !slices.Equal(got[:2], []string{
		`configure {"doneTitle":"完成","snoozeTitle":"稍后提醒","snoozeMinutes":15,"graceMs":43200000,"channel":"提醒"}`,
		`takeActions {}`,
	}) {
		t.Errorf("calls = %q", got)
	}
	snoozes, err := data.NewSnoozes(db).Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snoozes) != 1 || snoozes["t1"] != snoozeAt {
		t.Errorf("snoozes = %v", snoozes)
	}
	if !slices.Equal(responses, []data.ReminderResponse{data.NewReminderResponse("t2", data.ReminderActionDone)}) {
		t.Errorf("responses = %v", responses)
	}
	if changed != 1 {
		t.Errorf("changed %d times", changed)
	}

	// While the app runs, the event has the queue taken.
	f.mu.Lock()
	ev := f.events["actions"]
	f.answers["takeActions"] = `{"actions":[{"action":"done","taskId":"t3","kind":"task","at":5}]}`
	f.mu.Unlock()
	if ev == nil {
		t.Fatal("no actions listener")
	}
	b.TakeActions(ctx)
	if len(responses) != 2 || responses[1].TaskID != "t3" {
		t.Errorf("responses = %v", responses)
	}
	b.Stop()
	f.mu.Lock()
	_, still := f.events["actions"]
	f.mu.Unlock()
	if still {
		t.Error("Stop left the listener")
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
