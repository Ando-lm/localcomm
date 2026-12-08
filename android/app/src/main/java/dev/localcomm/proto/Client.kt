package dev.localcomm.proto

import org.json.JSONObject
import java.io.Closeable
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.InetSocketAddress
import java.net.Socket
import java.security.SecureRandom
import java.security.cert.X509Certificate
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket

/** A TLS connection to the desktop daemon, with pairing and authentication. */
class Client private constructor(
    private val socket: SSLSocket,
    val fingerprint: String,
) : Closeable {

    private val input: InputStream = socket.inputStream
    private val output: OutputStream = socket.outputStream

    data class PairResult(
        val secret: String,
        val serverId: String,
        val serverName: String,
        val btAddress: String,
        val fingerprint: String,
    )

    fun send(message: JSONObject) = Wire.write(output, message)

    fun read(): JSONObject = Wire.read(input)

    fun setReadTimeout(millis: Int) {
        socket.soTimeout = millis
    }

    /** Pairs using the one time code shown by `localcommd pair`. */
    fun pair(code: String, deviceId: String, deviceName: String): PairResult {
        val normalized = normalizeCode(code)
        if (normalized.length < 6) throw IOException("codice troppo corto")

        val secret = Crypto.randomBytes(32)
        val nonce = Crypto.randomB64(32)
        val nonceRaw = Crypto.decode(nonce)
        val key = Crypto.pairKey(normalized, nonceRaw)
        val sealed = Crypto.encrypt(key, secret, nonceRaw)

        send(
            JSONObject()
                .put("t", "pair")
                .put("proto", PROTO)
                .put("device_id", deviceId)
                .put("name", deviceName)
                .put("platform", "android")
                .put("nonce", nonce)
                .put("proof", Crypto.hmac(normalized.toByteArray(Charsets.UTF_8), "client", deviceId, nonce))
                .put("secret_enc", sealed)
        )
        val response = read()
        if (response.optString("t") != "paired") {
            throw IOException(response.optString("error", "pairing rifiutato"))
        }
        val serverNonce = response.optString("nonce")
        val serverProof = response.optString("proof")
        if (Crypto.hmac(normalized.toByteArray(Charsets.UTF_8), "server", deviceId, serverNonce) != serverProof) {
            throw IOException("il computer non conosce il codice di accoppiamento")
        }
        return PairResult(
            secret = Crypto.encode(secret),
            serverId = response.optString("server_id"),
            serverName = response.optString("server_name"),
            btAddress = response.optString("bt_addr"),
            fingerprint = fingerprint,
        )
    }

    /** Authenticates an already paired device. */
    fun hello(deviceId: String, secretB64: String): String {
        val secret = Crypto.decode(secretB64)
        val nonce = Crypto.randomB64(32)
        send(
            JSONObject()
                .put("t", "hello")
                .put("proto", PROTO)
                .put("device_id", deviceId)
                .put("platform", "android")
                .put("nonce", nonce)
                .put("proof", Crypto.hmac(secret, "hello", deviceId, nonce))
        )
        val response = read()
        if (response.optString("t") != "welcome") {
            throw IOException(response.optString("error", "autenticazione fallita"))
        }
        if (Crypto.hmac(secret, "welcome", deviceId, response.optString("nonce")) != response.optString("proof")) {
            throw IOException("il computer non conosce il segreto condiviso")
        }
        return response.optString("server_name")
    }

    override fun close() {
        runCatching { socket.close() }
    }

    companion object {
        const val PROTO = 1

        fun connect(host: String, port: Int, expectedFingerprint: String?, timeoutMs: Int = 6000): Client {
            val context = SSLContext.getInstance("TLS")
            context.init(null, arrayOf(PinningTrustManager(expectedFingerprint)), SecureRandom())

            val raw = Socket()
            raw.tcpNoDelay = true
            raw.keepAlive = true
            raw.connect(InetSocketAddress(host, port), timeoutMs)
            raw.soTimeout = timeoutMs

            val ssl = context.socketFactory.createSocket(raw, host, port, true) as SSLSocket
            ssl.sslParameters = ssl.sslParameters.apply { protocols = arrayOf("TLSv1.3") }
            ssl.startHandshake()

            val peer = ssl.session.peerCertificates[0] as X509Certificate
            val fingerprint = Crypto.sha256Hex(peer.encoded)
            if (!expectedFingerprint.isNullOrEmpty() && !fingerprint.equals(expectedFingerprint, true)) {
                ssl.close()
                throw IOException("fingerprint inatteso: $fingerprint")
            }
            return Client(ssl, fingerprint)
        }

        fun normalizeCode(code: String): String =
            code.uppercase().filter { it.isLetterOrDigit() }
    }
}
