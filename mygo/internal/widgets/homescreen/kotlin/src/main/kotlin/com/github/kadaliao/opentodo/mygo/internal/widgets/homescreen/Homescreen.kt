package com.github.kadaliao.opentodo.mygo.internal.widgets.homescreen

// The home-screen widgets on Android (docs/mygo.md, "Android 桌面小组件").
// Go hands over a snapshot (internal/widgets/snapshot.go) with every text
// written; it is kept in SharedPreferences, so the widgets draw from it
// whether the app runs or not (Widgets.kt draws them). A button pressed on
// a widget is written down in a queue with the moment it was pressed, and
// drawn at once from the snapshot (a done task's line goes, the focus
// widget shows the view its button leads to), since no Go runs in a
// receiver; Go takes the queue (actions, acknowledge) when it runs: at once
// while it does (listen), otherwise at its next start.

import android.content.Context
import dev.mygo.NativeCloser
import dev.mygo.PluginHost
import org.json.JSONArray
import org.json.JSONObject

fun makeWidgets(): Widgets = AndroidWidgets(PluginHost.context)

private class AndroidWidgets(private val ctx: Context) : Widgets {
    override fun publish(snapshot: String) {
        WidgetStore.publish(ctx, snapshot)
        WidgetDrawing.drawAll(ctx)
    }

    override fun actions(): String = JSONObject().put("actions", WidgetStore.actions(ctx)).toString()

    override fun acknowledge(seq: Long) = WidgetStore.acknowledge(ctx, seq)

    override fun listen(pressed: () -> Unit): AutoCloseable {
        WidgetStore.listener = pressed
        return NativeCloser {
            if (WidgetStore.listener === pressed) WidgetStore.listener = null
        }
    }

    override fun installed(): String = JSONObject()
        .put("today", WidgetDrawing.ids(ctx, TodayWidgetProvider::class.java).size)
        .put("quickAdd", WidgetDrawing.ids(ctx, QuickAddWidgetProvider::class.java).size)
        .put("countdown", WidgetDrawing.ids(ctx, CountdownWidgetProvider::class.java).size)
        .put("habits", WidgetDrawing.ids(ctx, HabitsWidgetProvider::class.java).size)
        .put("focus", WidgetDrawing.ids(ctx, FocusWidgetProvider::class.java).size)
        .toString()
}

/**
 * The snapshot, the queue of presses and the countdowns picked, in the
 * app's SharedPreferences.
 */
internal object WidgetStore {
    private const val PREFS = "opentodo.widgets"
    private val lock = Any()

    /** Go's, while it runs and listens: told of each press. */
    @Volatile
    var listener: (() -> Unit)? = null

    private fun prefs(ctx: Context) = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    // commit, not apply: a receiver's process may end as soon as it returns.
    private fun put(ctx: Context, key: String, value: String) {
        prefs(ctx).edit().putString(key, value).commit()
    }

    fun publish(ctx: Context, snapshot: String) = synchronized(lock) { put(ctx, "snapshot", snapshot) }

    /** The snapshot, null before Go handed one over (or one of another version). */
    fun snapshot(ctx: Context): JSONObject? = synchronized(lock) {
        val s = prefs(ctx).getString("snapshot", null) ?: return null
        runCatching { JSONObject(s) }.getOrNull()?.takeIf { it.optInt("v") == VERSION }
    }

    fun actions(ctx: Context): JSONArray = synchronized(lock) {
        runCatching { JSONArray(prefs(ctx).getString("actions", null) ?: "[]") }.getOrElse { JSONArray() }
    }

    fun acknowledge(ctx: Context, seq: Long) = synchronized(lock) {
        val left = JSONArray()
        val all = actions(ctx)
        for (i in 0 until all.length()) {
            val a = all.optJSONObject(i) ?: continue
            if (a.optLong("seq") > seq) left.put(a)
        }
        put(ctx, "actions", left.toString())
    }

    /**
     * A button pressed: queued for Go with the moment, and shown at once
     * (WidgetDrawing draws what is stored).
     */
    fun press(ctx: Context, action: String, taskId: String) {
        val now = System.currentTimeMillis()
        synchronized(lock) {
            val p = prefs(ctx)
            val seq = p.getLong("seq", 0) + 1
            p.edit().putLong("seq", seq).commit()
            val q = actions(ctx).put(JSONObject().put("seq", seq).put("action", action).put("taskId", taskId).put("at", now))
            put(ctx, "actions", q.toString())
            val s = snapshot(ctx)
            if (s != null) {
                if (action == "done") taskDone(s, taskId) else focusPressed(s, action, now)
                put(ctx, "snapshot", s.toString())
            }
        }
        listener?.invoke()
    }

    /** The countdown picked for a widget of 倒数日, "" for none (the first). */
    fun picked(ctx: Context, widget: Int): String = prefs(ctx).getString("countdown.$widget", null) ?: ""

    fun pick(ctx: Context, widget: Int, countdown: String) = put(ctx, "countdown.$widget", countdown)

    /** Drops what was picked for widgets taken off the home screen. */
    fun forget(ctx: Context, widgets: IntArray) {
        val e = prefs(ctx).edit()
        for (w in widgets) e.remove("countdown.$w")
        e.commit()
    }

    /** Takes a done task's line out of every entry of 今天. */
    private fun taskDone(s: JSONObject, taskId: String) {
        val entries = s.optJSONObject("today")?.optJSONArray("entries") ?: return
        for (i in 0 until entries.length()) {
            val e = entries.optJSONObject(i) ?: continue
            val lines = e.optJSONArray("lines") ?: continue
            val kept = JSONArray()
            for (j in 0 until lines.length()) {
                val l = lines.optJSONObject(j) ?: continue
                if (l.optString("id") == taskId) {
                    e.put("total", maxOf(e.optInt("total") - 1, 0))
                    if (l.optBoolean("overdue")) e.put("overdue", maxOf(e.optInt("overdue") - 1, 0))
                } else {
                    kept.put(l)
                }
            }
            e.put("lines", kept)
        }
    }

    /** The focus widget goes on to the view its button leads to, from now. */
    private fun focusPressed(s: JSONObject, action: String, now: Long) {
        val f = s.optJSONObject("focus") ?: return
        val (view, anchor) = FocusTime.current(f, now) ?: return
        if (view.optJSONObject("button")?.optString("action") != action) return
        val after = view.optJSONObject("after") ?: return
        val clock = after.optJSONObject("clock") ?: return
        if (clock.optBoolean("carry")) {
            clock.put("ms", FocusTime.reading(view, anchor, now))
            clock.remove("carry")
        }
        f.put("view", after)
        f.put("anchor", now)
    }

    const val VERSION = 1
}

/** Where the focus widget's views stand at a moment. */
internal object FocusTime {
    /**
     * The view showing at now, and when it began: the stored one, or what
     * follows it once its countdown ran out (its next, and so on). Null
     * without a view.
     */
    fun current(f: JSONObject, now: Long): Pair<JSONObject, Long>? {
        var view = f.optJSONObject("view") ?: return null
        var anchor = f.optLong("anchor")
        while (true) {
            val clock = view.optJSONObject("clock") ?: break
            if (clock.optString("mode") != "down") break
            val end = anchor + clock.optLong("ms")
            if (end > now) break
            val next = view.optJSONObject("next") ?: break
            view = next
            anchor = end
        }
        return view to anchor
    }

    /** What the view's clock reads at now, milliseconds. */
    fun reading(view: JSONObject, anchor: Long, now: Long): Long {
        val clock = view.optJSONObject("clock") ?: return 0
        val ms = clock.optLong("ms")
        return when (clock.optString("mode")) {
            "down" -> maxOf(anchor + ms - now, 0)
            "up" -> ms + maxOf(now - anchor, 0)
            else -> ms
        }
    }

    /** When the view's countdown runs out, or null. */
    fun end(view: JSONObject, anchor: Long): Long? {
        val clock = view.optJSONObject("clock") ?: return null
        return if (clock.optString("mode") == "down") anchor + clock.optLong("ms") else null
    }
}
