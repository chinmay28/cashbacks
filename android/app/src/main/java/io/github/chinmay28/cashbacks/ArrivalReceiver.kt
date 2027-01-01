package io.github.chinmay28.cashbacks

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import com.google.android.gms.location.Geofence
import com.google.android.gms.location.GeofencingEvent

/**
 * Woken by Android on entering a saved place. It only passes the place's
 * id to [ArrivalWorker]; the position in the event is not read.
 */
class ArrivalReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != ACTION) return
        val event = GeofencingEvent.fromIntent(intent) ?: return
        if (event.hasError() || event.geofenceTransition != Geofence.GEOFENCE_TRANSITION_ENTER) return
        for (fence in event.triggeringGeofences.orEmpty()) {
            ArrivalWorker.enqueue(context, fence.requestId)
        }
    }

    companion object {
        const val ACTION = "io.github.chinmay28.cashbacks.ARRIVED"
    }
}

/**
 * Android forgets the watched places on a restart and when the app is
 * updated, so they are handed over again.
 */
class RestartReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_BOOT_COMPLETED && intent.action != Intent.ACTION_MY_PACKAGE_REPLACED) return
        val store = PrefsStore(context)
        if (Arrivals(store, WidgetRepository(store)::config).enabled) PlacesWorker.schedule(context)
    }
}
