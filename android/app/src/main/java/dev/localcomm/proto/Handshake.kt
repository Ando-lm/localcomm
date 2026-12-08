package dev.localcomm.proto

import org.json.JSONObject
import java.io.IOException

/** Application level authentication, shared by every transport. */
object Handshake {

    data class Welcome(val serverName: String, val btAddress: String, val serverId: String)

    fun hello(transport: Transport, deviceId: String, secretB64: String): Welcome {
        val secret = Crypto.decode(secretB64)
        val nonce = Crypto.randomB64(32)
        transport.send(
            JSONObject()
                .put("t", "hello")
                .put("proto", Client.PROTO)
                .put("device_id", deviceId)
                .put("platform", "android")
                .put("nonce", nonce)
                .put("proof", Crypto.hmac(secret, "hello", deviceId, nonce))
        )
        val response = transport.read()
        if (response.optString("t") != "welcome") {
            throw IOException(response.optString("error", "autenticazione fallita"))
        }
        if (Crypto.hmac(secret, "welcome", deviceId, response.optString("nonce")) != response.optString("proof")) {
            throw IOException("il computer non conosce il segreto condiviso")
        }
        return Welcome(
            serverName = response.optString("server_name"),
            btAddress = response.optString("bt_addr"),
            serverId = response.optString("server_id"),
        )
    }
}
