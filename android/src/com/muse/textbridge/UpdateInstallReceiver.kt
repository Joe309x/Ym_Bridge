package com.muse.textbridge

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller

/**
 * Receives the PackageInstaller result for a self-update, so an install
 * refusal is never silent again (the old ACTION_VIEW flow got no result
 * back at all). The status is persisted in prefs first — the activity
 * may be recreated while the system install screen is up — then handed
 * to the live activity through [listener] when one is registered.
 *
 * STATUS_PENDING_USER_ACTION carries the confirmation intent the user
 * must approve; MainActivity launches it. Every other status is final.
 */
class UpdateInstallReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, -999)
        val message = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE) ?: ""
        val prefs = context.getSharedPreferences("tb", Context.MODE_PRIVATE)
        prefs.edit()
            .putInt("update_install_status", status)
            .putString("update_install_message", message)
            .putLong("update_install_at", System.currentTimeMillis())
            .apply()
        listener?.invoke(status, message, intent)
    }

    companion object {
        const val ACTION = "com.muse.textbridge.UPDATE_INSTALL_RESULT"

        /** Set by MainActivity while it is alive; cleared on destroy. */
        @Volatile var listener: ((Int, String, Intent) -> Unit)? = null
    }
}
