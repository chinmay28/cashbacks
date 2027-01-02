package io.github.chinmay28.cashbacks

import android.annotation.SuppressLint
import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.util.Log
import android.view.KeyEvent
import android.view.View
import android.view.WindowInsets
import android.webkit.JavascriptInterface
import android.webkit.RenderProcessGoneDetail
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.TextView
import android.window.OnBackInvokedCallback
import android.window.OnBackInvokedDispatcher
import io.github.chinmay28.cashbacks.core.Origins
import io.github.chinmay28.cashbacks.core.ServerConfig
import io.github.chinmay28.cashbacks.core.Start

/**
 * The app: the dashboard in a web view. The page comes from the engine on
 * this phone or from a server, whichever [Connection] says, and it is the
 * same page either way.
 *
 * The web view stays on the origin it was pointed at; any other link opens
 * in the browser. That is what makes it safe to hand the page its token
 * through [Bridge]: no other page is ever shown here.
 */
class MainActivity : Activity() {
    private lateinit var connection: Connection
    private lateinit var web: WebView
    private lateinit var notice: View
    private lateinit var noticeTitle: TextView
    private lateinit var noticeDetail: TextView
    private lateinit var noticeRetry: Button

    /** What the page was loaded from; null while nothing is shown. */
    private var shown: ServerConfig? = null

    /** Read by the bridge on the web view's own thread. */
    @Volatile
    private var bridgeToken = ""

    @Volatile
    private var onOrigin = false

    /** A page asked for from outside (a notification), until it is opened. */
    private var wantedPage: String? = null

    /** Set once the first screen was opened, so that backing out of it leaves the app. */
    private var sentToSetup = false
    private var failed = false

    /**
     * True while the page on screen was loaded from the web view's own
     * cache because the server did not answer. The page then shows what it
     * saved and says so, and looks for the server itself.
     */
    private var fromCache = false

    private var fileChooser: ValueCallback<Array<Uri>>? = null
    private var textToSave: String? = null
    private var backCallback: OnBackInvokedCallback? = null

    @SuppressLint("SetJavaScriptEnabled") // the dashboard is a script, and only its own origin is loaded
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)
        connection = Connection(this)
        wantedPage = intent?.getStringExtra(EXTRA_PAGE)

        notice = findViewById(R.id.notice)
        noticeTitle = findViewById(R.id.notice_title)
        noticeDetail = findViewById(R.id.notice_detail)
        noticeRetry = findViewById(R.id.notice_retry)
        noticeRetry.setOnClickListener { retry() }
        findViewById<Button>(R.id.notice_settings).setOnClickListener { openSetup() }

        // Content stops at the system bars and the keyboard, and this view is
        // the only one that makes room for them. The insets are consumed
        // here: passed on, the web view would report them to the page as
        // safe-area insets and the page would leave the same room again, an
        // empty band above the header and below the tabs.
        findViewById<View>(R.id.main_root).setOnApplyWindowInsetsListener { view, insets ->
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                val bars = insets.getInsets(
                    WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout() or WindowInsets.Type.ime(),
                )
                view.setPadding(bars.left, bars.top, bars.right, bars.bottom)
                WindowInsets.CONSUMED
            } else {
                @Suppress("DEPRECATION")
                view.setPadding(
                    insets.systemWindowInsetLeft,
                    insets.systemWindowInsetTop,
                    insets.systemWindowInsetRight,
                    insets.systemWindowInsetBottom,
                )
                @Suppress("DEPRECATION")
                insets.consumeSystemWindowInsets()
            }
        }

        web = findViewById(R.id.web)
        web.settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true
            allowFileAccess = false
            allowContentAccess = false
            mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            setSupportMultipleWindows(false)
        }
        web.setBackgroundColor(getColor(R.color.cashbacks_bg))
        web.webViewClient = OriginOnlyClient()
        web.webChromeClient = FileChooserClient()
        web.addJavascriptInterface(Bridge(), BRIDGE_NAME)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        wantedPage = intent.getStringExtra(EXTRA_PAGE)
    }

    override fun onStart() {
        super.onStart()
        connect()
    }

    override fun onResume() {
        super.onResume()
        web.onResume()
    }

    override fun onPause() {
        web.onPause()
        super.onPause()
    }

    override fun onDestroy() {
        fileChooser?.onReceiveValue(null)
        setBackCallback(false)
        web.destroy()
        super.onDestroy()
    }

    // ---- where the page comes from ----

    private fun connect() {
        when (val start = connection.start()) {
            Start.Setup -> {
                // Backing out of the first screen without choosing leaves the app.
                if (sentToSetup) finish() else openSetup()
                sentToSetup = true
            }
            is Start.Server -> show(start.config)
            Start.Phone -> {
                if (shown == null) showNotice(getString(R.string.main_starting), "", retry = false)
                EngineHost.get(this).whenReady(
                    onReady = { if (!isDestroyed && connection.start() == Start.Phone) show(it) },
                    onError = {
                        if (!isDestroyed) showNotice(getString(R.string.main_engine_failed), it.message.orEmpty(), retry = true)
                    },
                )
            }
        }
    }

    /** Shows the dashboard at [config], unless that is what is on screen already. */
    private fun show(config: ServerConfig) {
        sentToSetup = false
        val page = wantedPage
        wantedPage = null
        if (config == shown && page == null && !failed) {
            notice.visibility = View.GONE
            return
        }
        // A new source is a new page with a new history.
        if (config != shown) web.clearHistory()
        shown = config
        bridgeToken = config.token
        failed = false
        fromCache = false
        notice.visibility = View.GONE
        web.settings.cacheMode = WebSettings.LOAD_DEFAULT
        web.loadUrl(Origins.page(config.baseUrl, page))
    }

    private fun retry() {
        failed = true // so that the same address loads again
        connect()
    }

    private fun openSetup() = startActivity(Intent(this, SetupActivity::class.java))

    private fun showNotice(title: String, detail: String, retry: Boolean) {
        noticeTitle.text = title
        noticeDetail.text = detail
        noticeDetail.visibility = if (detail.isEmpty()) View.GONE else View.VISIBLE
        noticeRetry.visibility = if (retry) View.VISIBLE else View.GONE
        notice.visibility = View.VISIBLE
    }

    // ---- the page ----

    private inner class OriginOnlyClient : WebViewClient() {
        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
            val base = shown?.baseUrl ?: return true
            val url = request.url.toString()
            if (Origins.same(base, url)) return false
            // Anything else (an offer's page, a shopping portal) is for the browser.
            if (request.isForMainFrame && (request.url.scheme == "https" || request.url.scheme == "http")) {
                try {
                    startActivity(Intent(Intent.ACTION_VIEW, request.url))
                } catch (e: ActivityNotFoundException) {
                    Log.w(TAG, "nothing to open a link with")
                }
            }
            return true
        }

        override fun onPageStarted(view: WebView, url: String?, favicon: Bitmap?) {
            onOrigin = shown?.let { Origins.same(it.baseUrl, url) } == true
        }

        override fun doUpdateVisitedHistory(view: WebView, url: String?, isReload: Boolean) {
            setBackCallback(view.canGoBack())
        }

        override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
            if (!request.isForMainFrame) return
            // The server did not answer. The page it served last time is in
            // the web view's cache: show that once, and let it say that it
            // is showing saved data. The API's answers are never in that
            // cache (they are sent no-store); the page keeps its own.
            if (!fromCache && shown != null) {
                fromCache = true
                view.settings.cacheMode = WebSettings.LOAD_CACHE_ELSE_NETWORK
                view.loadUrl(Origins.page(shown!!.baseUrl, null))
                return
            }
            failed = true
            val where = shown?.baseUrl.orEmpty()
            showNotice(
                getString(R.string.main_unreachable),
                getString(R.string.main_unreachable_detail, where, error.description),
                retry = true,
            )
        }

        override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
            // The page's process was killed; this screen starts over.
            recreate()
            return true
        }
    }

    /** What the page can ask of the app. Called on the web view's own thread. */
    private inner class Bridge {
        /** The API token, for the dashboard's own page and no other. */
        @JavascriptInterface
        fun token(): String = if (onOrigin) bridgeToken else ""

        @JavascriptInterface
        fun openSetup() = runOnUiThread { this@MainActivity.openSetup() }

        /** The page reached the server again: load from the network as usual. */
        @JavascriptInterface
        fun serverBack() = runOnUiThread {
            if (!onOrigin) return@runOnUiThread
            fromCache = false
            web.settings.cacheMode = WebSettings.LOAD_DEFAULT
        }

        /** Saves [text] as a file the owner picks the place for (a web view cannot download a blob). */
        @JavascriptInterface
        fun saveFile(name: String, text: String) = runOnUiThread {
            if (!onOrigin || text.length > MAX_SAVE_CHARS) return@runOnUiThread
            textToSave = text
            val pick = Intent(Intent.ACTION_CREATE_DOCUMENT)
                .addCategory(Intent.CATEGORY_OPENABLE)
                .setType("application/json")
                .putExtra(Intent.EXTRA_TITLE, name.filter { it.isLetterOrDigit() || it in "-_." }.take(80))
            try {
                startActivityForResult(pick, REQUEST_SAVE)
            } catch (e: ActivityNotFoundException) {
                textToSave = null
            }
        }
    }

    private inner class FileChooserClient : WebChromeClient() {
        override fun onShowFileChooser(
            view: WebView,
            callback: ValueCallback<Array<Uri>>,
            params: FileChooserParams,
        ): Boolean {
            fileChooser?.onReceiveValue(null)
            fileChooser = callback
            return try {
                startActivityForResult(params.createIntent(), REQUEST_FILE)
                true
            } catch (e: ActivityNotFoundException) {
                fileChooser = null
                false
            }
        }
    }

    @Deprecated("The framework's own result callback; the app uses no androidx activity.")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        when (requestCode) {
            REQUEST_FILE -> {
                fileChooser?.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(resultCode, data))
                fileChooser = null
            }
            REQUEST_SAVE -> {
                val text = textToSave
                textToSave = null
                val uri = data?.data
                if (resultCode == RESULT_OK && uri != null && text != null) {
                    runCatching { contentResolver.openOutputStream(uri)?.use { it.write(text.toByteArray()) } }
                        .onFailure { Log.w(TAG, "could not save the file") }
                }
            }
        }
    }

    // ---- back ----

    /** Before Android 13, Back arrives as a key. */
    override fun onKeyDown(keyCode: Int, event: KeyEvent): Boolean {
        if (keyCode == KeyEvent.KEYCODE_BACK && notice.visibility != View.VISIBLE && web.canGoBack()) {
            web.goBack()
            return true
        }
        return super.onKeyDown(keyCode, event)
    }

    /** From Android 13, Back goes to the page only while it has somewhere to go back to. */
    private fun setBackCallback(wanted: Boolean) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return
        if (wanted && backCallback == null) {
            val callback = OnBackInvokedCallback { if (web.canGoBack()) web.goBack() else finish() }
            onBackInvokedDispatcher.registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, callback)
            backCallback = callback
        } else if (!wanted) {
            backCallback?.let { onBackInvokedDispatcher.unregisterOnBackInvokedCallback(it) }
            backCallback = null
        }
    }

    companion object {
        private const val TAG = "Cashbacks"
        private const val BRIDGE_NAME = "CashbacksNative"
        private const val EXTRA_PAGE = "page"
        private const val REQUEST_FILE = 1
        private const val REQUEST_SAVE = 2
        private const val MAX_SAVE_CHARS = 8 * 1024 * 1024

        /** Opens the app, on [page] ("#/advise") when one is given. */
        fun intent(context: Context, page: String? = null): Intent =
            Intent(context, MainActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
                .apply { if (page != null) putExtra(EXTRA_PAGE, page) }
    }
}
