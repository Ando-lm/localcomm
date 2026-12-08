package dev.localcomm.process

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.widget.Toast
import dev.localcomm.Config
import dev.localcomm.service.SyncService

/**
 * Handles ACTION_PROCESS_TEXT: appears as "Invia a Linux" in the text
 * selection toolbar. It has no UI and finishes immediately.
 */
class SendTextActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val text = intent.getCharSequenceExtra(Intent.EXTRA_PROCESS_TEXT)?.toString()
        val config = Config(this)
        when {
            text.isNullOrEmpty() -> Unit
            !config.paired -> Toast.makeText(this, "Accoppia prima un computer da Localcomm", Toast.LENGTH_SHORT).show()
            else -> {
                SyncService.sendText(this, text)
                Toast.makeText(this, "Invio a Linux…", Toast.LENGTH_SHORT).show()
            }
        }
        finish()
        overridePendingTransition(0, 0)
    }
}
