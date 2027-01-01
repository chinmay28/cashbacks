package io.github.chinmay28.cashbacks.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class JsonTest {
    @Test
    fun values() {
        val cases = listOf<Pair<String, Any?>>(
            "null" to null,
            "true" to true,
            "false" to false,
            "0" to 0L,
            "-12" to -12L,
            "12345678901234" to 12345678901234L,
            "1.5" to 1.5,
            "1e3" to 1000.0,
            "-2.5E-1" to -0.25,
            "99999999999999999999" to 1.0e20,
            "\"\"" to "",
            "\"a b\"" to "a b",
            "\"q\\\"b\\\\s\\/n\\nt\\tu\\u00e9\\u2026\"" to "q\"b\\s/n\nt\tu\u00e9\u2026",
            "\"Store · 5%\"" to "Store · 5%",
            "[]" to emptyList<Any?>(),
            "{}" to emptyMap<String, Any?>(),
            " [1, \"a\", null, [true]] " to listOf(1L, "a", null, listOf(true)),
            "{\"a\":1,\"b\":{\"c\":[{}]}}" to mapOf("a" to 1L, "b" to mapOf("c" to listOf(emptyMap<String, Any?>()))),
            "\n{\t\"a\" : 1 ,\r\n\"a\" : 2 }" to mapOf("a" to 2L),
        )
        for ((text, want) in cases) {
            assertEquals(text, want, Json.parse(text))
        }
    }

    @Test
    fun malformed() {
        val cases = listOf(
            "", " ", "{", "}", "[", "[1,]", "{\"a\"}", "{\"a\":}", "{\"a\":1,}", "{a:1}", "{\"a\":1 \"b\":2}",
            "tru", "nul", "True", "01", "-", "1.", ".5", "1e", "+1", "\"abc", "\"a\\x\"", "\"a\\u12\"", "\"a\\u+123\"",
            "\"line\nbreak\"", "1 2", "{} x", "[1 2]", "'a'",
            "[".repeat(100) + "]".repeat(100),
        )
        for (text in cases) {
            assertThrows(text, JsonException::class.java) { Json.parse(text) }
        }
    }
}
