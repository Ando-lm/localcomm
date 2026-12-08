package dev.localcomm.service

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import dev.localcomm.Config

/** Restarts the sync service after a reboot when a desktop is paired. */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_BOOT_COMPLETED) return
        val config = Config(context)
        if (config.paired && !config.paused) {
            runCatching { SyncService.start(context) }
        }
    }
}
