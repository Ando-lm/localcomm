package dev.localcomm.service

import java.util.concurrent.CopyOnWriteArrayList

/** In-process observable state, so the UI does not need broadcasts. */
object SyncState {
    enum class Status { OFF, CONNECTING, CONNECTED, PAUSED, ERROR }

    @Volatile var status: Status = Status.OFF
        private set

    @Volatile var serverName: String = ""
        private set

    @Volatile var transport: String = ""
        private set

    @Volatile var lastClip: String = ""
        private set

    @Volatile var lastError: String = ""
        private set

    private val listeners = CopyOnWriteArrayList<() -> Unit>()

    fun addListener(listener: () -> Unit) = listeners.add(listener)

    fun removeListener(listener: () -> Unit) = listeners.remove(listener)

    fun set(
        status: Status,
        server: String? = null,
        error: String? = null,
        transport: String? = null,
    ) {
        this.status = status
        if (server != null) serverName = server
        if (error != null) lastError = error
        if (transport != null) this.transport = transport
        notifyAllListeners()
    }

    fun clip(summary: String) {
        lastClip = summary
        notifyAllListeners()
    }

    fun reset() {
        status = Status.OFF
        transport = ""
        lastClip = ""
        lastError = ""
        notifyAllListeners()
    }

    private fun notifyAllListeners() {
        for (listener in listeners) runCatching { listener() }
    }
}
