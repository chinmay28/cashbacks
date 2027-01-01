package io.github.chinmay28.cashbacks.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class PlacesParserTest {
    @Test
    fun readsWhatTheServerSends() {
        val json = """[{"id":"p1","merchant":"m1","label":"Cafe downtown","lat_e6":47600000,"lon_e6":-122330000,"radius_m":150}]"""
        assertEquals(listOf(Place("p1", "Cafe downtown", 47.6, -122.33, 150f)), PlacesParser.parse(json))
        assertEquals(emptyList<Place>(), PlacesParser.parse("[]"))
    }

    @Test
    fun leavesOutWhatThePhoneCannotWatch() {
        val json = """[
            {"id":"","lat_e6":1,"lon_e6":1,"radius_m":100},
            {"id":"north","lat_e6":91000000,"lon_e6":0,"radius_m":100},
            {"id":"east","lat_e6":0,"lon_e6":181000000,"radius_m":100},
            {"id":"flat","lat_e6":0,"lon_e6":0,"radius_m":0},
            {"id":"text","lat_e6":"47","lon_e6":0,"radius_m":100},
            "not a place",
            {"id":"ok","lat_e6":-33865000,"lon_e6":151209000,"radius_m":200}
        ]"""
        assertEquals(listOf(Place("ok", "", -33.865, 151.209, 200f)), PlacesParser.parse(json))
    }

    @Test
    fun stopsAtTheLimit() {
        val many = (1..150).joinToString(",", "[", "]") { """{"id":"p$it","lat_e6":0,"lon_e6":0,"radius_m":100}""" }
        assertEquals(PlacesParser.MAX_PLACES, PlacesParser.parse(many).size)
    }

    @Test
    fun refusesWhatIsNotAList() {
        assertThrows(ReplyParseException::class.java) { PlacesParser.parse("{}") }
        assertThrows(ReplyParseException::class.java) { PlacesParser.parse("<html>") }
    }
}
