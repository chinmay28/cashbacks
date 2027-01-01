package io.github.chinmay28.cashbacks

import android.Manifest
import android.app.Activity
import android.appwidget.AppWidgetManager
import android.content.ActivityNotFoundException
import android.content.ComponentName
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.format.DateFormat
import android.view.View
import android.view.inputmethod.EditorInfo
import android.widget.Button
import android.widget.EditText
import android.widget.TextView
import io.github.chinmay28.cashbacks.core.ServerConfig
import io.github.chinmay28.cashbacks.core.WidgetText
import java.time.Instant
import java.time.ZoneId
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors

/**
 * The app's one screen: the server address and token, and "Save & test",
 * which stores them and asks the server for a summary. Everything else the
 * app does happens in the widget.
 */
class SetupActivity : Activity() {
    private val background: ExecutorService = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private lateinit var repository: WidgetRepository

    private lateinit var address: EditText
    private lateinit var token: EditText
    private lateinit var save: Button
    private lateinit var result: TextView
    private lateinit var openDashboard: Button
    private lateinit var addWidget: Button
    private lateinit var arrivals: Arrivals
    private lateinit var arrivalsCard: View
    private lateinit var arrivalsStatus: TextView
    private lateinit var arrivalsToggle: Button

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_setup)
        val store = PrefsStore(this)
        repository = WidgetRepository(store)
        arrivals = Arrivals(store, repository::config)

        address = findViewById(R.id.address)
        token = findViewById(R.id.token)
        save = findViewById(R.id.save)
        result = findViewById(R.id.result)
        openDashboard = findViewById(R.id.open_dashboard)
        addWidget = findViewById(R.id.add_widget)
        arrivalsCard = findViewById(R.id.arrivals_card)
        arrivalsStatus = findViewById(R.id.arrivals_status)
        arrivalsToggle = findViewById(R.id.arrivals_toggle)
        arrivalsToggle.setOnClickListener { if (arrivals.enabled) turnArrivalsOff() else turnArrivalsOn() }
        findViewById<TextView>(R.id.version).text = BuildVersion.name(this)

        if (savedInstanceState == null) {
            repository.config()?.let {
                address.setText(it.baseUrl)
                token.setText(it.token)
            }
        }
        showActions()

        save.setOnClickListener { saveAndTest() }
        token.setOnEditorActionListener { _, action, _ ->
            if (action == EditorInfo.IME_ACTION_DONE) saveAndTest()
            false
        }
        openDashboard.setOnClickListener {
            val config = repository.config() ?: return@setOnClickListener
            try {
                startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(config.dashboardUrl)))
            } catch (e: ActivityNotFoundException) {
                show(getString(R.string.setup_no_browser), ok = false)
            }
        }
        addWidget.setOnClickListener {
            getSystemService(AppWidgetManager::class.java)
                .requestPinAppWidget(ComponentName(this, SummaryWidgetProvider::class.java), null, null)
        }
    }

    override fun onResume() {
        super.onResume()
        showArrivals()
    }

    // ---- arrival alerts ----

    /** Asks for what is missing, one step at a time, then switches on. */
    private fun turnArrivalsOn() {
        val wanted = ArrayList<String>()
        if (!Geofences.hasLocation(this)) {
            wanted += Manifest.permission.ACCESS_FINE_LOCATION
            wanted += Manifest.permission.ACCESS_COARSE_LOCATION
        }
        if (!ArrivalWorker.canNotify(this)) {
            wanted += Manifest.permission.POST_NOTIFICATIONS
        }
        when {
            wanted.isNotEmpty() -> requestPermissions(wanted.toTypedArray(), REQUEST_FOREGROUND)
            // Android wants "all the time" asked for on its own, after the rest.
            !Geofences.hasBackground(this) -> {
                arrivalsStatus.text = getString(R.string.arrivals_background_ask)
                requestPermissions(arrayOf(Manifest.permission.ACCESS_BACKGROUND_LOCATION), REQUEST_BACKGROUND)
            }
            else -> {
                arrivals.enabled = true
                PlacesWorker.schedule(applicationContext)
                showArrivals()
                // The first fetch of the places takes a moment.
                main.postDelayed({ if (!isDestroyed) showArrivals() }, 4000)
            }
        }
    }

    private fun turnArrivalsOff() {
        arrivals.enabled = false
        PlacesWorker.stop(applicationContext)
        showArrivals()
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        when (requestCode) {
            // Whatever was answered, go on only while location was allowed.
            REQUEST_FOREGROUND -> if (Geofences.hasLocation(this)) turnArrivalsOnAfterForeground() else showArrivals(denied = true)
            REQUEST_BACKGROUND -> if (Geofences.hasBackground(this)) turnArrivalsOn() else showArrivals(denied = true)
        }
    }

    /** Notifications may have been refused; the alerts still go on, with a warning. */
    private fun turnArrivalsOnAfterForeground() {
        if (!Geofences.hasBackground(this)) {
            arrivalsStatus.text = getString(R.string.arrivals_background_ask)
            requestPermissions(arrayOf(Manifest.permission.ACCESS_BACKGROUND_LOCATION), REQUEST_BACKGROUND)
        } else {
            arrivals.enabled = true
            PlacesWorker.schedule(applicationContext)
            showArrivals()
            main.postDelayed({ if (!isDestroyed) showArrivals() }, 4000)
        }
    }

    private fun showArrivals(denied: Boolean = false) {
        arrivalsCard.visibility = if (repository.config() != null) View.VISIBLE else View.GONE
        val on = arrivals.enabled
        arrivalsToggle.text = getString(if (on) R.string.arrivals_turn_off else R.string.arrivals_turn_on)
        val count = arrivals.places().size
        arrivalsStatus.text = when {
            denied || (on && !Geofences.permitted(this)) -> getString(R.string.arrivals_need_permission)
            !on -> getString(R.string.arrivals_off)
            !ArrivalWorker.canNotify(this) -> getString(R.string.arrivals_no_notifications)
            arrivals.problem() != null -> arrivals.problem()
            count == 0 -> getString(R.string.arrivals_on_none)
            else -> resources.getQuantityString(R.plurals.arrivals_on, count, count)
        }
    }

    override fun onDestroy() {
        background.shutdownNow()
        main.removeCallbacksAndMessages(null)
        super.onDestroy()
    }

    private fun saveAndTest() {
        val parsed = ServerConfig.parse(address.text.toString(), token.text.toString())
        val config = when (parsed) {
            is ServerConfig.Parsed.Ok -> parsed.config
            is ServerConfig.Parsed.Invalid -> {
                show(
                    getString(
                        when (parsed.problem) {
                            ServerConfig.Problem.URL_EMPTY -> R.string.error_url_empty
                            ServerConfig.Problem.URL_NOT_HTTP -> R.string.error_url_not_http
                            ServerConfig.Problem.URL_INVALID -> R.string.error_url_invalid
                            ServerConfig.Problem.TOKEN_EMPTY -> R.string.error_token_empty
                            ServerConfig.Problem.TOKEN_INVALID -> R.string.error_token_invalid
                        },
                    ),
                    ok = false,
                )
                return
            }
        }
        // Show the address as it was understood (scheme added, slash gone).
        address.setText(config.baseUrl)
        save.isEnabled = false
        show(getString(R.string.setup_testing), ok = true)

        val app = applicationContext
        background.execute {
            // Places kept from a different server are someone else's.
            if (repository.config()?.baseUrl != config.baseUrl) arrivals.clear()
            repository.saveConfig(config)
            if (arrivals.enabled) PlacesWorker.schedule(app)
            val outcome = repository.refresh()
            SummaryWidgetProvider.redrawAll(app)
            val message: String
            val ok: Boolean
            when (outcome) {
                is FetchResult.Ok -> {
                    val lines = WidgetText.render(
                        repository.state(),
                        Instant.now(),
                        ZoneId.systemDefault(),
                        DateFormat.is24HourFormat(app),
                    )
                    message = getString(R.string.setup_saved, lines.headline)
                    ok = true
                }
                is FetchResult.Failed -> {
                    message = getString(R.string.setup_saved_but, outcome.message)
                    ok = false
                }
                null -> {
                    message = getString(R.string.error_url_invalid)
                    ok = false
                }
            }
            main.post {
                if (isDestroyed) return@post
                save.isEnabled = true
                show(message, ok)
                showActions()
                showArrivals()
            }
        }
    }

    private companion object {
        const val REQUEST_FOREGROUND = 1
        const val REQUEST_BACKGROUND = 2
    }

    private fun show(message: String, ok: Boolean) {
        result.text = message
        result.setTextColor(getColor(if (ok) R.color.cashbacks_ok else R.color.cashbacks_danger))
        result.visibility = View.VISIBLE
    }

    /** The dashboard and add-widget buttons appear once there is a server. */
    private fun showActions() {
        val configured = repository.config() != null
        openDashboard.visibility = if (configured) View.VISIBLE else View.GONE
        val canPin = getSystemService(AppWidgetManager::class.java).isRequestPinAppWidgetSupported
        addWidget.visibility = if (configured && canPin) View.VISIBLE else View.GONE
    }
}
