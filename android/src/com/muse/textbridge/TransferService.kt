package com.muse.textbridge

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder

/**
 * Foreground service that only holds a persistent notification while a
 * file transfer (upload, download or folder zipping) is running.
 *
 * The transfer threads themselves live in MainActivity's executors;
 * this service keeps the process in the foreground state so Android
 * does not kill it when the user leaves the app or turns the screen
 * off mid-transfer. MainActivity starts/updates/stops it as transfers
 * begin, progress and finish. Tapping the notification reopens the
 * app. stopWithTask=false in the manifest means swiping the app from
 * Recents does not stop an in-flight transfer either.
 */
class TransferService : Service() {

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val title = intent?.getStringExtra(EXTRA_TITLE) ?: "Ym_Bridge"
        val text = intent?.getStringExtra(EXTRA_TEXT) ?: ""
        val progress = intent?.getIntExtra(EXTRA_PROGRESS, -1) ?: -1
        val notification = buildNotification(title, text, progress)
        if (Build.VERSION.SDK_INT >= 29) {
            startForeground(NOTIF_ID, notification,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
        } else {
            startForeground(NOTIF_ID, notification)
        }
        return START_STICKY
    }

    private fun buildNotification(title: String, text: String,
                                  progress: Int): Notification {
        val nm = getSystemService(NotificationManager::class.java)
        if (Build.VERSION.SDK_INT >= 26 &&
            nm.getNotificationChannel(CHANNEL_ID) == null) {
            nm.createNotificationChannel(NotificationChannel(
                CHANNEL_ID, "Ym_Bridge", NotificationManager.IMPORTANCE_LOW
            ).apply { setShowBadge(false) })
        }
        val open = PendingIntent.getActivity(
            this, 0,
            Intent(this, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or
                    Intent.FLAG_ACTIVITY_CLEAR_TOP
            },
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        val builder = if (Build.VERSION.SDK_INT >= 26) {
            Notification.Builder(this, CHANNEL_ID)
        } else {
            @Suppress("DEPRECATION") Notification.Builder(this)
        }
        builder.setSmallIcon(R.drawable.ic_launcher)
            .setContentTitle(title)
            .setContentText(text)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(open)
            .setCategory(Notification.CATEGORY_PROGRESS)
        if (progress in 0..100) {
            builder.setProgress(100, progress, false)
        } else {
            builder.setProgress(0, 0, true)
        }
        return builder.build()
    }

    companion object {
        private const val CHANNEL_ID = "ymbridge_transfers"
        private const val NOTIF_ID = 8765
        private const val EXTRA_TITLE = "title"
        private const val EXTRA_TEXT = "text"
        private const val EXTRA_PROGRESS = "progress"

        // Which MainActivity instance owns the running transfer. A
        // recreated/relaunched activity must not hide the notification
        // of a transfer still running in the previous instance.
        @Volatile private var currentOwner: String? = null

        /** Starts (or updates) the foreground notification. Safe to call
         *  repeatedly; progress -1 means indeterminate. */
        fun show(context: Context, owner: String, title: String,
                 text: String, progress: Int) {
            currentOwner = owner
            val intent = Intent(context, TransferService::class.java).apply {
                putExtra(EXTRA_TITLE, title)
                putExtra(EXTRA_TEXT, text)
                putExtra(EXTRA_PROGRESS, progress)
            }
            try {
                if (Build.VERSION.SDK_INT >= 26) {
                    context.startForegroundService(intent)
                } else {
                    context.startService(intent)
                }
            } catch (_: Exception) {
                // Background-start restrictions can refuse this if the
                // app is already backgrounded; the transfer itself
                // still runs and resumes if the process is killed.
            }
        }

        fun hide(context: Context, owner: String) {
            if (currentOwner != null && currentOwner != owner) return
            currentOwner = null
            try {
                context.stopService(Intent(context, TransferService::class.java))
            } catch (_: Exception) {}
        }
    }
}
