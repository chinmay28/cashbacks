package io.github.chinmay28.cashbacks.core

object Money {
    /**
     * Dollars from cents, for a small widget: whole dollars from $100 up
     * (rounded half up, with thousands separators), dollars and cents below
     * that, and plain "$0" for nothing.
     */
    fun format(cents: Long): String {
        if (cents == 0L) return "$0"
        val sign = if (cents < 0) "-" else ""
        // Long.MIN_VALUE has no positive twin; nothing real is near it.
        val abs = if (cents == Long.MIN_VALUE) Long.MAX_VALUE else Math.abs(cents)
        if (abs >= 100_00) {
            val dollars = abs / 100 + if (abs % 100 >= 50) 1 else 0
            return sign + "$" + grouped(dollars)
        }
        return sign + "$" + (abs / 100) + "." + (abs % 100).toString().padStart(2, '0')
    }

    private fun grouped(n: Long): String {
        val digits = n.toString()
        val sb = StringBuilder()
        for ((index, c) in digits.withIndex()) {
            if (index > 0 && (digits.length - index) % 3 == 0) sb.append(',')
            sb.append(c)
        }
        return sb.toString()
    }
}
