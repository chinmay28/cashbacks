package io.github.chinmay28.cashbacks.core

/**
 * The server's answer to GET /api/v1/summary: what is at risk in the coming
 * week, and the item whose deadline comes first.
 */
data class Summary(
    /** The server's date when it answered, YYYY-MM-DD ("" if it sent none). */
    val today: String,
    val atRiskWeekCents: Long,
    val itemsWeek: Int,
    val queueSize: Int,
    /** Cards whose offers have not been captured recently. */
    val staleCards: Int,
    /** The head of the queue; null when the queue is empty. */
    val next: NextItem?,
)

data class NextItem(
    val ref: String,
    val kind: String,
    val title: String,
    val action: String,
    /** YYYY-MM-DD, or "" if the server sent none. */
    val deadline: String,
    val safeBy: String,
    val daysLeft: Int,
    /** Meaningless unless [valued]. */
    val atRiskCents: Long,
    val valued: Boolean,
)

/** The body was not a summary this app understands. */
class SummaryParseException(message: String) : Exception(message)

object SummaryParser {
    /**
     * Reads a summary. Unknown fields are ignored, so the server may add
     * more; `at_risk_week_cents` is the one field that must be there, and a
     * field of the wrong type is an error rather than a guess.
     */
    fun parse(json: String): Summary {
        val root = try {
            Json.parse(json)
        } catch (e: JsonException) {
            throw SummaryParseException("not JSON: ${e.message}")
        }
        val o = root.asObject("summary")
        if ("at_risk_week_cents" !in o) throw SummaryParseException("at_risk_week_cents is missing")
        return Summary(
            today = o.string("today"),
            atRiskWeekCents = o.long("at_risk_week_cents"),
            itemsWeek = o.int("items_week"),
            queueSize = o.int("queue_size"),
            staleCards = o.int("stale_cards"),
            next = o["next"]?.let { parseNext(it.asObject("next")) },
        )
    }

    /**
     * The message of an error body, `{"error":{"code":…,"message":…}}`, or
     * null when the body is anything else.
     */
    fun errorMessage(json: String): String? {
        val root = try {
            Json.parse(json)
        } catch (e: JsonException) {
            return null
        }
        val error = (root as? Map<*, *>)?.get("error") as? Map<*, *> ?: return null
        val message = (error["message"] as? String)?.trim().orEmpty()
        val code = (error["code"] as? String)?.trim().orEmpty()
        return message.ifEmpty { code }.ifEmpty { null }
    }

    private fun parseNext(o: Map<String, Any?>): NextItem {
        if ("title" !in o) throw SummaryParseException("next.title is missing")
        return NextItem(
            ref = o.string("ref"),
            kind = o.string("kind"),
            title = o.string("title"),
            action = o.string("action"),
            deadline = o.string("deadline"),
            safeBy = o.string("safe_by"),
            daysLeft = o.int("days_left"),
            atRiskCents = o.long("at_risk_cents"),
            valued = o.boolean("valued"),
        )
    }

    @Suppress("UNCHECKED_CAST")
    private fun Any?.asObject(name: String): Map<String, Any?> =
        this as? Map<String, Any?> ?: throw SummaryParseException("$name is not an object")

    private fun Map<String, Any?>.string(key: String): String = when (val v = this[key]) {
        null -> ""
        is String -> v
        else -> throw SummaryParseException("$key is not a string")
    }

    private fun Map<String, Any?>.long(key: String): Long = when (val v = this[key]) {
        null -> 0
        is Long -> v
        // 1500.0 is still a whole number of cents; 1500.5 is not.
        is Double -> if (v == Math.floor(v) && Math.abs(v) < 9.0e15) v.toLong()
        else throw SummaryParseException("$key is not a whole number")
        else -> throw SummaryParseException("$key is not a number")
    }

    private fun Map<String, Any?>.int(key: String): Int {
        val v = long(key)
        if (v < Int.MIN_VALUE || v > Int.MAX_VALUE) throw SummaryParseException("$key is out of range")
        return v.toInt()
    }

    private fun Map<String, Any?>.boolean(key: String): Boolean = when (val v = this[key]) {
        null -> false
        is Boolean -> v
        else -> throw SummaryParseException("$key is not true or false")
    }
}
