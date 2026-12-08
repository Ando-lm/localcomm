package dev.localcomm.proto

import org.json.JSONObject

/** TLS over TCP on the local network. */
class LanTransport private constructor(private val client: Client) : Transport {
    override val kind: String = "lan"

    override fun send(message: JSONObject) = client.send(message)
    override fun read(): JSONObject = client.read()
    override fun setReadTimeout(millis: Int) = client.setReadTimeout(millis)
    override fun close() = client.close()

    companion object {
        fun connect(host: String, port: Int, expectedFingerprint: String?): LanTransport =
            LanTransport(Client.connect(host, port, expectedFingerprint))
    }
}
