package com.github.kadaliao.opentodo.mygo.internal.widgets.homescreen

// 倒数日 (one countdown, picked in the widget's settings, as a big number)
// and 习惯 (today's habits and how far each is), as Swift's
// EfficiencyWidgets.swift; drawn with the others (WidgetDrawing.drawAll).
// The snapshot of a version before these widgets has neither part: they
// say to open the app, as before its first run.

import android.app.Activity
import android.app.AlertDialog
import android.appwidget.AppWidgetManager
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Path
import android.os.Bundle
import android.util.TypedValue
import android.view.View
import android.widget.RemoteViews
import org.json.JSONArray
import org.json.JSONObject
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.temporal.ChronoUnit

class HabitsWidgetProvider : DrawnWidgetProvider()

class CountdownWidgetProvider : DrawnWidgetProvider() {
    override fun onDeleted(context: Context, appWidgetIds: IntArray) = WidgetStore.forget(context, appWidgetIds)
}

/**
 * A 倒数日 widget's settings: which countdown it shows (Swift's
 * SelectCountdownIntent). The launcher opens it from the widget's menu, and
 * before Android 12 as the widget is placed, too.
 */
class CountdownPickActivity : Activity() {
    private var dialog: AlertDialog? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val widget = intent.getIntExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, AppWidgetManager.INVALID_APPWIDGET_ID)
        val result = Intent().putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, widget)
        // Until one is picked: leaving changes nothing.
        setResult(RESULT_CANCELED, result)
        if (widget == AppWidgetManager.INVALID_APPWIDGET_ID) {
            finish()
            return
        }
        val items = WidgetStore.snapshot(this)?.optJSONObject("countdowns")?.optJSONArray("items").objects()
        val ids = listOf("") + items.map { it.optString("id") }
        val titles = listOf(getString(R.string.opentodo_widget_countdown_first)) + items.map { it.optString("title") }
        dialog = AlertDialog.Builder(this, R.style.OpenTodoWidgetDialog)
            .setTitle(R.string.opentodo_widget_countdown_pick)
            .setSingleChoiceItems(titles.toTypedArray(), maxOf(ids.indexOf(WidgetStore.picked(this, widget)), 0)) { _, i ->
                WidgetStore.pick(this, widget, ids[i])
                WidgetDrawing.drawAll(this)
                setResult(RESULT_OK, result)
                finish()
            }
            .setNegativeButton(android.R.string.cancel) { _, _ -> finish() }
            .setOnCancelListener { finish() }
            .show()
    }

    override fun onDestroy() {
        dialog?.dismiss()
        super.onDestroy()
    }
}

internal object EfficiencyDrawing {
    /** From this width on, the wide layouts (as 今天's). */
    private const val WIDE = 200

    // MARK: - 倒数日

    fun countdown(ctx: Context, s: JSONObject?, now: Long, options: Bundle, picked: String): Pair<RemoteViews, Long?> {
        val wide = options.getInt(AppWidgetManager.OPTION_APPWIDGET_MIN_WIDTH, 110) >= WIDE
        val v = RemoteViews(ctx.packageName, if (wide) R.layout.opentodo_widget_countdown_wide else R.layout.opentodo_widget_countdown)
        val c = s?.optJSONObject("countdowns")
        if (c == null) {
            v.setTextViewText(R.id.opentodo_countdown_empty, ctx.getString(R.string.opentodo_widget_countdown_placeholder))
            v.setViewVisibility(R.id.opentodo_countdown_card, View.GONE)
            v.setViewVisibility(R.id.opentodo_countdown_empty, View.VISIBLE)
            WidgetDrawing.launch(ctx)?.let { v.setOnClickPendingIntent(android.R.id.background, it) }
            return v to null
        }
        WidgetDrawing.open(ctx, c.optString("open"))?.let { v.setOnClickPendingIntent(android.R.id.background, it) }
        val zone = ZoneId.systemDefault()
        val today = Instant.ofEpochMilli(now).atZone(zone).toLocalDate()
        val items = c.optJSONArray("items").objects()
        // The one picked, while it exists; else the first of the page.
        val item = items.find { it.optString("id") == picked }
            ?: since(c.optJSONArray("first"), today)?.let { f -> items.find { it.optString("id") == f.optString("id") } }
        val span = since(item?.optJSONArray("spans"), today)
        if (item == null || span == null) {
            v.setTextViewText(R.id.opentodo_countdown_empty, c.optString("empty"))
            v.setViewVisibility(R.id.opentodo_countdown_card, View.GONE)
            v.setViewVisibility(R.id.opentodo_countdown_empty, View.VISIBLE)
            return v to null
        }
        val gone = ChronoUnit.DAYS.between(LocalDate.parse(span.optString("from")), today)
        val days = maxOf(span.optInt("days") + span.optInt("step") * gone, 0).toString()
        val lead = span.optString("lead")
        val unit = c.optString("unit")
        v.setViewVisibility(R.id.opentodo_countdown_card, View.VISIBLE)
        v.setViewVisibility(R.id.opentodo_countdown_empty, View.GONE)
        v.setInt(R.id.opentodo_countdown_fill, "setColorFilter", color(ctx, item))
        v.setTextViewText(R.id.opentodo_countdown_title, item.optString("title"))
        v.setTextViewText(R.id.opentodo_countdown_lead, lead)
        v.setTextViewText(R.id.opentodo_countdown_days, days)
        v.setTextViewText(R.id.opentodo_countdown_unit, unit)
        v.setTextViewText(R.id.opentodo_countdown_date, span.optString("date"))
        v.setContentDescription(R.id.opentodo_countdown_count, "$lead $days $unit")
        // Smaller for a number of many digits, which would be cut off, and
        // where the widget is low.
        val low = options.getInt(AppWidgetManager.OPTION_APPWIDGET_MAX_HEIGHT, 110) < 130
        val size = when {
            days.length <= 3 -> if (wide) 60f else 46f
            days.length == 4 -> if (wide) 52f else 38f
            else -> if (wide) 44f else 31f
        }
        v.setTextViewTextSize(R.id.opentodo_countdown_days, TypedValue.COMPLEX_UNIT_DIP, if (low) minOf(size, 34f) else size)
        // A lunar one's date needs two lines in the small size.
        v.setInt(R.id.opentodo_countdown_date, "setMaxLines", if (low) 1 else 2)
        return v to today.plusDays(1).atStartOfDay(zone).toInstant().toEpochMilli()
    }

    /** The last of list from today or before, the first when there's none. */
    private fun since(list: JSONArray?, today: LocalDate): JSONObject? {
        val all = list.objects()
        // Days as 2026-11-26 sort as text.
        return all.lastOrNull { it.optString("from") <= today.toString() } ?: all.firstOrNull()
    }

    // MARK: - 习惯

    fun habits(ctx: Context, s: JSONObject?, now: Long, options: Bundle): Pair<RemoteViews, Long?> {
        val v = RemoteViews(ctx.packageName, R.layout.opentodo_widget_habits)
        v.removeAllViews(R.id.opentodo_habits_rows)
        val h = s?.optJSONObject("habits")
        if (h == null) {
            v.setTextViewText(R.id.opentodo_habits_empty, ctx.getString(R.string.opentodo_widget_habits_placeholder))
            v.setViewVisibility(R.id.opentodo_habits_count, View.GONE)
            v.setViewVisibility(R.id.opentodo_habits_ring, View.GONE)
            v.setViewVisibility(R.id.opentodo_habits_empty, View.VISIBLE)
            WidgetDrawing.launch(ctx)?.let { v.setOnClickPendingIntent(android.R.id.background, it) }
            return v to null
        }
        WidgetDrawing.open(ctx, h.optString("open"))?.let { v.setOnClickPendingIntent(android.R.id.background, it) }
        val (e, next) = WidgetDrawing.entry(h, now)
        val lines = e.optJSONArray("lines").objects()
        val wide = options.getInt(AppWidgetManager.OPTION_APPWIDGET_MIN_WIDTH, 110) >= WIDE
        val done = e.optInt("done")
        val due = e.optInt("due")
        v.setTextViewText(R.id.opentodo_habits_empty, h.optString("empty"))
        v.setTextViewText(R.id.opentodo_habits_count, "$done/$due")
        v.setViewVisibility(R.id.opentodo_habits_empty, if (lines.isEmpty()) View.VISIBLE else View.GONE)
        v.setViewVisibility(R.id.opentodo_habits_ring, if (lines.isNotEmpty() && !wide) View.VISIBLE else View.GONE)
        v.setViewVisibility(R.id.opentodo_habits_rows, if (lines.isNotEmpty() && wide) View.VISIBLE else View.GONE)
        v.setViewVisibility(R.id.opentodo_habits_count, if (lines.isNotEmpty() && wide) View.VISIBLE else View.GONE)
        if (lines.isEmpty()) return v to next
        if (!wide) {
            val label = h.optString("label")
            val progress = if (due == 0) 0.0 else done.toDouble() / due
            v.setImageViewBitmap(R.id.opentodo_habits_ring_image, ring(ctx, 86f, 9f, ctx.getColor(R.color.opentodo_widget_accent), progress, false))
            v.setTextViewText(R.id.opentodo_habits_ring_count, "$done/$due")
            v.setTextViewText(R.id.opentodo_habits_ring_label, label)
            v.setContentDescription(R.id.opentodo_habits_ring, "$label $done/$due")
            return v to next
        }
        // As many rows as fit: the title and the padding take about 54dp, a
        // row 38dp. Side by side where one column wouldn't hold them all.
        val height = options.getInt(AppWidgetManager.OPTION_APPWIDGET_MAX_HEIGHT, 110)
        val fit = maxOf((height - 54) / 38, 1)
        val columns = if (lines.size > fit) 2 else 1
        for (cells in lines.take(fit * columns).chunked(columns)) {
            val row = RemoteViews(ctx.packageName, R.layout.opentodo_widget_habits_row)
            row.removeAllViews(R.id.opentodo_habits_row)
            for (l in cells) row.addView(R.id.opentodo_habits_row, habit(ctx, l))
            // An odd one keeps to its half.
            repeat(columns - cells.size) {
                val gap = RemoteViews(ctx.packageName, R.layout.opentodo_widget_habit)
                gap.setViewVisibility(R.id.opentodo_habit, View.INVISIBLE)
                row.addView(R.id.opentodo_habits_row, gap)
            }
            v.addView(R.id.opentodo_habits_rows, row)
        }
        return v to next
    }

    private fun habit(ctx: Context, l: JSONObject): RemoteViews {
        val r = RemoteViews(ctx.packageName, R.layout.opentodo_widget_habit)
        val done = l.optBoolean("done")
        val name = l.optString("name")
        val amount = l.optString("amount")
        r.setImageViewBitmap(R.id.opentodo_habit_ring, ring(ctx, 28f, 3.5f, color(ctx, l), l.optDouble("progress", 0.0), done))
        r.setTextViewText(R.id.opentodo_habit_icon, if (done) "" else l.optString("icon"))
        r.setTextViewText(R.id.opentodo_habit_name, name)
        r.setTextViewText(R.id.opentodo_habit_amount, amount)
        r.setViewVisibility(R.id.opentodo_habit_amount, if (amount.isNotEmpty()) View.VISIBLE else View.GONE)
        r.setContentDescription(R.id.opentodo_habit, listOf(name, amount, l.optString("state")).filter { it.isNotEmpty() }.joinToString(" "))
        return r
    }

    /**
     * How far along, as a ring over its pale track from the top (Swift's
     * Ring), with a check in it when it's done; size and width in dp. A
     * bitmap: a widget can't draw an arc in a colour of its own otherwise.
     */
    private fun ring(ctx: Context, size: Float, width: Float, color: Int, progress: Double, check: Boolean): Bitmap {
        val dp = ctx.resources.displayMetrics.density
        val side = maxOf((size * dp).toInt(), 1)
        val bitmap = Bitmap.createBitmap(side, side, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(bitmap)
        val paint = Paint(Paint.ANTI_ALIAS_FLAG)
        paint.style = Paint.Style.STROKE
        paint.strokeWidth = width * dp
        paint.strokeCap = Paint.Cap.ROUND
        paint.color = Color.argb(0x33, Color.red(color), Color.green(color), Color.blue(color))
        val edge = width * dp / 2
        canvas.drawCircle(side / 2f, side / 2f, side / 2f - edge, paint)
        paint.color = color
        val sweep = (progress.coerceIn(0.0, 1.0) * 360).toFloat()
        if (sweep > 0) canvas.drawArc(edge, edge, side - edge, side - edge, -90f, sweep, false, paint)
        if (check) {
            paint.strokeWidth = side * 0.075f
            paint.strokeJoin = Paint.Join.ROUND
            canvas.drawPath(Path().apply {
                moveTo(side * 0.34f, side * 0.52f)
                lineTo(side * 0.45f, side * 0.63f)
                lineTo(side * 0.66f, side * 0.39f)
            }, paint)
        }
        return bitmap
    }

    /** A line's stored ARGB colour, opaque, or the accent. */
    private fun color(ctx: Context, l: JSONObject): Int {
        val argb = l.optLong("color")
        return if (argb == 0L) ctx.getColor(R.color.opentodo_widget_accent) else argb.toInt() or Color.BLACK
    }
}

/** The objects of a JSON array; none of null. */
internal fun JSONArray?.objects(): List<JSONObject> =
    if (this == null) emptyList() else (0 until length()).mapNotNull { optJSONObject(it) }
