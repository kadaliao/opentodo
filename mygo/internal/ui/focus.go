package ui

// 专注 (Efficiency/Focus/FocusRootView.swift): the timer's ring with its
// buttons and the task it's for, today's totals and focus; 专注记录,
// 专注统计 and 专注设置 are pages of their own.
//
// The ticking: the timer itself (a value the app keeps, Timer) changes
// only when something happens: a button, a stretch that ran out. The ring's
// clock is the one thing that moves every second. It reads a signal of its
// own (now) that only the ring's text and its drawing read; while the timer
// runs, an After set for the next whole second sets it and sets itself
// again, and it stops when the timer stops or the ring goes. So a tick
// repaints the ring's number and arc, not the screen.

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/kadaliao/opentodo/mygo/internal/sounds"
)

// FocusProps are FocusView's.
type FocusProps struct {
	Model *Model
	Phone bool
}

type focusView struct {
	e     *EfficiencyModel
	fm    *FocusModel
	phone bool
	m     *Metrics
	// page is "", "records", "stats" or "settings".
	page       *mui.Signal[string]
	abandoning *mui.Signal[bool]
	picking    *mui.Signal[bool]
	adding     *mui.Signal[bool]
}

// FocusView is 专注.
func FocusView(p FocusProps) mui.Element {
	e := p.Model.Efficiency
	fv := &focusView{e: e, fm: e.Focus, phone: p.Phone, m: metricsOf(p.Phone), page: mui.NewSignal(""),
		abandoning: mui.NewSignal(false), picking: mui.NewSignal(false), adding: mui.NewSignal(false)}
	root := effScreen("专注", p.Phone)
	root.Children(func() {
		mui.DynamicOn(fv.page.Get, func(page string) {
			switch page {
			case "records":
				fv.records()
			case "stats":
				fv.stats()
			case "settings":
				fv.settings()
			default:
				fv.main()
			}
		})
		fv.dialogs()
	})
	e.takePage("focus", func(page string) { fv.page.Set(page) })
	return root
}

// main is the module's root: the mode, the ring, the buttons, today.
func (fv *focusView) main() {
	fm := fv.fm
	effBar(fv.phone, nil, func() { effTitle(fv.e, "focus", "专注", fv.phone) }, func() {
		barButton("专注记录", macIcon("list.bullet.rectangle", "history"), fv.phone, func() { fv.page.Set("records") })
		barButton("专注设置", "settings", fv.phone, func() { fv.page.Set("settings") })
		barButton("统计", macIcon("chart.bar.xaxis", "chart-column"), fv.phone, func() { fv.page.Set("stats") })
	})
	effPage(fv.phone, 560, func() {
		mui.Column().Style(s.Align(s.Center), s.Gap(24), s.NoShrink(true), s.Padding(4, 0, 0, 0)).Children(func() {
			mode := mui.NewSignal("pomodoro")
			mui.Watch(func() bool { return fm.Timer().Stopwatch }, func(on, _ bool) {
				if on {
					mode.Set("stopwatch")
				} else {
					mode.Set("pomodoro")
				}
			})
			mui.Watch(mode.Get, func(v, _ string) {
				if on := v == "stopwatch"; on != mui.Untrack(fm.Timer).Stopwatch {
					fm.SetStopwatch(on)
				}
			})
			seg := segments("模式", mode, []string{"pomodoro", "stopwatch"}, []string{"番茄", "正计时"})
			seg.Disabled(func() bool { return !fm.Timer().Idle })
			if fv.phone {
				seg.FillEqually().Style(s.Width(240))
			}
			fv.ring()
			fv.controls()
			mui.Show(func() bool { return !fm.Timer().Stopwatch }, fv.cycleDots)
		})
		fv.ambientPanel()
		statTiles(func() []StatTile { return fm.Today().Tiles }, fv.phone)
		mui.Show(func() bool { return len(fm.Today().Sessions) > 0 }, func() {
			mui.Column().Style(panel(fv.phone), s.Padding(14, 16, 8, 16)).Children(func() {
				mui.Row().Style(s.Align(s.Center), s.Padding(0, 0, 6, 0)).Children(func() {
					panelHeading("今天的专注", fv.m)
					mui.Spacer()
					linkButton("全部记录", fv.m, func() { fv.page.Set("records") })
				})
				fv.sessionRows(func() []FocusSessionRow { return fm.Today().Sessions }, false)
			})
		})
	})
}

// linkButton is a small button that does something: on a computer the
// Mac's push button (grey, as the Swift app's plain Button there), on a
// phone a word in the accent colour.
func linkButton(label string, m *Metrics, onClick func()) mui.Element {
	if m != Phone {
		return mui.ButtonBase().Label(label).OnClick(onClick).
			Style(s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6)), s.Height(22), s.Padding(0, 10), s.Radius(11), s.Align(s.Center),
				s.Background(s.LightDark(s.RGBA(0, 0, 0, 0.06), s.RGBA(255, 255, 255, 0.12))), s.Hover(s.Background(s.LightDark(s.RGBA(0, 0, 0, 0.1), s.RGBA(255, 255, 255, 0.16))))).
			Children(func() { mui.Text(label).Style(s.FontSize(m.Sub+1), s.TextColor(TextPrimary), s.NoWrap(true)) })
	}
	return mui.ButtonBase().Label(label).OnClick(onClick).
		Style(s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6)), s.Padding(4, 0)).
		Children(func() { mui.Text(label).Style(s.FontSize(m.Sub+1), s.TextColor(Accent), s.NoWrap(true)) })
}

// ring is the timer's ring: the phase, the clock and the task, the arc of
// what's gone. It ticks on its own (see the top of the file).
func (fv *focusView) ring() {
	fm := fv.fm
	now := mui.NewSignal(fm.Now())
	c := mui.Current()
	var cancel func()
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	var next func()
	next = func() {
		ms := fm.Now()
		wait := time.Duration(1000-ms%1000)*time.Millisecond + 5*time.Millisecond
		cancel = c.After(wait, func() {
			now.Set(fm.Now())
			next()
		})
	}
	mui.WatchFunc(func() FocusTimerView { return fm.Timer() }, func(t, _ FocusTimerView) {
		now.Set(fm.Now())
		stop()
		if t.Running {
			next()
		}
	}, focusTimerEqual)
	if mui.Untrack(fm.Timer).Running {
		next()
	}
	mui.OnCleanup(stop)

	view := mui.NewMemoFunc(func() FocusRingView { return fm.Ring(now.Get()) }, nil)
	size := float32(330)
	if fv.phone {
		size = 290
	}
	ring(size, func() RingSpec {
		v := view.Get()
		tint := Accent
		switch v.Tint {
		case "paused":
			tint = TintOrange
		case "rest":
			tint = TintGreen
		}
		return RingSpec{Track: s.Hex("#8E8E93").Alpha(0.14), Width: 14, Fraction: v.Progress, Color: tint}
	}).Label(func() string { return view.Get().Phase + " " + view.Get().Clock }).Children(func() {
		mui.Column().Style(s.Align(s.Center), s.Gap(10), s.Padding(36), s.Width(s.Fill)).Children(func() {
			mui.Text(func() string { return view.Get().Phase }).
				Style(s.FontSize(fv.m.Sub+1), s.FontWeight(s.Medium), s.TextColor(TextSecondary))
			mui.Text(func() string { return view.Get().Clock }).
				Style(s.FontSize(60), s.FontWeight(s.Light), s.FontFeatures("tnum"), s.TextColor(TextPrimary), s.NoWrap(true), s.LineHeight(1.1))
			task := func() string { return fm.Timer().Task }
			mui.ButtonBase().Label(func() string {
				if t := task(); t != "" {
					return t
				}
				return "选择任务"
			}).Tooltip(func() string {
				if task() != "" {
					return "更换任务"
				}
				return ""
			}).OnClick(func() { fv.picking.Set(true) }).
				Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.Padding(6, 12), s.Radius(999), s.MaxWidth(200),
					s.Background(s.Hex("#8E8E93").Alpha(0.12)), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6))).
				Children(func() {
					mui.DynamicOn(func() bool { return task() == "" }, func(none bool) {
						if none {
							Icon("circle-plus", fv.m.Sub+2, TextSecondary)
						} else {
							Icon("list-checks", fv.m.Sub+2, TextPrimary)
						}
					})
					mui.Text(func() string {
						if t := task(); t != "" {
							return t
						}
						return "选择任务"
					}).Style(s.FontSize(fv.m.Sub+1), s.SingleLine(true), s.MinWidth(0), s.Shrink(1),
						s.TextColor(func() s.Color {
							if task() == "" {
								return TextSecondary
							}
							return TextPrimary
						}))
					mui.Show(func() bool { return task() != "" }, func() {
						Icon("chevron-down", fv.m.SmallIcon, TextSecondary)
					})
				})
		})
	})
}

func focusTimerEqual(a, b FocusTimerView) bool {
	if a.Stopwatch != b.Stopwatch || a.Idle != b.Idle || a.Running != b.Running || a.Focusing != b.Focusing || a.TaskID != b.TaskID || a.Task != b.Task ||
		a.CycleDone != b.CycleDone || a.CycleTotal != b.CycleTotal || len(a.Controls) != len(b.Controls) {
		return false
	}
	for i := range a.Controls {
		if a.Controls[i] != b.Controls[i] {
			return false
		}
	}
	return true
}

// controls are the buttons under the ring, the main one filled.
func (fv *focusView) controls() {
	fm := fv.fm
	key := func() string {
		var ids []string
		for _, c := range fm.Timer().Controls {
			ids = append(ids, c.ID)
		}
		return strings.Join(ids, ",")
	}
	mui.Row().Style(s.Gap(16), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		mui.DynamicOn(key, func(string) {
			for i, c := range mui.Untrack(fm.Timer).Controls {
				fv.control(c, i == 0)
			}
		})
	})
}

func (fv *focusView) control(c FocusControl, main bool) {
	// A computer's: the Mac's large prominent button.
	h, fs, minMain, minOther := float32(28), float32(13), float32(148), float32(96)
	if fv.phone {
		h, fs, minMain, minOther = 48, 15, 140, 100
	}
	fg := TextPrimary
	b := mui.ButtonBase().Label(c.Title).OnClick(func() {
		if c.ID == "abandon" {
			fv.abandoning.Set(true)
			return
		}
		fv.fm.Perform(c.ID)
	}).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(7), s.Height(h), s.Radius(h/2),
		s.Padding(0, 20), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7)), s.NoShrink(true))
	if main {
		fg = TextOnAccent
		b.Style(s.MinWidth(minMain), s.Background(Accent))
	} else {
		if c.ID == "abandon" {
			fg = TintRed
		}
		b.Style(s.MinWidth(minOther), s.Background(FieldFill))
	}
	b.Children(func() {
		switch c.Icon {
		case "play", "pause", "square", "skip-forward":
			FilledIcon(c.Icon, 15, fg)
		default:
			Icon(c.Icon, 16, fg)
		}
		mui.Text(c.Title).Style(s.FontSize(fs), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
	})
}

// cycleDots are the pomodoros toward the long break.
func (fv *focusView) cycleDots() {
	fm := fv.fm
	mui.Row().Style(s.Gap(6), s.NoShrink(true)).Label(func() string {
		t := fm.Timer()
		return "距长休息还有" + strconv.Itoa(t.CycleTotal-t.CycleDone) + "个番茄"
	}).Children(func() {
		mui.DynamicOn(func() int { return fm.Timer().CycleTotal }, func(total int) {
			for i := 0; i < total; i++ {
				mui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.Background(func() s.Color {
					if i < fm.Timer().CycleDone {
						return Accent
					}
					return s.Hex("#8E8E93").Alpha(0.25)
				}))
			}
		})
	})
}

// ambientPanel is 背景音 on the root itself: a tile for each sound, the one
// chosen lit, and its volume. A tile plays its sound at once (a few
// seconds while the timer isn't running; for good while it is).
func (fv *focusView) ambientPanel() {
	fm := fv.fm
	chosen := func() string {
		id := fm.Settings().AmbientSound
		if _, ok := sounds.AmbientByID(id); !ok {
			return ""
		}
		return id
	}
	playing := func() bool { return chosen() != "" && fm.Timer().Focusing }
	pick := func(id string) {
		v := mui.Untrack(fm.Settings)
		if id != mui.Untrack(chosen) {
			v.AmbientSound = id
			fm.SetSettings(v)
		}
		if fm.PreviewAmbient != nil {
			fm.PreviewAmbient(id, v.AmbientVolume)
		}
	}
	volume := mui.NewSignal(float64(mui.Untrack(fm.Settings).AmbientVolume) / 100)
	mui.Watch(func() int { return fm.Settings().AmbientVolume }, func(v, _ int) {
		if percent(volume.Peek()) != v {
			volume.Set(float64(v) / 100)
		}
	})
	mui.Watch(volume.Get, func(x, _ float64) {
		if v := mui.Untrack(fm.Settings); percent(x) != v.AmbientVolume {
			v.AmbientVolume = percent(x)
			fm.SetSettings(v)
		}
	})
	mui.Column().Style(panel(fv.phone), s.Gap(12)).Children(func() {
		mui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			panelHeading("背景音", fv.m)
			mui.Spacer()
			mui.Show(playing, func() { Icon("audio-waveform", fv.m.Sub+2, Accent) })
			mui.Text(func() string {
				if playing() {
					return "正在播放"
				}
				return "专注时循环播放"
			}).Style(s.FontSize(fv.m.Sub), s.TextColor(TextSecondary), s.NoWrap(true))
		})
		ids := []string{""}
		for _, a := range sounds.Ambients {
			ids = append(ids, a.ID)
		}
		across := len(ids)
		if fv.phone {
			across = (across + 1) / 2
		}
		for from := 0; from < len(ids); from += across {
			mui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
				for _, id := range ids[from:min(from+across, len(ids))] {
					fv.ambientTile(id, func() bool { return chosen() == id }, func() { pick(id) })
				}
				// The last row's tiles stay under the ones above.
				for range max(from+across-len(ids), 0) {
					mui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
				}
			})
		}
		mui.Show(func() bool { return chosen() != "" }, func() {
			mui.Row().Style(s.Align(s.Center), s.Gap(10), s.NoShrink(true)).Children(func() {
				Icon("volume-1", 15, TextSecondary)
				mui.Slider(volume, 0.05, 1).Label("背景音音量").Style(s.Grow(1), s.MinWidth(0))
				Icon("volume-2", 15, TextSecondary)
			})
		})
	})
}

// percent is a slider's 0 to 1 as the settings' 1 to 100.
func percent(x float64) int { return max(1, min(100, int(x*100+0.5))) }

// ambientIcons are the tiles' icons ("" is 无).
var ambientIcons = map[string]string{
	"": "volume-x", "chords": "music", "piano": "piano", "rainynight": "cloud-moon-rain", "space": "moon-star", "rain": "cloud-rain", "stream": "droplets",
	"waves": "waves", "fire": "flame", "brown": "audio-waveform", "clock": "clock",
}

// ambientTile is a background sound: its icon in a circle, its name under.
func (fv *focusView) ambientTile(id string, on func() bool, onClick func()) {
	name := "无"
	if a, ok := sounds.AmbientByID(id); ok {
		name = a.Name
	}
	size := float32(40)
	if fv.phone {
		size = 46
	}
	mui.ButtonBase().Label("背景音 "+name).AccessSelected(on).OnClick(onClick).
		Style(s.Direction(s.Vertical), s.Align(s.Center), s.Gap(5), s.Padding(4, 0), s.Grow(1), s.Basis(0), s.MinWidth(0),
			s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6))).
		Children(func() {
			mui.DynamicOn(on, func(on bool) {
				fill, icon, text, weight := FieldFill, TextSecondary, TextSecondary, s.Regular
				if on {
					fill, icon, text, weight = Accent, TextOnAccent, TextPrimary, s.Medium
				}
				mui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center),
					s.Background(fill), s.NoShrink(true)).Children(func() { Icon(ambientIcons[id], size*0.44, icon) })
				mui.Text(name).Style(s.FontSize(fv.m.Caption), s.FontWeight(weight), s.TextColor(text), s.NoWrap(true))
			})
		})
}

// sessionRows are records, a line between them; with a menu to delete
// them when deletable.
func (fv *focusView) sessionRows(rows func() []FocusSessionRow, deletable bool) {
	ids := mui.NewMemoFunc(func() []string {
		var out []string
		for _, r := range rows() {
			out = append(out, r.ID)
		}
		return out
	}, stringsEqual)
	mui.For(ids.Get, func(id string) string { return id }, func(id string) {
		row := mui.NewMemoFunc(func() FocusSessionRow {
			for _, r := range rows() {
				if r.ID == id {
					return r
				}
			}
			return FocusSessionRow{ID: id}
		}, func(a, b FocusSessionRow) bool { return a == b })
		mui.Show(func() bool { ids := ids.Get(); return len(ids) > 0 && ids[0] != id }, func() { Hairline() })
		fv.sessionRow(row.Get, deletable)
	})
}

// sessionRow is a record (FocusSessionRow): its icon, what it was for, when,
// how long.
func (fv *focusView) sessionRow(r func() FocusSessionRow, deletable bool) {
	m := fv.m
	row := mui.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(8, 0), s.NoShrink(true)).Role(mui.RoleListItem).
		Label(func() string { return r().Title + " " + r().Detail + " " + r().Duration })
	if deletable && fv.fm.DeleteRecord != nil {
		row.ContextMenu(func(menu *mui.Menu) {
			id := mui.Untrack(r).ID
			menu.Item("删除").Danger().OnClick(func() { fv.fm.DeleteRecord(id) })
		})
	}
	row.Children(func() {
		mui.Box().Style(s.Width(24), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			mui.DynamicOn(func() string { return r().Icon + strconv.FormatBool(r().Pomodoro) }, func(string) {
				x := mui.Untrack(r)
				color := TextSecondary
				if x.Pomodoro {
					color = TintRed
				}
				Icon(x.Icon, m.Body+1, color)
			})
		})
		mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mui.Text(func() string { return r().Title }).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.SingleLine(true))
			mui.Text(func() string { return r().Detail }).Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary), s.FontFeatures("tnum"))
		})
		mui.Text(func() string { return r().Duration }).Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary), s.FontFeatures("tnum"), s.NoWrap(true))
		if deletable && fv.fm.DeleteRecord != nil && !fv.phone {
			RoundButton("删除", func() { fv.fm.DeleteRecord(mui.Untrack(r).ID) }, func() { Icon("trash-2", 14, TextTertiary) }).
				Style(s.Width(28), s.Height(28), s.Radius(14), s.Padding(0), s.Background(s.Color{}), s.NoShrink(true))
		}
	})
}

// MARK: - Records

// records is 专注记录: every record by day, latest first; 补记 adds one.
func (fv *focusView) records() {
	fm := fv.fm
	effBar(fv.phone, func() { fv.page.Set("") }, func() { pageTitle("专注记录", fv.m) }, func() {
		barButton("补记", "plus", fv.phone, func() { fv.adding.Set(true) })
	})
	effPage(fv.phone, 640, func() {
		mui.Show(func() bool { return len(fm.Days()) == 0 }, func() {
			emptyHint("timer", "还没有专注记录", "开始一个番茄，或者点加号补记一条。", fv.m, "", nil)
		})
		titles := mui.NewMemoFunc(func() []string {
			var out []string
			for _, d := range fm.Days() {
				out = append(out, d.Title)
			}
			return out
		}, stringsEqual)
		mui.For(titles.Get, func(t string) string { return t }, func(title string) {
			day := func() FocusRecordDay {
				for _, d := range fm.Days() {
					if d.Title == title {
						return d
					}
				}
				return FocusRecordDay{Title: title}
			}
			mui.Column().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
				mui.Row().Style(s.Padding(0, 4)).Children(func() {
					mui.Text(title).Style(s.FontSize(fv.m.Sub+1), s.FontWeight(s.Semibold), s.TextColor(TextSecondary))
					mui.Spacer()
					mui.Text(func() string { return day().Total }).Style(s.FontSize(fv.m.Sub+1), s.FontWeight(s.Semibold),
						s.TextColor(TextSecondary), s.FontFeatures("tnum"))
				})
				mui.Column().Style(panel(fv.phone), s.Padding(4, 16)).Children(func() {
					fv.sessionRows(func() []FocusSessionRow { return day().Sessions }, true)
				})
			})
		})
	})
}

// recordEditor is 补记专注.
func (fv *focusView) recordEditor(p mui.Element) {
	fm := fv.fm
	today := mui.Untrack(fm.Today).Day
	kind := mui.NewSignal("pomodoro")
	day := mui.NewSignal(today)
	start := mui.NewSignal(9 * 60)
	minutes := mui.NewSignal(25)
	task := mui.NewSignal("")
	note := mui.NewSignal("")
	save := func() {
		fv.adding.Set(false)
		d := day.Peek()
		if d > today {
			d = today
		}
		fm.AddRecord(FocusRecordDraft{Day: d, Start: start.Peek(), Minutes: minutes.Peek(), Stopwatch: kind.Peek() == "stopwatch",
			TaskID: task.Peek(), Note: strings.TrimSpace(note.Peek())})
	}
	sheet(p, func() string { return "补记专注" }, 420, "添加", nil, func() { fv.adding.Set(false) }, save, func() {
		sheetSection("", "", func() {
			mui.Box().Style(s.Padding(10, 0), s.NoShrink(true)).Children(func() {
				segments("类型", kind, []string{"pomodoro", "stopwatch"}, []string{"番茄", "正计时"}).FillEqually()
			})
			Hairline()
			sheetRow("日期", func() { dayInput("日期", day) })
			Hairline()
			sheetRow("开始", func() { minuteInput("开始", start.Get, start.Set) })
			Hairline()
			sheetRow("时长", func() {
				intStepper("时长", minutes, 1, 600, 5, func(m int) string { return focusDurationText(m * 60) })
			})
		})
		sheetSection("", "", func() {
			choices := append([]Choice{{ID: "", Title: "不关联"}}, mui.Untrack(fm.Tasks)...)
			sheetRow("任务", func() { selectOf("任务", task, choices) })
			Hairline()
			typed(mui.TextInputBase(note)).Placeholder("备注").Label("备注").
				Style(s.FontSize(13), s.TextColor(TextPrimary), s.PlaceholderColor(TextTertiary), s.Padding(11, 0), s.NoShrink(true))
		})
	})
}

// focusDurationText is durationText: 1小时25分, 25分.
func focusDurationText(seconds int) string {
	m := max(seconds, 0) / 60
	if m >= 60 {
		if m%60 == 0 {
			return strconv.Itoa(m/60) + "小时"
		}
		return strconv.Itoa(m/60) + "小时" + strconv.Itoa(m%60) + "分"
	}
	return strconv.Itoa(m) + "分"
}

// MARK: - Settings

// settings is 专注设置: the lengths, 自动开始下一个, the chimes and the
// background sound (each played as it is picked).
func (fv *focusView) settings() {
	fm := fv.fm
	effBar(fv.phone, func() { fv.page.Set("") }, func() { pageTitle("专注设置", fv.m) }, nil)
	start := mui.Untrack(fm.Settings)
	pomodoro := mui.NewSignal(start.Pomodoro)
	short := mui.NewSignal(start.ShortBreak)
	long := mui.NewSignal(start.LongBreak)
	every := mui.NewSignal(start.LongBreakEvery)
	auto := mui.NewSignal(start.AutoStartNext)
	sound := mui.NewSignal(start.EndSound)
	focusEnd := mui.NewSignal(knownChime(start.FocusEndSound, sounds.DefaultFocusEndChime))
	breakEnd := mui.NewSignal(knownChime(start.BreakEndSound, sounds.DefaultBreakEndChime))
	ambientStart := start.AmbientSound
	if _, ok := sounds.AmbientByID(ambientStart); !ok {
		ambientStart = ""
	}
	ambient := mui.NewSignal(ambientStart)
	volume := mui.NewSignal(float64(start.AmbientVolume) / 100)
	draft := func() FocusSettingsView {
		return FocusSettingsView{Pomodoro: pomodoro.Get(), ShortBreak: short.Get(), LongBreak: long.Get(), LongBreakEvery: every.Get(),
			AutoStartNext: auto.Get(), EndSound: sound.Get(), FocusEndSound: focusEnd.Get(), BreakEndSound: breakEnd.Get(),
			AmbientSound: ambient.Get(), AmbientVolume: percent(volume.Get())}
	}
	// What is picked plays, so it can be heard before it's kept.
	preview := func(v, old string) {
		if v != old && v != chimeNone && fm.PreviewChime != nil {
			fm.PreviewChime(v)
		}
	}
	mui.Watch(focusEnd.Get, preview)
	mui.Watch(breakEnd.Get, preview)
	mui.Watch(ambient.Get, func(v, old string) {
		if v != old && fm.PreviewAmbient != nil {
			fm.PreviewAmbient(v, draft().AmbientVolume)
		}
	})
	mui.Watch(draft, func(v, _ FocusSettingsView) {
		if v != mui.Untrack(fm.Settings) {
			fm.SetSettings(v)
		}
	})
	minutes := func(m int) string { return strconv.Itoa(m) + "分钟" }
	effPage(fv.phone, 560, func() {
		mui.Column().Style(s.NoShrink(true)).Children(func() {
			sheetSection("时长", "", func() {
				sheetRow("番茄", func() { intStepper("番茄", pomodoro, 5, 120, 5, minutes) })
				Hairline()
				sheetRow("短休息", func() { intStepper("短休息", short, 1, 30, 1, minutes) })
				Hairline()
				sheetRow("长休息", func() { intStepper("长休息", long, 5, 60, 5, minutes) })
				Hairline()
				sheetRow("长休息间隔", func() {
					intStepper("长休息间隔", every, 2, 8, 1, func(n int) string { return "每" + strconv.Itoa(n) + "个番茄" })
				})
			})
			sheetSection("", "自动开始：番茄结束后直接开始休息，休息结束后直接开始下一个番茄。不足5分钟的专注不会记录。", func() {
				sheetRow("自动开始下一个", func() { boolSwitch("自动开始下一个", auto.Get, auto.Set) })
			})
			sheetSection("声音", "", func() {
				sheetRow("结束提示音", func() { boolSwitch("结束提示音", sound.Get, sound.Set) })
				mui.Show(sound.Get, func() {
					Hairline()
					sheetRow("番茄结束", func() { selectOf("番茄结束", focusEnd, chimeChoices()) })
					Hairline()
					sheetRow("休息结束", func() { selectOf("休息结束", breakEnd, chimeChoices()) })
				})
			})
			sheetSection("", "背景音在专注时循环播放，暂停、休息和结束时停下。", func() {
				sheetRow("背景音", func() { selectOf("背景音", ambient, ambientChoices()) })
				mui.Show(func() bool { return ambient.Get() != "" }, func() {
					Hairline()
					sheetRow("音量", func() {
						mui.Slider(volume, 0.05, 1).Label("背景音音量").Style(s.Width(160))
					})
				})
			})
		})
	})
}

// chimeNone is the chime that is silence (domain.FocusSoundNone).
const chimeNone = "none"

// knownChime is id if it is a chime this version has (or 无), else def.
func knownChime(id, def string) string {
	if _, ok := sounds.ChimeByID(id); ok || id == chimeNone {
		return id
	}
	return def
}

// chimeChoices are the chimes, then 无.
func chimeChoices() []Choice {
	out := make([]Choice, 0, len(sounds.Chimes)+1)
	for _, c := range sounds.Chimes {
		out = append(out, Choice{ID: c.ID, Title: c.Name})
	}
	return append(out, Choice{ID: chimeNone, Title: "无"})
}

// ambientChoices are 无, then the background sounds.
func ambientChoices() []Choice {
	out := []Choice{{ID: "", Title: "无"}}
	for _, a := range sounds.Ambients {
		out = append(out, Choice{ID: a.ID, Title: a.Name})
	}
	return out
}

// MARK: - Dialogs

func (fv *focusView) dialogs() {
	fm := fv.fm
	mui.AlertDialog(fv.abandoning, "放弃这次专注？", func() string { return fm.AbandonMessage() },
		mui.AlertButton{Label: "取消"},
		mui.AlertButton{Label: "放弃", Destructive: true, OnClick: func() { fm.Perform("abandon") }})
	mui.Dialog(fv.adding, fv.recordEditor)
	mui.Dialog(fv.picking, fv.picker)
}

// picker is 专注于: the open tasks under a field that searches them and,
// Return or the first row, names a new one.
func (fv *focusView) picker(p mui.Element) {
	fm := fv.fm
	query := mui.NewSignal("")
	pick := mui.NewMemoFunc(func() FocusPick { return fm.Pick(query.Get()) }, nil)
	selected := mui.Untrack(fm.Timer).TaskID
	choose := func(id string) {
		fv.picking.Set(false)
		fm.SetTask(id)
	}
	add := func() {
		if fm.CreateTask == nil {
			return
		}
		text := query.Peek()
		fv.picking.Set(false)
		fm.CreateTask(text)
	}
	p.Style(dialogPanel, s.Width(dialogWidth(420)))
	mui.Text("专注于").Style(dialogTitle).Role(mui.RoleHeading)
	mui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(8, 10), s.Margin(0, 16, 10, 16), s.Radius(10),
		s.Background(FieldFill), s.NoShrink(true)).Children(func() {
		Icon("search", 15, TextSecondary)
		placeholder := "搜索任务"
		if fm.CreateTask != nil {
			placeholder = "搜索或新建任务"
		}
		in := submitOn(mui.TextInputBase(query).Placeholder(placeholder), func() {
			if l := pick.Peek(); l.Exact != "" {
				choose(l.Exact)
			} else if l.NewTitle != "" {
				add()
			}
		}).Label(placeholder).Style(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.TextColor(TextPrimary), s.PlaceholderColor(TextTertiary))
		// On a computer the keyboard is at hand: type straight away.
		if !fv.phone {
			in.AutoFocus()
		}
	})
	mui.ScrollView().Style(s.Padding(0, 16), s.Height(dialogHeight(360)), s.MinHeight(0), s.Shrink(1)).Children(func() {
		mui.Column().Style(s.Gap(0), s.Padding(0, 0, 4, 0)).Children(func() {
			mui.Show(func() bool { return pick.Get().NewTitle != "" }, func() {
				pickRow(func() string { return "新建任务“" + pick.Get().NewTitle + "”" }, func() string { return pick.Get().NewDetail },
					"circle-plus", Accent, false, add)
			})
			if selected != "" {
				mui.Show(func() bool { return query.Get() == "" }, func() {
					pickRow(func() string { return "不关联任务" }, func() string { return "" }, "circle-minus", TextPrimary, false,
						func() { choose("") })
				})
			}
			ids := mui.NewMemoFunc(func() []string {
				var out []string
				for _, t := range pick.Get().Tasks {
					out = append(out, t.ID)
				}
				return out
			}, stringsEqual)
			mui.For(ids.Get, func(id string) string { return id }, func(id string) {
				t := mui.NewMemoFunc(func() FocusPickTask {
					for _, t := range pick.Get().Tasks {
						if t.ID == id {
							return t
						}
					}
					return FocusPickTask{ID: id}
				}, func(a, b FocusPickTask) bool { return a == b })
				pickRow(func() string { return t.Get().Title }, func() string { return t.Get().List }, "", TextPrimary, id == selected,
					func() { choose(id) })
			})
			mui.Show(func() bool { return pick.Get().Hint != "" }, func() {
				mui.Text(func() string { return pick.Get().Hint }).Style(s.FontSize(13), s.TextColor(TextSecondary), s.Padding(10, 4))
			})
		})
	})
	mui.Row().Style(dialogFoot).Children(func() {
		mui.Button("取消").OnClick(func() { fv.picking.Set(false) })
	})
}

// pickRow is a row of the picker.
func pickRow(title, detail func() string, icon string, color s.Color, checked bool, onClick func()) {
	mui.ButtonBase().Label(title).OnClick(onClick).
		Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Padding(7, 6), s.Radius(6), s.NoShrink(true),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(RowHover)), s.Pressed(s.Opacity(0.6))).
		Children(func() {
			if icon != "" {
				Icon(icon, 16, color)
			}
			mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mui.Text(title).Style(s.FontSize(14), s.TextColor(color), s.SingleLine(true))
				mui.Show(func() bool { return detail() != "" }, func() {
					mui.Text(detail).Style(s.FontSize(12), s.TextColor(TextSecondary), s.SingleLine(true))
				})
			})
			if checked {
				Icon("check", 15, Accent)
			}
		})
}
