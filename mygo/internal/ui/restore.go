package ui

import (
	"encoding/json"

	mui "github.com/egoist/mygo/ui"
)

// Android ends an app in the background when it needs the memory, and
// shows it again as if it had only been away: MyGo hands what the app gave
// at App.OnSaveState back to the next launch (App.RestoredState), and only
// then. The app keeps its place: the phone's tab and how deep its 任务
// stack is, the view and the task chosen, and whether two columns show
// the task in the list's place. The tasks themselves are in the database.

// Place is where the shell is.
type Place struct {
	Tab    int    `json:"tab"`
	Depth  int    `json:"depth"`
	Pushed bool   `json:"pushed,omitempty"`
	View   string `json:"view"`
	Task   string `json:"task,omitempty"`
}

// Places keeps the shell's place for the system to give back.
type Places struct {
	start Place
	ok    bool
	now   func() Place
}

// NewPlaces starts from what the last launch kept (App.RestoredState):
// nil, or what does not read as a Place, starts as usual.
func NewPlaces(saved []byte) *Places {
	p := &Places{}
	p.Restore(saved)
	return p
}

// Restore starts the next shell from saved, as NewPlaces does.
func (p *Places) Restore(saved []byte) {
	var pl Place
	if len(saved) > 0 && json.Unmarshal(saved, &pl) == nil && pl.View != "" {
		p.start, p.ok = pl, true
	}
}

// Save is what to keep now (App.OnSaveState): nil while no shell shows.
// Call it on the main thread.
func (p *Places) Save() []byte {
	if p == nil || p.now == nil {
		return nil
	}
	b, _ := json.Marshal(p.now())
	return b
}

// View is the view to start on: the restored one, else def.
func (p *Places) View(def string) string {
	if p == nil || !p.ok {
		return def
	}
	return p.start.View
}

// Task is the task to start with chosen: the restored one, else "".
func (p *Places) Task() string {
	if p == nil || !p.ok {
		return ""
	}
	return p.start.Task
}

// startPlace is where the shell starts: the restored place, else the
// views' list's first view on the 任务 tab.
func (p *Places) startPlace() Place {
	if p == nil || !p.ok {
		return Place{Tab: tabTasks, Depth: 1}
	}
	pl := p.start
	// The tabs, and a module's own tab (tabModule, efficiency.go).
	if (pl.Tab < tabTasks || pl.Tab > tabSearch) && (pl.Tab < tabModule || pl.Tab >= tabModule+len(efficiencyModules)) {
		pl.Tab = tabTasks
	}
	pl.Depth = min(max(pl.Depth, 0), 2)
	if pl.Task == "" && pl.Depth == 2 {
		pl.Depth = 1
	}
	return pl
}

// keepPlace has p ask st where it is, until the shell goes.
func (st *shellState) keepPlace(p *Places) {
	if p == nil {
		return
	}
	p.now = func() Place {
		return Place{
			Tab:    st.tab.Peek(),
			Depth:  st.depth.Peek(),
			Pushed: st.pushed.Peek(),
			View:   st.m.Current.Peek(),
			Task:   st.m.Selected.Peek(),
		}
	}
	// Once the place is the shell's own, a later shell (a test's, a
	// window made again) starts as usual.
	p.ok = false
	mui.OnCleanup(func() { p.now = nil })
}
