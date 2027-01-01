package io.github.chinmay28.cashbacks.core

import java.time.LocalDate
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class ArrivalTest {
    /** A reply as the Go server sends it, trimmed of fields this app ignores. */
    private val reply = """{"advice":{"merchant":{"id":"m1","name":"Sample Cafe","category":"dining"},
        "options":[
          {"card":{"id":"c1","nickname":"Gold","last4":"1234","issuer":"amex"},"return_cents":1600,"confirmed_return_cents":1600,"unconfirmed":false,
           "layers":[{"kind":"earn","value_cents":600,"note":"4x example points on dining"},
                     {"kind":"card_offer","value_cents":1000,"note":"Earn 10% back, up to $20 (expires 2027-01-21)"}],
           "reasons":["No amount given: figures assume a $100.00 purchase."]},
          {"card":{"id":"c2","nickname":"Blue","last4":"5678","issuer":"chase"},"return_cents":200,"layers":[{"kind":"earn","value_cents":200,"note":"2% on everything"}],"reasons":[]}],
        "offers":[{"id":"o1","title":"Earn 10% back","status":"added"},{"id":"o2","title":"Other","status":"available"}],
        "deals":[],"portal_link":""},
        "place":{"id":"p1","merchant":"m1","label":"Cafe downtown","lat_e6":47600000,"lon_e6":-122330000,"radius_m":150}}"""

    @Test
    fun parsesTheBestCard() {
        val advice = ArrivalParser.parse(reply)
        assertEquals("Sample Cafe", advice.store)
        assertEquals("Cafe downtown", advice.placeLabel)
        assertEquals(1, advice.offersNotAdded)
        assertEquals(
            ArrivalAdvice.Best("Gold", "1234", 1600, listOf("4x example points on dining", "Earn 10% back, up to $20 (expires 2027-01-21)"), false),
            advice.best,
        )
    }

    @Test
    fun rendersTheNotification() {
        val lines = ArrivalText.render(ArrivalParser.parse(reply))!!
        assertEquals("Sample Cafe: use Gold ··1234", lines.title)
        assertEquals(
            "4x example points on dining\nEarn 10% back, up to $20 (expires 2027-01-21)\nAbout $16.00 back on $100.\n1 offer here is not on a card yet.",
            lines.body,
        )
    }

    @Test
    fun saysWhenTheStackIsNotConfirmed() {
        val best = ArrivalAdvice.Best("", "", 12345, emptyList(), unconfirmed = true)
        val lines = ArrivalText.render(ArrivalAdvice("Example Store", "", best, 3))!!
        assertEquals("Example Store: use your best card", lines.title)
        assertEquals("About $123 back on $100, if the layers combine.\n3 offers here are not on a card yet.", lines.body)
    }

    @Test
    fun saysNothingWhenNoCardEarns() {
        val none = """{"advice":{"merchant":{"name":"Sample Cafe"},"options":[],"offers":[],"deals":[]},"place":{"id":"p1"}}"""
        val advice = ArrivalParser.parse(none)
        assertNull(advice.best)
        assertNull(ArrivalText.render(advice))
    }

    @Test
    fun refusesOtherReplies() {
        for (bad in listOf("[]", "{}", """{"advice":{"options":[]}}""", "nope")) {
            assertThrows(bad, ReplyParseException::class.java) { ArrivalParser.parse(bad) }
        }
    }

    @Test
    fun logAnnouncesAPlaceOnceADay() {
        val monday = LocalDate.of(2027, 1, 4)
        assertFalse(ArrivalLog.seen(null, "p1", monday))
        var log = ArrivalLog.record(null, "p1", monday)
        assertTrue(ArrivalLog.seen(log, "p1", monday))
        assertFalse(ArrivalLog.seen(log, "p2", monday))
        assertFalse(ArrivalLog.seen(log, "p1", monday.plusDays(1)))

        log = ArrivalLog.record(ArrivalLog.record(log, "p2", monday), "p1", monday)
        assertEquals("p2\t2027-01-04\np1\t2027-01-04", log)
        // The next day's first entry drops yesterday's.
        assertEquals("p2\t2027-01-05", ArrivalLog.record(log, "p2", monday.plusDays(1)))
        assertFalse(ArrivalLog.seen("garbage\nmore\tgarbage\textra", "p1", monday))
    }
}
