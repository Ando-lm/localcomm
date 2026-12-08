package dev.localcomm

import android.content.Context
import android.content.SharedPreferences
import android.os.Build
import java.util.UUID

/**
 * Persistent settings. Everything lives in SharedPreferences: there is no
 * account, no cloud, only the paired desktop.
 */
class Config(context: Context) {
    private val prefs: SharedPreferences =
        context.getSharedPreferences("localcomm", Context.MODE_PRIVATE)

    var serverAddr: String
        get() = prefs.getString(KEY_ADDR, "").orEmpty()
        set(value) = prefs.edit().putString(KEY_ADDR, value).apply()

    var serverName: String
        get() = prefs.getString(KEY_SERVER_NAME, "").orEmpty()
        set(value) = prefs.edit().putString(KEY_SERVER_NAME, value).apply()

    var serverFp: String
        get() = prefs.getString(KEY_SERVER_FP, "").orEmpty()
        set(value) = prefs.edit().putString(KEY_SERVER_FP, value).apply()

    var secret: String
        get() = prefs.getString(KEY_SECRET, "").orEmpty()
        set(value) = prefs.edit().putString(KEY_SECRET, value).apply()

    var paused: Boolean
        get() = prefs.getBoolean(KEY_PAUSED, false)
        set(value) = prefs.edit().putBoolean(KEY_PAUSED, value).apply()

    var launcherIcon: Boolean
        get() = prefs.getBoolean(KEY_LAUNCHER_ICON, true)
        set(value) = prefs.edit().putBoolean(KEY_LAUNCHER_ICON, value).apply()

    var btAddr: String
        get() = prefs.getString(KEY_BT_ADDR, "").orEmpty()
        set(value) = prefs.edit().putString(KEY_BT_ADDR, value).apply()

    var useBluetooth: Boolean
        get() = prefs.getBoolean(KEY_BT_FALLBACK, true)
        set(value) = prefs.edit().putBoolean(KEY_BT_FALLBACK, value).apply()

    var deviceId: String
        get() {
            val existing = prefs.getString(KEY_DEVICE_ID, "").orEmpty()
            if (existing.isNotEmpty()) return existing
            val generated = "lc_" + UUID.randomUUID().toString().replace("-", "").take(12)
            prefs.edit().putString(KEY_DEVICE_ID, generated).apply()
            return generated
        }
        set(value) = prefs.edit().putString(KEY_DEVICE_ID, value).apply()

    val deviceName: String
        get() {
            val custom = prefs.getString(KEY_DEVICE_NAME, "").orEmpty()
            if (custom.isNotEmpty()) return custom
            return (Build.MANUFACTURER + " " + Build.MODEL).trim().ifEmpty { "Android" }
        }

    val paired: Boolean
        get() = secret.isNotEmpty() && serverAddr.isNotEmpty()

    fun forget() {
        prefs.edit()
            .remove(KEY_ADDR)
            .remove(KEY_SERVER_NAME)
            .remove(KEY_SERVER_FP)
            .remove(KEY_SECRET)
            .remove(KEY_BT_ADDR)
            .apply()
    }

    private companion object {
        const val KEY_ADDR = "server_addr"
        const val KEY_SERVER_NAME = "server_name"
        const val KEY_SERVER_FP = "server_fp"
        const val KEY_SECRET = "secret"
        const val KEY_PAUSED = "paused"
        const val KEY_LAUNCHER_ICON = "launcher_icon"
        const val KEY_BT_ADDR = "bt_addr"
        const val KEY_BT_FALLBACK = "bt_fallback"
        const val KEY_DEVICE_ID = "device_id"
        const val KEY_DEVICE_NAME = "device_name"
    }
}
