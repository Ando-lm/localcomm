package dev.localcomm.process

import android.app.Activity
import android.content.ClipboardManager
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.widget.Toast
import dev.localcomm.Config
import dev.localcomm.service.SyncService

/**
 * Sends the current Android clipboard to the desktop.
 *
 * Android 10+ only allows reading the clipboard from an app that has window
 * focus, so this activity is transparent, waits for focus and then reads. It
 * is started by the "Invia appunti" notification action, by the Quick Settings
 * tile entry point and by the button in the main screen.
 */
class ClipboardSendActivity : Activity() {

    private val handler = Handler(Looper.getMainLooper())
    private var done = false
    private val fallback = Runnable { send() }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (!Config(this).paired) {
            toast("Accoppia prima un computer da Localcomm")
            finish()
            return
        }
        // If the window never reports focus (some OEMs), try anyway.
        handler.postDelayed(fallback, 1_500)
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus && !done) {
            handler.removeCallbacks(fallback)
            handler.postDelayed({ if (!done) send() }, 120)
        }
    }

    override fun onDestroy() {
        handler.removeCallbacksAndMessages(null)
        super.onDestroy()
    }

    private fun send() {
        if (done) return
        done = true
        handler.removeCallbacks(fallback)

        try {
            val manager = getSystemService(ClipboardManager::class.java)
            if (!manager.hasPrimaryClip()) {
                toast("Clipboard vuoto")
                finish()
                return
            }
            val clip = manager.primaryClip
            val description = manager.primaryClipDescription
            val sensitive = description?.extras?.getBoolean(SENSITIVE, false) == true
            if (sensitive) {
                toast("Clip sensibile: non inviato")
                finish()
                return
            }
            val item = if ((clip?.itemCount ?: 0) > 0) clip!!.getItemAt(0) else null
            val text = item?.text?.toString()
            val uri = item?.uri
            when {
                !text.isNullOrEmpty() -> {
                    SyncService.sendText(this, text)
                    toast("Invio a Linux…")
                }
                uri != null -> {
                    SyncService.sendImage(this, uri)
                    toast("Invio immagine a Linux…")
                }
                else -> toast("Clipboard vuoto")
            }
        } catch (t: Throwable) {
            toast("Clipboard non leggibile: ${t.message}")
        }
        finish()
        @Suppress("DEPRECATION")
        overridePendingTransition(0, 0)
    }

    private fun toast(message: String) {
        Toast.makeText(this, message, Toast.LENGTH_SHORT).show()
    }

    private companion object {
        const val SENSITIVE = "android.content.extra.IS_SENSITIVE"
    }
}
