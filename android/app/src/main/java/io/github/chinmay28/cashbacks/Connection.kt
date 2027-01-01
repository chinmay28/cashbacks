package io.github.chinmay28.cashbacks

import android.app.Application
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import androidx.work.Constraints
import androidx.work.NetworkType
import io.github.chinmay28.cashbacks.core.AppMode
import io.github.chinmay28.cashbacks.core.ModeSwitch
import io.github.chinmay28.cashbacks.core.ServerConfig
import io.github.chinmay28.cashbacks.core.Start

/**
 * Where the app reads from: the engine on this phone, or a server. It is
 * the one place that knows the mode; the widget, the arrival alerts and the
 * page all ask here and get a [ServerConfig] either way.
 *
 * Each mode keeps its own state and a switch touches neither: the server's
 * address and token stay saved while the phone is in use, and the engine's
 * database stays on disk while a server is.
 */
class Connection(context: Context) {
    private val app = context.applicationContext
    private val store = PrefsStore(app)
    private val saved = WidgetRepository(store)

    val mode: AppMode? get() = AppMode.of(store.get(KEY_MODE))

    /** Whether the engine is in this install. */
    fun canRunHere(): Boolean = EngineHost.available(app)

    /** The saved server, whichever mode is in use. */
    fun server(): ServerConfig? = saved.config()

    /** Where a launch goes. Cheap: it starts nothing. */
    fun start(): Start = ModeSwitch.start(mode, saved.config(), canRunHere())

    fun configured(): Boolean = start() != Start.Setup

    /**
     * Where to send requests now, or null when there is nowhere. On the
     * phone this starts the engine and waits for it, so never call it on
     * the main thread.
     */
    fun config(): ServerConfig? = when (val start = start()) {
        Start.Setup -> null
        is Start.Server -> start.config
        Start.Phone -> runCatching { EngineHost.get(app).awaitReady() }.getOrNull()
    }

    fun repository(): WidgetRepository = WidgetRepository(store, connect = ::config, configured = ::configured)

    fun arrivals(): Arrivals = Arrivals(store, ::config)

    /** Runs on this phone from now on. */
    fun usePhone() = switchTo(AppMode.ON_PHONE, changed = start() != Start.Phone)

    /** Connects to [server] from now on, and remembers it. */
    fun useServer(server: ServerConfig) {
        val changed = mode == AppMode.ON_PHONE || saved.config()?.baseUrl != server.baseUrl
        saved.saveConfig(server)
        switchTo(AppMode.REMOTE, changed)
    }

    private fun switchTo(next: AppMode, changed: Boolean) {
        store.put(mapOf(KEY_MODE to next.value))
        if (changed) {
            // Numbers and places kept from the other source are not this one's.
            saved.forgetSummary()
            arrivals().clear()
        }
        if (next == AppMode.REMOTE) EngineHost.get(app).stop()
    }

    /** Background work waits for a network only when there is a server to reach. */
    fun constraints(): Constraints = Constraints.Builder()
        .setRequiredNetworkType(if (start() == Start.Phone) NetworkType.NOT_REQUIRED else NetworkType.CONNECTED)
        .build()

    private companion object {
        const val KEY_MODE = "mode"
    }
}

/** Process-wide wiring: the engine follows the phone's time zone. */
class CashbacksApp : Application() {
    override fun onCreate() {
        super.onCreate()
        // The engine's zone is fixed at launch (Go cannot read Android's),
        // so a zone change means a new engine. An open page reloads onto it
        // the next time it comes to the front.
        registerReceiver(
            object : BroadcastReceiver() {
                override fun onReceive(context: Context, intent: Intent) = EngineHost.get(context).restart()
            },
            IntentFilter(Intent.ACTION_TIMEZONE_CHANGED),
        )
    }
}
