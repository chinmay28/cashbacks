package io.github.chinmay28.cashbacks

import io.github.chinmay28.cashbacks.core.Problem
import io.github.chinmay28.cashbacks.core.ServerConfig
import io.github.chinmay28.cashbacks.core.Summary
import io.github.chinmay28.cashbacks.core.SummaryParseException
import io.github.chinmay28.cashbacks.core.SummaryParser
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URL

/** How one GET /api/v1/summary went. */
sealed interface FetchResult {
    /** [body] is the JSON as sent, kept so the widget can show it later. */
    data class Ok(val summary: Summary, val body: String) : FetchResult

    /** [message] is for the setup screen; it never holds the token. */
    data class Failed(val problem: Problem, val message: String) : FetchResult
}

/**
 * The one request this app makes. Plain HttpURLConnection: a bearer token,
 * ten-second timeouts, no redirects (a redirect would carry the token to
 * wherever it points), and a cap on how much it will read.
 */
class SummaryClient(private val timeoutMillis: Int = 10_000) {

    fun fetch(config: ServerConfig): FetchResult {
        val connection = try {
            URL(config.summaryUrl).openConnection() as HttpURLConnection
        } catch (e: Exception) {
            return FetchResult.Failed(Problem.UNREACHABLE, "Can't open ${config.baseUrl}")
        }
        try {
            connection.requestMethod = "GET"
            connection.connectTimeout = timeoutMillis
            connection.readTimeout = timeoutMillis
            connection.instanceFollowRedirects = false
            connection.useCaches = false
            connection.setRequestProperty("Authorization", "Bearer ${config.token}")
            connection.setRequestProperty("Accept", "application/json")

            val code = connection.responseCode
            if (code == HttpURLConnection.HTTP_OK) {
                val body = read(connection.inputStream)
                return try {
                    FetchResult.Ok(SummaryParser.parse(body), body)
                } catch (e: SummaryParseException) {
                    FetchResult.Failed(Problem.BAD_RESPONSE, "The server's reply was not a summary (${e.message})")
                }
            }
            val said = connection.errorStream?.let { stream ->
                try {
                    SummaryParser.errorMessage(read(stream))
                } catch (e: IOException) {
                    null
                }
            }
            val detail = if (said != null) "HTTP $code: $said" else "HTTP $code"
            return when {
                code == 401 || code == 403 -> FetchResult.Failed(Problem.UNAUTHORIZED, "The server refused the token ($detail)")
                code >= 500 -> FetchResult.Failed(Problem.UNREACHABLE, "The server is having trouble ($detail)")
                code == 404 -> FetchResult.Failed(Problem.BAD_RESPONSE, "No cashbacks server at that address ($detail)")
                else -> FetchResult.Failed(Problem.BAD_RESPONSE, "Unexpected reply ($detail)")
            }
        } catch (e: IOException) {
            // The exception's text names the host at most, never the token.
            val why = e.message?.takeIf { it.isNotBlank() } ?: e.javaClass.simpleName
            return FetchResult.Failed(Problem.UNREACHABLE, "Can't reach the server ($why)")
        } catch (e: RuntimeException) {
            // HttpURLConnection throws these for a header or URL it dislikes.
            return FetchResult.Failed(Problem.BAD_RESPONSE, "The request could not be made (${e.javaClass.simpleName})")
        } finally {
            connection.disconnect()
        }
    }

    private fun read(stream: InputStream): String = stream.use {
        val out = ByteArrayOutputStream()
        val buffer = ByteArray(8192)
        while (true) {
            val n = it.read(buffer)
            if (n < 0) break
            out.write(buffer, 0, n)
            if (out.size() > MAX_BODY_BYTES) throw IOException("the reply is too large")
        }
        String(out.toByteArray(), Charsets.UTF_8)
    }

    private companion object {
        /** A summary is a few hundred bytes. */
        const val MAX_BODY_BYTES = 256 * 1024
    }
}
