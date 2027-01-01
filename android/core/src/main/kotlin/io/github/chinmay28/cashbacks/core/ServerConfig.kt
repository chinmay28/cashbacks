package io.github.chinmay28.cashbacks.core

import java.net.URI
import java.net.URISyntaxException

/**
 * Where the server is and the bearer token it expects. [baseUrl] never ends
 * in a slash.
 */
data class ServerConfig(val baseUrl: String, val token: String) {
    /** The endpoint the widget reads. */
    val summaryUrl: String get() = "$baseUrl/api/v1/summary"

    /** The saved places the phone watches for. */
    val placesUrl: String get() = "$baseUrl/api/v1/places"

    /** Which card to use at one saved place. [placeId] is a server id. */
    fun placeAdviceUrl(placeId: String): String =
        "$baseUrl/api/v1/places/${java.net.URLEncoder.encode(placeId, "UTF-8")}/advice"

    /** The dashboard: the server's root page. */
    val dashboardUrl: String get() = "$baseUrl/"

    /** Never print the token (logs, crash reports). */
    override fun toString(): String = "ServerConfig(baseUrl=$baseUrl, token=***)"

    enum class Problem {
        URL_EMPTY,
        URL_NOT_HTTP,
        URL_INVALID,
        TOKEN_EMPTY,
        TOKEN_INVALID,
    }

    sealed interface Parsed {
        data class Ok(val config: ServerConfig) : Parsed
        data class Invalid(val problem: Problem) : Parsed
    }

    companion object {
        /**
         * Validates what was typed. The address must be http or https (a
         * bare `pi.local:8080` means http, the usual case on a private
         * network), with a host and no query, fragment or user:password;
         * trailing slashes go. The token must be non-empty and free of
         * whitespace and control characters, since it travels in a header.
         */
        fun parse(url: String, token: String): Parsed {
            val typed = url.trim()
            if (typed.isEmpty()) return Parsed.Invalid(Problem.URL_EMPTY)
            val withScheme = if ("://" in typed) typed else "http://$typed"
            val uri = try {
                URI(withScheme)
            } catch (e: URISyntaxException) {
                return Parsed.Invalid(Problem.URL_INVALID)
            }
            val scheme = uri.scheme?.lowercase()
            if (scheme != "http" && scheme != "https") return Parsed.Invalid(Problem.URL_NOT_HTTP)
            val host = uri.host
            if (host.isNullOrEmpty() || uri.rawUserInfo != null || uri.rawQuery != null ||
                uri.rawFragment != null || uri.port == 0 || uri.port > 65535
            ) {
                return Parsed.Invalid(Problem.URL_INVALID)
            }
            val port = if (uri.port == -1) "" else ":${uri.port}"
            val path = (uri.rawPath ?: "").trimEnd('/')
            val base = "$scheme://${host.lowercase()}$port$path"

            val t = token.trim()
            if (t.isEmpty()) return Parsed.Invalid(Problem.TOKEN_EMPTY)
            if (t.any { it.isWhitespace() || it < ' ' || it == '\u007F' || it > '\u00FF' }) {
                return Parsed.Invalid(Problem.TOKEN_INVALID)
            }
            return Parsed.Ok(ServerConfig(base, t))
        }
    }
}
