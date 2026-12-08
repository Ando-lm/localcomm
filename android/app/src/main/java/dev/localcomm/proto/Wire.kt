package dev.localcomm.proto

import org.json.JSONObject
import java.io.EOFException
import java.io.InputStream
import java.io.OutputStream
import java.nio.ByteBuffer

/** Length prefixed JSON frames, mirroring proto.ReadFrame/WriteFrame in Go. */
object Wire {
    const val MAX_FRAME = 32 * 1024 * 1024

    fun write(out: OutputStream, obj: JSONObject) {
        val bytes = obj.toString().toByteArray(Charsets.UTF_8)
        require(bytes.size in 1..MAX_FRAME) { "frame non valido: ${bytes.size}" }
        val header = ByteBuffer.allocate(4).putInt(bytes.size).array()
        synchronized(out) {
            out.write(header)
            out.write(bytes)
            out.flush()
        }
    }

    fun read(input: InputStream): JSONObject {
        val header = readFully(input, 4)
        val size = ByteBuffer.wrap(header).int
        require(size in 1..MAX_FRAME) { "frame non valido: $size" }
        return JSONObject(String(readFully(input, size), Charsets.UTF_8))
    }

    private fun readFully(input: InputStream, size: Int): ByteArray {
        val buffer = ByteArray(size)
        var offset = 0
        while (offset < size) {
            val read = input.read(buffer, offset, size - offset)
            if (read < 0) throw EOFException("connessione chiusa")
            offset += read
        }
        return buffer
    }
}
