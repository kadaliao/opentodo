package com.github.kadaliao.opentodo.mygo.internal.appupdate.apk

// The app's own updates through Android's package installer (docs/mygo.md,
// "自动更新"). Go downloaded the APK and checked its signature by the update
// key; the system checks that it is signed as the installed app is, and that
// it is newer.
//
// PackageInstaller answers with broadcasts (InstallReceiver, which only the
// system and the app itself can reach): that the person has to be asked,
// with the Intent that asks, then how it ended. On Android 12 and later the
// app asks to update itself without a question
// (UPDATE_PACKAGES_WITHOUT_USER_ACTION), which the system grants or not. The
// app ends as it is replaced, and nothing of the system's opens it again:
// UpdatedReceiver shows a notification that does.

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.content.pm.PackageManager
import android.graphics.drawable.Icon
import android.os.Build
import dev.mygo.PluginHost
import java.io.File
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.CancellableContinuation
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext

fun makeInstaller(): Installer = AndroidInstaller(PluginHost.context)

private class AndroidInstaller(private val ctx: Context) : Installer {
    override fun allowed(): Boolean {
        val info = ctx.packageManager.getPackageInfo(ctx.packageName, PackageManager.GET_PERMISSIONS)
        return info.requestedPermissions?.contains(android.Manifest.permission.REQUEST_INSTALL_PACKAGES) == true
    }

    override suspend fun install(path: String) {
        val installer = ctx.packageManager.packageInstaller
        // What an install given up, or the app's end, left behind.
        for (s in installer.mySessions) runCatching { installer.abandonSession(s.sessionId) }
        val file = File(path)
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
            setAppPackageName(ctx.packageName)
            setSize(file.length())
            setInstallReason(PackageManager.INSTALL_REASON_USER)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
            }
        }
        val id = installer.createSession(params)
        try {
            installer.openSession(id).use { session ->
                withContext(Dispatchers.IO) {
                    session.openWrite("opentodo.apk", 0, file.length()).use { out ->
                        file.inputStream().use { it.copyTo(out, 1 shl 16) }
                        session.fsync(out)
                    }
                }
                suspendCancellableCoroutine<Unit> { waiting ->
                    Sessions.waiting(id, waiting)
                    Updated.expect(ctx, true)
                    session.commit(status(id).intentSender)
                }
            }
        } catch (e: Throwable) {
            // Refused, canceled or failed: the app goes on.
            Updated.expect(ctx, false)
            runCatching { installer.abandonSession(id) }
            throw e
        } finally {
            Sessions.done(id)
        }
    }

    /** Where the system reports on session id; mutable, as it adds the report. */
    private fun status(id: Int): PendingIntent {
        val mutable = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) PendingIntent.FLAG_MUTABLE else 0
        return PendingIntent.getBroadcast(ctx, id, Intent(ctx, InstallReceiver::class.java), PendingIntent.FLAG_UPDATE_CURRENT or mutable)
    }
}

/** The installs whose end Go waits for, by session. */
internal object Sessions {
    private val waiting = HashMap<Int, CancellableContinuation<Unit>>()

    fun waiting(id: Int, c: CancellableContinuation<Unit>) = synchronized(this) { waiting[id] = c }

    fun done(id: Int) = synchronized(this) { waiting.remove(id) }

    /** Ends the wait for id: with error, or well when it is null. */
    fun end(id: Int, error: ApkError?, message: String) {
        val c = done(id) ?: return
        if (!c.isActive) return
        if (error == null) c.resume(Unit) else c.resumeWithException(ApkException(error, message))
    }

    fun fail(id: Int, message: String) {
        done(id)?.takeIf { it.isActive }?.resumeWithException(Exception(message))
    }
}

/** What PackageInstaller says of a session. */
class InstallReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        val id = intent.getIntExtra(PackageInstaller.EXTRA_SESSION_ID, -1)
        val message = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE).orEmpty()
        when (intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> ask(ctx, id, intent)
            PackageInstaller.STATUS_SUCCESS -> Sessions.end(id, null, message)
            PackageInstaller.STATUS_FAILURE_ABORTED -> Sessions.end(id, ApkError.CANCELED, message)
            PackageInstaller.STATUS_FAILURE_BLOCKED -> Sessions.end(id, ApkError.BLOCKED, message)
            PackageInstaller.STATUS_FAILURE_CONFLICT -> Sessions.end(id, ApkError.CONFLICT, message)
            PackageInstaller.STATUS_FAILURE_INCOMPATIBLE -> Sessions.end(id, ApkError.INCOMPATIBLE, message)
            PackageInstaller.STATUS_FAILURE_STORAGE -> Sessions.end(id, ApkError.STORAGE, message)
            else -> Sessions.fail(id, message.ifEmpty { "the package installer failed" })
        }
    }

    /**
     * Shows the system's question over the app. It leads the person to the
     * setting that allows the app to install packages when that is off.
     */
    private fun ask(ctx: Context, id: Int, intent: Intent) {
        @Suppress("DEPRECATION")
        val question = intent.getParcelableExtra<Intent>(Intent.EXTRA_INTENT)
        val activity = PluginHost.activity
        if (question == null || activity == null || runCatching { activity.startActivity(question) }.isFailure) {
            Sessions.end(id, ApkError.CANCELED, "no window to ask from")
        }
    }
}

/** Whether the app is updating itself: an update that came another way isn't told of. */
internal object Updated {
    private fun prefs(ctx: Context) = ctx.getSharedPreferences("opentodo.update", Context.MODE_PRIVATE)

    // commit, not apply: the app ends as soon as the system replaces it.
    fun expect(ctx: Context, on: Boolean) {
        prefs(ctx).edit().putBoolean("updating", on).commit()
    }

    /** Whether the update just installed was the app's own, once. */
    fun take(ctx: Context): Boolean = prefs(ctx).getBoolean("updating", false).also { if (it) expect(ctx, false) }
}

/** The app was replaced: when it did that itself, a notification opens it again. */
class UpdatedReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_MY_PACKAGE_REPLACED || !Updated.take(ctx)) return
        val open = ctx.packageManager.getLaunchIntentForPackage(ctx.packageName) ?: return
        val version = ctx.packageManager.getPackageInfo(ctx.packageName, 0).versionName
        val nm = ctx.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(
            NotificationChannel(CHANNEL, ctx.getString(R.string.opentodo_update_channel), NotificationManager.IMPORTANCE_HIGH),
        )
        nm.notify(
            CHANNEL, 1,
            Notification.Builder(ctx, CHANNEL)
                .setSmallIcon(Icon.createWithResource(ctx, R.drawable.opentodo_update))
                .setContentTitle(ctx.getString(R.string.opentodo_update_title, version))
                .setContentText(ctx.getString(R.string.opentodo_update_text))
                .setContentIntent(PendingIntent.getActivity(ctx, 0, open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
                .setAutoCancel(true)
                .build(),
        )
    }

    private companion object {
        const val CHANNEL = "opentodo.update"
    }
}
