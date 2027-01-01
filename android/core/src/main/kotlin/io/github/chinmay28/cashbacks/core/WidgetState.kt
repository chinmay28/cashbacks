package io.github.chinmay28.cashbacks.core

import java.time.Instant

/** Why the last refresh did not give a fresh summary. */
enum class Problem {
    /** No answer: off the network, server down, timeout, or a 5xx. */
    UNREACHABLE,

    /** The server refused the token (401 or 403). */
    UNAUTHORIZED,

    /** An answer this app does not understand. */
    BAD_RESPONSE,
}

/** What the widget has to show. */
sealed interface WidgetState {
    /** No server address and token yet. */
    data object NotSetUp : WidgetState

    /** Nothing has ever been fetched, and the last try failed (or none ran). */
    data class NoData(val problem: Problem?) : WidgetState

    /**
     * A summary, fetched at [fetchedAt]. [problem] is set when it is the
     * last good one, kept because a later refresh failed.
     */
    data class Data(val summary: Summary, val fetchedAt: Instant, val problem: Problem?) : WidgetState

    companion object {
        /** Picks the state from what is stored. */
        fun select(configured: Boolean, cached: Summary?, fetchedAtMillis: Long?, problem: Problem?): WidgetState =
            when {
                !configured -> NotSetUp
                cached == null || fetchedAtMillis == null -> NoData(problem)
                else -> Data(cached, Instant.ofEpochMilli(fetchedAtMillis), problem)
            }
    }
}
