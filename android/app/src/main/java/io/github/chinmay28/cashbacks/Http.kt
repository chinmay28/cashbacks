package io.github.chinmay28.cashbacks

import io.github.chinmay28.cashbacks.core.Problem
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URL

/** How one GET went: the body of a 200, or what kind of failure it was. */
sealed interface HttpResult {
    data class Ok(val body: String) : HttpResult

    /** [message] is for the owner to read; it never holds the token. */
    data class Failed(val problem: Problem, val message: String) : HttpResult
}

/**
 * One authorised GET, by the same rules as the summary request: a bearer
 * token, short timeouts, no redirects (a redirect would carry the token to
 * wherever it points), and a cap on how much is read.
 */
object Http {
    private const val MAX_BODY_BYTES = 1024 * 1024

    fun get(url: String, token: String, timeoutMillis: Int = 10_000): HttpResult {
        val connection = try {
            URL(url).openConnection() as HttpURLConnection
        } catch (e: Exception) {
            return HttpResult.Failed(Problem.UNREACHABLE, "Can't open the server address")
        }
        try {
            connection.requestMethod = "GET"
            connection.connectTimeout = timeoutMillis
            connection.readTimeout = timeoutMillis
            connection.instanceFollowRedirects = false
            connection.useCaches = false
            connection.setRequestProperty("Authorization", "Bearer $token")
            connection.setRequestProperty("Accept", "application/json")
            val code = connection.responseCode
            return when {
                code == HttpURLConnection.HTTP_OK -> HttpResult.Ok(read(connection.inputStream))
                code == 401 || code == 403 -> HttpResult.Failed(Problem.UNAUTHORIZED, "The server refused the token (HTTP $code)")
                code >= 500 -> HttpResult.Failed(Problem.UNREACHABLE, "The server is having trouble (HTTP $code)")
                else -> HttpResult.Failed(Problem.BAD_RESPONSE, "Unexpected reply (HTTP $code)")
            }
        } catch (e: IOException) {
            val why = e.message?.takeIf { it.isNotBlank() } ?: e.javaClass.simpleName
            return HttpResult.Failed(Problem.UNREACHABLE, "Can't reach the server ($why)")
        } catch (e: RuntimeException) {
            return HttpResult.Failed(Problem.BAD_RESPONSE, "The request could not be made (${e.javaClass.simpleName})")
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
}
