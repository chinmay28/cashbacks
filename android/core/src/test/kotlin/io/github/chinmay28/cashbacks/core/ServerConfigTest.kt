package io.github.chinmay28.cashbacks.core

import io.github.chinmay28.cashbacks.core.ServerConfig.Parsed
import io.github.chinmay28.cashbacks.core.ServerConfig.Problem
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

class ServerConfigTest {
    @Test
    fun accepted() {
        val cases = listOf(
            "http://192.168.1.20:8080" to "http://192.168.1.20:8080",
            "http://192.168.1.20:8080/" to "http://192.168.1.20:8080",
            "http://192.168.1.20:8080///" to "http://192.168.1.20:8080",
            "  https://cash.example.ts.net  " to "https://cash.example.ts.net",
            "HTTPS://Cash.Example.TS.net/" to "https://cash.example.ts.net",
            "pi.local:8080" to "http://pi.local:8080",
            "pi.local" to "http://pi.local",
            "10.0.0.5" to "http://10.0.0.5",
            "http://pi.local/cashbacks/" to "http://pi.local/cashbacks",
            "http://[fd00::1]:8080/" to "http://[fd00::1]:8080",
        )
        for ((typed, base) in cases) {
            assertEquals(typed, Parsed.Ok(ServerConfig(base, "tok")), ServerConfig.parse(typed, " tok\n"))
        }
    }

    @Test
    fun rejected() {
        data class Case(val url: String, val token: String, val want: Problem)
        val cases = listOf(
            Case("", "tok", Problem.URL_EMPTY),
            Case("   ", "tok", Problem.URL_EMPTY),
            Case("ftp://pi.local", "tok", Problem.URL_NOT_HTTP),
            Case("file:///etc/hosts", "tok", Problem.URL_NOT_HTTP),
            Case("javascript://alert(1)", "tok", Problem.URL_NOT_HTTP),
            Case("http://", "tok", Problem.URL_INVALID),
            Case("http:///path", "tok", Problem.URL_INVALID),
            Case("http://pi local", "tok", Problem.URL_INVALID),
            Case("http://user:pw@pi.local", "tok", Problem.URL_INVALID),
            Case("http://pi.local/?q=1", "tok", Problem.URL_INVALID),
            Case("http://pi.local/#top", "tok", Problem.URL_INVALID),
            Case("http://pi.local:0", "tok", Problem.URL_INVALID),
            Case("http://pi.local:99999", "tok", Problem.URL_INVALID),
            Case("http://pi.local:port", "tok", Problem.URL_INVALID),
            Case("http://pi.local", "", Problem.TOKEN_EMPTY),
            Case("http://pi.local", "  \n", Problem.TOKEN_EMPTY),
            Case("http://pi.local", "two words", Problem.TOKEN_INVALID),
            Case("http://pi.local", "line\r\nX-Evil: 1", Problem.TOKEN_INVALID),
            Case("http://pi.local", "tok\u0000en", Problem.TOKEN_INVALID),
            Case("http://pi.local", "tök…", Problem.TOKEN_INVALID),
            // The address is checked first.
            Case("", "", Problem.URL_EMPTY),
        )
        for (c in cases) {
            assertEquals("${c.url} / ${c.token}", Parsed.Invalid(c.want), ServerConfig.parse(c.url, c.token))
        }
    }

    @Test
    fun urls() {
        val config = ServerConfig("http://pi.local:8080", "tok")
        assertEquals("http://pi.local:8080/api/v1/summary", config.summaryUrl)
        assertEquals("http://pi.local:8080/", config.dashboardUrl)
        val nested = ServerConfig("https://host/cashbacks", "tok")
        assertEquals("https://host/cashbacks/api/v1/summary", nested.summaryUrl)
        assertEquals("https://host/cashbacks/", nested.dashboardUrl)
    }

    @Test
    fun theTokenStaysOutOfToString() {
        assertFalse(ServerConfig("http://pi.local", "s3cret-token").toString().contains("s3cret"))
    }
}
