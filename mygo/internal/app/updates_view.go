package app

// 设置 › 关于 › 软件更新 for the window: the updater's state (updates.go)
// in a signal, and in words.

import (
	"fmt"
	"strings"
	"sync/atomic"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// updatesModel is 软件更新 over Options.Updates; nil without it.
func (l *Live) updatesModel() *ui.UpdatesModel {
	u := l.opts.Updates
	if u == nil {
		return nil
	}
	var posted atomic.Bool
	// Subscribed before the first read, so no change falls between.
	unsubscribe := u.Subscribe(func() {
		if !posted.CompareAndSwap(false, true) {
			return
		}
		l.c.Post(func() {
			posted.Store(false)
			l.updates.Set(u.State())
		})
	})
	l.updates = mui.NewSignalFunc(u.State(), func(a, b UpdateState) bool { return a == b })
	mui.OnCleanup(unsubscribe)
	return &ui.UpdatesModel{
		View: func() ui.UpdateView { return updateView(l.updates.Get()) },
		Act: func() {
			switch l.updates.Peek().Phase {
			case UpdateIdle, UpdateCurrent:
				u.Check()
			case UpdateAvailable:
				u.Install()
			case UpdateFailed:
				u.Retry()
			case UpdateReady:
				u.Restart()
			}
		},
		SetAutoCheck: u.SetAutoCheck,
		Seen:         u.Seen,
	}
}

// updateView is what 软件更新 says of st.
func updateView(st UpdateState) ui.UpdateView {
	v := ui.UpdateView{Progress: -1, HasAutoCheck: true, AutoCheck: st.AutoCheck}
	switch st.Phase {
	case UpdateIdle:
		v.Line, v.Button = "还没有检查过更新", "检查更新"
		if at := st.Checked; !at.IsZero() {
			v.Line = fmt.Sprintf("上次检查：%d月%d日 %d:%02d", at.Month(), at.Day(), at.Hour(), at.Minute())
		}
	case UpdateChecking:
		v.Line, v.Busy = "正在检查更新…", true
	case UpdateCurrent:
		v.Line, v.Button = "已是最新版本", "检查更新"
		if !st.Checked.IsZero() {
			v.Line += fmt.Sprintf("（%d:%02d 检查过）", st.Checked.Hour(), st.Checked.Minute())
		}
	case UpdateAvailable:
		v.Line, v.Button = "有新版本 "+st.Version, "下载并安装"
		if st.Installer {
			v.Button = "下载"
		}
	case UpdateDownloading:
		v.Line, v.Progress = fmt.Sprintf("正在下载 %s… %d%%", st.Version, int(st.Progress*100)), st.Progress
		if st.Progress >= 1 && !st.Installer {
			// Checked and put in place; a .deb asks for the password now.
			v.Line, v.Progress, v.Busy = "正在安装 "+st.Version+"…", -1, true
		}
	case UpdateReady:
		v.Line, v.Button = st.Version+" 已经装好，重新启动后生效", "重新启动"
		if st.Installer {
			v.Line, v.Button = st.Version+" 已经下载好", "安装"
			if st.Applying {
				// No spinner: the system's window is over the app.
				v.Line = "正在交给系统安装…"
			}
		}
	case UpdateFailed:
		v.Line, v.Problem, v.Button = st.Error, true, "重试"
	case UpdateUnavailable:
		v.Line, v.Note, v.HasAutoCheck = "不能自动更新", st.Why, false
	}
	switch st.Phase {
	case UpdateAvailable, UpdateDownloading, UpdateReady:
		if notes := plainNotes(st.Notes); notes != "" {
			v.Notes = st.Version + " 的更新内容：\n" + notes
		}
	}
	if st.Phase == UpdateReady {
		v.Note = "不重新启动的话，下次打开 OpenTodo 就是新版本。"
		if st.Installer {
			v.Note = "安装时 OpenTodo 会关掉，装好后点通知重新打开。系统第一次可能会问要不要允许 OpenTodo 安装应用。"
		}
		if v.Notes != "" {
			v.Notes += "\n\n" + v.Note
		}
	}
	if st.Found {
		v.Found = st.Version
	}
	switch st.Phase {
	case UpdateAvailable, UpdateDownloading, UpdateReady:
		v.Newer = st.Version
	}
	return v
}

// plainNotes is a CHANGELOG section as text: headings without their #,
// list items with a dot, no emphasis marks.
func plainNotes(md string) string {
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(md), "\n") {
		line = strings.TrimRight(line, " ")
		switch {
		case strings.HasPrefix(line, "#"):
			line = strings.TrimSpace(strings.TrimLeft(line, "#"))
		case strings.HasPrefix(line, "- "), strings.HasPrefix(line, "* "):
			line = "• " + line[2:]
		}
		line = strings.NewReplacer("**", "", "`", "").Replace(line)
		if line == "" && (len(out) == 0 || out[len(out)-1] == "") {
			continue
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
