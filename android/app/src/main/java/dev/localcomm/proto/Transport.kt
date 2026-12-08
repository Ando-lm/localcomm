package dev.localcomm.proto

import org.json.JSONObject
import java.io.Closeable

/** A bidirectional, already authenticated byte transport (LAN or Bluetooth). */
interface Transport : Closeable {
    /** "lan" or "bt". */
    val kind: String

    fun send(message: JSONObject)

    fun read(): JSONObject

    fun setReadTimeout(millis: Int)
}
