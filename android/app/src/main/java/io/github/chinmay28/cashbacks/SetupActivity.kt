package io.github.chinmay28.cashbacks

import android.Manifest
import android.app.Activity
import android.appwidget.AppWidgetManager
import android.content.ComponentName
import android.content.Context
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
import io.github.chinmay28.cashbacks.core.Start
import io.github.chinmay28.cashbacks.core.WidgetText
import java.time.Instant
import java.time.ZoneId
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors

/**
 * The first screen and the app's settings: where Cashbacks keeps its data
 * (this phone, or a server at an address with a token), the widget and the
 * arrival alerts. Choosing tests the choice by asking it for a summary.
 */
class SetupActivity : Activity() {
    private val background: ExecutorService = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private lateinit var connection: Connection
    private lateinit var repository: WidgetRepository
    private lateinit var modeStatus: TextView
    private lateinit var usePhone: Button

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
        connection = Connection(this)
        repository = connection.repository()
        arrivals = connection.arrivals()
        modeStatus = findViewById(R.id.mode_status)
        usePhone = findViewById(R.id.use_phone)
        if (connection.canRunHere()) {
            usePhone.setOnClickListener { useThisPhone() }
        } else {
            usePhone.visibility = View.GONE
            findViewById<TextView>(R.id.phone_text).setText(R.string.mode_phone_unavailable)
        }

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
            startActivity(MainActivity.intent(this))
            finish()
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
        arrivalsCard.visibility = if (connection.configured()) View.VISIBLE else View.GONE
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
            connection.useServer(config)
            val outcome = afterSwitch(app)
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

    /** Switches to the engine on this phone and checks that it answers. */
    private fun useThisPhone() {
        usePhone.isEnabled = false
        save.isEnabled = false
        show(getString(R.string.mode_phone_starting), ok = true)
        val app = applicationContext
        background.execute {
            connection.usePhone()
            val outcome = afterSwitch(app)
            val message: String
            val ok = outcome is FetchResult.Ok
            message = when (outcome) {
                is FetchResult.Ok -> getString(R.string.mode_on_phone)
                is FetchResult.Failed -> getString(R.string.mode_phone_failed, outcome.message)
                null -> getString(R.string.mode_phone_failed, getString(R.string.main_engine_failed))
            }
            main.post {
                if (isDestroyed) return@post
                usePhone.isEnabled = true
                save.isEnabled = true
                show(message, ok)
                showActions()
                showArrivals()
            }
        }
    }

    /** After a change of source: the background jobs follow it, and it is asked for a summary. */
    private fun afterSwitch(app: Context): FetchResult? {
        if (arrivals.enabled) PlacesWorker.schedule(app)
        SummaryWidgetProvider.reschedule(app)
        val outcome = repository.refresh()
        SummaryWidgetProvider.redrawAll(app)
        return outcome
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

    /** The open and add-widget buttons appear once there is somewhere to read from. */
    private fun showActions() {
        val configured = connection.configured()
        modeStatus.text = when (val start = connection.start()) {
            Start.Setup -> getString(R.string.mode_none)
            Start.Phone -> getString(R.string.mode_on_phone)
            is Start.Server -> getString(R.string.mode_on_server, start.config.baseUrl)
        }
        openDashboard.visibility = if (configured) View.VISIBLE else View.GONE
        val canPin = getSystemService(AppWidgetManager::class.java).isRequestPinAppWidgetSupported
        addWidget.visibility = if (configured && canPin) View.VISIBLE else View.GONE
    }
}
