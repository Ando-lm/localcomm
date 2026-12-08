package dev.localcomm.service

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.bluetooth.BluetoothManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.graphics.BitmapFactory
import android.graphics.drawable.Icon
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.util.Log
import dev.localcomm.Config
import dev.localcomm.Profile
import dev.localcomm.R
import dev.localcomm.clip.ClipboardWriter
import dev.localcomm.process.ClipboardSendActivity
import dev.localcomm.proto.BtTransport
import dev.localcomm.proto.Crypto
import dev.localcomm.proto.Handshake
import dev.localcomm.proto.LanTransport
import dev.localcomm.proto.Transport
import dev.localcomm.ui.MainActivity
import org.json.JSONObject
import java.io.IOException
import java.io.InputStream
import java.net.InetSocketAddress
import java.net.Socket
import java.net.SocketTimeoutException
import java.util.ArrayDeque
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import kotlin.math.min

/**
 * Keeps an encrypted connection to the desktop and mirrors clips in both
 * directions. Runs as a `connectedDevice` foreground service, which has no
 * time limit (unlike `dataSync`).
 */
class SyncService : Service() {

    private lateinit var cfg: Config
    private val main = Handler(Looper.getMainLooper())
    private val sender = Executors.newSingleThreadExecutor()

    @Volatile private var running = false
    @Volatile private var client: Transport? = null
    private val lastInbound = java.util.concurrent.atomic.AtomicLong(0)
    private var worker: Thread? = null
    private var probeThread: Thread? = null
    @Volatile private var preferredNotified = false

    private val pending = ArrayDeque<JSONObject>()
    private val pendingLock = Any()

    /** Wakes the connection loop when the screen turns on or the network returns. */
    private val wakeReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) = kick()
    }

    private val networkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) = kick()
    }

    private val stateListener: () -> Unit = {
        main.post {
            updateNotification()
        }
    }

    override fun onCreate() {
        super.onCreate()
        cfg = Config(this)
        createChannel()
        SyncState.addListener(stateListener)

        val filter = IntentFilter().apply {
            addAction(Intent.ACTION_SCREEN_ON)
            addAction(Intent.ACTION_USER_PRESENT)
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            registerReceiver(wakeReceiver, filter, Context.RECEIVER_NOT_EXPORTED)
        } else {
            @Suppress("DEPRECATION")
            registerReceiver(wakeReceiver, filter)
        }
        runCatching {
            val manager = getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
            manager.registerDefaultNetworkCallback(networkCallback)
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        startAsForeground()

        when (intent?.action) {
            ACTION_STOP -> {
                stopSelf()
                return START_NOT_STICKY
            }
            ACTION_SEND_TEXT -> intent.getStringExtra(EXTRA_TEXT)?.let { text ->
                sender.execute { sendText(text) }
            }
            ACTION_SEND_IMAGE -> (intent.getParcelableExtra(EXTRA_URI) as? Uri)?.let { uri ->
                sender.execute { sendImage(uri) }
            }
            ACTION_RECONNECT -> kick()
            ACTION_SWITCH_PREFERRED -> {
                preferredNotified = false
                cancelPreferredNotification()
                kick()
            }
        }

        ensureWorker()
        updateNotification()
        return START_STICKY
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        running = false
        runCatching { client?.close() }
        client = null
        serverThread = null
        probeThread?.interrupt()
        probeThread = null
        cancelPreferredNotification()
        runCatching { unregisterReceiver(wakeReceiver) }
        runCatching {
            val manager = getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
            manager.unregisterNetworkCallback(networkCallback)
        }
        SyncState.removeListener(stateListener)
        SyncState.reset()
        sender.shutdownNow()
        super.onDestroy()
    }

    /** Forces the connection loop to retry now. */
    private fun kick() {
        runCatching { client?.close() }
        worker?.interrupt()
    }

    @Volatile private var serverThread: Thread? = null

    // -----------------------------------------------------------------------
    // lifecycle helpers
    // -----------------------------------------------------------------------

    private fun ensureWorker() {
        if (worker?.isAlive == true) return
        running = true
        worker = Thread({ connectionLoop() }, "localcomm-sync").also {
            serverThread = it
            it.start()
        }
        if (probeThread?.isAlive != true) {
            probeThread = Thread({ probeLoop() }, "localcomm-probe").also { it.start() }
        }
    }

    private fun startAsForeground() {
        val notification = buildNotification()
        runCatching {
            if (Build.VERSION.SDK_INT >= 29) {
                startForeground(NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE)
            } else {
                startForeground(NOTIFICATION_ID, notification)
            }
        }.onFailure {
            Log.e(TAG, "impossibile avviare il servizio in primo piano: ${it.message}")
            stopSelf()
        }
    }

    // -----------------------------------------------------------------------
    // connection
    // -----------------------------------------------------------------------

    private fun connectionLoop() {
        var backoff = 2_000L
        while (running) {
            if (cfg.paused) {
                SyncState.set(SyncState.Status.PAUSED, transport = "")
                sleep(1_000)
                continue
            }
            val candidates = cfg.candidates()
            if (candidates.isEmpty()) {
                SyncState.set(SyncState.Status.OFF, transport = "")
                sleep(1_000)
                continue
            }

            SyncState.set(SyncState.Status.CONNECTING)
            var lastError: Throwable? = null
            var connection: Transport? = null
            var selected: Profile? = null

            for (profile in candidates) {
                if (!running) break
                if (networkAvailable()) {
                    val target = parseAddress(profile.addr)
                    if (target != null) {
                        try {
                            val lan = LanTransport.connect(
                                target.first,
                                target.second,
                                profile.fingerprint.ifEmpty { null },
                            )
                            lan.setReadTimeout(20_000)
                            val welcome = Handshake.hello(lan, cfg.deviceId, profile.secret)
                            selected = applyWelcome(profile, welcome)
                            connection = lan
                            break
                        } catch (t: Throwable) {
                            lastError = t
                            Log.w(TAG, "lan ${profile.name}: ${t.message}")
                        }
                    }
                }
                if (cfg.useBluetooth && profile.btAddr.isNotEmpty() && bluetoothUsable()) {
                    Log.i(TAG, "bt: tentativo verso ${profile.btAddr} (${profile.name})")
                    try {
                        val bt = connectBluetooth(profile.btAddr)
                        val welcome = Handshake.hello(bt, cfg.deviceId, profile.secret)
                        selected = applyWelcome(profile, welcome)
                        connection = bt
                        break
                    } catch (t: Throwable) {
                        lastError = t
                        Log.w(TAG, "bt ${profile.name}: ${t.message}")
                    }
                }
            }

            if (connection == null || selected == null) {
                SyncState.set(
                    SyncState.Status.ERROR,
                    error = lastError?.message ?: "nessun computer raggiungibile",
                    transport = "",
                )
                if (running && !cfg.paused) {
                    sleep(backoff)
                    backoff = min(backoff * 2, 15_000)
                }
                continue
            }

            val active = connection
            val profile = selected
            cfg.markUsed(profile.id)
            client = active
            startKeepAlive(active)
            SyncState.set(SyncState.Status.CONNECTED, server = profile.name, transport = active.kind)
            if (profile.id == cfg.preferredId) {
                preferredNotified = false
                cancelPreferredNotification()
            }
            backoff = 2_000
            try {
                flushPending(active)
                readLoop(active)
            } catch (t: Throwable) {
                Log.w(TAG, "connessione: ${t.message}")
                SyncState.set(SyncState.Status.ERROR, error = t.message ?: t.javaClass.simpleName, transport = "")
            } finally {
                client = null
                runCatching { active.close() }
                if (running && !cfg.paused) {
                    sleep(backoff)
                    backoff = min(backoff * 2, 15_000)
                }
            }
        }
    }

    private fun applyWelcome(profile: Profile, welcome: Handshake.Welcome): Profile {
        val effectiveId = welcome.serverId.ifEmpty { profile.id }
        if (effectiveId != profile.id) {
            cfg.rekeyProfile(profile.id, effectiveId, welcome.serverName, welcome.btAddress)
        } else {
            cfg.updateProfile(profile.id, welcome.serverName, welcome.btAddress, null)
        }
        return profile.copy(
            id = effectiveId,
            name = welcome.serverName.ifEmpty { profile.name },
            btAddr = welcome.btAddress.ifEmpty { profile.btAddr },
        )
    }

    private fun connectBluetooth(address: String): Transport {
        val executor = Executors.newSingleThreadExecutor { runnable ->
            Thread(runnable, "localcomm-bt-connect").apply { isDaemon = true }
        }
        val future = executor.submit<Transport> { BtTransport.connect(this, address) }
        return try {
            future.get(15, TimeUnit.SECONDS)
        } catch (timeout: java.util.concurrent.TimeoutException) {
            future.cancel(true)
            throw IOException("timeout bluetooth")
        } finally {
            executor.shutdown()
        }
    }

    private fun probeLoop() {
        var first = true
        while (running) {
            try {
                Thread.sleep(if (first) 30_000 else 120_000)
            } catch (_: InterruptedException) {
                return
            }
            first = false
            if (!running || cfg.paused) continue
            val preferred = cfg.profile(cfg.preferredId)
            if (preferred == null || cfg.activeId == preferred.id) {
                preferredNotified = false
                cancelPreferredNotification()
                continue
            }
            if (tcpReachable(preferred.addr)) {
                showPreferredNotification(preferred)
            } else {
                preferredNotified = false
                cancelPreferredNotification()
            }
        }
    }

    private fun tcpReachable(address: String): Boolean {
        val target = parseAddress(address) ?: return false
        return runCatching {
            Socket().use { it.connect(InetSocketAddress(target.first, target.second), 2_000) }
            true
        }.getOrDefault(false)
    }

    private fun showPreferredNotification(profile: Profile) {
        if (preferredNotified) return
        preferredNotified = true
        val switch = PendingIntent.getService(
            this,
            2,
            Intent(this, SyncService::class.java).setAction(ACTION_SWITCH_PREFERRED),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val notification = Notification.Builder(this, CHANNEL_ID)
            .setSmallIcon(StatusAssets.small(StatusAssets.GRAY))
            .setContentTitle("${profile.name} è raggiungibile")
            .setContentText("Tocca per passare al PC preferito")
            .setContentIntent(switch)
            .addAction(
                Notification.Action.Builder(
                    Icon.createWithResource(this, R.drawable.ic_send),
                    "Passa",
                    switch,
                ).build(),
            )
            .setAutoCancel(true)
            .build()
        runCatching {
            getSystemService(NotificationManager::class.java)
                .notify(PREFERRED_NOTIFICATION_ID, notification)
        }
    }

    private fun cancelPreferredNotification() {
        runCatching {
            getSystemService(NotificationManager::class.java).cancel(PREFERRED_NOTIFICATION_ID)
        }
    }

    private fun networkAvailable(): Boolean = runCatching {
        val manager = getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        val network = manager.activeNetwork ?: return false
        val capabilities = manager.getNetworkCapabilities(network) ?: return false
        capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
    }.getOrDefault(false)

    private fun bluetoothUsable(): Boolean {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S &&
            checkSelfPermission(android.Manifest.permission.BLUETOOTH_CONNECT) != PackageManager.PERMISSION_GRANTED
        ) {
            Log.i(TAG, "bt: permesso BLUETOOTH_CONNECT non concesso")
            return false
        }
        val manager = getSystemService(Context.BLUETOOTH_SERVICE) as? BluetoothManager ?: return false
        val adapter = manager.adapter ?: return false
        if (!adapter.isEnabled) {
            Log.i(TAG, "bt: bluetooth spento")
            return false
        }
        return true
    }

    private fun readLoop(connection: Transport) {
        var lastSeen = System.currentTimeMillis()
        while (running) {
            try {
                val message = connection.read()
                lastSeen = System.currentTimeMillis()
                lastInbound.set(lastSeen)
                when (message.optString("t")) {
                    "clip" -> handleClip(connection, message)
                    "ping" -> runCatching { connection.send(JSONObject().put("t", "pong")) }
                    "error" -> throw IOException(message.optString("error", "errore dal computer"))
                    else -> Unit
                }
            } catch (timeout: SocketTimeoutException) {
                if (System.currentTimeMillis() - lastSeen > 60_000) throw timeout
                runCatching { connection.send(JSONObject().put("t", "ping")) }
            }
        }
    }

    /**
     * Sends a ping every 20s and closes the connection if nothing arrives for
     * 70s. Needed on Bluetooth, where reads are blocking and there is no
     * socket timeout; it also keeps the server's read deadline satisfied.
     */
    private fun startKeepAlive(connection: Transport) {
        lastInbound.set(System.currentTimeMillis())
        Thread({
            while (running && client === connection) {
                try {
                    Thread.sleep(20_000)
                } catch (_: InterruptedException) {
                    return@Thread
                }
                if (!running || client !== connection) return@Thread
                try {
                    connection.send(JSONObject().put("t", "ping"))
                } catch (_: Throwable) {
                    runCatching { connection.close() }
                    return@Thread
                }
                if (System.currentTimeMillis() - lastInbound.get() > 70_000) {
                    Log.w(TAG, "keepalive: nessuna risposta, chiudo")
                    runCatching { connection.close() }
                    return@Thread
                }
            }
        }, "localcomm-keepalive").apply { isDaemon = true }.start()
    }

    private fun handleClip(connection: Transport, message: JSONObject) {
        if (message.optString("origin") == cfg.deviceId) return

        when (message.optString("kind")) {
            "text" -> {
                val text = message.optString("text")
                if (text.isNotEmpty()) {
                    ClipboardWriter.writeText(this, text)
                    SyncState.clip(summary(text))
                }
            }
            "image" -> {
                val data = runCatching { Crypto.decode(message.optString("data")) }.getOrNull()
                if (data != null && data.isNotEmpty() && data.size <= MAX_IMAGE_BYTES) {
                    val mime = message.optString("mime", "image/png")
                    ClipboardWriter.writeImage(this, data, mime)
                    SyncState.clip("immagine (${sizeLabel(data.size)})")
                }
            }
        }
        runCatching {
            connection.send(JSONObject().put("t", "ack").put("id", message.optString("id")))
        }
    }

    // -----------------------------------------------------------------------
    // outgoing clips
    // -----------------------------------------------------------------------

    private fun sendText(text: String) {
        val message = JSONObject()
            .put("t", "clip")
            .put("id", newId())
            .put("origin", cfg.deviceId)
            .put("kind", "text")
            .put("text", text)
        dispatch(message)
        SyncState.clip("inviato: " + summary(text))
    }

    private fun sendImage(uri: Uri) {
        val bytes = runCatching { readImage(uri) }.getOrNull()
        if (bytes == null) {
            SyncState.clip("immagine non leggibile")
            return
        }
        val mime = contentResolver.getType(uri) ?: "image/png"
        val message = JSONObject()
            .put("t", "clip")
            .put("id", newId())
            .put("origin", cfg.deviceId)
            .put("kind", "image")
            .put("mime", mime)
            .put("data", Crypto.encode(bytes))
            .put("size", bytes.size)
        dispatch(message)
        SyncState.clip("inviato: immagine (${sizeLabel(bytes.size)})")
    }

    private fun readImage(uri: Uri): ByteArray? {
        val stream: InputStream = contentResolver.openInputStream(uri) ?: return null
        stream.use {
            val out = java.io.ByteArrayOutputStream()
            val buffer = ByteArray(64 * 1024)
            var total = 0
            while (true) {
                val read = it.read(buffer)
                if (read < 0) break
                total += read
                if (total > MAX_IMAGE_BYTES) return null
                out.write(buffer, 0, read)
            }
            return out.toByteArray()
        }
    }

    private fun dispatch(message: JSONObject) {
        val connection = client
        if (connection != null) {
            try {
                connection.send(message)
                return
            } catch (t: Throwable) {
                Log.w(TAG, "invio: ${t.message}")
            }
        }
        synchronized(pendingLock) {
            while (pending.size >= MAX_PENDING) pending.removeFirst()
            pending.addLast(message)
        }
    }

    private fun flushPending(connection: Transport) {
        val items = synchronized(pendingLock) {
            val copy = pending.toList()
            pending.clear()
            copy
        }
        for (item in items) {
            runCatching { connection.send(item) }
        }
    }

    // -----------------------------------------------------------------------
    // notification
    // -----------------------------------------------------------------------

    private fun createChannel() {
        val manager = getSystemService(NotificationManager::class.java)
        if (manager.getNotificationChannel(CHANNEL_ID) == null) {
            val channel = NotificationChannel(
                CHANNEL_ID,
                "Sincronizzazione appunti",
                NotificationManager.IMPORTANCE_DEFAULT,
            ).apply {
                description = "Stato della connessione con il computer"
                setShowBadge(false)
                setSound(null, null)
                enableVibration(false)
            }
            manager.createNotificationChannel(channel)
        }
    }

    private fun buildNotification(): Notification {
        val open = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val send = PendingIntent.getActivity(
            this,
            1,
            Intent(this, ClipboardSendActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val state = StatusAssets.visualState()

        val title = when (SyncState.status) {
            SyncState.Status.CONNECTED ->
                "Connesso a ${SyncState.serverName.ifEmpty { "Linux" }}${if (SyncState.transport == "bt") " · Bluetooth" else " · Wi-Fi"}"
            SyncState.Status.CONNECTING -> "Connessione al computer…"
            SyncState.Status.PAUSED -> "Sincronizzazione in pausa"
            SyncState.Status.ERROR -> "Non connesso"
            SyncState.Status.OFF -> "Localcomm"
        }
        val text = when {
            SyncState.lastClip.isNotEmpty() -> "Ultimo: ${SyncState.lastClip}"
            SyncState.status == SyncState.Status.ERROR && SyncState.lastError.isNotEmpty() -> SyncState.lastError
            else -> "Appunti condivisi con il computer"
        }
        val action = Notification.Action.Builder(
            Icon.createWithResource(this, R.drawable.ic_send),
            "Invia appunti",
            send,
        ).build()

        return Notification.Builder(this, CHANNEL_ID)
            .setSmallIcon(StatusAssets.small(state))
            .setColor(StatusAssets.color(state))
            .setLargeIcon(BitmapFactory.decodeResource(resources, StatusAssets.large(state)))
            .setContentTitle(title)
            .setContentText(text)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(open)
            .addAction(action)
            .build()
    }

    private fun updateNotification() {
        runCatching {
            getSystemService(NotificationManager::class.java)
                .notify(NOTIFICATION_ID, buildNotification())
        }
    }

    // -----------------------------------------------------------------------
    // helpers
    // -----------------------------------------------------------------------

    private fun parseAddress(address: String): Pair<String, Int>? {
        val index = address.lastIndexOf(':')
        if (index <= 0) return null
        val host = address.substring(0, index).trim().removeSurrounding("[", "]")
        val port = address.substring(index + 1).trim().toIntOrNull() ?: return null
        if (host.isEmpty() || port !in 1..65535) return null
        return host to port
    }

    private fun summary(text: String): String =
        if (text.length <= 80) text.replace('\n', ' ') else text.take(77).replace('\n', ' ') + "…"

    private fun sizeLabel(bytes: Int): String =
        if (bytes < 1024) "$bytes B" else "${(bytes / 1024.0).toInt()} KB"

    private fun newId(): String =
        Crypto.randomBytes(8).joinToString("") { "%02x".format(it) }

    private fun sleep(millis: Long) {
        runCatching { Thread.sleep(millis) }
    }

    companion object {
        private const val TAG = "Localcomm"
        private const val CHANNEL_ID = "sync_v3"
        private const val NOTIFICATION_ID = 42
        private const val MAX_PENDING = 8
        private const val MAX_IMAGE_BYTES = 16 * 1024 * 1024

        const val ACTION_START = "dev.localcomm.action.START"
        const val ACTION_STOP = "dev.localcomm.action.STOP"
        const val ACTION_RECONNECT = "dev.localcomm.action.RECONNECT"
        const val ACTION_SWITCH_PREFERRED = "dev.localcomm.action.SWITCH_PREFERRED"
        const val ACTION_SEND_TEXT = "dev.localcomm.action.SEND_TEXT"
        const val ACTION_SEND_IMAGE = "dev.localcomm.action.SEND_IMAGE"
        const val EXTRA_TEXT = "text"
        const val EXTRA_URI = "uri"
        private const val PREFERRED_NOTIFICATION_ID = 43

        fun start(context: Context) = launch(context, Intent(context, SyncService::class.java).setAction(ACTION_START))

        fun reconnect(context: Context) =
            launch(context, Intent(context, SyncService::class.java).setAction(ACTION_RECONNECT))

        fun stopService(context: Context) =
            context.startService(Intent(context, SyncService::class.java).setAction(ACTION_STOP))

        fun sendText(context: Context, text: String) = launch(
            context,
            Intent(context, SyncService::class.java)
                .setAction(ACTION_SEND_TEXT)
                .putExtra(EXTRA_TEXT, text),
        )

        fun sendImage(context: Context, uri: Uri) = launch(
            context,
            Intent(context, SyncService::class.java)
                .setAction(ACTION_SEND_IMAGE)
                .putExtra(EXTRA_URI, uri),
        )

        private fun launch(context: Context, intent: Intent) {
            runCatching {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                    context.startForegroundService(intent)
                } else {
                    context.startService(intent)
                }
            }.onFailure {
                Log.e("Localcomm", "avvio servizio rifiutato: ${it.message}")
            }
        }
    }
}
