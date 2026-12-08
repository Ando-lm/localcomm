package dev.localcomm.proto

import android.bluetooth.BluetoothManager
import android.content.Context
import org.json.JSONObject
import java.io.IOException
import java.util.UUID

/**
 * Bluetooth RFCOMM/SPP transport.
 *
 * The channel is authenticated by the same HMAC handshake used on the LAN
 * (see [Handshake]). The Bluetooth link itself is encrypted by the OS when the
 * two devices are bonded.
 */
class BtTransport private constructor(private val socket: android.bluetooth.BluetoothSocket) : Transport {
    override val kind: String = "bt"

    private val input = socket.inputStream
    private val output = socket.outputStream

    override fun send(message: JSONObject) = Wire.write(output, message)
    override fun read(): JSONObject = Wire.read(input)

    override fun setReadTimeout(millis: Int) {
        // BluetoothSocket reads are blocking; disconnections surface as IOException.
    }

    override fun close() {
        runCatching { socket.close() }
    }

    companion object {
        private val SPP_UUID: UUID = UUID.fromString("00001101-0000-1000-8000-00805F9B34FB")

        fun connect(context: Context, address: String): BtTransport {
            if (address.isEmpty()) throw IOException("indirizzo bluetooth assente")
            val manager = context.getSystemService(Context.BLUETOOTH_SERVICE) as BluetoothManager
            val adapter = manager.adapter ?: throw IOException("bluetooth non disponibile")
            if (!adapter.isEnabled) throw IOException("bluetooth spento")

            runCatching { adapter.cancelDiscovery() }
            val device = adapter.getRemoteDevice(address)
            val socket = device.createRfcommSocketToServiceRecord(SPP_UUID)
            socket.connect()
            return BtTransport(socket)
        }
    }
}
