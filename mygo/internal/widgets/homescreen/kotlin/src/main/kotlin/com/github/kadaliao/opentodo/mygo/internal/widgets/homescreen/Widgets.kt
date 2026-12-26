package com.github.kadaliao.opentodo.mygo.internal.widgets.homescreen

// Drawing the widgets from the stored snapshot (Homescreen.kt), as of the
// moment they're drawn: 今天's entry for now, the focus view for now (its
// clock a Chronometer while it runs, which counts by itself), 习惯 and 倒数日
// (EfficiencyWidgets.kt); 快速添加 needs no snapshot. Each drawing
// sets one alarm for the next moment something changes by itself (a task
// turns due, midnight, a countdown runs out), which draws them again. A
// click opens MyGoActivity with MyGo's notification extra: the app hears it
// as App.OnNotificationClick, with the snapshot's ID.

import android.app.AlarmManager
import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.os.SystemClock
import android.text.format.DateUtils
import android.util.TypedValue
import android.view.View
import android.widget.RemoteViews
import dev.mygo.MyGoActivity
import org.json.JSONObject

/** A widget of any kind, placed, resized or woken: all are drawn at once. */
abstract class DrawnWidgetProvider : AppWidgetProvider() {
    override fun onUpdate(context: Context, manager: AppWidgetManager, appWidgetIds: IntArray) {
        WidgetDrawing.drawAll(context)
    }

    override fun onAppWidgetOptionsChanged(context: Context, manager: AppWidgetManager, appWidgetId: Int, newOptions: Bundle) {
        WidgetDrawing.drawAll(context)
    }
}

class TodayWidgetProvider : DrawnWidgetProvider()

class QuickAddWidgetProvider : DrawnWidgetProvider()

class FocusWidgetProvider : DrawnWidgetProvider()

/** A widget's button (ACTION_PRESS) and the widgets' own wake-up (ACTION_TICK). */
class WidgetPressReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        when (intent.action) {
            ACTION_PRESS -> {
                val action = intent.getStringExtra("action") ?: return
                WidgetStore.press(context, action, intent.getStringExtra("taskId") ?: "")
                WidgetDrawing.drawAll(context)
            }
            ACTION_TICK -> WidgetDrawing.drawAll(context)
        }
    }

    companion object {
        const val ACTION_PRESS = "com.github.kadaliao.opentodo.widgets.PRESS"
        const val ACTION_TICK = "com.github.kadaliao.opentodo.widgets.TICK"
    }
}

internal object WidgetDrawing {
    fun ids(ctx: Context, cls: Class<*>): IntArray =
        AppWidgetManager.getInstance(ctx).getAppWidgetIds(ComponentName(ctx, cls))

    /** Draws every widget as of now, and wakes up for the next change. */
    fun drawAll(ctx: Context) {
        val manager = AppWidgetManager.getInstance(ctx)
        val s = WidgetStore.snapshot(ctx)
        val now = System.currentTimeMillis()
        var wake: Long? = null
        fun each(cls: Class<*>, draw: (Int, Bundle) -> Pair<RemoteViews, Long?>) {
            for (id in ids(ctx, cls)) {
                val (views, next) = draw(id, manager.getAppWidgetOptions(id))
                manager.updateAppWidget(id, views)
                wake = earliest(wake, next)
            }
        }
        each(TodayWidgetProvider::class.java) { _, options -> today(ctx, s, now, options) }
        each(QuickAddWidgetProvider::class.java) { _, options -> quickAdd(ctx, options) to null }
        each(CountdownWidgetProvider::class.java) { id, options -> EfficiencyDrawing.countdown(ctx, s, now, options, WidgetStore.picked(ctx, id)) }
        each(HabitsWidgetProvider::class.java) { _, options -> EfficiencyDrawing.habits(ctx, s, now, options) }
        each(FocusWidgetProvider::class.java) { _, options -> focus(ctx, s, now, options) }
        schedule(ctx, wake)
    }

    private fun earliest(a: Long?, b: Long?): Long? = if (a == null) b else if (b == null) a else minOf(a, b)

    /**
     * What a part of the snapshot shows at now, and when that changes: of
     * its entries the last that has begun (one not opened for longer than
     * they go stays at the last), and the next one's moment.
     */
    fun entry(part: JSONObject, now: Long): Pair<JSONObject, Long?> {
        val entries = part.optJSONArray("entries")
        var entry: JSONObject? = null
        for (i in 0 until (entries?.length() ?: 0)) {
            val e = entries!!.optJSONObject(i) ?: continue
            if (entry != null && e.optLong("from") > now) return entry to e.optLong("from")
            entry = e
        }
        return (entry ?: JSONObject()) to null
    }

    // MARK: - 今天

    private fun today(ctx: Context, s: JSONObject?, now: Long, options: Bundle): Pair<RemoteViews, Long?> {
        val v = RemoteViews(ctx.packageName, R.layout.opentodo_widget_today)
        v.removeAllViews(R.id.opentodo_today_rows)
        val t = s?.optJSONObject("today")
        if (t == null) {
            v.setViewVisibility(R.id.opentodo_today_empty, View.VISIBLE)
            v.setViewVisibility(R.id.opentodo_today_add, View.GONE)
            launch(ctx)?.let { v.setOnClickPendingIntent(android.R.id.background, it) }
            return v to null
        }
        val (e, next) = entry(t, now)
        val height = options.getInt(AppWidgetManager.OPTION_APPWIDGET_MAX_HEIGHT, 110)
        val width = options.getInt(AppWidgetManager.OPTION_APPWIDGET_MIN_WIDTH, 250)
        val small = width < 200

        v.setTextViewText(R.id.opentodo_today_title, t.optString("title"))
        v.setTextViewText(R.id.opentodo_today_day, e.optString("day"))
        v.setViewVisibility(R.id.opentodo_today_day, if (small) View.GONE else View.VISIBLE)
        val total = e.optInt("total")
        val overdue = e.optInt("overdue") > 0
        v.setTextViewText(R.id.opentodo_today_count, total.toString())
        v.setTextViewText(R.id.opentodo_today_count_overdue, total.toString())
        v.setViewVisibility(R.id.opentodo_today_count, if (total > 0 && !overdue) View.VISIBLE else View.GONE)
        v.setViewVisibility(R.id.opentodo_today_count_overdue, if (total > 0 && overdue) View.VISIBLE else View.GONE)
        v.setContentDescription(R.id.opentodo_today_add, t.optString("addLabel"))
        open(ctx, t.optString("open"))?.let { v.setOnClickPendingIntent(R.id.opentodo_today_header, it) }
        open(ctx, t.optString("add"))?.let { v.setOnClickPendingIntent(R.id.opentodo_today_add, it) }

        val lines = e.optJSONArray("lines")
        val count = lines?.length() ?: 0
        // As many lines as fit: the header, 还有 N 项 and the padding take
        // about 70dp, a line 34dp.
        val fit = maxOf((height - 70) / 34, 1)
        val shown = minOf(count, fit)
        for (i in 0 until shown) {
            v.addView(R.id.opentodo_today_rows, line(ctx, lines!!.getJSONObject(i), small))
        }
        v.setViewVisibility(R.id.opentodo_today_empty, if (total == 0) View.VISIBLE else View.GONE)
        v.setTextViewText(R.id.opentodo_today_empty, t.optString("empty"))
        val more = total - shown
        v.setViewVisibility(R.id.opentodo_today_more, if (more > 0) View.VISIBLE else View.GONE)
        v.setTextViewText(R.id.opentodo_today_more, t.optString("more").replace("%d", more.toString()))
        return v to next
    }

    private fun line(ctx: Context, l: JSONObject, small: Boolean): RemoteViews {
        val r = RemoteViews(ctx.packageName, R.layout.opentodo_widget_today_row)
        r.setImageViewResource(R.id.opentodo_row_check, when (l.optInt("priority")) {
            3 -> R.drawable.opentodo_widget_check_high
            2 -> R.drawable.opentodo_widget_check_medium
            1 -> R.drawable.opentodo_widget_check_low
            else -> R.drawable.opentodo_widget_check_none
        })
        r.setContentDescription(R.id.opentodo_row_check, l.optString("check"))
        r.setTextViewText(R.id.opentodo_row_title, l.optString("title"))
        if (small) r.setTextViewTextSize(R.id.opentodo_row_title, TypedValue.COMPLEX_UNIT_SP, 13f)
        val time = l.optString("time")
        val overdue = l.optBoolean("overdue")
        val showTime = !small && time.isNotEmpty()
        r.setTextViewText(R.id.opentodo_row_time, time)
        r.setTextViewText(R.id.opentodo_row_time_overdue, time)
        r.setViewVisibility(R.id.opentodo_row_time, if (showTime && !overdue) View.VISIBLE else View.GONE)
        r.setViewVisibility(R.id.opentodo_row_time_overdue, if (showTime && overdue) View.VISIBLE else View.GONE)
        r.setViewVisibility(R.id.opentodo_row_repeat, if (showTime && l.optBoolean("repeats")) View.VISIBLE else View.GONE)
        val id = l.optString("id")
        r.setOnClickPendingIntent(R.id.opentodo_row_check, press(ctx, "done", id))
        open(ctx, l.optString("open"))?.let { r.setOnClickPendingIntent(R.id.opentodo_row_body, it) }
        return r
    }

    // MARK: - 快速添加

    private fun quickAdd(ctx: Context, options: Bundle): RemoteViews {
        val width = options.getInt(AppWidgetManager.OPTION_APPWIDGET_MIN_WIDTH, 110)
        val height = options.getInt(AppWidgetManager.OPTION_APPWIDGET_MAX_HEIGHT, 110)
        val small = width < 100 || height < 100
        val v = RemoteViews(ctx.packageName, if (small) R.layout.opentodo_widget_quick_add_small else R.layout.opentodo_widget_quick_add)
        // As the + of 今天 (ClickAdd in internal/widgets/actions.go).
        open(ctx, "widget:add")?.let { v.setOnClickPendingIntent(android.R.id.background, it) }
        return v
    }

    // MARK: - 专注

    private fun focus(ctx: Context, s: JSONObject?, now: Long, options: Bundle): Pair<RemoteViews, Long?> {
        val v = RemoteViews(ctx.packageName, R.layout.opentodo_widget_focus)
        val f = s?.optJSONObject("focus")
        val current = f?.let { FocusTime.current(it, now) }
        if (f == null || current == null) {
            v.setViewVisibility(R.id.opentodo_focus_placeholder, View.VISIBLE)
            v.setViewVisibility(R.id.opentodo_focus_clock, View.GONE)
            launch(ctx)?.let { v.setOnClickPendingIntent(android.R.id.background, it) }
            return v to null
        }
        val (view, anchor) = current
        val height = options.getInt(AppWidgetManager.OPTION_APPWIDGET_MAX_HEIGHT, 110)
        v.setTextViewText(R.id.opentodo_focus_title, f.optString("title"))
        v.setTextViewText(R.id.opentodo_focus_phase, view.optString("title"))
        val phase = view.optString("phase")
        val color = ctx.getColor(when (phase) {
            "focusing" -> R.color.opentodo_widget_accent
            "resting" -> R.color.opentodo_widget_low
            "paused" -> R.color.opentodo_widget_medium
            else -> R.color.opentodo_widget_primary
        })
        var next: Long? = null
        val clock = view.optJSONObject("clock") ?: JSONObject()
        val reading = FocusTime.reading(view, anchor, now)
        val mode = clock.optString("mode")
        val running = (mode == "down" && reading > 0) || mode == "up"
        if (running) {
            val base = if (mode == "down") SystemClock.elapsedRealtime() + reading else SystemClock.elapsedRealtime() - reading
            v.setChronometer(R.id.opentodo_focus_clock, base, null, true)
            v.setChronometerCountDown(R.id.opentodo_focus_clock, mode == "down")
            v.setTextColor(R.id.opentodo_focus_clock, color)
            v.setViewVisibility(R.id.opentodo_focus_clock, View.VISIBLE)
            v.setViewVisibility(R.id.opentodo_focus_clock_still, View.GONE)
            if (mode == "down") next = now + reading
        } else {
            v.setChronometer(R.id.opentodo_focus_clock, SystemClock.elapsedRealtime(), null, false)
            v.setTextViewText(R.id.opentodo_focus_clock_still, DateUtils.formatElapsedTime(reading / 1000))
            v.setTextColor(R.id.opentodo_focus_clock_still, color)
            v.setViewVisibility(R.id.opentodo_focus_clock, View.GONE)
            v.setViewVisibility(R.id.opentodo_focus_clock_still, View.VISIBLE)
        }
        val task = view.optString("task")
        v.setTextViewText(R.id.opentodo_focus_task, task)
        v.setViewVisibility(R.id.opentodo_focus_task, if (task.isNotEmpty() && height >= 130) View.VISIBLE else View.GONE)
        // Past midnight, a view from before it says the new day's sums.
        val dayEnds = f.optLong("dayEnds")
        val sums = if (dayEnds in (anchor + 1)..now) f.optJSONObject("nextDay") ?: view else view
        v.setTextViewText(R.id.opentodo_focus_pomodoros, sums.optString("pomodoros"))
        v.setTextViewText(R.id.opentodo_focus_duration, sums.optString("duration"))
        if (dayEnds > now) next = if (next == null) dayEnds else minOf(next, dayEnds)
        val button = view.optJSONObject("button")
        if (button != null) {
            v.setTextViewText(R.id.opentodo_focus_button, button.optString("title"))
            v.setOnClickPendingIntent(R.id.opentodo_focus_button, press(ctx, button.optString("action"), ""))
            v.setViewVisibility(R.id.opentodo_focus_button, View.VISIBLE)
        } else {
            v.setViewVisibility(R.id.opentodo_focus_button, View.GONE)
        }
        open(ctx, f.optString("open"))?.let { v.setOnClickPendingIntent(android.R.id.background, it) }
        return v to next
    }

    // MARK: - Intents

    /** Opens the app with what Go reads as a notification's click. */
    fun open(ctx: Context, id: String): PendingIntent? {
        if (id.isEmpty()) return null
        val i = Intent(ctx, MyGoActivity::class.java)
            .putExtra("mygo.notification", id)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        return PendingIntent.getActivity(ctx, id.hashCode(), i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** Opens the app as its icon does (before Go handed a snapshot over). */
    fun launch(ctx: Context): PendingIntent? {
        val i = ctx.packageManager.getLaunchIntentForPackage(ctx.packageName) ?: return null
        return PendingIntent.getActivity(ctx, 0, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    private fun press(ctx: Context, action: String, taskId: String): PendingIntent {
        val i = Intent(ctx, WidgetPressReceiver::class.java)
            .setAction(WidgetPressReceiver.ACTION_PRESS)
            .putExtra("action", action)
            .putExtra("taskId", taskId)
        return PendingIntent.getBroadcast(ctx, "$action:$taskId".hashCode(), i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** One alarm, for the next change; none when nothing changes by itself. */
    private fun schedule(ctx: Context, at: Long?) {
        val am = ctx.getSystemService(Context.ALARM_SERVICE) as AlarmManager
        val i = Intent(ctx, WidgetPressReceiver::class.java).setAction(WidgetPressReceiver.ACTION_TICK)
        val pi = PendingIntent.getBroadcast(ctx, 0x7769, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        am.cancel(pi)
        if (at == null) return
        // Not a wake-up: a widget nobody looks at can wait for the screen.
        try {
            if (Build.VERSION.SDK_INT < 31 || am.canScheduleExactAlarms()) {
                am.setExact(AlarmManager.RTC, at, pi)
            } else {
                am.setWindow(AlarmManager.RTC, at, 60_000, pi)
            }
        } catch (e: SecurityException) {
            am.setWindow(AlarmManager.RTC, at, 60_000, pi)
        }
    }
}
