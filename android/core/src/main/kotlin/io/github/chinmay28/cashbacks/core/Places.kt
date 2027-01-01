package io.github.chinmay28.cashbacks.core

/** A reply from the server that is not what this app expects. */
class ReplyParseException(message: String) : Exception(message)

/**
 * A store location saved on the server: the centre of a circle and its
 * radius. The phone watches for these itself.
 */
data class Place(
    val id: String,
    val label: String,
    val latitude: Double,
    val longitude: Double,
    val radiusMetres: Float,
)

object PlacesParser {
    /** The most places one phone watches; Android allows an app 100. */
    const val MAX_PLACES = 100

    /**
     * Reads GET /api/v1/places. A place the phone could not watch (no id, a
     * position off the globe, no radius) is left out, and so is anything
     * past [MAX_PLACES].
     */
    fun parse(json: String): List<Place> {
        val root = try {
            Json.parse(json)
        } catch (e: JsonException) {
            throw ReplyParseException("not JSON: ${e.message}")
        }
        val list = root as? List<*> ?: throw ReplyParseException("the places are not a list")
        val out = ArrayList<Place>()
        for (item in list) {
            val o = item as? Map<*, *> ?: continue
            val id = o["id"] as? String ?: continue
            val lat = (o["lat_e6"] as? Long ?: continue) / 1e6
            val lon = (o["lon_e6"] as? Long ?: continue) / 1e6
            val radius = (o["radius_m"] as? Long ?: continue).toFloat()
            if (id.isEmpty() || lat < -90 || lat > 90 || lon < -180 || lon > 180 || radius <= 0f) continue
            out.add(Place(id, o["label"] as? String ?: "", lat, lon, radius))
            if (out.size == MAX_PLACES) break
        }
        return out
    }
}
