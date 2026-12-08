package dev.localcomm.proto

import java.security.MessageDigest
import java.security.SecureRandom
import java.security.cert.X509Certificate
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.Mac
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.PBEKeySpec
import javax.crypto.spec.SecretKeySpec
import javax.net.ssl.X509TrustManager

/**
 * Cryptography shared with the Go daemon.
 *
 * - pairing: HMAC-SHA256 proofs over a 9 character code (never transmitted)
 *   and AES-256-GCM for the shared secret, keyed with PBKDF2(code, nonce)
 * - session: HMAC-SHA256 challenge/response over a 32 byte shared secret
 */
object Crypto {
    private val random = SecureRandom()
    private const val PBKDF2_ROUNDS = 100_000
    private const val GCM_TAG_BITS = 128

    fun randomBytes(size: Int): ByteArray = ByteArray(size).also { random.nextBytes(it) }

    fun randomB64(size: Int): String = encode(randomBytes(size))

    fun encode(bytes: ByteArray): String = Base64.getEncoder().encodeToString(bytes)

    fun decode(text: String): ByteArray = Base64.getDecoder().decode(text)

    fun sha256Hex(bytes: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(bytes)
            .joinToString("") { "%02x".format(it) }

    fun hmac(secret: ByteArray, label: String, deviceId: String, nonce: String): String {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(secret, "HmacSHA256"))
        mac.update(label.toByteArray(Charsets.UTF_8))
        mac.update(0)
        mac.update(deviceId.toByteArray(Charsets.UTF_8))
        mac.update(0)
        mac.update(nonce.toByteArray(Charsets.UTF_8))
        return encode(mac.doFinal())
    }

    fun pairKey(code: String, salt: ByteArray): ByteArray {
        val factory = SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256")
        val spec = PBEKeySpec(code.toCharArray(), salt, PBKDF2_ROUNDS, 256)
        return factory.generateSecret(spec).encoded
    }

    fun encrypt(key: ByteArray, plain: ByteArray, aad: ByteArray): String {
        val iv = randomBytes(12)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(GCM_TAG_BITS, iv))
        cipher.updateAAD(aad)
        return encode(iv + cipher.doFinal(plain))
    }

    fun decrypt(key: ByteArray, blob: String, aad: ByteArray): ByteArray {
        val raw = decode(blob)
        require(raw.size > 12) { "payload cifrato troppo corto" }
        val iv = raw.copyOfRange(0, 12)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(GCM_TAG_BITS, iv))
        cipher.updateAAD(aad)
        return cipher.doFinal(raw.copyOfRange(12, raw.size))
    }
}

/**
 * Trust manager that pins the desktop certificate by SHA-256 fingerprint.
 * When no fingerprint is known yet (first pairing) the certificate is accepted
 * and learned: the pairing code still proves the server's identity.
 */
class PinningTrustManager(private val expectedFingerprint: String?) : X509TrustManager {
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        if (chain.isNullOrEmpty()) throw java.security.cert.CertificateException("nessun certificato")
        val expected = expectedFingerprint
        if (!expected.isNullOrEmpty()) {
            val actual = Crypto.sha256Hex(chain[0].encoded)
            if (!actual.equals(expected, ignoreCase = true)) {
                throw java.security.cert.CertificateException("fingerprint inatteso: $actual")
            }
        }
    }

    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}
