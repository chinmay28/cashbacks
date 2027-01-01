package io.github.chinmay28.cashbacks.core

import org.junit.Test
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull

class EngineLaunchTest {
    private val command = EngineCommand(
        binary = "/data/app/lib/arm64/libcashbacks_engine.so",
        dataDir = "/data/user/0/app/files/engine",
        timezone = "America/Los_Angeles",
        tmpDir = "/data/user/0/app/cache",
    )

    @Test
    fun `the command line binds loopback on a free port`() {
        assertEquals(
            listOf(
                "/data/app/lib/arm64/libcashbacks_engine.so",
                "--data-dir", "/data/user/0/app/files/engine",
                "--host", "127.0.0.1",
                "--port", "0",
                "--tz", "America/Los_Angeles",
            ),
            command.argv(),
        )
    }

    @Test
    fun `no zone means no zone flag`() {
        assertFalse("--tz" in command.copy(timezone = " ").argv())
    }

    @Test
    fun `the secret is in the environment and never on the command line`() {
        val secret = "s".repeat(64)
        val env = command.environment(secret)
        assertEquals(secret, env["CASHBACKS_ENGINE_SECRET"])
        assertEquals("/data/user/0/app/cache", env["TMPDIR"])
        assertEquals("/data/user/0/app/cache", env["SQLITE_TMPDIR"])
        assertFalse(command.argv().any { secret in it })
        assertEquals(setOf("CASHBACKS_ENGINE_SECRET"), command.copy(tmpDir = null).environment(secret).keys)
    }

    @Test
    fun `the ready line gives the port`() {
        assertEquals(41234, ReadyLine.port("""CASHBACKS_ENGINE_READY {"port":41234,"version":"v2027.1.12"}"""))
        assertEquals(8, ReadyLine.port("""CASHBACKS_ENGINE_READY {"version":"v1","port": 8}"""))
    }

    @Test
    fun `other lines are not the ready line`() {
        assertNull(ReadyLine.port("""time=… level=INFO msg=listening port=41234"""))
        assertNull(ReadyLine.port("""CASHBACKS_ENGINE_READY {"port":0}"""))
        assertNull(ReadyLine.port("""CASHBACKS_ENGINE_READY {"port":70000}"""))
        assertNull(ReadyLine.port("""CASHBACKS_ENGINE_READY {}"""))
        assertNull(ReadyLine.port(""" CASHBACKS_ENGINE_READY {"port":41234}"""))
    }
}
