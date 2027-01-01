package io.github.chinmay28.cashbacks

import java.io.ByteArrayOutputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.SocketException
import java.util.concurrent.CopyOnWriteArrayList

/** A key-value store in a map. */
class MemoryStore : KeyValueStore {
    private val map = HashMap<String, String>()

    @Synchronized
    override fun get(key: String): String? = map[key]

    @Synchronized
    override fun put(values: Map<String, String?>) {
        for ((key, value) in values) {
            if (value == null) map.remove(key) else map[key] = value
        }
    }
}

/**
 * A few lines of HTTP/1.1 on a loopback socket, enough to stand in for the
 * cashbacks server: it records each request and answers with [reply].
 */
class FakeServer : AutoCloseable {
    data class Request(val method: String, val path: String, val headers: Map<String, String>)

    class Reply(
        val status: Int,
        val body: String,
        val headers: Map<String, String> = emptyMap(),
        /** Accept the request, then say nothing for this long. */
        val stallMillis: Long = 0,
    )

    @Volatile
    var reply: Reply = Reply(200, "{}")
    val requests = CopyOnWriteArrayList<Request>()

    @Volatile
    private var closed = false

    private val socket = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
    val url: String = "http://127.0.0.1:${socket.localPort}"

    private val thread = Thread {
        while (!socket.isClosed) {
            val client = try {
                socket.accept()
            } catch (e: SocketException) {
                break
            }
            // A connection can still be handed over while close() is under
            // way; a closed server answers nobody.
            if (closed) {
                client.close()
                break
            }
            try {
                client.use(::serve)
            } catch (e: Exception) {
                // The client went away; the test will say what it expected.
            }
        }
    }.apply {
        isDaemon = true
        start()
    }

    private fun serve(client: Socket) {
        val head = ByteArrayOutputStream()
        val input = client.getInputStream()
        // Read up to the blank line that ends the headers.
        while (!head.toString("ISO-8859-1").endsWith("\r\n\r\n")) {
            val b = input.read()
            if (b < 0) return
            head.write(b)
        }
        val lines = head.toString("ISO-8859-1").trim().split("\r\n")
        val (method, path) = lines[0].split(" ")
        val headers = lines.drop(1).associate {
            it.substringBefore(":").trim().lowercase() to it.substringAfter(":").trim()
        }
        requests.add(Request(method, path, headers))

        val r = reply
        if (r.stallMillis > 0) {
            try {
                Thread.sleep(r.stallMillis)
            } catch (e: InterruptedException) {
                return
            }
        }
        val body = r.body.toByteArray(Charsets.UTF_8)
        val out = client.getOutputStream()
        val sb = StringBuilder("HTTP/1.1 ${r.status} X\r\n")
        sb.append("Content-Type: application/json\r\nContent-Length: ${body.size}\r\nConnection: close\r\n")
        for ((k, v) in r.headers) sb.append("$k: $v\r\n")
        sb.append("\r\n")
        out.write(sb.toString().toByteArray(Charsets.ISO_8859_1))
        out.write(body)
        out.flush()
    }

    /** Stops listening. When this returns, a connection to [url] is refused. */
    override fun close() {
        closed = true
        socket.close()
        thread.interrupt()
        thread.join(5_000)
    }

    companion object {
        /** The wire contract's example. */
        const val SUMMARY = """{"today":"2027-01-10","at_risk_week_cents":12345,"items_week":4,"queue_size":9,"stale_cards":1,
 "next":{"ref":"offer:0194…","kind":"offer","title":"Example Store: ${'$'}15 back on ${'$'}75","action":"Use it","deadline":"2027-01-12","safe_by":"2027-01-10","days_left":2,"at_risk_cents":1500,"valued":true}}"""

        const val EMPTY = """{"today":"2027-01-10","at_risk_week_cents":0,"items_week":0,"queue_size":0,"stale_cards":0,"next":null}"""

        /** A loopback port with nothing listening on it. */
        fun closedPortUrl(): String {
            val port = ServerSocket(0, 1, InetAddress.getByName("127.0.0.1")).use { it.localPort }
            return "http://127.0.0.1:$port"
        }
    }
}
