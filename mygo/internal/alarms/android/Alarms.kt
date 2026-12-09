// OpenTodo's reminders on Android, while the app runs or not (docs/mygo.md,
// "Android 上应用没运行时的提醒"). Go hands each reminder over as JSON
// (internal/alarms/alarms.go): it is kept in SharedPreferences, because
// AlarmManager forgets its alarms when the phone restarts, and armed with
// AlarmManager. At its moment AlarmsReceiver posts the notification itself:
// no Go runs in a receiver. A click opens MyGoActivity with the extra MyGo
// reads for App.OnNotificationClick ("mygo.notification"), so Go hears it
// as any notification's click. The 完成 and 稍后提醒 buttons are written
// down in a queue that Go takes (takeActions) the next time it runs, or at
// once when it runs now (the "actions" event); 稍后提醒 also arms the
// alarm again by itself, so it goes off even if the app never runs.

package dev.mygo

import android.Manifest
import android.app.AlarmManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import org.json.JSONArray
import org.json.JSONObject

/** What Go calls: mygo.Native("alarms"). */
class AlarmsPlugin : MyGoPlugin {
    init {
        live = this
    }

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val ctx = PluginHost.context
        when (method) {
            "configure" -> {
                Alarms.configure(ctx, args)
                // Go configures at every start: the stored list armed again,
                // because the system may have dropped the alarms while the
                // table kept them (taking away "Alarms & reminders" cancels
                // the app's exact alarms and stops it), and Go reads the
                // table as what is armed.
                Alarms.rearm(ctx)
                reply.success(null)
            }
            "schedule" -> {
                Alarms.schedule(ctx, args)
                reply.success(null)
            }
            "cancel" -> {
                Alarms.cancel(ctx, args.optInt("id"))
                reply.success(null)
            }
            "pending" -> reply.success(JSONObject().put("pending", Alarms.pendingList(ctx)))
            "permission" -> reply.success(JSONObject().put("permission", Alarms.permission(ctx)))
            "requestPermission" -> {
                if (Build.VERSION.SDK_INT < 33) {
                    reply.success(JSONObject().put("allowed", Alarms.enabled(ctx)))
                    return
                }
                Alarms.setAsked(ctx)
                PluginHost.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS)) { granted ->
                    reply.success(JSONObject().put("allowed", granted && Alarms.enabled(ctx)))
                }
            }
            "openSettings" -> {
                val i = Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                    .putExtra(Settings.EXTRA_APP_PACKAGE, ctx.packageName)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                try {
                    ctx.startActivity(i)
                    reply.success(null)
                } catch (e: Exception) {
                    reply.failure(PluginFailure("NoSettings", e.toString()))
                }
            }
            "takeActions" -> reply.success(JSONObject().put("actions", Alarms.takeActions(ctx)))
            "exact" -> reply.success(JSONObject().put("exact", Alarms.canExact(ctx)))
            "openExactSettings" -> {
                // Android 12+: the app's page of "Alarms & reminders".
                if (Build.VERSION.SDK_INT < 31) {
                    reply.success(null)
                    return
                }
                val i = Intent(Settings.ACTION_REQUEST_SCHEDULE_EXACT_ALARM, Uri.parse("package:" + ctx.packageName))
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                try {
                    ctx.startActivity(i)
                    reply.success(null)
                } catch (e: Exception) {
                    reply.failure(PluginFailure("NoSettings", e.toString()))
                }
            }
            "quiet" -> {
                // Do not disturb: anything but "all interruptions" (or not known).
                val f = Alarms.notificationFilter(ctx)
                reply.success(JSONObject().put("quiet", f != NotificationManager.INTERRUPTION_FILTER_ALL &&
                    f != NotificationManager.INTERRUPTION_FILTER_UNKNOWN))
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }

    companion object {
        /** The plugin of the running app: null in a process a receiver started, where no Go runs. */
        @Volatile
        var live: AlarmsPlugin? = null

        /** Tells Go, when it runs, that there are buttons pressed to take. */
        fun actionsArrived() {
            if (live != null) PluginHost.emit("alarms", "actions")
        }
    }
}

/** A reminder's moment (ACTION_FIRE) and its buttons (ACTION_DONE, ACTION_SNOOZE). */
class AlarmsReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        when (intent.action) {
            Alarms.ACTION_FIRE -> Alarms.fire(context, intent.getIntExtra("id", 0))
            Alarms.ACTION_DONE, Alarms.ACTION_SNOOZE -> {
                val entry = intent.getStringExtra("entry") ?: return
                val r = runCatching { JSONObject(entry) }.getOrNull() ?: return
                Alarms.pressed(context, intent.action == Alarms.ACTION_SNOOZE, r)
            }
        }
    }
}

/** The phone started, the app was updated or got exact alarms back: the alarms again, from the stored list. */
class AlarmsBootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        when (intent.action) {
            Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED,
            AlarmManager.ACTION_SCHEDULE_EXACT_ALARM_PERMISSION_STATE_CHANGED -> Alarms.rearm(context)
        }
    }
}

internal object Alarms {
    const val ACTION_FIRE = "dev.mygo.alarms.FIRE"
    const val ACTION_DONE = "dev.mygo.alarms.DONE"
    const val ACTION_SNOOZE = "dev.mygo.alarms.SNOOZE"
    private const val CHANNEL = "opentodo.reminders"
    private const val TAG = "opentodo.reminder"
    private const val PREFS = "opentodo.alarms"
    private const val DEFAULT_GRACE_MS = 12L * 60 * 60 * 1000
    private val lock = Any()

    private fun prefs(ctx: Context) = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    private fun obj(ctx: Context, key: String): JSONObject =
        runCatching { JSONObject(prefs(ctx).getString(key, null) ?: "{}") }.getOrElse { JSONObject() }

    private fun arr(ctx: Context, key: String): JSONArray =
        runCatching { JSONArray(prefs(ctx).getString(key, null) ?: "[]") }.getOrElse { JSONArray() }

    // commit, not apply: a receiver's process may end as soon as it returns.
    private fun put(ctx: Context, key: String, value: String) {
        prefs(ctx).edit().putString(key, value).commit()
    }

    fun configure(ctx: Context, args: JSONObject) = synchronized(lock) { put(ctx, "config", args.toString()) }

    private fun config(ctx: Context): JSONObject = synchronized(lock) { obj(ctx, "config") }

    fun schedule(ctx: Context, r: JSONObject) {
        synchronized(lock) {
            val p = obj(ctx, "pending")
            p.put(r.getInt("id").toString(), r)
            put(ctx, "pending", p.toString())
        }
        arm(ctx, r)
    }

    fun cancel(ctx: Context, id: Int) {
        synchronized(lock) {
            val p = obj(ctx, "pending")
            p.remove(id.toString())
            put(ctx, "pending", p.toString())
        }
        alarmManager(ctx).cancel(firing(ctx, id))
    }

    fun pendingList(ctx: Context): JSONArray {
        val p = synchronized(lock) { obj(ctx, "pending") }
        val out = JSONArray()
        for (key in p.keys()) {
            val r = p.optJSONObject(key) ?: continue
            out.put(JSONObject().put("id", r.optInt("id")).put("title", r.optString("title")).put("body", r.optString("body")))
        }
        return out
    }

    fun takeActions(ctx: Context): JSONArray = synchronized(lock) {
        val a = arr(ctx, "actions")
        put(ctx, "actions", "[]")
        a
    }

    fun enabled(ctx: Context): Boolean = notificationManager(ctx).areNotificationsEnabled()

    fun setAsked(ctx: Context) {
        prefs(ctx).edit().putBoolean("asked", true).commit()
    }

    /** As data.ReminderPermission: allowed, denied, or notDetermined while never asked. */
    fun permission(ctx: Context): String = when {
        enabled(ctx) -> "allowed"
        Build.VERSION.SDK_INT >= 33 && !prefs(ctx).getBoolean("asked", false) &&
            ctx.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED -> "notDetermined"
        else -> "denied"
    }

    fun canExact(ctx: Context): Boolean = Build.VERSION.SDK_INT < 31 || alarmManager(ctx).canScheduleExactAlarms()

    /** The do-not-disturb setting (NotificationManager.INTERRUPTION_FILTER_*). */
    fun notificationFilter(ctx: Context): Int = notificationManager(ctx).currentInterruptionFilter

    private fun alarmManager(ctx: Context) = ctx.getSystemService(Context.ALARM_SERVICE) as AlarmManager

    private fun notificationManager(ctx: Context) = ctx.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager

    private fun firing(ctx: Context, id: Int): PendingIntent {
        val i = Intent(ctx, AlarmsReceiver::class.java).setAction(ACTION_FIRE).putExtra("id", id)
        return PendingIntent.getBroadcast(ctx, id, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** Exact while the app may (SCHEDULE_EXACT_ALARM), otherwise within minutes of it. */
    private fun arm(ctx: Context, r: JSONObject) {
        val am = alarmManager(ctx)
        val at = r.getLong("at")
        val pi = firing(ctx, r.getInt("id"))
        try {
            if (canExact(ctx)) {
                am.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, pi)
            } else {
                am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, pi)
            }
        } catch (e: SecurityException) {
            // The permission went between the check and the call.
            am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, pi)
        }
    }

    fun fire(ctx: Context, id: Int) {
        val r = synchronized(lock) {
            val p = obj(ctx, "pending")
            val r = p.optJSONObject(id.toString()) ?: return
            p.remove(id.toString())
            put(ctx, "pending", p.toString())
            r
        }
        post(ctx, r)
    }

    /** At start: what is still ahead armed again, what came due while the phone was off posted once within the grace, the rest dropped. */
    fun rearm(ctx: Context) {
        val now = System.currentTimeMillis()
        val grace = config(ctx).optLong("graceMs", DEFAULT_GRACE_MS)
        val due = ArrayList<JSONObject>()
        val ahead = ArrayList<JSONObject>()
        synchronized(lock) {
            val p = obj(ctx, "pending")
            val gone = ArrayList<String>()
            for (key in p.keys()) {
                val r = p.optJSONObject(key) ?: continue
                val at = r.optLong("at")
                if (at > now) {
                    ahead.add(r)
                } else {
                    gone.add(key)
                    if (now - at <= grace) due.add(r)
                }
            }
            for (key in gone) p.remove(key)
            put(ctx, "pending", p.toString())
        }
        for (r in ahead) arm(ctx, r)
        for (r in due.sortedBy { it.optLong("at") }) post(ctx, r)
    }

    private fun post(ctx: Context, r: JSONObject) {
        val cfg = config(ctx)
        val nm = notificationManager(ctx)
        if (nm.getNotificationChannel(CHANNEL) == null) {
            val name = cfg.optString("channel").ifEmpty { "提醒" }
            nm.createNotificationChannel(NotificationChannel(CHANNEL, name, NotificationManager.IMPORTANCE_HIGH))
        }
        val id = r.getInt("id")
        // What MyGo's own notifications carry, so App.OnNotificationClick hears the click.
        val open = Intent(ctx, MyGoActivity::class.java)
            .putExtra("mygo.notification", r.optString("notification"))
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
        val content = PendingIntent.getActivity(ctx, id, open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val b = Notification.Builder(ctx, CHANNEL)
            .setSmallIcon(smallIcon(ctx))
            .setContentTitle(r.optString("title"))
            .setContentText(r.optString("body"))
            .setContentIntent(content)
            .setAutoCancel(true)
            .setWhen(r.optLong("at"))
            .setShowWhen(true)
        val group = r.optString("group")
        if (group.isNotEmpty()) b.setGroup(group)
        if (r.optBoolean("buttons")) {
            b.addAction(Notification.Action.Builder(null as android.graphics.drawable.Icon?, cfg.optString("doneTitle").ifEmpty { "完成" }, button(ctx, ACTION_DONE, r)).build())
            b.addAction(Notification.Action.Builder(null as android.graphics.drawable.Icon?, cfg.optString("snoozeTitle").ifEmpty { "稍后提醒" }, button(ctx, ACTION_SNOOZE, r)).build())
        }
        nm.notify(TAG, id, b.build())
    }

    /**
     * The status bar's icon: Android draws a notification's small icon by its
     * alpha alone, so the app's colored icon came out a white square. A
     * plugin brings no drawables, so it is drawn here: a box with a tick, as
     * the app's icon has.
     */
    private fun smallIcon(ctx: Context): android.graphics.drawable.Icon {
        val d = ctx.resources.displayMetrics.density
        val n = (24 * d).toInt().coerceAtLeast(24)
        val bmp = android.graphics.Bitmap.createBitmap(n, n, android.graphics.Bitmap.Config.ARGB_8888)
        val c = android.graphics.Canvas(bmp)
        val p = android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG).apply {
            color = android.graphics.Color.WHITE
            style = android.graphics.Paint.Style.STROKE
            strokeWidth = 2.2f * d
            strokeCap = android.graphics.Paint.Cap.ROUND
            strokeJoin = android.graphics.Paint.Join.ROUND
        }
        c.drawRoundRect(android.graphics.RectF(3.5f * d, 3.5f * d, 20.5f * d, 20.5f * d), 5f * d, 5f * d, p)
        val tick = android.graphics.Path().apply {
            moveTo(7.8f * d, 12.4f * d)
            lineTo(10.8f * d, 15.4f * d)
            lineTo(16.4f * d, 9.2f * d)
        }
        c.drawPath(tick, p)
        return android.graphics.drawable.Icon.createWithBitmap(bmp)
    }

    private fun button(ctx: Context, action: String, r: JSONObject): PendingIntent {
        val i = Intent(ctx, AlarmsReceiver::class.java).setAction(action).putExtra("entry", r.toString())
        return PendingIntent.getBroadcast(ctx, r.getInt("id"), i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** A button pressed: the notification goes, the press is queued for Go; 稍后提醒 arms the reminder again by itself. */
    fun pressed(ctx: Context, snooze: Boolean, r: JSONObject) {
        val now = System.currentTimeMillis()
        val id = r.getInt("id")
        notificationManager(ctx).cancel(TAG, id)
        val a = JSONObject()
            .put("action", if (snooze) "snooze" else "done")
            .put("taskId", r.optString("taskId"))
            .put("kind", r.optString("kind", "task"))
            .put("at", now)
        if (snooze) {
            val minutes = config(ctx).optInt("snoozeMinutes", 10)
            val snoozeAt = now + minutes * 60_000L
            a.put("snoozeAt", snoozeAt)
            // Its own id, which Go cancels once it has the snooze and
            // hands over its own reminder for that moment.
            schedule(ctx, JSONObject(r.toString()).put("id", id xor SNOOZE_BIT).put("at", snoozeAt))
        }
        synchronized(lock) {
            val q = arr(ctx, "actions")
            q.put(a)
            put(ctx, "actions", q.toString())
        }
        AlarmsPlugin.actionsArrived()
    }

    /** Flips a 31-bit id into another for a snooze's alarm. */
    private const val SNOOZE_BIT = 0x40000000
}
