package io.github.chinmay28.cashbacks.core

import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeParseException
import java.time.temporal.ChronoUnit

/** The widget's words. Every field is ready to put in a text view. */
data class WidgetLines(
    /** The big figure: "$123", "3", or "—" when there is nothing to count. */
    val figure: String,
    /** What the figure counts: "at risk this week". */
    val caption: String,
    /** Figure and caption as one sentence: "$123 at risk this week". */
    val headline: String,
    /** "Next: Example Store: $15 back on $75", or null with an empty queue. */
    val nextTitle: String?,
    /** "2 days (Jan 12)"; null exactly when [nextTitle] is. */
    val nextWhen: String?,
    /** "1 card needs a fresh capture", or null when none does. */
    val stale: String?,
    /** "Updated 14:05", or what went wrong and when the data is from. */
    val status: String,
    /** Money is at risk and the next deadline is two days away or less. */
    val urgent: Boolean,
) {
    /** "Next: Example Store · 2 days (Jan 12)". */
    val next: String? get() = if (nextTitle != null && nextWhen != null) "$nextTitle · $nextWhen" else nextTitle

    /** The one-row widget has room for two short lines beside the figure. */
    val compactTop: String get() = caption
    val compactBottom: String get() = next ?: stale ?: status
}

object WidgetText {
    private val MONTHS = arrayOf("Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec")
    private const val URGENT_DAYS = 2

    fun render(state: WidgetState, now: Instant, zone: ZoneId, use24Hour: Boolean = true): WidgetLines = when (state) {
        WidgetState.NotSetUp -> WidgetLines(
            figure = "—",
            caption = "Not set up",
            headline = "Not set up",
            nextTitle = null,
            nextWhen = null,
            stale = null,
            status = "Tap to add your server",
            urgent = false,
        )
        is WidgetState.NoData -> {
            val what = when (state.problem) {
                null -> "Waiting for the server"
                else -> problemText(state.problem)
            }
            WidgetLines(
                figure = "—",
                caption = what,
                headline = what,
                nextTitle = null,
                nextWhen = null,
                stale = null,
                status = if (state.problem == Problem.UNAUTHORIZED) "Tap to check the token" else "Nothing fetched yet",
                urgent = false,
            )
        }
        is WidgetState.Data -> data(state, now, zone, use24Hour)
    }

    private fun data(state: WidgetState.Data, now: Instant, zone: ZoneId, use24Hour: Boolean): WidgetLines {
        val s = state.summary
        val fetchedDay = state.fetchedAt.atZone(zone).toLocalDate()
        val today = now.atZone(zone).toLocalDate()
        // The server counted days_left on the day it answered; a kept
        // summary is shown on later days, so the count moves with the date.
        val elapsed = ChronoUnit.DAYS.between(fetchedDay, today).coerceAtLeast(0)
        val daysLeft = s.next?.let { it.daysLeft - elapsed }

        val figure: String
        val caption: String
        val headline: String
        when {
            s.atRiskWeekCents > 0 -> {
                figure = Money.format(s.atRiskWeekCents)
                caption = "at risk this week"
                headline = "$figure $caption"
            }
            // Items with no known value: nothing to add up, but not nothing.
            s.itemsWeek > 0 -> {
                figure = s.itemsWeek.toString()
                caption = if (s.itemsWeek == 1) "item due this week" else "items due this week"
                headline = "$figure $caption"
            }
            else -> {
                figure = "$0"
                caption = "Nothing at risk this week"
                headline = caption
            }
        }

        val updated = clock(state.fetchedAt, today, zone, use24Hour)
        return WidgetLines(
            figure = figure,
            caption = caption,
            headline = headline,
            nextTitle = s.next?.let { "Next: " + it.title.trim().ifEmpty { "untitled" } },
            nextWhen = s.next?.let { whenText(daysLeft!!, it.deadline) },
            stale = staleText(s.staleCards),
            status = when (state.problem) {
                null -> "Updated $updated"
                else -> "${problemText(state.problem)} · last updated $updated"
            },
            urgent = s.atRiskWeekCents > 0 && daysLeft != null && daysLeft <= URGENT_DAYS,
        )
    }

    fun problemText(problem: Problem): String = when (problem) {
        Problem.UNREACHABLE -> "Server unreachable"
        Problem.UNAUTHORIZED -> "Token rejected"
        Problem.BAD_RESPONSE -> "Unexpected server reply"
    }

    fun staleText(cards: Int): String? = when {
        cards <= 0 -> null
        cards == 1 -> "1 card needs a fresh capture"
        else -> "$cards cards need a fresh capture"
    }

    /** "today (Jan 12)", "tomorrow (Jan 12)", "2 days (Jan 12)", "overdue (Jan 12)". */
    fun whenText(daysLeft: Long, deadline: String): String {
        val days = when {
            daysLeft < 0 -> "overdue"
            daysLeft == 0L -> "today"
            daysLeft == 1L -> "tomorrow"
            else -> "$daysLeft days"
        }
        val date = shortDate(deadline)
        return if (date.isEmpty()) days else "$days ($date)"
    }

    /** "2027-01-12" → "Jan 12"; anything else comes back as it was. */
    fun shortDate(iso: String): String {
        val date = try {
            LocalDate.parse(iso.trim())
        } catch (e: DateTimeParseException) {
            return iso.trim()
        }
        return shortDate(date)
    }

    private fun shortDate(date: LocalDate): String = "${MONTHS[date.monthValue - 1]} ${date.dayOfMonth}"

    /** The time alone when it was today, with the date in front otherwise. */
    private fun clock(at: Instant, today: LocalDate, zone: ZoneId, use24Hour: Boolean): String {
        val t = at.atZone(zone)
        val minute = t.minute.toString().padStart(2, '0')
        val time = if (use24Hour) {
            "${t.hour.toString().padStart(2, '0')}:$minute"
        } else {
            val hour = if (t.hour % 12 == 0) 12 else t.hour % 12
            "$hour:$minute ${if (t.hour < 12) "AM" else "PM"}"
        }
        return if (t.toLocalDate().isEqual(today)) time else "${shortDate(t.toLocalDate())}, $time"
    }
}
