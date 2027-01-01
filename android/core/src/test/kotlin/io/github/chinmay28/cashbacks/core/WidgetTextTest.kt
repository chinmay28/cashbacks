package io.github.chinmay28.cashbacks.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.Instant
import java.time.LocalDateTime
import java.time.ZoneId
import java.time.ZoneOffset

class WidgetTextTest {
    private val zone: ZoneId = ZoneOffset.UTC

    private fun at(text: String): Instant = LocalDateTime.parse(text).toInstant(ZoneOffset.UTC)

    private val fetched = at("2027-01-10T14:05:00")

    private fun next(daysLeft: Int = 2, deadline: String = "2027-01-12", title: String = "Example Store") =
        NextItem("offer:1", "offer", title, "Use it", deadline, "2027-01-10", daysLeft, 1500, true)

    private fun summary(cents: Long = 12345, items: Int = 4, stale: Int = 1, next: NextItem? = next()) =
        Summary("2027-01-10", cents, items, 9, stale, next)

    private fun render(state: WidgetState, now: Instant = at("2027-01-10T15:00:00"), use24Hour: Boolean = true) =
        WidgetText.render(state, now, zone, use24Hour)

    @Test
    fun fresh() {
        val lines = render(WidgetState.Data(summary(), fetched, null))
        assertEquals(
            WidgetLines(
                figure = "$123",
                caption = "at risk this week",
                headline = "$123 at risk this week",
                nextTitle = "Next: Example Store",
                nextWhen = "2 days (Jan 12)",
                stale = "1 card needs a fresh capture",
                status = "Updated 14:05",
                urgent = true,
            ),
            lines,
        )
        assertEquals("Next: Example Store · 2 days (Jan 12)", lines.next)
        assertEquals("at risk this week", lines.compactTop)
        assertEquals("Next: Example Store · 2 days (Jan 12)", lines.compactBottom)
    }

    @Test
    fun headlines() {
        data class Case(val cents: Long, val items: Int, val figure: String, val caption: String, val headline: String)
        val cases = listOf(
            Case(12345, 4, "$123", "at risk this week", "$123 at risk this week"),
            Case(1500, 1, "$15.00", "at risk this week", "$15.00 at risk this week"),
            Case(0, 0, "$0", "Nothing at risk this week", "Nothing at risk this week"),
            Case(0, 1, "1", "item due this week", "1 item due this week"),
            Case(0, 3, "3", "items due this week", "3 items due this week"),
        )
        for (c in cases) {
            val lines = render(WidgetState.Data(summary(cents = c.cents, items = c.items), fetched, null))
            assertEquals("figure for $c", c.figure, lines.figure)
            assertEquals("caption for $c", c.caption, lines.caption)
            assertEquals("headline for $c", c.headline, lines.headline)
        }
    }

    @Test
    fun nothingAtRisk() {
        val lines = render(WidgetState.Data(summary(cents = 0, items = 0, stale = 0, next = null), fetched, null))
        assertEquals("Nothing at risk this week", lines.headline)
        assertNull(lines.nextTitle)
        assertNull(lines.nextWhen)
        assertNull(lines.next)
        assertNull(lines.stale)
        assertEquals("Updated 14:05", lines.status)
        assertEquals(false, lines.urgent)
        assertEquals("Updated 14:05", lines.compactBottom)
    }

    @Test
    fun whenText() {
        val cases = listOf(
            Triple(0L, "2027-01-10", "today (Jan 10)"),
            Triple(1L, "2027-01-11", "tomorrow (Jan 11)"),
            Triple(2L, "2027-01-12", "2 days (Jan 12)"),
            Triple(30L, "2027-02-09", "30 days (Feb 9)"),
            Triple(-1L, "2027-01-09", "overdue (Jan 9)"),
            Triple(5L, "2027-12-31", "5 days (Dec 31)"),
            Triple(5L, "", "5 days"),
            Triple(5L, "soon", "5 days (soon)"),
            Triple(5L, "2027-02-30", "5 days (2027-02-30)"),
        )
        for ((days, deadline, want) in cases) {
            assertEquals("$days / $deadline", want, WidgetText.whenText(days, deadline))
        }
    }

    @Test
    fun staleText() {
        val cases = listOf(
            -1 to null,
            0 to null,
            1 to "1 card needs a fresh capture",
            2 to "2 cards need a fresh capture",
            11 to "11 cards need a fresh capture",
        )
        for ((cards, want) in cases) {
            assertEquals("$cards", want, WidgetText.staleText(cards))
        }
    }

    @Test
    fun urgent() {
        data class Case(val cents: Long, val next: NextItem?, val want: Boolean)
        val cases = listOf(
            Case(12345, next(daysLeft = 0), true),
            Case(12345, next(daysLeft = 2), true),
            Case(12345, next(daysLeft = 3), false),
            Case(0, next(daysLeft = 0), false),
            Case(12345, null, false),
        )
        for (c in cases) {
            val lines = render(WidgetState.Data(summary(cents = c.cents, next = c.next), fetched, null))
            assertEquals("$c", c.want, lines.urgent)
        }
    }

    @Test
    fun problemsKeepTheLastGoodSummary() {
        val cases = listOf(
            Problem.UNREACHABLE to "Server unreachable · last updated 14:05",
            Problem.UNAUTHORIZED to "Token rejected · last updated 14:05",
            Problem.BAD_RESPONSE to "Unexpected server reply · last updated 14:05",
        )
        for ((problem, status) in cases) {
            val lines = render(WidgetState.Data(summary(), fetched, problem))
            assertEquals("$problem", status, lines.status)
            assertEquals("$problem", "$123 at risk this week", lines.headline)
            assertEquals("$problem", "Next: Example Store · 2 days (Jan 12)", lines.next)
        }
    }

    @Test
    fun aKeptSummaryCountsDaysFromToday() {
        val state = WidgetState.Data(summary(next = next(daysLeft = 2)), fetched, Problem.UNREACHABLE)
        val cases = listOf(
            "2027-01-10T23:59:00" to ("2 days (Jan 12)" to "Server unreachable · last updated 14:05"),
            "2027-01-11T00:01:00" to ("tomorrow (Jan 12)" to "Server unreachable · last updated Jan 10, 14:05"),
            "2027-01-12T09:00:00" to ("today (Jan 12)" to "Server unreachable · last updated Jan 10, 14:05"),
            "2027-01-13T09:00:00" to ("overdue (Jan 12)" to "Server unreachable · last updated Jan 10, 14:05"),
            // A phone clock set back never adds days.
            "2027-01-08T09:00:00" to ("2 days (Jan 12)" to "Server unreachable · last updated Jan 10, 14:05"),
        )
        for ((now, want) in cases) {
            val lines = render(state, at(now))
            assertEquals(now, want.first, lines.nextWhen)
            assertEquals(now, want.second, lines.status)
        }
    }

    @Test
    fun theDayTurnsInThePhonesZone() {
        val tokyo = ZoneId.of("Asia/Tokyo")
        val state = WidgetState.Data(summary(next = next(daysLeft = 2)), fetched, null)
        // 14:05 UTC is 23:05 in Tokyo; an hour later it is the next day there.
        val lines = WidgetText.render(state, at("2027-01-10T15:05:00"), tokyo, true)
        assertEquals("tomorrow (Jan 12)", lines.nextWhen)
        assertEquals("Updated Jan 10, 23:05", lines.status)
    }

    @Test
    fun clocks() {
        data class Case(val fetched: String, val use24Hour: Boolean, val want: String)
        val cases = listOf(
            Case("2027-01-10T00:00:00", true, "Updated 00:00"),
            Case("2027-01-10T09:07:00", true, "Updated 09:07"),
            Case("2027-01-10T00:00:00", false, "Updated 12:00 AM"),
            Case("2027-01-10T09:07:00", false, "Updated 9:07 AM"),
            Case("2027-01-10T12:30:00", false, "Updated 12:30 PM"),
            Case("2027-01-10T14:05:00", false, "Updated 2:05 PM"),
            Case("2027-01-09T14:05:00", false, "Updated Jan 9, 2:05 PM"),
        )
        for (c in cases) {
            val lines = render(WidgetState.Data(summary(), at(c.fetched), null), at("2027-01-10T23:00:00"), c.use24Hour)
            assertEquals("$c", c.want, lines.status)
        }
    }

    @Test
    fun titles() {
        val cases = listOf(
            "Example Store: \$15 back on \$75" to "Next: Example Store: \$15 back on \$75",
            "  padded  " to "Next: padded",
            "" to "Next: untitled",
        )
        for ((title, want) in cases) {
            val lines = render(WidgetState.Data(summary(next = next(title = title)), fetched, null))
            assertEquals(title, want, lines.nextTitle)
        }
    }

    @Test
    fun notSetUp() {
        val lines = render(WidgetState.NotSetUp)
        assertEquals("—", lines.figure)
        assertEquals("Not set up", lines.headline)
        assertEquals("Tap to add your server", lines.status)
        assertNull(lines.next)
        assertNull(lines.stale)
        assertEquals("Not set up", lines.compactTop)
        assertEquals("Tap to add your server", lines.compactBottom)
    }

    @Test
    fun nothingFetchedYet() {
        val cases = listOf(
            null to ("Waiting for the server" to "Nothing fetched yet"),
            Problem.UNREACHABLE to ("Server unreachable" to "Nothing fetched yet"),
            Problem.UNAUTHORIZED to ("Token rejected" to "Tap to check the token"),
            Problem.BAD_RESPONSE to ("Unexpected server reply" to "Nothing fetched yet"),
        )
        for ((problem, want) in cases) {
            val lines = render(WidgetState.NoData(problem))
            assertEquals("$problem", "—", lines.figure)
            assertEquals("$problem", want.first, lines.headline)
            assertEquals("$problem", want.first, lines.caption)
            assertEquals("$problem", want.second, lines.status)
            assertEquals("$problem", false, lines.urgent)
        }
    }

    @Test
    fun select() {
        val s = summary()
        data class Case(val configured: Boolean, val cached: Summary?, val at: Long?, val problem: Problem?, val want: WidgetState)
        val cases = listOf(
            Case(false, null, null, null, WidgetState.NotSetUp),
            // Not set up wins over anything left behind.
            Case(false, s, 1000, Problem.UNREACHABLE, WidgetState.NotSetUp),
            Case(true, null, null, null, WidgetState.NoData(null)),
            Case(true, null, null, Problem.UNREACHABLE, WidgetState.NoData(Problem.UNREACHABLE)),
            Case(true, s, null, null, WidgetState.NoData(null)),
            Case(true, s, 1000, null, WidgetState.Data(s, Instant.ofEpochMilli(1000), null)),
            Case(true, s, 1000, Problem.UNAUTHORIZED, WidgetState.Data(s, Instant.ofEpochMilli(1000), Problem.UNAUTHORIZED)),
        )
        for (c in cases) {
            assertEquals("$c", c.want, WidgetState.select(c.configured, c.cached, c.at, c.problem))
        }
    }
}
