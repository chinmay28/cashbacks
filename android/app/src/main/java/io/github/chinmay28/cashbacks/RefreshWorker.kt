package io.github.chinmay28.cashbacks

import android.content.Context
import androidx.work.BackoffPolicy
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.OneTimeWorkRequest
import androidx.work.PeriodicWorkRequest
import androidx.work.WorkManager
import androidx.work.Worker
import androidx.work.WorkerParameters
import io.github.chinmay28.cashbacks.core.Problem
import java.util.concurrent.TimeUnit

/**
 * Fetches the summary and redraws the widgets: hourly while a widget is on
 * the home screen, and once whenever a widget is added, the refresh target
 * is tapped or the settings are saved. Both wait for a network when there is a server to reach.
 */
class RefreshWorker(context: Context, params: WorkerParameters) : Worker(context, params) {

    override fun doWork(): Result {
        val result = Connection(applicationContext).repository().refresh()
        SummaryWidgetProvider.redrawAll(applicationContext)
        // An unreachable server is worth a few more tries (30 s, then
        // doubling); anything else waits for the next hour or the next tap.
        val unreachable = result is FetchResult.Failed && result.problem == Problem.UNREACHABLE
        return if (unreachable && runAttemptCount < MAX_RETRIES) Result.retry() else Result.success()
    }

    companion object {
        private const val PERIODIC = "cashbacks-refresh-hourly"
        private const val ONCE = "cashbacks-refresh-once"
        private const val MAX_RETRIES = 3

        /**
         * Keeps the hourly refresh going; safe to call again and again. Each
         * call brings the job's network rule up to date with where the app
         * reads from.
         */
        fun schedulePeriodic(context: Context) {
            val request = PeriodicWorkRequest.Builder(RefreshWorker::class.java, 1, TimeUnit.HOURS)
                .setConstraints(Connection(context).constraints())
                .build()
            WorkManager.getInstance(context)
                .enqueueUniquePeriodicWork(PERIODIC, ExistingPeriodicWorkPolicy.UPDATE, request)
        }

        fun cancelPeriodic(context: Context) {
            WorkManager.getInstance(context).cancelUniqueWork(PERIODIC)
        }

        /** One refresh as soon as there is a network. */
        fun refreshNow(context: Context) {
            val request = OneTimeWorkRequest.Builder(RefreshWorker::class.java)
                .setConstraints(Connection(context).constraints())
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork(ONCE, ExistingWorkPolicy.REPLACE, request)
        }
    }
}
