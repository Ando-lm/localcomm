package dev.localcomm.service

import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager

/**
 * Switches the launcher icon using activity-alias components: only one alias
 * is enabled at a time, so the home screen shows the colour of the current
 * state. Some launchers (HONOR, MIUI) cache icons, hence the setting to turn
 * this off.
 */
object LauncherIcon {
    private val aliases = listOf(
        ".LauncherDefault",
        ".LauncherGray",
        ".LauncherGreen",
        ".LauncherBlue",
        ".LauncherError",
    )

    fun applyState(context: Context, state: String) {
        apply(context, StatusAssets.launcherAlias(state))
    }

    fun reset(context: Context) = apply(context, ".LauncherDefault")

    private fun apply(context: Context, alias: String) {
        val manager = context.packageManager
        val target = context.packageName + alias
        set(manager, context, target, PackageManager.COMPONENT_ENABLED_STATE_ENABLED)
        for (other in aliases) {
            val name = context.packageName + other
            if (name != target) {
                set(manager, context, name, PackageManager.COMPONENT_ENABLED_STATE_DISABLED)
            }
        }
    }

    private fun set(manager: PackageManager, context: Context, name: String, state: Int) {
        val component = ComponentName(context.packageName, name)
        if (manager.getComponentEnabledSetting(component) != state) {
            runCatching {
                manager.setComponentEnabledSetting(component, state, PackageManager.DONT_KILL_APP)
            }
        }
    }
}
