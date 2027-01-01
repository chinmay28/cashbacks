package io.github.chinmay28.cashbacks

import android.annotation.SuppressLint
import android.content.Context
import android.content.SharedPreferences

/** The little the app remembers, as strings, so tests can use a map. */
interface KeyValueStore {
    fun get(key: String): String?

    /** Writes every entry at once; a null value removes its key. */
    fun put(values: Map<String, String?>)
}

/**
 * The app's private preferences (MODE_PRIVATE: readable by this app alone,
 * and left out of backups by allowBackup="false"). This is where the bearer
 * token lives; see the README for why it is not encrypted again.
 */
class PrefsStore(context: Context) : KeyValueStore {
    private val prefs: SharedPreferences =
        context.applicationContext.getSharedPreferences("cashbacks", Context.MODE_PRIVATE)

    override fun get(key: String): String? = prefs.getString(key, null)

    // commit, not apply: every caller is on a background thread, and a
    // worker may be killed right after it returns.
    @SuppressLint("ApplySharedPref")
    override fun put(values: Map<String, String?>) {
        val edit = prefs.edit()
        for ((key, value) in values) {
            if (value == null) edit.remove(key) else edit.putString(key, value)
        }
        edit.commit()
    }
}
