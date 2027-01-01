package io.github.chinmay28.cashbacks.core

import org.junit.Test
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue

class ModeTest {
    private val server = ServerConfig("http://pi.local:8484", "a-token-of-some-length")

    @Test
    fun `a fresh install starts at the first screen`() {
        assertEquals(Start.Setup, ModeSwitch.start(null, null, canRunHere = true))
    }

    @Test
    fun `an install from before the modes keeps its server`() {
        assertEquals(Start.Server(server), ModeSwitch.start(null, server, canRunHere = true))
    }

    @Test
    fun `each mode opens when it can`() {
        assertEquals(Start.Phone, ModeSwitch.start(AppMode.ON_PHONE, null, canRunHere = true))
        assertEquals(Start.Server(server), ModeSwitch.start(AppMode.REMOTE, server, canRunHere = false))
    }

    @Test
    fun `a mode that cannot be entered leads to the first screen`() {
        assertEquals(Start.Setup, ModeSwitch.start(AppMode.ON_PHONE, server, canRunHere = false))
        assertEquals(Start.Setup, ModeSwitch.start(AppMode.REMOTE, null, canRunHere = true))
    }

    @Test
    fun `configured follows start`() {
        assertTrue(ModeSwitch.configured(AppMode.ON_PHONE, null, canRunHere = true))
        assertTrue(ModeSwitch.configured(AppMode.REMOTE, server, canRunHere = false))
        assertFalse(ModeSwitch.configured(null, null, canRunHere = true))
        assertFalse(ModeSwitch.configured(AppMode.ON_PHONE, null, canRunHere = false))
    }

    @Test
    fun `stored mode values round trip and unknown ones are no mode`() {
        for (mode in AppMode.entries) assertEquals(mode, AppMode.of(mode.value))
        assertNull(AppMode.of(null))
        assertNull(AppMode.of("cloud"))
    }

    @Test
    fun `same origin means scheme host and port`() {
        val base = "http://pi.local:8484"
        assertTrue(Origins.same(base, "http://pi.local:8484/"))
        assertTrue(Origins.same(base, "http://PI.local:8484/#/advise"))
        assertTrue(Origins.same("https://cash.example", "https://cash.example:443/x"))
        assertTrue(Origins.same("http://127.0.0.1:40123", "http://127.0.0.1:40123/app.js"))
        assertFalse(Origins.same(base, "https://pi.local:8484/"))
        assertFalse(Origins.same(base, "http://pi.local:8485/"))
        assertFalse(Origins.same(base, "http://pi.local.evil.example:8484/"))
        assertFalse(Origins.same(base, "http://pi.local:8484@evil.example/"))
        assertFalse(Origins.same(base, "javascript:alert(1)"))
        assertFalse(Origins.same(base, "about:blank"))
        assertFalse(Origins.same(base, null))
        assertFalse(Origins.same(base, "not a url"))
    }

    @Test
    fun `a page is the start page or a plain fragment on it`() {
        val base = "http://pi.local:8484"
        assertEquals("$base/", Origins.page(base, null))
        assertEquals("$base/#/advise", Origins.page(base, "#/advise"))
        assertEquals("$base/#/more/places", Origins.page(base, "#/more/places"))
        // Anything that is not a plain fragment is dropped.
        assertEquals("$base/", Origins.page(base, "//evil.example/"))
        assertEquals("$base/", Origins.page(base, "@evil.example"))
        assertEquals("$base/", Origins.page(base, "#/x?y=z"))
        assertEquals("$base/", Origins.page(base, "advise"))
    }
}
