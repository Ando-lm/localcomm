package dev.localcomm.share

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.widget.Toast
import dev.localcomm.Config
import dev.localcomm.service.SyncService

/**
 * Handles the system share sheet for text and images. Invisible: it forwards
 * the payload and finishes.
 */
class SendActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val config = Config(this)
        if (!config.paired) {
            Toast.makeText(this, "Accoppia prima un computer da Localcomm", Toast.LENGTH_SHORT).show()
            finish()
            return
        }

        val type = intent.type.orEmpty()
        when {
            type.startsWith("image/") -> {
                @Suppress("DEPRECATION")
                val uri = intent.getParcelableExtra(Intent.EXTRA_STREAM) as? Uri
                if (uri != null) {
                    SyncService.sendImage(this, uri)
                    Toast.makeText(this, "Invio immagine a Linux…", Toast.LENGTH_SHORT).show()
                }
            }
            else -> {
                val text = intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString()
                if (!text.isNullOrEmpty()) {
                    SyncService.sendText(this, text)
                    Toast.makeText(this, "Invio a Linux…", Toast.LENGTH_SHORT).show()
                }
            }
        }
        finish()
        overridePendingTransition(0, 0)
    }
}
