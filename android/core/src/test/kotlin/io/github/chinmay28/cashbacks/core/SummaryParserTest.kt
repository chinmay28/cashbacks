package io.github.chinmay28.cashbacks.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test

class SummaryParserTest {
    private val wire = """
        {"today":"2027-01-10","at_risk_week_cents":12345,"items_week":4,"queue_size":9,"stale_cards":1,
         "next":{"ref":"offer:0194…","kind":"offer","title":"Example Store: ${'$'}15 back on ${'$'}75","action":"Use it","deadline":"2027-01-12","safe_by":"2027-01-10","days_left":1,"at_risk_cents":1500,"valued":true}}
    """.trimIndent()

    @Test
    fun theWireContract() {
        assertEquals(
            Summary(
                today = "2027-01-10",
                atRiskWeekCents = 12345,
                itemsWeek = 4,
                queueSize = 9,
                staleCards = 1,
                next = NextItem(
                    ref = "offer:0194…",
                    kind = "offer",
                    title = "Example Store: \$15 back on \$75",
                    action = "Use it",
                    deadline = "2027-01-12",
                    safeBy = "2027-01-10",
                    daysLeft = 1,
                    atRiskCents = 1500,
                    valued = true,
                ),
            ),
            SummaryParser.parse(wire),
        )
    }

    @Test
    fun emptyQueue() {
        val s = SummaryParser.parse(
            """{"today":"2027-01-10","at_risk_week_cents":0,"items_week":0,"queue_size":0,"stale_cards":0,"next":null}""",
        )
        assertEquals(Summary("2027-01-10", 0, 0, 0, 0, null), s)
    }

    @Test
    fun lenientWhereItIsSafe() {
        data class Case(val name: String, val json: String, val want: Summary)
        val cases = listOf(
            Case("only the required field", """{"at_risk_week_cents":7}""", Summary("", 7, 0, 0, 0, null)),
            Case(
                "unknown fields are ignored, at every level",
                """{"at_risk_week_cents":7,"new_thing":{"a":[1,2]},"items_week":2,
                    "next":{"title":"T","days_left":3,"badge":"x","tags":[1]}}""",
                Summary("", 7, 2, 0, 0, NextItem("", "", "T", "", "", "", 3, 0, false)),
            ),
            Case("whole numbers written as decimals", """{"at_risk_week_cents":1500.0,"stale_cards":2e0}""", Summary("", 1500, 0, 0, 2, null)),
            Case(
                "an unvalued item",
                """{"at_risk_week_cents":0,"items_week":1,"next":{"title":"T","deadline":"2027-02-01","days_left":22,"valued":false}}""",
                Summary("", 0, 1, 0, 0, NextItem("", "", "T", "", "2027-02-01", "", 22, 0, false)),
            ),
        )
        for (c in cases) {
            assertEquals(c.name, c.want, SummaryParser.parse(c.json))
        }
    }

    @Test
    fun rejected() {
        val cases = listOf(
            "not JSON" to "<html>hello</html>",
            "empty" to "",
            "an array" to "[]",
            "a string" to "\"ok\"",
            "null" to "null",
            "no at_risk_week_cents" to """{"today":"2027-01-10"}""",
            "an error body" to """{"error":{"code":"unauthorized","message":"bad token"}}""",
            "cents as text" to """{"at_risk_week_cents":"12"}""",
            "fractional cents" to """{"at_risk_week_cents":12.5}""",
            "null cents" to """{"at_risk_week_cents":null}""".replace("null}", "\"x\"}"),
            "today as number" to """{"at_risk_week_cents":1,"today":20270110}""",
            "count out of range" to """{"at_risk_week_cents":1,"stale_cards":99999999999}""",
            "next as text" to """{"at_risk_week_cents":1,"next":"soon"}""",
            "next without a title" to """{"at_risk_week_cents":1,"next":{"days_left":1}}""",
            "valued as text" to """{"at_risk_week_cents":1,"next":{"title":"T","valued":"yes"}}""",
            "truncated" to """{"at_risk_week_cents":1,"next":{"title":"T""",
        )
        for ((name, json) in cases) {
            assertThrows(name, SummaryParseException::class.java) { SummaryParser.parse(json) }
        }
    }

    @Test
    fun errorMessages() {
        val cases = listOf(
            """{"error":{"code":"unauthorized","message":"Token not recognised"}}""" to "Token not recognised",
            """{"error":{"code":"unauthorized","message":""}}""" to "unauthorized",
            """{"error":{"code":"unauthorized"}}""" to "unauthorized",
            """{"error":{"code":"x","message":"m","extra":1},"more":true}""" to "m",
            """{"error":{}}""" to null,
            """{"error":"nope"}""" to null,
            """{"at_risk_week_cents":1}""" to null,
            "<html>502</html>" to null,
            "" to null,
        )
        for ((json, want) in cases) {
            if (want == null) assertNull(json, SummaryParser.errorMessage(json))
            else assertEquals(json, want, SummaryParser.errorMessage(json))
        }
    }
}
