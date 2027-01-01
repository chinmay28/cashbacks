package io.github.chinmay28.cashbacks

import android.annotation.SuppressLint
import android.content.Context
import android.os.Handler
import android.os.Looper
import android.util.Log
import io.github.chinmay28.cashbacks.core.EngineCommand
import io.github.chinmay28.cashbacks.core.ServerConfig
import io.github.chinmay28.cashbacks.engine.EngineProcess
import io.github.chinmay28.cashbacks.engine.Secret
import java.io.File
import java.util.TimeZone
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * Owns the engine process for the app's lifetime: starts it on first use
 * and again when it died or the time zone changed.
 *
 * A running engine is described by a [ServerConfig], its loopback address
 * and the launch's secret as the token, so that everything which talks to a
 * server (the page, the widget, arrival alerts) talks to the engine the
 * same way.
 *
 * Every start and stop runs on one background thread, so there is never
 * more than one engine and callers never block the main thread on it.
 */
class EngineHost private constructor(private val app: Context) {

    private val worker = Executors.newSingleThreadExecutor { r -> Thread(r, "engine-host") }
    private val main = Handler(Looper.getMainLooper())

    // Only touched on the worker thread.
    private var process: EngineProcess? = null
    private var endpoint: ServerConfig? = null

    /** Makes sure an engine runs; [onReady] or [onError] runs on the main thread. */
    fun whenReady(onReady: (ServerConfig) -> Unit, onError: (Throwable) -> Unit) {
        worker.execute {
            try {
                val ep = ensureRunning()
                main.post { onReady(ep) }
            } catch (t: Throwable) {
                Log.e(TAG, "the engine failed to start", t)
                main.post { onError(t) }
            }
        }
    }

    /** The same for background work. Blocks, so never on the main thread. */
    fun awaitReady(timeoutSeconds: Long = 30): ServerConfig =
        worker.submit<ServerConfig> { ensureRunning() }.get(timeoutSeconds, TimeUnit.SECONDS)

    /**
     * Replaces a running engine after a time zone change, since its zone is
     * fixed at launch. With none running there is nothing to replace: the
     * next start picks up the new zone.
     */
    fun restart() {
        worker.execute {
            if (process == null) return@execute
            stopLocked()
            runCatching { ensureRunning() }.onFailure { Log.e(TAG, "the engine did not restart", it) }
        }
    }

    /**
     * Stops the engine: the app switched to a server. Its data directory is
     * left as it is; switching back starts a new engine over it.
     */
    fun stop() {
        worker.execute { stopLocked() }
    }

    private fun ensureRunning(): ServerConfig {
        val current = endpoint
        if (current != null && process?.isAlive == true) return current
        stopLocked()

        val dataDir = File(app.filesDir, DATA_DIR).apply { mkdirs() }
        val command = EngineCommand(
            binary = binary(app).path,
            dataDir = dataDir.path,
            timezone = TimeZone.getDefault().id,
            tmpDir = app.cacheDir.path,
        )
        val secret = Secret.generate()
        val started = EngineProcess.start(command.argv(), command.environment(secret), workingDir = dataDir) { line ->
            Log.i(ENGINE_TAG, line)
        }
        val ep = ServerConfig("http://127.0.0.1:${started.port}", secret)
        process = started
        endpoint = ep
        Log.i(TAG, "the engine is up at ${ep.baseUrl}")
        return ep
    }

    private fun stopLocked() {
        process?.stop()
        process = null
        endpoint = null
    }

    companion object {
        private const val TAG = "Cashbacks"
        private const val ENGINE_TAG = "CashbacksEngine"

        /** The engine's data directory under `filesDir`. */
        const val DATA_DIR = "engine"

        // Holds the application context only, which lives as long as the process.
        @SuppressLint("StaticFieldLeak")
        @Volatile
        private var instance: EngineHost? = null

        fun get(context: Context): EngineHost =
            instance ?: synchronized(this) {
                instance ?: EngineHost(context.applicationContext).also { instance = it }
            }

        private fun binary(context: Context) = File(context.applicationInfo.nativeLibraryDir, EngineCommand.BINARY_NAME)

        /** Whether the engine is in this install (it is built for arm64 phones). */
        fun available(context: Context): Boolean = binary(context).exists()
    }
}
