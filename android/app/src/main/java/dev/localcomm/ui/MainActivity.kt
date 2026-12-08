package dev.localcomm.ui

import android.app.Activity
import android.app.AlertDialog
import android.bluetooth.BluetoothDevice
import android.bluetooth.BluetoothManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.view.Gravity
import android.view.View
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import dev.localcomm.Config
import dev.localcomm.process.ClipboardSendActivity
import dev.localcomm.service.LauncherIcon
import dev.localcomm.service.StatusAssets
import dev.localcomm.service.SyncService
import dev.localcomm.service.SyncState

/** Main screen: connection state, pairing, pause and device management. */
class MainActivity : Activity() {

    private lateinit var config: Config

    private lateinit var dot: View
    private lateinit var statusTitle: TextView
    private lateinit var statusDetail: TextView
    private lateinit var lastClip: TextView
    private lateinit var serverName: TextView
    private lateinit var serverAddress: TextView
    private lateinit var syncSwitch: PillSwitch
    private lateinit var forgetButton: android.widget.Button
    private lateinit var pairButton: android.widget.Button

    private val listener: () -> Unit = { runOnUiThread { refresh() } }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        config = Config(this)
        window.statusBarColor = Ui.BG
        window.navigationBarColor = Ui.BG
        setContentView(buildRoot())
        requestRuntimePermissions()
        runCatching { SyncService.start(this) }
        refresh()
    }

    override fun onResume() {
        super.onResume()
        SyncState.addListener(listener)
        refresh()
    }

    override fun onPause() {
        SyncState.removeListener(listener)
        super.onPause()
    }

    private fun buildRoot(): View {
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setBackgroundColor(Ui.BG)
            setPadding(Ui.dp(this@MainActivity, 22), Ui.dp(this@MainActivity, 28), Ui.dp(this@MainActivity, 22), Ui.dp(this@MainActivity, 32))
        }

        root.addView(Ui.label(this, "Localcomm", 34f, Ui.TEXT, bold = true))
        root.addView(Ui.spacing(this, 6))
        root.addView(Ui.label(this, "I tuoi appunti, su ogni dispositivo.", 15f, Ui.MUTED))
        root.addView(Ui.spacing(this, 24))

        // Status card
        val status = Ui.card(this)
        val row = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL }
        dot = View(this).apply {
            background = Ui.circle(this@MainActivity, Ui.MUTED, 10)
            layoutParams = LinearLayout.LayoutParams(Ui.dp(this@MainActivity, 10), Ui.dp(this@MainActivity, 10)).apply {
                marginEnd = Ui.dp(this@MainActivity, 10)
            }
        }
        statusTitle = Ui.label(this, "Non connesso", 18f, Ui.TEXT, bold = true)
        row.addView(dot)
        row.addView(statusTitle)
        status.addView(row)
        status.addView(Ui.spacing(this, 10))
        statusDetail = Ui.label(this, "Nessun computer accoppiato", 14f, Ui.MUTED)
        status.addView(statusDetail)
        status.addView(Ui.spacing(this, 6))
        lastClip = Ui.label(this, "Nessun clip recente", 13f, Ui.MUTED)
        status.addView(lastClip)
        root.addView(status)

        root.addView(Ui.spacing(this, 16))

        // Actions
        val actions = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        pairButton = Ui.button(this, "Accoppia un computer", primary = true)
        pairButton.setOnClickListener {
            startActivity(Intent(this, PairActivity::class.java))
        }
        val reconnect = Ui.button(this, "Riconnetti")
        reconnect.setOnClickListener {
            SyncService.reconnect(this)
            SyncState.set(SyncState.Status.CONNECTING)
        }
        actions.addView(pairButton, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1.6f))
        actions.addView(View(this), LinearLayout.LayoutParams(Ui.dp(this, 10), 1))
        actions.addView(reconnect, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        root.addView(actions)

        root.addView(Ui.spacing(this, 10))
        val sendClipboard = Ui.button(this, "Invia gli appunti a Linux")
        sendClipboard.setOnClickListener {
            startActivity(Intent(this, ClipboardSendActivity::class.java))
        }
        root.addView(sendClipboard)

        root.addView(Ui.spacing(this, 24))

        // Sync toggle
        val sync = Ui.card(this)
        val syncRow = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL }
        val syncText = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        syncText.addView(Ui.label(this, "Sincronizzazione", 16f, Ui.TEXT, bold = true))
        syncText.addView(Ui.spacing(this, 4))
        syncText.addView(Ui.label(this, "Attiva o sospendi lo scambio di appunti.", 13f, Ui.MUTED))
        syncSwitch = PillSwitch(this).apply {
            checked = !config.paused
            onCheckedChange = { checked ->
                config.paused = !checked
                SyncState.set(if (checked) SyncState.Status.CONNECTING else SyncState.Status.PAUSED)
                SyncService.reconnect(this@MainActivity)
                refresh()
            }
        }
        syncRow.addView(syncText, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        syncRow.addView(syncSwitch)
        sync.addView(syncRow)

        sync.addView(Ui.spacing(this, 16))
        val iconRow = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
        }
        val iconText = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        iconText.addView(Ui.label(this, "Icona in base allo stato", 15f, Ui.TEXT, bold = true))
        iconText.addView(Ui.spacing(this, 4))
        iconText.addView(Ui.label(this, "Verde Wi-Fi, blu Bluetooth, grigia offline, X rossa errore.", 12f, Ui.MUTED))
        val iconSwitch = PillSwitch(this).apply {
            checked = config.launcherIcon
            onCheckedChange = { checked ->
                config.launcherIcon = checked
                if (checked) {
                    LauncherIcon.applyState(this@MainActivity, StatusAssets.visualState())
                } else {
                    LauncherIcon.reset(this@MainActivity)
                }
            }
        }
        iconRow.addView(iconText, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        iconRow.addView(iconSwitch)
        sync.addView(iconRow)

        sync.addView(Ui.spacing(this, 16))
        val btRow = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
        }
        val btText = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        btText.addView(Ui.label(this, "Bluetooth come fallback", 15f, Ui.TEXT, bold = true))
        btText.addView(Ui.spacing(this, 4))
        btText.addView(Ui.label(this, "Se il Wi-Fi non c'è, prova il Bluetooth.", 12f, Ui.MUTED))
        btText.addView(Ui.spacing(this, 2))
        btText.addView(Ui.label(this, "Serve il permesso “Dispositivi nelle vicinanze” e l'associazione una tantum.", 11f, Ui.MUTED))
        val btSwitch = PillSwitch(this).apply {
            checked = config.useBluetooth
            onCheckedChange = { checked ->
                config.useBluetooth = checked
                SyncService.reconnect(this@MainActivity)
            }
        }
        btRow.addView(btText, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        btRow.addView(btSwitch)
        sync.addView(btRow)

        sync.addView(Ui.spacing(this, 10))
        val bondButton = Ui.button(this, "Associa Bluetooth")
        bondButton.setOnClickListener { bondBluetooth() }
        sync.addView(bondButton)
        root.addView(sync)

        root.addView(Ui.spacing(this, 16))

        // Paired device
        val device = Ui.card(this)
        device.addView(Ui.label(this, "COMPUTER", 11f, Ui.MUTED, bold = true))
        device.addView(Ui.spacing(this, 10))
        serverName = Ui.label(this, "Nessuno", 17f, Ui.TEXT, bold = true)
        serverAddress = Ui.label(this, "—", 13f, Ui.MUTED)
        device.addView(serverName)
        device.addView(Ui.spacing(this, 4))
        device.addView(serverAddress)
        device.addView(Ui.spacing(this, 16))
        forgetButton = Ui.button(this, "Dimentica questo computer")
        forgetButton.setOnClickListener { confirmForget() }
        device.addView(forgetButton)
        root.addView(device)

        root.addView(Ui.spacing(this, 16))

        // Hints
        val hints = Ui.card(this)
        hints.addView(Ui.label(this, "COME SI USA", 11f, Ui.MUTED, bold = true))
        hints.addView(Ui.spacing(this, 10))
        hints.addView(
            Ui.label(
                this,
                "• Copia su Linux → incolla qui: arriva da solo.\n" +
                    "• Dal tablet: seleziona il testo → “Invia a Linux”, oppure usa Condividi.\n" +
                    "• Le immagini che copi sul PC arrivano nel clipboard.",
                14f,
                Ui.MUTED,
            )
        )
        hints.addView(Ui.spacing(this, 14))
        val openSettings = Ui.button(this, "Impostazioni app (batteria / avvio)")
        openSettings.setOnClickListener { openAppSettings() }
        hints.addView(openSettings)
        hints.addView(Ui.spacing(this, 8))
        hints.addView(
            Ui.label(
                this,
                "Su HONOR/MagicOS e Xiaomi/POCO imposta “Avvio automatico” e togli l’ottimizzazione batteria, altrimenti il sistema chiude la connessione.",
                12f,
                Ui.MUTED,
            )
        )
        root.addView(hints)

        root.addView(Ui.spacing(this, 24))
        root.addView(Ui.label(this, "Localcomm 0.1 · connessione diretta, nessun cloud", 12f, Ui.MUTED))

        return ScrollView(this).apply {
            setBackgroundColor(Ui.BG)
            isFillViewport = true
            addView(root)
        }
    }

    private fun refresh() {
        val status = SyncState.status
        dot.background = Ui.circle(
            this,
            when (status) {
                SyncState.Status.CONNECTED -> Ui.GREEN
                SyncState.Status.CONNECTING -> Ui.ACCENT
                SyncState.Status.ERROR -> Ui.RED
                else -> Ui.MUTED
            },
            10,
        )
        statusTitle.text = when (status) {
            SyncState.Status.CONNECTED -> "Connesso"
            SyncState.Status.CONNECTING -> "Connessione…"
            SyncState.Status.PAUSED -> "In pausa"
            SyncState.Status.ERROR -> "Non connesso"
            SyncState.Status.OFF -> "Non connesso"
        }
        statusDetail.text = if (config.paired) {
            "Computer: ${config.serverName.ifEmpty { config.serverAddr }}"
        } else {
            "Nessun computer accoppiato"
        }
        lastClip.text = when {
            SyncState.lastClip.isNotEmpty() -> "Ultimo clip: ${SyncState.lastClip}"
            status == SyncState.Status.ERROR && SyncState.lastError.isNotEmpty() -> SyncState.lastError
            else -> "Nessun clip recente"
        }
        serverName.text = if (config.paired) config.serverName.ifEmpty { "Computer" } else "Nessuno"
        serverAddress.text = if (config.paired) config.serverAddr else "—"
        syncSwitch.checked = !config.paused
        forgetButton.isEnabled = config.paired
        forgetButton.alpha = if (config.paired) 1f else 0.4f
        pairButton.text = if (config.paired) "Accoppia un altro computer" else "Accoppia un computer"
        if (config.launcherIcon) {
            LauncherIcon.applyState(this, StatusAssets.visualState())
        }
    }

    private fun confirmForget() {
        AlertDialog.Builder(this)
            .setTitle("Dimenticare il computer?")
            .setMessage("Dovrai inserire un nuovo codice di accoppiamento per riconnetterti.")
            .setNegativeButton("Annulla", null)
            .setPositiveButton("Dimentica") { _, _ ->
                config.forget()
                SyncService.stopService(this)
                SyncState.reset()
                refresh()
            }
            .show()
    }

    private fun openAppSettings() {
        val intent = Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS).apply {
            data = Uri.parse("package:$packageName")
        }
        runCatching { startActivity(intent) }
    }

    private fun bondBluetooth() {
        if (config.btAddr.isEmpty()) {
            toast("Connettiti prima via Wi-Fi per ricevere l'indirizzo Bluetooth")
            return
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S &&
            checkSelfPermission(android.Manifest.permission.BLUETOOTH_CONNECT) !=
            android.content.pm.PackageManager.PERMISSION_GRANTED
        ) {
            requestRuntimePermissions()
            return
        }
        val manager = getSystemService(Context.BLUETOOTH_SERVICE) as? BluetoothManager
        val adapter = manager?.adapter
        if (adapter == null || !adapter.isEnabled) {
            toast("Attiva il Bluetooth")
            return
        }
        val device = adapter.getRemoteDevice(config.btAddr)
        when (device.bondState) {
            BluetoothDevice.BOND_BONDED -> toast("Già associato")
            BluetoothDevice.BOND_BONDING -> toast("Associazione in corso…")
            else -> {
                device.createBond()
                toast("Conferma l'associazione sul tablet")
            }
        }
    }

    private fun toast(message: String) {
        Toast.makeText(this, message, Toast.LENGTH_SHORT).show()
    }

    private fun requestRuntimePermissions() {        val missing = mutableListOf<String>()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) !=
            android.content.pm.PackageManager.PERMISSION_GRANTED
        ) {
            missing.add(android.Manifest.permission.POST_NOTIFICATIONS)
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S &&
            checkSelfPermission(android.Manifest.permission.BLUETOOTH_CONNECT) !=
            android.content.pm.PackageManager.PERMISSION_GRANTED
        ) {
            missing.add(android.Manifest.permission.BLUETOOTH_CONNECT)
        }
        if (missing.isNotEmpty()) {
            requestPermissions(missing.toTypedArray(), 10)
        }
    }
}
