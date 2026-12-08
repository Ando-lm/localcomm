package dev.localcomm.ui

import android.app.Activity
import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import android.text.InputFilter
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import dev.localcomm.Config
import dev.localcomm.Profile
import dev.localcomm.discovery.Discovery
import dev.localcomm.proto.Client
import dev.localcomm.service.SyncService
import org.json.JSONObject

/** Discovery + pairing with a desktop daemon. */
class PairActivity : Activity() {

    private lateinit var config: Config
    private lateinit var discovery: Discovery

    private lateinit var listContainer: LinearLayout
    private lateinit var emptyHint: TextView
    private lateinit var addressField: EditText
    private lateinit var codeField: EditText
    private lateinit var statusText: TextView
    private lateinit var pairButton: Button
    private lateinit var scanButton: Button

    private val found = LinkedHashMap<String, Discovery.Host>()
    private var pairing = false
    private var qrFingerprint: String? = null
    private var qrAddrs: List<String> = emptyList()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        config = Config(this)
        window.statusBarColor = Ui.BG
        window.navigationBarColor = Ui.BG
        setContentView(buildRoot())

        discovery = Discovery(
            this,
            onFound = { host ->
                val key = "${host.address}:${host.port}"
                if (found.put(key, host) == null) renderHosts()
            },
            onLost = { name ->
                found.entries.removeAll { it.value.name == name }
                renderHosts()
            },
            onError = { message -> statusText.text = message },
        )
    }

    override fun onResume() {
        super.onResume()
        if (!pairing) discovery.start()
    }

    override fun onPause() {
        discovery.stop()
        super.onPause()
    }

    override fun onDestroy() {
        discovery.stop()
        super.onDestroy()
    }

    private fun buildRoot(): View {
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setBackgroundColor(Ui.BG)
            setPadding(Ui.dp(this@PairActivity, 22), Ui.dp(this@PairActivity, 28), Ui.dp(this@PairActivity, 22), Ui.dp(this@PairActivity, 32))
        }

        root.addView(Ui.label(this, "Accoppia un computer", 28f, Ui.TEXT, bold = true))
        root.addView(Ui.spacing(this, 8))
        root.addView(
            Ui.label(
                this,
                "Sul PC esegui:  localcommd pair\nPoi inserisci qui il codice mostrato.",
                14f,
                Ui.MUTED,
            )
        )
        root.addView(Ui.spacing(this, 20))

        // Discovery card
        val discovered = Ui.card(this)
        discovered.addView(Ui.label(this, "COMPUTER SULLA RETE", 11f, Ui.MUTED, bold = true))
        discovered.addView(Ui.spacing(this, 10))
        emptyHint = Ui.label(this, "Ricerca in corso…", 14f, Ui.MUTED)
        discovered.addView(emptyHint)
        listContainer = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        discovered.addView(listContainer)
        root.addView(discovered)

        root.addView(Ui.spacing(this, 16))

        // Manual / code card
        val manual = Ui.card(this)
        manual.addView(Ui.label(this, "CODICE DI ACCOPPIAMENTO", 11f, Ui.MUTED, bold = true))
        manual.addView(Ui.spacing(this, 10))
        codeField = EditText(this).apply {
            hint = "es. K7F2QM9XT"
            textSize = 20f
            isSingleLine = true
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_CHARACTERS
            filters = arrayOf(InputFilter.LengthFilter(9))
            setTextColor(Ui.TEXT)
            setHintTextColor(Ui.MUTED)
            background = Ui.rounded(this@PairActivity, Ui.CARD_ALT, 14, 1, Color.parseColor("#2A2F3A"))
            setPadding(Ui.dp(this@PairActivity, 16), Ui.dp(this@PairActivity, 14), Ui.dp(this@PairActivity, 16), Ui.dp(this@PairActivity, 14))
        }
        manual.addView(codeField)
        manual.addView(Ui.spacing(this, 14))
        manual.addView(Ui.label(this, "INDIRIZZO DEL COMPUTER", 11f, Ui.MUTED, bold = true))
        manual.addView(Ui.spacing(this, 10))
        addressField = EditText(this).apply {
            hint = "es. 192.168.1.42:45870"
            textSize = 15f
            isSingleLine = true
            inputType = InputType.TYPE_CLASS_TEXT
            setTextColor(Ui.TEXT)
            setHintTextColor(Ui.MUTED)
            background = Ui.rounded(this@PairActivity, Ui.CARD_ALT, 14, 1, Color.parseColor("#2A2F3A"))
            setPadding(Ui.dp(this@PairActivity, 16), Ui.dp(this@PairActivity, 14), Ui.dp(this@PairActivity, 16), Ui.dp(this@PairActivity, 14))
        }
        manual.addView(addressField)
        manual.addView(Ui.spacing(this, 14))
        scanButton = Ui.button(this, "Inquadra QR dal PC", primary = false)
        scanButton.setOnClickListener { scanQR() }
        manual.addView(scanButton)
        manual.addView(Ui.spacing(this, 18))
        pairButton = Ui.button(this, "Accoppia", primary = true)
        pairButton.setOnClickListener { pair() }
        manual.addView(pairButton)
        manual.addView(Ui.spacing(this, 12))
        statusText = Ui.label(this, "", 13f, Ui.MUTED)
        manual.addView(statusText)
        root.addView(manual)

        root.addView(Ui.spacing(this, 16))
        root.addView(
            Ui.label(
                this,
                "Il codice vale pochi minuti e serve solo la prima volta. " +
                    "La connessione è cifrata e resta nella rete locale.",
                12f,
                Ui.MUTED,
            )
        )

        return ScrollView(this).apply {
            setBackgroundColor(Ui.BG)
            addView(root)
        }
    }

    private fun renderHosts() {
        emptyHint.visibility = if (found.isEmpty()) View.VISIBLE else View.GONE
        emptyHint.text = "Ricerca in corso…"
        listContainer.removeAllViews()
        for (host in found.values) {
            val row = LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                background = Ui.rounded(this@PairActivity, Ui.CARD_ALT, 14, 1, Color.parseColor("#2A2F3A"))
                setPadding(Ui.dp(this@PairActivity, 16), Ui.dp(this@PairActivity, 14), Ui.dp(this@PairActivity, 16), Ui.dp(this@PairActivity, 14))
                setOnClickListener {
                    addressField.setText("${host.address}:${host.port}")
                    codeField.requestFocus()
                    statusText.text = "Ora inserisci il codice mostrato sul computer."
                }
            }
            row.addView(Ui.label(this, host.name.ifEmpty { "Computer" }, 16f, Ui.TEXT, bold = true))
            row.addView(Ui.label(this, "${host.address}:${host.port}", 12f, Ui.MUTED))
            val params = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT)
            params.topMargin = Ui.dp(this, 8)
            listContainer.addView(row, params)
        }
        if (found.isEmpty()) {
            emptyHint.text = "Nessun computer trovato. Avvia il demone e riprova, oppure inserisci l’indirizzo a mano."
        }
    }

    private fun scanQR() {
        startActivityForResult(Intent(this, ScanActivity::class.java), REQ_QR)
    }

    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != REQ_QR || resultCode != RESULT_OK) return
        val raw = data?.getStringExtra(ScanActivity.EXTRA_QR) ?: return
        applyQR(raw)
    }

    private fun applyQR(raw: String) {
        try {
            val value = JSONObject(raw)
            val addrs = value.optJSONArray("a")
            val list = ArrayList<String>()
            if (addrs != null) {
                for (i in 0 until addrs.length()) {
                    val item = addrs.optString(i).trim()
                    if (item.isNotEmpty()) list.add(item)
                }
            }
            val code = value.optString("c").trim()
            if (code.isEmpty()) throw IllegalArgumentException("QR senza codice")
            qrAddrs = list
            qrFingerprint = value.optString("f").ifBlank { null }
            addressField.setText(list.firstOrNull().orEmpty())
            codeField.setText(code)
            val name = value.optString("n").ifBlank { "il PC" }
            statusText.text = "QR letto: accoppiamento con $name…"
            pair()
        } catch (t: Throwable) {
            statusText.text = "QR non valido: ${t.message ?: "formato sconosciuto"}"
        }
    }

    private fun pair() {
        if (pairing) return
        val code = codeField.text.toString().trim()
        val manual = addressField.text.toString().trim()
        val candidates = (if (qrAddrs.isNotEmpty()) qrAddrs else listOf(manual))
            .mapNotNull { parseAddress(it) }
        if (candidates.isEmpty()) {
            statusText.text = "Indirizzo non valido: usa la forma 192.168.1.42:45870"
            return
        }
        if (Client.normalizeCode(code).length < 6) {
            statusText.text = "Inserisci il codice mostrato da localcommd pair"
            return
        }

        pairing = true
        discovery.stop()
        setEnabled(false)
        statusText.text = "Accoppiamento in corso…"

        Thread {
            var lastError: Throwable? = null
            for ((host, port) in candidates) {
                try {
                    val client = Client.connect(host, port, expectedFingerprint = qrFingerprint)
                    client.setReadTimeout(12_000)
                    val result = client.pair(code, config.deviceId, config.deviceName)
                    client.close()
                    runOnUiThread { onPaired(host, port, result) }
                    return@Thread
                } catch (t: Throwable) {
                    lastError = t
                }
            }
            runOnUiThread {
                pairing = false
                setEnabled(true)
                discovery.start()
                qrFingerprint = null
                qrAddrs = emptyList()
                statusText.text = "Errore: ${lastError?.message ?: "accoppiamento fallito"}"
            }
        }.start()
    }

    private fun onPaired(host: String, port: Int, result: Client.PairResult) {
        val id = result.serverId.ifEmpty { "$host:$port" }
        config.upsertProfile(
            Profile(
                id = id,
                name = result.serverName.ifEmpty { host },
                addr = "$host:$port",
                fingerprint = result.fingerprint,
                secret = result.secret,
                btAddr = result.btAddress,
                lastUsed = System.currentTimeMillis(),
            ),
        )
        config.preferredId = id
        config.paused = false
        SyncService.start(this)
        Toast.makeText(this, "Accoppiato con ${result.serverName.ifEmpty { host }}", Toast.LENGTH_SHORT).show()
        finish()
    }

    private fun setEnabled(enabled: Boolean) {
        pairButton.isEnabled = enabled
        pairButton.alpha = if (enabled) 1f else 0.5f
        scanButton.isEnabled = enabled
        scanButton.alpha = if (enabled) 1f else 0.5f
        addressField.isEnabled = enabled
        codeField.isEnabled = enabled
    }

    private fun parseAddress(address: String): Pair<String, Int>? {
        if (address.isBlank()) return null
        val index = address.lastIndexOf(':')
        if (index <= 0) return null
        val host = address.substring(0, index).trim().removeSurrounding("[", "]")
        val port = address.substring(index + 1).trim().toIntOrNull() ?: return null
        if (host.isEmpty() || port !in 1..65535) return null
        return host to port
    }

    private companion object {
        const val REQ_QR = 42
    }
}
