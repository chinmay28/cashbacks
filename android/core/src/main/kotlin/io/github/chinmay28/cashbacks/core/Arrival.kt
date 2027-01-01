package io.github.chinmay28.cashbacks.core

import java.time.LocalDate

/** What the server says about one saved place: the best card there. */
data class ArrivalAdvice(
    val store: String,
    val placeLabel: String,
    /** Null when no card of the owner's earns there. */
    val best: Best?,
    /** Offers at this store that are on no card yet. */
    val offersNotAdded: Int,
) {
    data class Best(
        val cardNickname: String,
        val cardLast4: String,
        /** What a $100 purchase returns, in cents. */
        val returnCents: Long,
        /** One line per layer of the return: the earn rate, an offer, a credit. */
        val why: List<String>,
        /** True when the layers are not known to pay together. */
        val unconfirmed: Boolean,
    )
}

object ArrivalParser {
    /** Reads GET /api/v1/places/{id}/advice. */
    fun parse(json: String): ArrivalAdvice {
        val root = try {
            Json.parse(json)
        } catch (e: JsonException) {
            throw ReplyParseException("not JSON: ${e.message}")
        }
        val o = root as? Map<*, *> ?: throw ReplyParseException("the reply is not an object")
        val advice = o["advice"] as? Map<*, *> ?: throw ReplyParseException("the reply has no advice")
        val store = (advice["merchant"] as? Map<*, *>)?.get("name") as? String
            ?: throw ReplyParseException("the advice names no store")
        val first = (advice["options"] as? List<*>)?.firstOrNull() as? Map<*, *>
        val best = first?.let { option ->
            val card = option["card"] as? Map<*, *> ?: throw ReplyParseException("an option has no card")
            ArrivalAdvice.Best(
                cardNickname = card["nickname"] as? String ?: "",
                cardLast4 = card["last4"] as? String ?: "",
                returnCents = option["return_cents"] as? Long ?: 0,
                why = (option["layers"] as? List<*>).orEmpty()
                    .mapNotNull { (it as? Map<*, *>)?.get("note") as? String }
                    .filter { it.isNotBlank() },
                unconfirmed = option["unconfirmed"] == true,
            )
        }
        val notAdded = (advice["offers"] as? List<*>).orEmpty()
            .count { (it as? Map<*, *>)?.get("status") == "available" }
        return ArrivalAdvice(
            store = store,
            placeLabel = (o["place"] as? Map<*, *>)?.get("label") as? String ?: "",
            best = best,
            offersNotAdded = notAdded,
        )
    }
}

/** The words of an arrival notification. */
object ArrivalText {
    data class Lines(val title: String, val body: String)

    /** Null when there is nothing worth saying: no card earns at the store. */
    fun render(advice: ArrivalAdvice): Lines? {
        val best = advice.best ?: return null
        val card = listOf(best.cardNickname, if (best.cardLast4.isEmpty()) "" else "··${best.cardLast4}")
            .filter { it.isNotEmpty() }
            .joinToString(" ")
            .ifEmpty { "your best card" }
        val lines = ArrayList<String>(best.why)
        if (best.returnCents > 0) {
            lines.add("About ${Money.format(best.returnCents)} back on \$100" + if (best.unconfirmed) ", if the layers combine." else ".")
        }
        when (advice.offersNotAdded) {
            0 -> {}
            1 -> lines.add("1 offer here is not on a card yet.")
            else -> lines.add("${advice.offersNotAdded} offers here are not on a card yet.")
        }
        return Lines("${advice.store}: use $card", lines.joinToString("\n"))
    }
}

/**
 * Which places were announced today, kept as one string so it fits in a
 * preference: a line per place, "<place id>\t<date>". One announcement per
 * place per day is the rule; lines from other days are dropped on writing.
 */
object ArrivalLog {
    fun seen(log: String?, placeId: String, today: LocalDate): Boolean =
        entries(log).any { it.first == placeId && it.second == today.toString() }

    fun record(log: String?, placeId: String, today: LocalDate): String {
        val kept = entries(log).filter { it.second == today.toString() && it.first != placeId }
        return (kept + (placeId to today.toString())).joinToString("\n") { "${it.first}\t${it.second}" }
    }

    private fun entries(log: String?): List<Pair<String, String>> =
        log.orEmpty().lineSequence()
            .map { it.split('\t') }
            .filter { it.size == 2 && it[0].isNotEmpty() }
            .map { it[0] to it[1] }
            .toList()
}
