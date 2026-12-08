package dev.localcomm

import android.content.Context
import android.content.SharedPreferences
import android.os.Build
import org.json.JSONArray
import org.json.JSONObject
import java.util.UUID

/** One paired desktop. */
data class Profile(
    val id: String,
    val name: String,
    val addr: String,
    val fingerprint: String,
    val secret: String,
    val btAddr: String = "",
    val lastUsed: Long = 0L,
)

/**
 * Persistent settings and the list of paired desktops. The data model is
 * already shaped for a future account service: profiles are keyed by the
 * desktop id and every profile keeps its own secret, fingerprint and
 * Bluetooth address.
 */
class Config(context: Context) {
    private val prefs: SharedPreferences =
        context.getSharedPreferences("localcomm", Context.MODE_PRIVATE)

    var paused: Boolean
        get() = prefs.getBoolean(KEY_PAUSED, false)
        set(value) = prefs.edit().putBoolean(KEY_PAUSED, value).apply()

    var launcherIcon: Boolean
        get() = prefs.getBoolean(KEY_LAUNCHER_ICON, true)
        set(value) = prefs.edit().putBoolean(KEY_LAUNCHER_ICON, value).apply()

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

    var preferredId: String
        get() = prefs.getString(KEY_PREFERRED, "").orEmpty()
        set(value) = prefs.edit().putString(KEY_PREFERRED, value).apply()

    var activeId: String
        get() = prefs.getString(KEY_ACTIVE, "").orEmpty()
        set(value) = prefs.edit().putString(KEY_ACTIVE, value).apply()

    val paired: Boolean
        get() = profiles().isNotEmpty()

    @Synchronized
    fun profiles(): List<Profile> {
        migrateLocked()
        val raw = prefs.getString(KEY_PROFILES, "").orEmpty()
        if (raw.isBlank()) return emptyList()
        return runCatching {
            val array = JSONArray(raw)
            (0 until array.length()).map { index ->
                val objectValue = array.getJSONObject(index)
                Profile(
                    id = objectValue.optString("id"),
                    name = objectValue.optString("name"),
                    addr = objectValue.optString("addr"),
                    fingerprint = objectValue.optString("fp"),
                    secret = objectValue.optString("secret"),
                    btAddr = objectValue.optString("bt_addr"),
                    lastUsed = objectValue.optLong("last_used"),
                )
            }
        }.getOrDefault(emptyList())
    }

    /** Sorted for connection attempts: preferred first, then most recently used. */
    @Synchronized
    fun candidates(): List<Profile> {
        val preferred = preferredId
        return profiles().sortedWith(
            compareByDescending<Profile> { it.id == preferred }
                .thenByDescending { it.lastUsed },
        )
    }

    @Synchronized
    fun profile(id: String): Profile? = profiles().firstOrNull { it.id == id }

    @Synchronized
    fun upsertProfile(profile: Profile) {
        val list = profiles().toMutableList()
        val index = list.indexOfFirst { it.id == profile.id }
        if (index >= 0) list[index] = profile else list.add(profile)
        saveProfilesLocked(list)
    }

    @Synchronized
    fun removeProfile(id: String) {
        val list = profiles().filterNot { it.id == id }
        saveProfilesLocked(list)
        if (preferredId == id) prefs.edit().remove(KEY_PREFERRED).apply()
        if (activeId == id) prefs.edit().remove(KEY_ACTIVE).apply()
    }

    @Synchronized
    fun markUsed(id: String) {
        val list = profiles().map {
            if (it.id == id) it.copy(lastUsed = System.currentTimeMillis()) else it
        }
        saveProfilesLocked(list)
        prefs.edit().putString(KEY_ACTIVE, id).apply()
    }

    /**
     * The desktop id is learned from the pairing reply or from the welcome
     * message: replace the temporary id and keep preferred/active references.
     */
    @Synchronized
    fun rekeyProfile(oldId: String, newId: String, name: String?, btAddr: String?) {
        if (oldId == newId) {
            val current = profile(oldId) ?: return
            upsertProfile(
                current.copy(
                    name = if (name.isNullOrEmpty()) current.name else name,
                    btAddr = if (btAddr.isNullOrEmpty()) current.btAddr else btAddr,
                ),
            )
            return
        }
        val list = profiles().toMutableList()
        // If a profile with the final id already exists, replace it.
        list.removeAll { it.id == newId }
        val index = list.indexOfFirst { it.id == oldId }
        if (index < 0) return
        val old = list[index]
        list[index] = old.copy(
            id = newId,
            name = if (name.isNullOrEmpty()) old.name else name,
            btAddr = if (btAddr.isNullOrEmpty()) old.btAddr else btAddr,
        )
        saveProfilesLocked(list)
        if (preferredId == oldId) prefs.edit().putString(KEY_PREFERRED, newId).apply()
        if (activeId == oldId) prefs.edit().putString(KEY_ACTIVE, newId).apply()
    }

    @Synchronized
    fun updateProfile(id: String, name: String?, btAddr: String?, addr: String?) {
        val current = profile(id) ?: return
        upsertProfile(
            current.copy(
                name = if (name.isNullOrEmpty()) current.name else name,
                btAddr = if (btAddr.isNullOrEmpty()) current.btAddr else btAddr,
                addr = if (addr.isNullOrEmpty()) current.addr else addr,
            ),
        )
    }

    fun forgetAll() {
        prefs.edit()
            .remove(KEY_PROFILES)
            .remove(KEY_PREFERRED)
            .remove(KEY_ACTIVE)
            .apply()
    }

    private fun saveProfilesLocked(list: List<Profile>) {
        val array = JSONArray()
        for (profile in list) {
            array.put(
                JSONObject()
                    .put("id", profile.id)
                    .put("name", profile.name)
                    .put("addr", profile.addr)
                    .put("fp", profile.fingerprint)
                    .put("secret", profile.secret)
                    .put("bt_addr", profile.btAddr)
                    .put("last_used", profile.lastUsed),
            )
        }
        prefs.edit().putString(KEY_PROFILES, array.toString()).apply()
    }

    /** Moves the single-server configuration of older versions into the list. */
    private fun migrateLocked() {
        if (prefs.contains(KEY_PROFILES)) return
        val addr = prefs.getString(KEY_ADDR, "").orEmpty()
        val secret = prefs.getString(KEY_SECRET, "").orEmpty()
        if (addr.isEmpty() || secret.isEmpty()) return
        val profile = Profile(
            id = "legacy",
            name = prefs.getString(KEY_SERVER_NAME, "").orEmpty().ifEmpty { addr },
            addr = addr,
            fingerprint = prefs.getString(KEY_SERVER_FP, "").orEmpty(),
            secret = secret,
            btAddr = prefs.getString(KEY_BT_ADDR, "").orEmpty(),
            lastUsed = System.currentTimeMillis(),
        )
        saveProfilesLocked(listOf(profile))
        prefs.edit()
            .putString(KEY_PREFERRED, "legacy")
            .putString(KEY_ACTIVE, "legacy")
            .remove(KEY_ADDR)
            .remove(KEY_SERVER_NAME)
            .remove(KEY_SERVER_FP)
            .remove(KEY_SECRET)
            .remove(KEY_BT_ADDR)
            .apply()
    }

    private companion object {
        const val KEY_PROFILES = "profiles"
        const val KEY_PREFERRED = "preferred_id"
        const val KEY_ACTIVE = "active_id"
        const val KEY_PAUSED = "paused"
        const val KEY_LAUNCHER_ICON = "launcher_icon"
        const val KEY_BT_FALLBACK = "bt_fallback"
        const val KEY_DEVICE_ID = "device_id"
        const val KEY_DEVICE_NAME = "device_name"

        // Legacy single-server keys, migrated on first use.
        const val KEY_ADDR = "server_addr"
        const val KEY_SERVER_NAME = "server_name"
        const val KEY_SERVER_FP = "server_fp"
        const val KEY_SECRET = "secret"
        const val KEY_BT_ADDR = "bt_addr"
    }
}
