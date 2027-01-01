package io.github.chinmay28.cashbacks

import io.github.chinmay28.cashbacks.FakeServer.Reply
import io.github.chinmay28.cashbacks.core.Problem
import io.github.chinmay28.cashbacks.core.ServerConfig
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SummaryClientTest {
    private val server = FakeServer()
    private val token = "s3cret-token"
    private val client = SummaryClient(timeoutMillis = 2_000)

    @After
    fun stop() = server.close()

    private fun config(url: String = server.url) = ServerConfig(url, token)

    @Test
    fun fetchesTheSummaryWithTheBearerToken() {
        server.reply = Reply(200, FakeServer.SUMMARY)
        val result = client.fetch(config())

        assertTrue("$result", result is FetchResult.Ok)
        result as FetchResult.Ok
        assertEquals(12345L, result.summary.atRiskWeekCents)
        assertEquals(1, result.summary.staleCards)
        assertEquals("Example Store: \$15 back on \$75", result.summary.next?.title)
        assertEquals("offer:0194…", result.summary.next?.ref)
        assertEquals(FakeServer.SUMMARY, result.body)

        val request = server.requests.single()
        assertEquals("GET", request.method)
        assertEquals("/api/v1/summary", request.path)
        assertEquals("Bearer $token", request.headers["authorization"])
        assertEquals("application/json", request.headers["accept"])
    }

    @Test
    fun aBasePathIsKept() {
        server.reply = Reply(200, FakeServer.EMPTY)
        val result = client.fetch(config(server.url + "/cashbacks"))
        assertTrue("$result", result is FetchResult.Ok)
        assertEquals("/cashbacks/api/v1/summary", server.requests.single().path)
    }

    @Test
    fun failures() {
        data class Case(val name: String, val reply: Reply, val problem: Problem, val says: String)
        val unauthorized = """{"error":{"code":"unauthorized","message":"Token not recognised"}}"""
        val cases = listOf(
            Case("401 with an error body", Reply(401, unauthorized), Problem.UNAUTHORIZED, "HTTP 401: Token not recognised"),
            Case("401 with no body", Reply(401, ""), Problem.UNAUTHORIZED, "HTTP 401"),
            Case("403", Reply(403, unauthorized), Problem.UNAUTHORIZED, "HTTP 403"),
            Case("500", Reply(500, """{"error":{"code":"internal","message":"database is locked"}}"""), Problem.UNREACHABLE, "database is locked"),
            Case("502 from a proxy", Reply(502, "<html>Bad Gateway</html>"), Problem.UNREACHABLE, "HTTP 502"),
            Case("404", Reply(404, "not found"), Problem.BAD_RESPONSE, "HTTP 404"),
            Case("400", Reply(400, """{"error":{"code":"bad_request","message":"nope"}}"""), Problem.BAD_RESPONSE, "HTTP 400: nope"),
            Case("200 that is a web page", Reply(200, "<html>router login</html>"), Problem.BAD_RESPONSE, "not a summary"),
            Case("200 with the wrong JSON", Reply(200, """{"ok":true}"""), Problem.BAD_RESPONSE, "at_risk_week_cents"),
            Case("200 with nothing", Reply(200, ""), Problem.BAD_RESPONSE, "not a summary"),
            Case("a reply far too large", Reply(200, "[" + " ".repeat(300_000) + "]"), Problem.UNREACHABLE, "too large"),
        )
        for (c in cases) {
            server.reply = c.reply
            val result = client.fetch(config())
            assertTrue("${c.name}: $result", result is FetchResult.Failed)
            result as FetchResult.Failed
            assertEquals(c.name, c.problem, result.problem)
            assertTrue("${c.name}: ${result.message}", result.message.contains(c.says))
            assertFalse("${c.name}: the token leaked into the message", result.message.contains(token))
        }
    }

    @Test
    fun redirectsAreNotFollowed() {
        FakeServer().use { elsewhere ->
            elsewhere.reply = Reply(200, FakeServer.SUMMARY)
            server.reply = Reply(302, "", mapOf("Location" to elsewhere.url + "/api/v1/summary"))

            val result = client.fetch(config())

            assertTrue("$result", result is FetchResult.Failed)
            assertEquals(Problem.BAD_RESPONSE, (result as FetchResult.Failed).problem)
            assertTrue(result.message, result.message.contains("HTTP 302"))
            // The token went to the configured server and nowhere else.
            assertEquals(1, server.requests.size)
            assertTrue(elsewhere.requests.isEmpty())
        }
    }

    @Test
    fun nothingListening() {
        val result = client.fetch(config(FakeServer.closedPortUrl()))
        assertTrue("$result", result is FetchResult.Failed)
        result as FetchResult.Failed
        assertEquals(Problem.UNREACHABLE, result.problem)
        assertFalse(result.message.contains(token))
    }

    @Test
    fun aSilentServerTimesOut() {
        server.reply = Reply(200, FakeServer.SUMMARY, stallMillis = 5_000)
        val started = System.nanoTime()
        val result = SummaryClient(timeoutMillis = 300).fetch(config())
        val tookMillis = (System.nanoTime() - started) / 1_000_000

        assertTrue("$result", result is FetchResult.Failed)
        assertEquals(Problem.UNREACHABLE, (result as FetchResult.Failed).problem)
        assertTrue("took $tookMillis ms", tookMillis < 4_000)
    }

    @Test
    fun anUnknownHost() {
        // .invalid never resolves (RFC 6761).
        val result = client.fetch(config("http://cashbacks.invalid:8080"))
        assertTrue("$result", result is FetchResult.Failed)
        assertEquals(Problem.UNREACHABLE, (result as FetchResult.Failed).problem)
    }
}
