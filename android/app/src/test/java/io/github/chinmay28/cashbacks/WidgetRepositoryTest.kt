package io.github.chinmay28.cashbacks

import io.github.chinmay28.cashbacks.FakeServer.Reply
import io.github.chinmay28.cashbacks.core.Problem
import io.github.chinmay28.cashbacks.core.ServerConfig
import io.github.chinmay28.cashbacks.core.WidgetState
import io.github.chinmay28.cashbacks.core.WidgetText
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant
import java.time.LocalDateTime
import java.time.ZoneOffset

/** Which state the widget lands in, end to end: HTTP, the store, the words. */
class WidgetRepositoryTest {
    private val server = FakeServer()
    private val store = MemoryStore()
    private var now = at("2027-01-10T14:05:00")
    private val repository = WidgetRepository(store, SummaryClient(timeoutMillis = 2_000), clock = { now.toEpochMilli() })

    @After
    fun stop() = server.close()

    private fun at(text: String): Instant = LocalDateTime.parse(text).toInstant(ZoneOffset.UTC)

    private fun config(url: String = server.url, token: String = "tok") = ServerConfig(url, token)

    private fun lines() = WidgetText.render(repository.state(), now, ZoneOffset.UTC, true)

    @Test
    fun notSetUp() {
        assertNull(repository.config())
        assertEquals(WidgetState.NotSetUp, repository.state())
        assertNull(repository.refresh())
        assertTrue(server.requests.isEmpty())
        assertEquals("Not set up", lines().headline)
    }

    @Test
    fun savedButNotYetFetched() {
        repository.saveConfig(config())
        assertEquals(config(), repository.config())
        assertEquals(WidgetState.NoData(null), repository.state())
        assertEquals("Waiting for the server", lines().headline)
    }

    @Test
    fun aGoodRefresh() {
        server.reply = Reply(200, FakeServer.SUMMARY)
        repository.saveConfig(config())
        assertTrue(repository.refresh() is FetchResult.Ok)

        val state = repository.state() as WidgetState.Data
        assertEquals(now, state.fetchedAt)
        assertNull(state.problem)
        val lines = lines()
        assertEquals("$123 at risk this week", lines.headline)
        assertEquals("Next: Example Store: \$15 back on \$75 · 2 days (Jan 12)", lines.next)
        assertEquals("1 card needs a fresh capture", lines.stale)
        assertEquals("Updated 14:05", lines.status)
    }

    @Test
    fun anEmptyQueue() {
        server.reply = Reply(200, FakeServer.EMPTY)
        repository.saveConfig(config())
        repository.refresh()
        val lines = lines()
        assertEquals("Nothing at risk this week", lines.headline)
        assertNull(lines.next)
        assertNull(lines.stale)
    }

    @Test
    fun aFailedRefreshKeepsTheLastGoodSummary() {
        server.reply = Reply(200, FakeServer.SUMMARY)
        repository.saveConfig(config())
        repository.refresh()
        val fetched = now

        data class Case(val reply: Reply, val problem: Problem, val status: String)
        val cases = listOf(
            Case(Reply(503, ""), Problem.UNREACHABLE, "Server unreachable · last updated Jan 10, 14:05"),
            Case(Reply(401, """{"error":{"code":"unauthorized","message":"no"}}"""), Problem.UNAUTHORIZED, "Token rejected · last updated Jan 10, 14:05"),
            Case(Reply(200, "<html>"), Problem.BAD_RESPONSE, "Unexpected server reply · last updated Jan 10, 14:05"),
        )
        now = at("2027-01-11T09:00:00")
        for (c in cases) {
            server.reply = c.reply
            val result = repository.refresh()
            assertEquals(c.problem, (result as FetchResult.Failed).problem)

            val state = repository.state() as WidgetState.Data
            assertEquals(fetched, state.fetchedAt)
            assertEquals(c.problem, state.problem)
            val lines = lines()
            assertEquals("$123 at risk this week", lines.headline)
            // A day on, the kept deadline is a day closer.
            assertEquals("tomorrow (Jan 12)", lines.nextWhen)
            assertEquals(c.status, lines.status)
        }

        // And the next good answer clears the problem and moves the time.
        server.reply = Reply(200, FakeServer.EMPTY)
        repository.refresh()
        val state = repository.state() as WidgetState.Data
        assertEquals(now, state.fetchedAt)
        assertNull(state.problem)
        assertEquals("Updated 09:00", lines().status)
    }

    @Test
    fun theServerGoesAway() {
        server.reply = Reply(200, FakeServer.SUMMARY)
        repository.saveConfig(config())
        repository.refresh()
        server.close()

        assertEquals(Problem.UNREACHABLE, (repository.refresh() as FetchResult.Failed).problem)
        assertEquals("Server unreachable · last updated 14:05", lines().status)
        assertEquals("$123 at risk this week", lines().headline)
    }

    @Test
    fun failingBeforeAnythingWasFetched() {
        val cases = listOf(
            Reply(503, "") to ("Server unreachable" to "Nothing fetched yet"),
            Reply(401, "") to ("Token rejected" to "Tap to check the token"),
            Reply(200, "[]") to ("Unexpected server reply" to "Nothing fetched yet"),
        )
        repository.saveConfig(config())
        for ((reply, want) in cases) {
            server.reply = reply
            repository.refresh()
            assertTrue(repository.state() is WidgetState.NoData)
            assertEquals(want.first, lines().headline)
            assertEquals(want.second, lines().status)
        }
    }

    @Test
    fun aNewServerDropsTheOldNumbersAndANewTokenKeepsThem() {
        server.reply = Reply(200, FakeServer.SUMMARY)
        repository.saveConfig(config())
        repository.refresh()
        server.reply = Reply(401, "")
        repository.refresh()

        // Same server, new token: the numbers stay, the old problem goes.
        repository.saveConfig(config(token = "tok2"))
        val kept = repository.state() as WidgetState.Data
        assertNull(kept.problem)
        assertEquals(12345L, kept.summary.atRiskWeekCents)

        server.reply = Reply(200, FakeServer.SUMMARY)
        repository.refresh()
        assertEquals("Bearer tok2", server.requests.last().headers["authorization"])

        // Another server: its numbers are not these.
        repository.saveConfig(config(url = "http://192.168.1.99:8080"))
        assertEquals(WidgetState.NoData(null), repository.state())
    }

    @Test
    fun aDamagedStoreIsNotACrash() {
        store.put(
            mapOf(
                "server_url" to server.url,
                "token" to "tok",
                "summary_json" to "{\"at_risk_week",
                "fetched_at" to "soon",
                "problem" to "GREMLINS",
            ),
        )
        assertEquals(WidgetState.NoData(null), repository.state())

        store.put(mapOf("server_url" to "ftp://nope"))
        assertNull(repository.config())
        assertEquals(WidgetState.NotSetUp, repository.state())
    }

    /** On the phone there is no saved server: the engine is what answers. */
    @Test
    fun readingFromSomewhereOtherThanTheSavedServer() {
        server.reply = Reply(200, FakeServer.SUMMARY)
        var engine: ServerConfig? = config(token = "the-launch-secret")
        val onPhone = WidgetRepository(
            store,
            SummaryClient(timeoutMillis = 2_000),
            clock = { now.toEpochMilli() },
            connect = { engine },
            configured = { true },
        )
        assertNull(onPhone.config())
        assertEquals(WidgetState.NoData(null), onPhone.state())
        assertTrue(onPhone.refresh() is FetchResult.Ok)
        assertEquals("Bearer the-launch-secret", server.requests.last().headers["authorization"])
        assertTrue(onPhone.state() is WidgetState.Data)

        // The engine could not start: nothing to ask, and the numbers stay.
        engine = null
        assertNull(onPhone.refresh())
        assertTrue(onPhone.state() is WidgetState.Data)
    }

    @Test
    fun forgettingTheSummaryKeepsTheServer() {
        server.reply = Reply(200, FakeServer.SUMMARY)
        repository.saveConfig(config())
        repository.refresh()
        repository.forgetSummary()
        assertEquals(config(), repository.config())
        assertEquals(WidgetState.NoData(null), repository.state())
    }
}
