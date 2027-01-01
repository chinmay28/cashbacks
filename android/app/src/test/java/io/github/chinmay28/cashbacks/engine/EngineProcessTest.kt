package io.github.chinmay28.cashbacks.engine

import io.github.chinmay28.cashbacks.core.EngineCommand
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import java.io.File
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.nio.file.Files

/** The launcher against stand-in engines: small shell scripts that keep the contract, or break it. */
class EngineProcessTest {
    private fun sh(script: String) = listOf("/bin/sh", "-c", script)

    @Test
    fun `starts on the ready line and stops when stdin closes`() {
        val lines = ArrayList<String>()
        val engine = EngineProcess.start(
            sh("""echo starting; echo 'CASHBACKS_ENGINE_READY {"port":41234,"version":"v1"}'; cat > /dev/null"""),
            emptyMap(),
        ) { synchronized(lines) { lines.add(it) } }
        assertEquals(41234, engine.port)
        assertTrue(engine.isAlive)
        engine.stop()
        assertFalse(engine.isAlive)
        assertEquals(listOf("starting"), synchronized(lines) { lines.toList() })
    }

    @Test
    fun `the secret reaches the engine through the environment`() {
        val engine = EngineProcess.start(
            sh("""echo "CASHBACKS_ENGINE_READY {\"port\":${'$'}{#CASHBACKS_ENGINE_SECRET}}"; cat > /dev/null"""),
            mapOf(EngineCommand.SECRET_ENV to "s".repeat(64)),
        )
        assertEquals(64, engine.port) // the stand-in reports the secret's length as its port
        engine.stop()
    }

    @Test
    fun `an engine that exits first fails with what it printed`() {
        val e = assertThrows(IOException::class.java) {
            EngineProcess.start(sh("echo 'no data directory' >&2; exit 3"), emptyMap())
        }
        assertTrue(e.message, e.message!!.contains("status 3"))
        assertTrue(e.message, e.message!!.contains("no data directory"))
    }

    @Test
    fun `an engine that never says ready is stopped`() {
        val e = assertThrows(IOException::class.java) {
            EngineProcess.start(sh("sleep 30"), emptyMap(), timeoutMillis = 300)
        }
        assertTrue(e.message, e.message!!.contains("did not start"))
    }

    @Test
    fun `an engine that ignores stdin is killed`() {
        val engine = EngineProcess.start(sh("""echo 'CASHBACKS_ENGINE_READY {"port":5}'; exec sleep 30 < /dev/null"""), emptyMap())
        engine.stop(graceMillis = 300)
        Thread.sleep(200)
        assertFalse(engine.isAlive)
    }

    @Test
    fun `secrets are long, hex and different each time`() {
        val a = Secret.generate()
        val b = Secret.generate()
        assertEquals(64, a.length)
        assertTrue(a.all { it in "0123456789abcdef" })
        assertTrue(a != b)
    }

    /**
     * The real engine, through the real launcher: built for this machine by
     * scripts/build-android.sh, and skipped when it has not been.
     */
    @Test
    fun `the real engine serves with the launch secret as its token`() {
        val binary = File(System.getProperty("cashbacks.hostEngine") ?: "")
        assumeTrue("no host engine at $binary; run scripts/build-android.sh", binary.canExecute())
        val dir = Files.createTempDirectory("cashbacks-engine").toFile()
        val command = EngineCommand(binary.path, dir.path, "America/Los_Angeles", tmpDir = dir.path)
        val secret = Secret.generate()
        val engine = EngineProcess.start(command.argv(), command.environment(secret), workingDir = dir)
        try {
            val base = "http://127.0.0.1:${engine.port}"
            assertEquals(200, status("$base/api/v1/health", null))
            assertEquals(200, status("$base/api/v1/summary", secret))
            assertEquals(401, status("$base/api/v1/summary", "not-the-secret"))
            assertEquals(200, status("$base/", null))
            assertTrue(File(dir, "cashbacks.db").exists())
        } finally {
            engine.stop()
            dir.deleteRecursively()
        }
        assertFalse(engine.isAlive)
    }

    private fun status(url: String, token: String?): Int {
        val conn = URL(url).openConnection() as HttpURLConnection
        if (token != null) conn.setRequestProperty("Authorization", "Bearer $token")
        return try {
            conn.responseCode
        } finally {
            conn.disconnect()
        }
    }
}
