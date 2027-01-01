package io.github.chinmay28.cashbacks.core

import java.net.URI

/** The two ways the app runs. */
enum class AppMode(val value: String) {
    /** Thin client: the dashboard of a cashbacks server elsewhere. */
    REMOTE("remote"),

    /** The engine (the Go server, on this phone) behind the same dashboard. */
    ON_PHONE("phone"),
    ;

    companion object {
        /** The mode a stored [value] names; null for none or an unknown one. */
        fun of(value: String?): AppMode? = entries.firstOrNull { it.value == value }
    }
}

/** Where a launch lands, before anything is shown. */
sealed interface Start {
    /** The first screen: choose the phone or a server. */
    data object Setup : Start

    /** The engine on this phone. */
    data object Phone : Start

    /** The server, in the web view. */
    data class Server(val config: ServerConfig) : Start
}

/**
 * Every decision behind the app's two modes, kept here so that it is the
 * same wherever it is asked and can be tested without Android.
 */
object ModeSwitch {
    /**
     * Where a launch goes. [server] is the saved server, if any;
     * [canRunHere] says whether the engine is in this install. A mode that
     * cannot be entered (no engine, no server saved) leads to the first
     * screen, never to a blank page. An install from before the modes
     * existed has a server and no mode, and goes on with its server.
     */
    fun start(mode: AppMode?, server: ServerConfig?, canRunHere: Boolean): Start = when (mode) {
        AppMode.ON_PHONE -> if (canRunHere) Start.Phone else Start.Setup
        AppMode.REMOTE -> if (server != null) Start.Server(server) else Start.Setup
        null -> if (server != null) Start.Server(server) else Start.Setup
    }

    /** Whether the app has somewhere to read from, without starting anything. */
    fun configured(mode: AppMode?, server: ServerConfig?, canRunHere: Boolean): Boolean =
        start(mode, server, canRunHere) != Start.Setup
}

/**
 * Same-origin checks. The web view loads only the origin it was pointed at
 * (anything else opens in the browser), so the bridge that hands the page
 * its token is only ever offered to the dashboard's own page.
 */
object Origins {
    /** Whether [url] has the scheme, host and port of [baseUrl]. */
    fun same(baseUrl: String, url: String?): Boolean {
        val a = key(baseUrl) ?: return false
        return a == key(url ?: return false)
    }

    private fun key(url: String): Triple<String, String, Int>? = try {
        val uri = URI(url)
        val scheme = uri.scheme?.lowercase()
        val host = uri.host?.removePrefix("[")?.removeSuffix("]")?.lowercase()
        if ((scheme != "http" && scheme != "https") || host.isNullOrEmpty() || uri.rawUserInfo != null) {
            null
        } else {
            Triple(scheme, host, if (uri.port > 0) uri.port else if (scheme == "https") 443 else 80)
        }
    } catch (e: Exception) {
        null
    }

    /**
     * Where the page goes for [fragment] ("#/advise", or nothing for the
     * start page). Only a fragment is accepted, so that an intent from
     * outside can never send the web view to another address.
     */
    fun page(baseUrl: String, fragment: String?): String {
        val safe = fragment?.takeIf { f -> f.startsWith("#/") && f.all { it.isLetterOrDigit() || it in "#/-_" } }
        return "$baseUrl/" + (safe ?: "")
    }
}
