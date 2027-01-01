package io.github.chinmay28.cashbacks.engine

import io.github.chinmay28.cashbacks.core.ReadyLine
import java.io.File
import java.io.IOException
import java.security.SecureRandom
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ExecutionException
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException
import kotlin.concurrent.thread

/**
 * One engine child process. Its stdin stays open for as long as it is
 * wanted: the engine exits when stdin reaches end of file, so if this app
 * process dies, however it dies, the engine follows it.
 */
class EngineProcess private constructor(
    private val process: Process,
    val port: Int,
) {
    val isAlive: Boolean get() = process.isAlive

    /** Asks the engine to exit (closes stdin), and insists if it does not. */
    fun stop(graceMillis: Long = 3_000) {
        runCatching { process.outputStream.close() }
        if (!process.waitFor(graceMillis, TimeUnit.MILLISECONDS)) process.destroyForcibly()
    }

    companion object {
        private const val TAIL_LINES = 20

        /**
         * Starts the engine and waits for its ready line. [log] receives
         * every other line it prints (stdout and stderr).
         */
        @Throws(IOException::class)
        fun start(
            argv: List<String>,
            environment: Map<String, String>,
            timeoutMillis: Long = 15_000,
            workingDir: File? = null,
            log: (String) -> Unit = {},
        ): EngineProcess {
            val process = ProcessBuilder(argv).apply {
                environment().putAll(environment)
                workingDir?.let { directory(it) }
            }.start()
            val ready = CompletableFuture<Int>()
            // The last lines the engine printed, so that a failure to start
            // can say why.
            val tail = ArrayDeque<String>()
            val record = { line: String ->
                synchronized(tail) {
                    tail.addLast(line)
                    if (tail.size > TAIL_LINES) tail.removeFirst()
                }
                log(line)
            }

            val stderr = thread(isDaemon = true, name = "engine-stderr") {
                runCatching { process.errorStream.bufferedReader().forEachLine(record) }
            }
            thread(isDaemon = true, name = "engine-stdout") {
                try {
                    process.inputStream.bufferedReader().forEachLine { line ->
                        val port = ReadyLine.port(line)
                        if (port != null && !ready.isDone) ready.complete(port) else record(line)
                    }
                } catch (_: IOException) {
                    // The stream closed under us: the process is going away.
                }
                if (!ready.isDone) {
                    val status = runCatching {
                        if (process.waitFor(2, TimeUnit.SECONDS)) process.exitValue() else null
                    }.getOrNull()
                    stderr.join(1_000)
                    val output = synchronized(tail) { tail.joinToString("\n") }
                    ready.completeExceptionally(
                        IOException(
                            "the engine exited${status?.let { " with status $it" } ?: ""} before it was ready" +
                                if (output.isNotEmpty()) ":\n$output" else "",
                        ),
                    )
                }
            }

            try {
                return EngineProcess(process, ready.get(timeoutMillis, TimeUnit.MILLISECONDS))
            } catch (e: TimeoutException) {
                process.destroyForcibly()
                throw IOException("the engine did not start within ${timeoutMillis}ms", e)
            } catch (e: ExecutionException) {
                process.destroyForcibly()
                throw IOException(e.cause?.message ?: "the engine failed to start", e.cause)
            }
        }
    }
}

/** The per-launch secret: the engine's API token for as long as it runs. */
object Secret {
    private val random = SecureRandom()

    fun generate(bytes: Int = 32): String {
        val buf = ByteArray(bytes)
        random.nextBytes(buf)
        return buf.joinToString("") { "%02x".format(it) }
    }
}
