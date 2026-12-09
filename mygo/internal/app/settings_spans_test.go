package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
)

// 时间段默认时长: Swift's choices (60 分钟 to start), kept on the device.
func TestSpanMinutesSetting(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	f.openSettings()
	f.tab("任务")
	f.has("时间段默认时长", "1小时", "设置只保存在这台设备上。")
	golden.Match(t, f.tt, "testdata/settings-tasks-1280-light.png")
	f.pick("时间段默认时长", "1小时30分钟")
	if got := f.settings.Settings().Defaults.SpanMinutes; got != 90 {
		t.Fatalf("span %d", got)
	}
	if got := data.NewLocalSettings(context.Background(), f.db).Settings().Defaults.SpanMinutes; got != 90 {
		t.Errorf("stored %d", got)
	}
	f.has("1小时30分钟")
}
