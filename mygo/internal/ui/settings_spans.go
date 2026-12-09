package ui

// 时间段默认时长 (TaskDefaultsSection's second part): how long a span lasts
// when a task first gets one in the date editor; kept on this device.

import mui "github.com/egoist/mygo/ui"

// spansSection is the section, when the model has it.
func spansSection(sm *SettingsModel, m *Metrics) {
	if sm.SetSpanMinutes == nil {
		return
	}
	formCard(m, func() {
		formRow(m, func() {
			mui.Text("时间段默认时长").Style(formTitle(m))
			choiceSelect("时间段默认时长", func() []Choice { return sm.Values().SpanMinutes }, sm.SetSpanMinutes)
		})
	})
	formFooter(m, func() { formNote("设置只保存在这台设备上。", m) })
}
