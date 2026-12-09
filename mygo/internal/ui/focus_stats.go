package ui

// 专注统计 (Efficiency/Focus/FocusStatsView.swift): today's and all-time
// totals, focus per day, week or month as bars, where the time went (by
// task or by list) as a ring of slices, and one day's timeline.

import (
	"math"
	"strconv"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// sliceColors are the slices' colours, in order (Charts' default).
var sliceColors = []s.Color{TintBlue, TintGreen, TintOrange, TintPurple, TintRed, TintTeal, TintYellow, TintPink}

func (fv *focusView) stats() {
	fm := fv.fm
	bucket := mui.NewSignal("day")
	byList := mui.NewSignal("task")
	day := mui.NewSignal("")
	st := mui.NewMemoFunc(func() FocusStats {
		return fm.Stats(FocusStatsQuery{Bucket: bucket.Get(), ByList: byList.Get() == "list", Day: day.Get()})
	}, nil)
	effBar(fv.phone, func() { fv.page.Set("") }, func() { pageTitle("专注统计", fv.m) }, nil)
	effPage(fv.phone, 640, func() {
		statTiles(func() []StatTile { return st.Get().Tiles }, fv.phone)

		// 专注时长
		mui.Column().Style(panel(fv.phone), s.Gap(12)).Children(func() {
			mui.Row().Style(s.Align(s.Center)).Children(func() {
				panelHeading("专注时长", fv.m)
				mui.Spacer()
				segments("按", bucket, []string{"day", "week", "month"}, []string{"日", "周", "月"}).FillEqually().Style(s.Width(150))
			})
			mui.Text(func() string { return st.Get().Summary }).Style(s.FontSize(fv.m.Sub+1), s.TextColor(TextSecondary))
			fv.bars(func() []FocusBarView { return st.Get().Bars }).Label(func() string { return st.Get().BarsLabel })
		})

		// 专注分布
		mui.Column().Style(panel(fv.phone), s.Gap(12)).Children(func() {
			mui.Row().Style(s.Align(s.Center)).Children(func() {
				panelHeading("专注分布", fv.m)
				mui.Spacer()
				segments("按", byList, []string{"task", "list"}, []string{"任务", "清单"}).FillEqually().Style(s.Width(120))
			})
			mui.Show(func() bool { return len(st.Get().Slices) == 0 }, func() {
				mui.Text("这段时间还没有专注记录").Style(s.FontSize(fv.m.Sub+1), s.TextColor(TextSecondary), s.AlignSelf(s.Center),
					s.Padding(30, 0))
			}, func() {
				layout := mui.Row().Style(s.Gap(20), s.Align(s.Center))
				if fv.phone {
					// Too narrow for the names beside the ring.
					layout = mui.Column().Style(s.Gap(16), s.Align(s.Stretch))
				}
				layout.Children(func() {
					fv.donut(func() []FocusSliceView { return st.Get().Slices })
					mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
						mui.For(func() []int {
							out := make([]int, len(st.Get().Slices))
							for i := range out {
								out[i] = i
							}
							return out
						}, func(i int) int { return i }, func(i int) {
							slice := func() FocusSliceView {
								if all := st.Get().Slices; i < len(all) {
									return all[i]
								}
								return FocusSliceView{}
							}
							mui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								mui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(sliceColors[i%len(sliceColors)]))
								mui.Text(func() string { return slice().Name }).Style(s.FontSize(fv.m.Sub+1), s.TextColor(TextPrimary),
									s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
								mui.Spacer()
								mui.Text(func() string { return slice().Text }).Style(s.FontSize(fv.m.Sub+1), s.TextColor(TextSecondary),
									s.FontFeatures("tnum"), s.NoWrap(true))
							})
						})
					})
				})
			})
		})

		// 专注时间轴
		mui.Column().Style(panel(fv.phone), s.Gap(12)).Children(func() {
			mui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				panelHeading("专注时间轴", fv.m)
				mui.Spacer()
				RoundButton("前一天", func() { day.Set(st.Peek().Prev) }, func() { Icon("chevron-left", 15, Accent) }).
					Style(s.Width(28), s.Height(28), s.Radius(14), s.Padding(0), s.Background(s.Color{}))
				mui.Text(func() string { return st.Get().DayTitle }).Style(s.FontSize(fv.m.Sub+1), s.TextColor(TextPrimary), s.NoWrap(true))
				RoundButton("后一天", func() { day.Set(st.Peek().Next) }, func() { Icon("chevron-right", 15, Accent) }).
					Disabled(func() bool { return st.Get().Next == "" }).
					Style(s.Width(28), s.Height(28), s.Radius(14), s.Padding(0), s.Background(s.Color{}))
			})
			fv.dayBar(func() []FocusSpan { return st.Get().Timeline })
			mui.Show(func() bool { return len(st.Get().DaySessions) == 0 }, func() {
				mui.Text("这天没有专注").Style(s.FontSize(fv.m.Sub+1), s.TextColor(TextSecondary))
			}, func() {
				mui.Column().Children(func() {
					fv.sessionRows(func() []FocusSessionRow { return st.Get().DaySessions }, false)
				})
			})
		})
	})
}

// niceStep is the gridlines' step in minutes for a chart up to top.
func niceStep(top float64) float64 {
	for _, step := range []float64{5, 10, 15, 30, 60, 120, 180, 240, 360, 600, 1200, 2400, 6000} {
		if top/step <= 4 {
			return step
		}
	}
	return math.Ceil(top / 4)
}

func minuteLabel(m float64) string {
	n := int(m)
	if n >= 60 && n%60 == 0 {
		return strconv.Itoa(n/60) + "时"
	}
	return strconv.Itoa(n) + "分"
}

// bars is the bar chart: minutes up the left, the bars' labels under them.
func (fv *focusView) bars(bars func() []FocusBarView) mui.Element {
	const height = 200
	scale := func() (top, step float64) {
		peak := 0.0
		for _, b := range bars() {
			peak = max(peak, b.Minutes)
		}
		step = niceStep(max(peak, 1))
		top = math.Max(step, math.Ceil(peak/step)*step)
		return top, step
	}
	ticks := func() []float64 {
		top, step := scale()
		var out []float64
		for v := top; v >= 0; v -= step {
			out = append(out, v)
		}
		return out
	}
	var chart mui.Element
	col := mui.Column().Style(s.Gap(4), s.NoShrink(true))
	col.Children(func() {
		mui.Row().Style(s.Height(height), s.Gap(6)).Children(func() {
			// The minutes, top to bottom, level with the lines.
			// Each label on a line of no height, so its middle is level
			// with its gridline.
			mui.Column().Style(s.Width(34), s.Height(height), s.Justify(s.SpaceBetween), s.NoShrink(true)).Children(func() {
				mui.For(func() []float64 { return ticks() }, func(v float64) float64 { return v }, func(v float64) {
					mui.Column().Style(s.Height(0), s.Justify(s.Center), s.Align(s.End), s.Overflow(s.Visible)).Children(func() {
						mui.Text(minuteLabel(v)).Style(s.FontSize(10.5), s.TextColor(TextSecondary), s.FontFeatures("tnum"), s.NoWrap(true),
							s.NoShrink(true))
					})
				})
			})
			chart = mui.Box().Ref(&chart).Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Draw(func(p *mui.Painter, r mui.Rect) {
				bs := mui.Untrack(bars)
				var top, step float64
				mui.Untrack(func() int { top, step = scale(); return 0 })
				for v := 0.0; v <= top+0.01; v += step {
					y := r.Y + r.H - float32(v/top)*r.H
					p.Fill(mui.Rect{X: r.X, Y: y - 0.5, W: r.W, H: 1}, Separator, 0)
				}
				if len(bs) == 0 {
					return
				}
				slot := r.W / float32(len(bs))
				w := min(slot*0.6, 28)
				for i, b := range bs {
					h := float32(b.Minutes/top) * r.H
					if h <= 0 {
						continue
					}
					x := r.X + slot*float32(i) + (slot-w)/2
					p.Fill(mui.Rect{X: x, Y: r.Y + r.H - h, W: w, H: h}, Accent, min(4, h/2))
				}
			})
			mui.WatchFunc(bars, func(_, _ []FocusBarView) { chart.Repaint() }, nil)
		})
		mui.Row().Style(s.Margin(0, 0, 0, 40)).Children(func() {
			mui.For(func() []int {
				out := make([]int, len(bars()))
				for i := range out {
					out[i] = i
				}
				return out
			}, func(i int) int { return i }, func(i int) {
				mui.Text(func() string {
					if bs := bars(); i < len(bs) {
						return bs[i].Label
					}
					return ""
				}).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(10.5), s.TextColor(TextSecondary), s.TextAlign(s.Center),
					s.SingleLine(true), s.FontFeatures("tnum"))
			})
		})
	})
	return col
}

// donut is 专注分布's ring: a slice per row, with gaps.
func (fv *focusView) donut(slices func() []FocusSliceView) {
	var box mui.Element
	box = mui.Box().Ref(&box).Style(s.Width(120), s.Height(120), s.NoShrink(true), s.AlignSelf(s.Center)).Draw(func(p *mui.Painter, r mui.Rect) {
		ss := mui.Untrack(slices)
		total := 0
		for _, x := range ss {
			total += x.Seconds
		}
		if total == 0 {
			return
		}
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		outer := r.W / 2
		width := outer * 0.38
		rad := outer - width/2
		gap := 0.006
		from := 0.0
		for i, x := range ss {
			f := float64(x.Seconds) / float64(total)
			a, b := from+gap, from+f-gap
			if len(ss) == 1 {
				a, b = 0, 1
			}
			if b > a {
				p.StrokePath(arc(cx, cy, rad, a, b), width, sliceColors[i%len(sliceColors)])
			}
			from += f
		}
	})
	mui.WatchFunc(slices, func(_, _ []FocusSliceView) { box.Repaint() }, nil)
}

// dayBar is the day's 24 hours as a bar with each session on it.
func (fv *focusView) dayBar(spans func() []FocusSpan) {
	var bar mui.Element
	mui.Column().Style(s.Gap(4), s.NoShrink(true)).Label(func() string {
		return "这天专注了" + strconv.Itoa(len(spans())) + "次"
	}).Children(func() {
		bar = mui.Box().Ref(&bar).Style(s.Height(24), s.Width(s.Fill)).Draw(func(p *mui.Painter, r mui.Rect) {
			p.Fill(r, s.Hex("#8E8E93").Alpha(0.12), 6)
			for _, x := range mui.Untrack(spans) {
				c := Accent
				if x.Stopwatch {
					c = TintTeal
				}
				w := max(r.W*float32(x.End-x.Start)/1440, 2)
				p.Fill(mui.Rect{X: r.X + r.W*float32(x.Start)/1440, Y: r.Y, W: w, H: r.H}, c, 3)
			}
		})
		mui.WatchFunc(spans, func(_, _ []FocusSpan) { bar.Repaint() }, nil)
		mui.Row().Style(s.Justify(s.SpaceBetween)).Children(func() {
			for _, h := range []string{"0", "6", "12", "18", "24"} {
				mui.Text(h).Style(s.FontSize(10.5), s.TextColor(TextSecondary), s.FontFeatures("tnum"))
			}
		})
	})
}
