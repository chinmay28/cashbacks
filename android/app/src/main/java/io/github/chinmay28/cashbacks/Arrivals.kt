package io.github.chinmay28.cashbacks

import io.github.chinmay28.cashbacks.core.ArrivalLog
import io.github.chinmay28.cashbacks.core.ArrivalParser
import io.github.chinmay28.cashbacks.core.ArrivalText
import io.github.chinmay28.cashbacks.core.Place
import io.github.chinmay28.cashbacks.core.PlacesParser
import io.github.chinmay28.cashbacks.core.Problem
import io.github.chinmay28.cashbacks.core.ReplyParseException
import io.github.chinmay28.cashbacks.core.ServerConfig
import java.time.LocalDate

/**
 * Arrival alerts, without Android: whether they are on, the saved places
 * last fetched from the server, and what to say on reaching one.
 *
 * The phone's position is never read here and never sent anywhere. Android
 * tells the app which saved place was reached, and the app asks the server
 * only about that place.
 */
class Arrivals(
    private val store: KeyValueStore,
    private val config: () -> ServerConfig?,
    private val get: (url: String, token: String) -> HttpResult = { url, token -> Http.get(url, token) },
    private val today: () -> LocalDate = LocalDate::now,
) {
    var enabled: Boolean
        get() = store.get(KEY_ENABLED) == "1"
        set(on) = store.put(mapOf(KEY_ENABLED to if (on) "1" else null))

    /** The places as last fetched; empty before the first fetch. */
    fun places(): List<Place> = store.get(KEY_PLACES)?.let {
        try {
            PlacesParser.parse(it)
        } catch (e: ReplyParseException) {
            null
        }
    }.orEmpty()

    /** Why the last fetch or registration failed, or null when it worked. */
    fun problem(): String? = store.get(KEY_PROBLEM)

    fun setProblem(message: String?) = store.put(mapOf(KEY_PROBLEM to message))

    /** Forgets the places, as when the server address changes. */
    fun clear() = store.put(mapOf(KEY_PLACES to null, KEY_PROBLEM to null, KEY_LOG to null))

    sealed interface Synced {
        data class Ok(val places: List<Place>) : Synced
        data class Failed(val problem: Problem, val message: String) : Synced
    }

    /** Fetches the saved places. A failure keeps the ones already held. */
    fun sync(): Synced {
        val server = config() ?: return Synced.Failed(Problem.BAD_RESPONSE, "The server is not set up")
        return when (val result = get(server.placesUrl, server.token)) {
            is HttpResult.Failed -> {
                setProblem(result.message)
                Synced.Failed(result.problem, result.message)
            }
            is HttpResult.Ok -> try {
                val places = PlacesParser.parse(result.body)
                store.put(mapOf(KEY_PLACES to result.body, KEY_PROBLEM to null))
                Synced.Ok(places)
            } catch (e: ReplyParseException) {
                val message = "The server's reply was not a list of places (${e.message})"
                setProblem(message)
                Synced.Failed(Problem.BAD_RESPONSE, message)
            }
        }
    }

    sealed interface Arrived {
        /** Show this. It is already recorded as today's announcement. */
        data class Announce(val lines: ArrivalText.Lines) : Arrived

        /** Nothing to show: off, already announced today, or no card earns there. */
        data object Quiet : Arrived

        /** The server could not be asked; worth another try. */
        data class Failed(val problem: Problem) : Arrived
    }

    /** Called when Android reports that the saved place [placeId] was reached. */
    fun arrived(placeId: String): Arrived {
        if (!enabled) return Arrived.Quiet
        val server = config() ?: return Arrived.Quiet
        val day = today()
        if (ArrivalLog.seen(store.get(KEY_LOG), placeId, day)) return Arrived.Quiet
        val body = when (val result = get(server.placeAdviceUrl(placeId), server.token)) {
            is HttpResult.Failed -> return Arrived.Failed(result.problem)
            is HttpResult.Ok -> result.body
        }
        val lines = try {
            ArrivalText.render(ArrivalParser.parse(body))
        } catch (e: ReplyParseException) {
            return Arrived.Failed(Problem.BAD_RESPONSE)
        }
        // Recorded either way: a store where no card earns stays quiet all day.
        store.put(mapOf(KEY_LOG to ArrivalLog.record(store.get(KEY_LOG), placeId, day)))
        return if (lines == null) Arrived.Quiet else Arrived.Announce(lines)
    }

    private companion object {
        const val KEY_ENABLED = "arrivals_enabled"
        const val KEY_PLACES = "places_json"
        const val KEY_PROBLEM = "arrivals_problem"
        const val KEY_LOG = "arrivals_log"
    }
}
