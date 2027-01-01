package io.github.chinmay28.cashbacks

import android.content.Context
import android.content.pm.PackageManager

internal object BuildVersion {
    /** "Cashbacks dev", from the package's versionName. */
    fun name(context: Context): String {
        val version = try {
            context.packageManager.getPackageInfo(context.packageName, 0).versionName
        } catch (e: PackageManager.NameNotFoundException) {
            null
        }
        return listOfNotNull(context.getString(R.string.app_name), version).joinToString(" ")
    }
}
