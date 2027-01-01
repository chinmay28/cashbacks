package io.github.chinmay28.cashbacks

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

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_setup)
        repository = WidgetRepository(PrefsStore(this))

        address = findViewById(R.id.address)
        token = findViewById(R.id.token)
        save = findViewById(R.id.save)
        result = findViewById(R.id.result)
        openDashboard = findViewById(R.id.open_dashboard)
        addWidget = findViewById(R.id.add_widget)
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
            repository.saveConfig(config)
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
            }
        }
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
