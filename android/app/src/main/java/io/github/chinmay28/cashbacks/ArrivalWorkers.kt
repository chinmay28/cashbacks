package io.github.chinmay28.cashbacks

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.Data
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequest
import androidx.work.PeriodicWorkRequest
import androidx.work.WorkManager
import androidx.work.Worker
import androidx.work.WorkerParameters
import io.github.chinmay28.cashbacks.core.ArrivalText
import io.github.chinmay28.cashbacks.core.Problem
import java.util.concurrent.TimeUnit

private val onNetwork = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()

private fun arrivals(context: Context): Arrivals {
    val store = PrefsStore(context)
    return Arrivals(store, WidgetRepository(store)::config)
}

/**
 * Fetches the saved places and hands them to Android to watch: twice a day
 * while arrival alerts are on, after a restart, and whenever the settings
 * change. With alerts off it stops the watching.
 */
class PlacesWorker(context: Context, params: WorkerParameters) : Worker(context, params) {
    override fun doWork(): Result {
        val arrivals = arrivals(applicationContext)
        if (!arrivals.enabled) {
            Geofences.apply(applicationContext, emptyList())
            return Result.success()
        }
        val synced = arrivals.sync()
        // Watch what is held even when the fetch failed: after a restart
        // with no network, yesterday's places are better than none.
        val problem = Geofences.apply(applicationContext, arrivals.places())
        if (problem != null) arrivals.setProblem(problem)
        val unreachable = synced is Arrivals.Synced.Failed && synced.problem == Problem.UNREACHABLE
        return if (unreachable && runAttemptCount < 3) Result.retry() else Result.success()
    }

    companion object {
        private const val PERIODIC = "cashbacks-places"
        private const val ONCE = "cashbacks-places-once"

        /** Syncs now and keeps syncing; safe to call again and again. */
        fun schedule(context: Context) {
            val manager = WorkManager.getInstance(context)
            manager.enqueueUniquePeriodicWork(
                PERIODIC,
                ExistingPeriodicWorkPolicy.KEEP,
                PeriodicWorkRequest.Builder(PlacesWorker::class.java, 12, TimeUnit.HOURS).setConstraints(onNetwork).build(),
            )
            // No network constraint: it must at least re-register what is held.
            manager.enqueueUniqueWork(
                ONCE,
                ExistingWorkPolicy.REPLACE,
                OneTimeWorkRequest.Builder(PlacesWorker::class.java)
                    .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
                    .build(),
            )
        }

        /** Stops the syncing and, through one last run, the watching. */
        fun stop(context: Context) {
            val manager = WorkManager.getInstance(context)
            manager.cancelUniqueWork(PERIODIC)
            manager.enqueueUniqueWork(ONCE, ExistingWorkPolicy.REPLACE, OneTimeWorkRequest.Builder(PlacesWorker::class.java).build())
        }
    }
}

/** Asks the server which card to use at the place just reached, and says so. */
class ArrivalWorker(context: Context, params: WorkerParameters) : Worker(context, params) {
    override fun doWork(): Result {
        val placeId = inputData.getString(KEY_PLACE) ?: return Result.success()
        return when (val outcome = arrivals(applicationContext).arrived(placeId)) {
            is Arrivals.Arrived.Announce -> {
                notify(applicationContext, placeId, outcome.lines)
                Result.success()
            }
            Arrivals.Arrived.Quiet -> Result.success()
            // Worth a few tries while the owner is still walking in.
            is Arrivals.Arrived.Failed ->
                if (outcome.problem == Problem.UNREACHABLE && runAttemptCount < 3) Result.retry() else Result.success()
        }
    }

    companion object {
        private const val KEY_PLACE = "place"
        private const val CHANNEL = "arrivals"

        fun enqueue(context: Context, placeId: String) {
            val request = OneTimeWorkRequest.Builder(ArrivalWorker::class.java)
                .setConstraints(onNetwork)
                .setInputData(Data.Builder().putString(KEY_PLACE, placeId).build())
                .setBackoffCriteria(BackoffPolicy.LINEAR, 20, TimeUnit.SECONDS)
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork("cashbacks-arrival-$placeId", ExistingWorkPolicy.KEEP, request)
        }

        fun canNotify(context: Context): Boolean =
            Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
                context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED

        private fun notify(context: Context, placeId: String, lines: ArrivalText.Lines) {
            if (!canNotify(context)) return
            val manager = context.getSystemService(NotificationManager::class.java)
            manager.createNotificationChannel(
                NotificationChannel(CHANNEL, context.getString(R.string.arrivals_channel), NotificationManager.IMPORTANCE_DEFAULT)
                    .apply { description = context.getString(R.string.arrivals_channel_description) },
            )
            val builder = Notification.Builder(context, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat_card)
                .setContentTitle(lines.title)
                .setContentText(lines.body.lineSequence().firstOrNull().orEmpty())
                .setStyle(Notification.BigTextStyle().bigText(lines.body))
                .setCategory(Notification.CATEGORY_RECOMMENDATION)
                .setColor(context.getColor(R.color.cashbacks_primary))
                .setAutoCancel(true)
            // A tap opens the dashboard, where the whole stack is shown.
            WidgetRepository(PrefsStore(context)).config()?.let { config ->
                val open = Intent(Intent.ACTION_VIEW, Uri.parse(config.dashboardUrl + "#/advise"))
                builder.setContentIntent(PendingIntent.getActivity(context, 0, open, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE))
            }
            // One notification per place: a new day's replaces the old.
            manager.notify(placeId, 1, builder.build())
        }
    }
}
