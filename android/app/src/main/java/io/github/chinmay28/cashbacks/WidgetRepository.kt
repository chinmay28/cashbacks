package io.github.chinmay28.cashbacks

import io.github.chinmay28.cashbacks.core.Problem
import io.github.chinmay28.cashbacks.core.ServerConfig
import io.github.chinmay28.cashbacks.core.Summary
import io.github.chinmay28.cashbacks.core.SummaryParseException
import io.github.chinmay28.cashbacks.core.SummaryParser
import io.github.chinmay28.cashbacks.core.WidgetState

/**
 * What the widget knows: the server settings, the last good summary and
 * when it was fetched, and how the latest refresh went. A failed refresh
 * never throws the last good summary away; it only records the problem, so
 * the widget keeps showing the numbers with their time.
 */
class WidgetRepository(
    private val store: KeyValueStore,
    private val client: SummaryClient = SummaryClient(),
    private val clock: () -> Long = System::currentTimeMillis,
    /** Where to send requests now; by default the saved server. May block. */
    connect: (() -> ServerConfig?)? = null,
    /** Whether there is somewhere to read from, without starting anything. */
    configured: (() -> Boolean)? = null,
) {
    private val connect: () -> ServerConfig? = connect ?: ::config
    private val configured: () -> Boolean = configured ?: { config() != null }

    /** The saved server: its address and token as typed on the setup screen. */
    fun config(): ServerConfig? {
        val url = store.get(KEY_URL) ?: return null
        val token = store.get(KEY_TOKEN) ?: return null
        return (ServerConfig.parse(url, token) as? ServerConfig.Parsed.Ok)?.config
    }

    /**
     * Saves the settings. A summary kept from a different server is dropped:
     * it would be someone else's numbers.
     */
    fun saveConfig(config: ServerConfig) {
        val changes = HashMap<String, String?>()
        if (store.get(KEY_URL) != config.baseUrl) {
            changes[KEY_SUMMARY] = null
            changes[KEY_FETCHED_AT] = null
        }
        changes[KEY_URL] = config.baseUrl
        changes[KEY_TOKEN] = config.token
        changes[KEY_PROBLEM] = null
        store.put(changes)
    }

    /** Drops the kept summary, as when the app starts reading from somewhere else. */
    fun forgetSummary() = store.put(mapOf(KEY_SUMMARY to null, KEY_FETCHED_AT to null, KEY_PROBLEM to null))

    /** Asks the server and records the outcome; null when not set up. */
    fun refresh(): FetchResult? {
        val config = connect() ?: return null
        val result = client.fetch(config)
        // The settings may have changed while the request was out.
        if (connect() != config) return result
        when (result) {
            is FetchResult.Ok -> store.put(
                mapOf(KEY_SUMMARY to result.body, KEY_FETCHED_AT to clock().toString(), KEY_PROBLEM to null),
            )
            is FetchResult.Failed -> store.put(mapOf(KEY_PROBLEM to result.problem.name))
        }
        return result
    }

    fun state(): WidgetState {
        val cached: Summary? = store.get(KEY_SUMMARY)?.let {
            try {
                SummaryParser.parse(it)
            } catch (e: SummaryParseException) {
                null
            }
        }
        val problem = store.get(KEY_PROBLEM)?.let { name -> Problem.entries.firstOrNull { it.name == name } }
        return WidgetState.select(
            configured = configured(),
            cached = cached,
            fetchedAtMillis = store.get(KEY_FETCHED_AT)?.toLongOrNull(),
            problem = problem,
        )
    }

    private companion object {
        const val KEY_URL = "server_url"
        const val KEY_TOKEN = "token"
        const val KEY_SUMMARY = "summary_json"
        const val KEY_FETCHED_AT = "fetched_at"
        const val KEY_PROBLEM = "problem"
    }
}
