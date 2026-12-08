package dev.localcomm.discovery

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.os.Handler
import android.os.Looper
import java.util.ArrayDeque

/**
 * Finds Localcomm daemons on the local network with mDNS.
 *
 * The service advertises `_localcomm._tcp.` with TXT records: id, name, fp, v.
 */
class Discovery(
    context: Context,
    private val onFound: (Host) -> Unit,
    private val onLost: (String) -> Unit,
    private val onError: (String) -> Unit,
) {
    data class Host(
        val name: String,
        val address: String,
        val port: Int,
        val deviceId: String,
        val fingerprint: String,
    )

    private val nsd = context.getSystemService(Context.NSD_SERVICE) as NsdManager
    private val main = Handler(Looper.getMainLooper())
    private val queue = ArrayDeque<NsdServiceInfo>()
    private var resolving = false
    @Volatile private var running = false

    private val discoveryListener = object : NsdManager.DiscoveryListener {
        override fun onDiscoveryStarted(serviceType: String) = Unit
        override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) {
            running = false
            onError("Ricerca non disponibile (codice $errorCode)")
        }

        override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) = Unit

        override fun onDiscoveryStopped(serviceType: String) = Unit

        override fun onServiceFound(info: NsdServiceInfo) {
            if (!info.serviceType.contains(SERVICE_TYPE.trimEnd('.'))) return
            queue.add(info)
            pump()
        }

        override fun onServiceLost(info: NsdServiceInfo) {
            onLost(info.serviceName)
        }
    }

    fun start() {
        if (running) return
        running = true
        runCatching {
            nsd.discoverServices(SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, discoveryListener)
        }.onFailure {
            running = false
            onError("Impossibile avviare la ricerca: ${it.message}")
        }
    }

    fun stop() {
        running = false
        runCatching { nsd.stopServiceDiscovery(discoveryListener) }
    }

    private fun pump() {
        if (resolving || queue.isEmpty() || !running) return
        resolving = true
        val info = queue.removeFirst()
        runCatching {
            nsd.resolveService(info, object : NsdManager.ResolveListener {
                override fun onResolveFailed(serviceInfo: NsdServiceInfo, errorCode: Int) {
                    resolving = false
                    pump()
                }

                override fun onServiceResolved(serviceInfo: NsdServiceInfo) {
                    resolving = false
                    val attributes = serviceInfo.attributes ?: emptyMap()
                    val name = attributes["name"]?.toString(Charsets.UTF_8)
                        ?: serviceInfo.serviceName
                    val id = attributes["id"]?.toString(Charsets.UTF_8).orEmpty()
                    val fp = attributes["fp"]?.toString(Charsets.UTF_8).orEmpty()
                    @Suppress("DEPRECATION")
                    val address = serviceInfo.host?.hostAddress
                    if (!address.isNullOrEmpty()) {
                        main.post {
                            onFound(Host(name, address, serviceInfo.port, id, fp))
                        }
                    }
                    pump()
                }
            })
        }.onFailure {
            resolving = false
            pump()
        }
    }

    companion object {
        const val SERVICE_TYPE = "_localcomm._tcp."
    }
}
