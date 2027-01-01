package io.github.chinmay28.cashbacks.core

import org.junit.Assert.assertEquals
import org.junit.Test

class MoneyTest {
    @Test
    fun format() {
        val cases = listOf(
            0L to "$0",
            1L to "$0.01",
            50L to "$0.50",
            100L to "$1.00",
            1500L to "$15.00",
            9999L to "$99.99",
            10000L to "$100",
            10049L to "$100",
            10050L to "$101",
            12345L to "$123",
            99950L to "$1,000",
            123456L to "$1,235",
            100000000L to "$1,000,000",
            -1L to "-$0.01",
            -1500L to "-$15.00",
            -12345L to "-$123",
        )
        for ((cents, want) in cases) {
            assertEquals("$cents cents", want, Money.format(cents))
        }
    }

    @Test
    fun extremesDoNotThrow() {
        assertEquals("$92,233,720,368,547,758", Money.format(Long.MAX_VALUE))
        assertEquals("-$92,233,720,368,547,758", Money.format(Long.MIN_VALUE))
    }
}
