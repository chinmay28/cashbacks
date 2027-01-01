package io.github.chinmay28.cashbacks

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.text.format.DateFormat
import android.util.SizeF
import android.view.View
import android.widget.RemoteViews
import io.github.chinmay28.cashbacks.core.WidgetLines
import io.github.chinmay28.cashbacks.core.WidgetText
import java.time.Instant
import java.time.ZoneId

/**
 * The home-screen widget (requirement S3): dollars at risk this week, the
 * next deadline, stale cards, and when the numbers are from. It draws what
 * is stored and never touches the network itself; RefreshWorker does that
 * and then calls [redrawAll].
 */
class SummaryWidgetProvider : AppWidgetProvider() {

    override fun onEnabled(context: Context) {
        RefreshWorker.schedulePeriodic(context)
    }

    override fun onDisabled(context: Context) {
        RefreshWorker.cancelPeriodic(context)
    }

    override fun onUpdate(context: Context, manager: AppWidgetManager, ids: IntArray) {
        draw(context, manager, ids, refreshing = false)
        // The periodic work goes first: while it is enqueued WorkManager
        // leaves its own components enabled, so finishing the one-off below
        // cannot cause a package change that sends another APPWIDGET_UPDATE.
        RefreshWorker.schedulePeriodic(context)
        RefreshWorker.refreshNow(context)
    }

    override fun onAppWidgetOptionsChanged(context: Context, manager: AppWidgetManager, id: Int, options: Bundle) {
        draw(context, manager, intArrayOf(id), refreshing = false)
    }

    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action == ACTION_REFRESH) {
            val manager = AppWidgetManager.getInstance(context)
            draw(context, manager, allIds(context, manager), refreshing = true)
            RefreshWorker.schedulePeriodic(context)
            RefreshWorker.refreshNow(context)
            return
        }
        super.onReceive(context, intent)
    }

    companion object {
        private const val ACTION_REFRESH = "io.github.chinmay28.cashbacks.action.REFRESH"

        /** Below this height (dp) the widget is one row and uses the compact layout. */
        private const val FULL_MIN_HEIGHT_DP = 100

        /** Redraws every widget from what is stored. */
        /** After the app starts reading from somewhere else: the hourly refresh follows, if a widget is placed. */
        fun reschedule(context: Context) {
            val manager = AppWidgetManager.getInstance(context)
            if (allIds(context, manager).isNotEmpty()) RefreshWorker.schedulePeriodic(context)
        }

        fun redrawAll(context: Context) {
            val manager = AppWidgetManager.getInstance(context)
            draw(context, manager, allIds(context, manager), refreshing = false)
        }

        private fun allIds(context: Context, manager: AppWidgetManager): IntArray =
            manager.getAppWidgetIds(ComponentName(context, SummaryWidgetProvider::class.java))

        private fun draw(context: Context, manager: AppWidgetManager, ids: IntArray, refreshing: Boolean) {
            if (ids.isEmpty()) return
            val connection = Connection(context)
            val repository = connection.repository()
            val configured = connection.configured()
            val lines = WidgetText.render(
                repository.state(),
                Instant.now(),
                ZoneId.systemDefault(),
                DateFormat.is24HourFormat(context),
            ).let { if (refreshing && configured) it.copy(status = context.getString(R.string.widget_refreshing)) else it }

            // A tap opens the app, which shows the dashboard, or its first
            // screen until it has somewhere to read from.
            val open = MainActivity.intent(context)
            val flags = PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            val openTap = PendingIntent.getActivity(context, 0, open, flags)
            val refreshTap = PendingIntent.getBroadcast(
                context,
                0,
                Intent(context, SummaryWidgetProvider::class.java).setAction(ACTION_REFRESH),
                flags,
            )

            for (id in ids) {
                val full = full(context, lines, openTap, refreshTap)
                val compact = compact(context, lines, openTap, refreshTap)
                val views = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                    // The launcher picks by the size it gives the widget.
                    RemoteViews(mapOf(SizeF(180f, 40f) to compact, SizeF(180f, FULL_MIN_HEIGHT_DP.toFloat()) to full))
                } else {
                    // Portrait height is the "max" of the two reported.
                    val height = manager.getAppWidgetOptions(id).getInt(AppWidgetManager.OPTION_APPWIDGET_MAX_HEIGHT, 0)
                    if (height in 1 until FULL_MIN_HEIGHT_DP) compact else full
                }
                manager.updateAppWidget(id, views)
            }
        }

        private fun full(context: Context, lines: WidgetLines, open: PendingIntent, refresh: PendingIntent): RemoteViews =
            RemoteViews(context.packageName, R.layout.widget_summary).apply {
                common(context, lines, open, refresh)
                setTextViewText(R.id.widget_caption, lines.caption)
                setViewVisibility(R.id.widget_next, if (lines.nextTitle != null) View.VISIBLE else View.GONE)
                setTextViewText(R.id.widget_next_title, lines.nextTitle.orEmpty())
                setTextViewText(R.id.widget_next_when, lines.nextWhen.orEmpty())
                setViewVisibility(R.id.widget_stale, if (lines.stale != null) View.VISIBLE else View.GONE)
                setTextViewText(R.id.widget_stale, lines.stale.orEmpty())
                setTextViewText(R.id.widget_status, lines.status)
                // One sentence for a screen reader, in place of the pieces.
                setContentDescription(
                    R.id.widget_root,
                    listOfNotNull(lines.headline, lines.next, lines.stale, lines.status).joinToString(". "),
                )
            }

        private fun compact(context: Context, lines: WidgetLines, open: PendingIntent, refresh: PendingIntent): RemoteViews =
            RemoteViews(context.packageName, R.layout.widget_summary_compact).apply {
                common(context, lines, open, refresh)
                setTextViewText(R.id.widget_compact_top, lines.compactTop)
                setTextViewText(R.id.widget_compact_bottom, lines.compactBottom)
                setContentDescription(R.id.widget_root, "${lines.headline}. ${lines.compactBottom}")
            }

        private fun RemoteViews.common(context: Context, lines: WidgetLines, open: PendingIntent, refresh: PendingIntent) {
            setTextViewText(R.id.widget_figure, lines.figure)
            setTextColor(
                R.id.widget_figure,
                context.getColor(if (lines.urgent) R.color.cashbacks_danger else R.color.cashbacks_text),
            )
            setOnClickPendingIntent(R.id.widget_root, open)
            setOnClickPendingIntent(R.id.widget_refresh, refresh)
        }
    }
}
