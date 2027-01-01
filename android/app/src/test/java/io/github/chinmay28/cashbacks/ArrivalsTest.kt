package io.github.chinmay28.cashbacks

import io.github.chinmay28.cashbacks.core.Problem
import io.github.chinmay28.cashbacks.core.ServerConfig
import java.time.LocalDate
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ArrivalsTest {
    private val server = FakeServer()
    private val store = MemoryStore()
    private var day = LocalDate.of(2027, 1, 4)
    private val arrivals = Arrivals(store, { ServerConfig(server.url, "secret-token") }, today = { day })

    private val places = """[{"id":"p1","merchant":"m1","label":"Cafe downtown","lat_e6":47600000,"lon_e6":-122330000,"radius_m":150}]"""
    private val advice = """{"advice":{"merchant":{"name":"Sample Cafe"},
        "options":[{"card":{"nickname":"Gold","last4":"1234"},"return_cents":1600,"unconfirmed":false,
                    "layers":[{"kind":"earn","value_cents":600,"note":"4x example points on dining"}]}],
        "offers":[],"deals":[]},"place":{"id":"p1","label":"Cafe downtown"}}"""

    @After
    fun tearDown() = server.close()

    @Test
    fun syncFetchesAndKeepsThePlaces() {
        server.reply = FakeServer.Reply(200, places)
        val synced = arrivals.sync() as Arrivals.Synced.Ok
        assertEquals(1, synced.places.size)
        assertEquals("/api/v1/places", server.requests.single().path)
        assertEquals("Bearer secret-token", server.requests.single().headers["authorization"])
        assertEquals("p1", arrivals.places().single().id)
        assertNull(arrivals.problem())

        // A failure says so and keeps what was held.
        server.reply = FakeServer.Reply(401, """{"error":{"code":"unauthorized","message":"no"}}""")
        assertEquals(Problem.UNAUTHORIZED, (arrivals.sync() as Arrivals.Synced.Failed).problem)
        assertEquals(1, arrivals.places().size)
        assertTrue(arrivals.problem()!!.contains("401"))
        assertFalse(arrivals.problem()!!.contains("secret-token"))

        server.reply = FakeServer.Reply(200, "{}")
        assertEquals(Problem.BAD_RESPONSE, (arrivals.sync() as Arrivals.Synced.Failed).problem)
        assertEquals(1, arrivals.places().size)
    }

    @Test
    fun announcesAPlaceOnceADay() {
        arrivals.enabled = true
        server.reply = FakeServer.Reply(200, advice)
        val first = arrivals.arrived("p1") as Arrivals.Arrived.Announce
        assertEquals("Sample Cafe: use Gold ··1234", first.lines.title)
        assertEquals("/api/v1/places/p1/advice", server.requests.single().path)

        assertEquals(Arrivals.Arrived.Quiet, arrivals.arrived("p1"))
        assertEquals(1, server.requests.size) // the second arrival asked nothing

        day = day.plusDays(1)
        assertTrue(arrivals.arrived("p1") is Arrivals.Arrived.Announce)
    }

    @Test
    fun staysQuietWhenOffOrWhenNoCardEarns() {
        server.reply = FakeServer.Reply(200, advice)
        assertEquals(Arrivals.Arrived.Quiet, arrivals.arrived("p1"))
        assertTrue(server.requests.isEmpty())

        arrivals.enabled = true
        server.reply = FakeServer.Reply(200, """{"advice":{"merchant":{"name":"Sample Cafe"},"options":[],"offers":[]},"place":{"id":"p1"}}""")
        assertEquals(Arrivals.Arrived.Quiet, arrivals.arrived("p1"))
        assertEquals(Arrivals.Arrived.Quiet, arrivals.arrived("p1"))
        assertEquals(1, server.requests.size)
    }

    @Test
    fun aFailureIsNotRecordedSoTheNextTryCanAnnounce() {
        arrivals.enabled = true
        server.reply = FakeServer.Reply(503, "")
        assertEquals(Arrivals.Arrived.Failed(Problem.UNREACHABLE), arrivals.arrived("p1"))
        server.reply = FakeServer.Reply(200, "not json")
        assertEquals(Arrivals.Arrived.Failed(Problem.BAD_RESPONSE), arrivals.arrived("p1"))
        server.reply = FakeServer.Reply(200, advice)
        assertTrue(arrivals.arrived("p1") is Arrivals.Arrived.Announce)
    }

    @Test
    fun clearForgetsPlacesButNotTheSwitch() {
        arrivals.enabled = true
        server.reply = FakeServer.Reply(200, places)
        arrivals.sync()
        arrivals.clear()
        assertTrue(arrivals.places().isEmpty())
        assertTrue(arrivals.enabled)
    }
}
