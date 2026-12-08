package dev.localcomm.clip

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.net.Uri
import java.io.File

/**
 * Writes clips into the system clipboard. Writing from a background service is
 * always allowed on Android 10+; only reading is restricted.
 */
object ClipboardWriter {

    fun writeText(context: Context, text: String) {
        val manager = context.getSystemService(ClipboardManager::class.java)
        manager.setPrimaryClip(ClipData.newPlainText("Localcomm", text))
    }

    /** Stores an image in the cache and exposes it through ImageProvider. */
    fun writeImage(context: Context, data: ByteArray, mime: String): String {
        val dir = File(context.cacheDir, "incoming").apply { mkdirs() }
        val name = "clip-${System.currentTimeMillis()}${extensionFor(mime)}"
        File(dir, name).writeBytes(data)

        val uri = Uri.parse("content://${ImageProvider.AUTHORITY}/$name")
        val manager = context.getSystemService(ClipboardManager::class.java)
        manager.setPrimaryClip(ClipData.newUri(context.contentResolver, "Localcomm", uri))
        return name
    }

    fun extensionFor(mime: String): String = when (mime.lowercase()) {
        "image/png" -> ".png"
        "image/jpeg", "image/jpg" -> ".jpg"
        "image/webp" -> ".webp"
        "image/gif" -> ".gif"
        else -> ".img"
    }
}
