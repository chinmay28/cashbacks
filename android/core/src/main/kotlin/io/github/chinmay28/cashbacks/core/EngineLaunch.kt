package io.github.chinmay28.cashbacks.core

/**
 * How to launch the engine: the Kotlin half of the launcher contract in
 * cmd/cashbacks-engine/main.go. Keep the two in step.
 */
data class EngineCommand(
    /** The engine executable (libcashbacks_engine.so in nativeLibraryDir). */
    val binary: String,
    /** Where the database lives. */
    val dataDir: String,
    /** IANA zone id. Go on Android cannot read the system's, so it is passed. */
    val timezone: String,
    /**
     * Scratch space (the app's cache directory). SQLite otherwise falls back
     * to /var/tmp, /tmp or the working directory, none writable by an app.
     */
    val tmpDir: String? = null,
) {
    fun argv(): List<String> = buildList {
        add(binary)
        add("--data-dir"); add(dataDir)
        add("--host"); add("127.0.0.1")
        add("--port"); add("0")
        if (timezone.isNotBlank()) {
            add("--tz"); add(timezone)
        }
    }

    /** The secret travels in the environment, never on the command line. */
    fun environment(secret: String): Map<String, String> = buildMap {
        put(SECRET_ENV, secret)
        tmpDir?.let {
            put("TMPDIR", it)
            put("SQLITE_TMPDIR", it)
        }
    }

    companion object {
        const val SECRET_ENV = "CASHBACKS_ENGINE_SECRET"
        const val BINARY_NAME = "libcashbacks_engine.so"
    }
}

/**
 * The engine says it is listening with one stdout line:
 * `CASHBACKS_ENGINE_READY {"port":41234,"version":"…"}`.
 */
object ReadyLine {
    const val PREFIX = "CASHBACKS_ENGINE_READY "
    private val portField = Regex("\"port\"\\s*:\\s*(\\d{1,5})")

    /** The port the line announces, or null if it is not the ready line. */
    fun port(line: String): Int? {
        if (!line.startsWith(PREFIX)) return null
        val port = portField.find(line, PREFIX.length)?.groupValues?.get(1)?.toIntOrNull()
        return port?.takeIf { it in 1..65535 }
    }
}
