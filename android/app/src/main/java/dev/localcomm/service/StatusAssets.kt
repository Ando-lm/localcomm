package dev.localcomm.service

import dev.localcomm.R

/**
 * Maps the connection state to the assets used by the notification and the
 * launcher icon. The same colours as the Linux tray: gray (no device),
 * green (Wi-Fi), blue (Bluetooth), gray with a red cross (error).
 */
object StatusAssets {
    const val GRAY = "gray"
    const val GREEN = "green"
    const val BLUE = "blue"
    const val ERROR = "error"
    const val PAUSED = "paused"

    fun visualState(): String = when (SyncState.status) {
        SyncState.Status.ERROR -> ERROR
        SyncState.Status.PAUSED -> PAUSED
        SyncState.Status.CONNECTED -> if (SyncState.transport == "bt") BLUE else GREEN
        else -> GRAY
    }

    fun large(state: String): Int = when (state) {
        GREEN -> R.drawable.ic_state_green
        BLUE -> R.drawable.ic_state_blue
        ERROR -> R.drawable.ic_state_error
        else -> R.drawable.ic_state_gray
    }

    fun small(state: String): Int = when (state) {
        ERROR -> R.drawable.ic_status_error
        PAUSED -> R.drawable.ic_status_paused
        GRAY -> R.drawable.ic_status_off
        else -> R.drawable.ic_status_connected
    }

    fun color(state: String): Int = when (state) {
        GREEN -> 0xFF43D17A.toInt()
        BLUE -> 0xFF3B82F6.toInt()
        ERROR -> 0xFFFF5C5C.toInt()
        else -> 0xFF8A91A3.toInt()
    }

    fun launcherAlias(state: String): String = when (state) {
        GREEN -> ".LauncherGreen"
        BLUE -> ".LauncherBlue"
        ERROR -> ".LauncherError"
        else -> ".LauncherGray"
    }
}
