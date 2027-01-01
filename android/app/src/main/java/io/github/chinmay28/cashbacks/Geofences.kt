package io.github.chinmay28.cashbacks

import android.Manifest
import android.annotation.SuppressLint
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import com.google.android.gms.location.Geofence
import com.google.android.gms.location.GeofencingRequest
import com.google.android.gms.location.LocationServices
import com.google.android.gms.tasks.Tasks
import io.github.chinmay28.cashbacks.core.Place
import java.util.concurrent.ExecutionException
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException

/**
 * Hands the saved places to Android's geofencing, which watches for them
 * on the phone and wakes [ArrivalReceiver] on entering one. The app never
 * asks where the phone is.
 */
object Geofences {
    private const val TIMEOUT_SECONDS = 20L

    fun hasLocation(context: Context): Boolean = granted(context, Manifest.permission.ACCESS_FINE_LOCATION)

    /** From Android 10, watching with the app closed needs "allow all the time". */
    fun hasBackground(context: Context): Boolean =
        Build.VERSION.SDK_INT < Build.VERSION_CODES.Q || granted(context, Manifest.permission.ACCESS_BACKGROUND_LOCATION)

    fun permitted(context: Context): Boolean = hasLocation(context) && hasBackground(context)

    private fun granted(context: Context, permission: String) =
        context.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED

    /**
     * Replaces the watched places with [places]; an empty list stops the
     * watching. Blocks, so call it off the main thread. Returns null when
     * it worked, or why it did not.
     */
    @SuppressLint("MissingPermission") // checked by permitted()
    fun apply(context: Context, places: List<Place>): String? {
        val client = LocationServices.getGeofencingClient(context)
        val intent = pendingIntent(context)
        return try {
            Tasks.await(client.removeGeofences(intent), TIMEOUT_SECONDS, TimeUnit.SECONDS)
            if (places.isEmpty()) return null
            if (!permitted(context)) return context.getString(R.string.arrivals_need_permission)
            val request = GeofencingRequest.Builder()
                // Also announce a place the phone is already inside; the
                // once-a-day rule keeps that from repeating.
                .setInitialTrigger(GeofencingRequest.INITIAL_TRIGGER_ENTER)
                .addGeofences(
                    places.map {
                        Geofence.Builder()
                            .setRequestId(it.id)
                            .setCircularRegion(it.latitude, it.longitude, it.radiusMetres)
                            .setExpirationDuration(Geofence.NEVER_EXPIRE)
                            .setTransitionTypes(Geofence.GEOFENCE_TRANSITION_ENTER)
                            .build()
                    },
                )
                .build()
            Tasks.await(client.addGeofences(request, intent), TIMEOUT_SECONDS, TimeUnit.SECONDS)
            null
        } catch (e: ExecutionException) {
            // Location switched off, or no Google Play services on the phone.
            context.getString(R.string.arrivals_cannot_watch, e.cause?.message ?: e.javaClass.simpleName)
        } catch (e: TimeoutException) {
            context.getString(R.string.arrivals_cannot_watch, "timed out")
        } catch (e: InterruptedException) {
            Thread.currentThread().interrupt()
            context.getString(R.string.arrivals_cannot_watch, "interrupted")
        }
    }

    // Mutable: Android adds which place was entered to the intent.
    private fun pendingIntent(context: Context): PendingIntent = PendingIntent.getBroadcast(
        context,
        0,
        Intent(context, ArrivalReceiver::class.java).setAction(ArrivalReceiver.ACTION),
        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_MUTABLE,
    )
}
