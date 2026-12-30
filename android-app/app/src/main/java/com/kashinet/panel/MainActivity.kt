package com.kashinet.panel

import android.annotation.SuppressLint
import android.app.Activity
import android.app.DownloadManager
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.net.http.SslError
import android.os.Bundle
import android.os.Environment
import android.view.View
import android.webkit.CookieManager
import android.webkit.JavascriptInterface
import android.webkit.SslErrorHandler
import android.webkit.URLUtil
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.LinearLayout
import android.widget.Toast
import androidx.activity.OnBackPressedCallback
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.swiperefreshlayout.widget.SwipeRefreshLayout

class MainActivity : AppCompatActivity() {

    private lateinit var webView: WebView
    private lateinit var swipeRefresh: SwipeRefreshLayout
    private lateinit var topBar: LinearLayout
    private lateinit var bottomNav: LinearLayout

    private var filePathCallback: ValueCallback<Array<Uri>>? = null
    private var savedBaseUrl: String = ""

    private val fileChooserLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        val callback = filePathCallback ?: return@registerForActivityResult
        val uris = if (result.resultCode == Activity.RESULT_OK && result.data != null) {
            val clip = result.data?.clipData
            if (clip != null && clip.itemCount > 0) {
                Array(clip.itemCount) { i -> clip.getItemAt(i).uri }
            } else {
                result.data?.data?.let { arrayOf(it) }
            }
        } else {
            null
        }
        callback.onReceiveValue(uris)
        filePathCallback = null
    }

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)

        webView = findViewById(R.id.webView)
        swipeRefresh = findViewById(R.id.swipeRefresh)
        topBar = findViewById(R.id.topBar)
        bottomNav = findViewById(R.id.bottomNav)

        val prefs = getSharedPreferences("kashinet_prefs", Context.MODE_PRIVATE)
        savedBaseUrl = prefs.getString("panel_url", "") ?: ""

        configureWebView()
        bindButtons()

        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (webView.canGoBack() && webView.url?.startsWith("file://") == false) {
                    webView.goBack()
                } else {
                    finish()
                }
            }
        })

        val deepLinkUrl = extractDeepLinkUrl(intent)
        if (!deepLinkUrl.isNullOrBlank()) {
            saveAndOpenUrl(deepLinkUrl)
        } else {
            openSplash(mode = if (savedBaseUrl.isNotBlank()) "splash" else "setup")
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        val deepLinkUrl = extractDeepLinkUrl(intent)
        if (!deepLinkUrl.isNullOrBlank()) {
            saveAndOpenUrl(deepLinkUrl)
        }
    }

    @SuppressLint("SetJavaScriptEnabled")
    private fun configureWebView() {
        val settings = webView.settings
        settings.javaScriptEnabled = true
        settings.domStorageEnabled = true
        settings.databaseEnabled = true
        settings.allowFileAccess = true
        settings.useWideViewPort = true
        settings.loadWithOverviewMode = true
        settings.mixedContentMode = WebSettings.MIXED_CONTENT_ALWAYS_ALLOW
        settings.userAgentString = settings.userAgentString + " KashiNetAndroid/1.0"

        CookieManager.getInstance().setAcceptCookie(true)
        CookieManager.getInstance().setAcceptThirdPartyCookies(webView, true)

        webView.addJavascriptInterface(NativeBridge(), "KashiNetNative")

        swipeRefresh.setColorSchemeColors(0xFFFF2A55.toInt(), 0xFFA83AF3.toInt())
        swipeRefresh.setOnRefreshListener { webView.reload() }

        webView.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(view: WebView?, request: WebResourceRequest?): Boolean {
                val url = request?.url?.toString() ?: return false
                if (url.startsWith("kashinet://connect")) {
                    val target = Uri.parse(url).getQueryParameter("url")
                    if (!target.isNullOrBlank()) saveAndOpenUrl(target)
                    return true
                }
                return false
            }

            override fun onPageFinished(view: WebView?, url: String?) {
                swipeRefresh.isRefreshing = false
                val isLocal = url?.startsWith("file://") == true
                topBar.visibility = if (isLocal) View.GONE else View.VISIBLE
                bottomNav.visibility = if (isLocal) View.GONE else View.VISIBLE
            }

            @SuppressLint("WebViewClientOnReceivedSslError")
            override fun onReceivedSslError(view: WebView?, handler: SslErrorHandler?, error: SslError?) {
                handler?.proceed()
            }
        }

        webView.webChromeClient = object : WebChromeClient() {
            override fun onShowFileChooser(
                view: WebView?,
                callback: ValueCallback<Array<Uri>>?,
                params: FileChooserParams?,
            ): Boolean {
                filePathCallback?.onReceiveValue(null)
                filePathCallback = callback
                return try {
                    val intent = params?.createIntent() ?: Intent(Intent.ACTION_GET_CONTENT).apply {
                        type = "*/*"
                        addCategory(Intent.CATEGORY_OPENABLE)
                    }
                    fileChooserLauncher.launch(intent)
                    true
                } catch (_: Exception) {
                    filePathCallback = null
                    false
                }
            }
        }

        webView.setDownloadListener { url, userAgent, contentDisposition, mimeType, _ ->
            try {
                val request = DownloadManager.Request(Uri.parse(url)).apply {
                    setMimeType(mimeType)
                    val cookies = CookieManager.getInstance().getCookie(url)
                    if (!cookies.isNullOrBlank()) addRequestHeader("Cookie", cookies)
                    addRequestHeader("User-Agent", userAgent)
                    val fileName = URLUtil.guessFileName(url, contentDisposition, mimeType)
                    setTitle(fileName)
                    setDescription("Downloading from KashiNet Panel...")
                    setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED)
                    setDestinationInExternalPublicDir(Environment.DIRECTORY_DOWNLOADS, fileName)
                }
                val dm = getSystemService(Context.DOWNLOAD_SERVICE) as DownloadManager
                dm.enqueue(request)
                Toast.makeText(this, "Downloading...", Toast.LENGTH_SHORT).show()
            } catch (e: Exception) {
                Toast.makeText(this, "Download failed: ${e.message}", Toast.LENGTH_LONG).show()
            }
        }
    }

    private fun bindButtons() {
        findViewById<Button>(R.id.btnReload).setOnClickListener { webView.reload() }
        findViewById<Button>(R.id.btnSwitch).setOnClickListener { openSplash("setup") }

        findViewById<Button>(R.id.navHome).setOnClickListener { navigatePanel("") }
        findViewById<Button>(R.id.navClients).setOnClickListener { navigatePanel("panel/clients") }
        findViewById<Button>(R.id.navInbounds).setOnClickListener { navigatePanel("panel/inbounds") }
        findViewById<Button>(R.id.navAdmins).setOnClickListener { navigatePanel("panel/admins") }
        findViewById<Button>(R.id.navSettings).setOnClickListener { navigatePanel("panel/settings") }
    }

    private fun navigatePanel(subPath: String) {
        if (savedBaseUrl.isBlank()) {
            openSplash("setup")
            return
        }
        val base = if (savedBaseUrl.endsWith("/")) savedBaseUrl else "$savedBaseUrl/"
        webView.loadUrl(base + subPath)
    }

    private fun openSplash(mode: String) {
        topBar.visibility = View.GONE
        bottomNav.visibility = View.GONE
        webView.loadUrl("file:///android_asset/splash.html?mode=$mode")
    }

    private fun normalizeUrl(raw: String): String {
        val trimmed = raw.trim()
        val withScheme = if (trimmed.startsWith("http://") || trimmed.startsWith("https://")) {
            trimmed
        } else {
            "https://$trimmed"
        }
        return if (withScheme.endsWith("/")) withScheme else "$withScheme/"
    }

    private fun saveAndOpenUrl(raw: String) {
        val normalized = normalizeUrl(raw)
        savedBaseUrl = normalized
        getSharedPreferences("kashinet_prefs", Context.MODE_PRIVATE)
            .edit()
            .putString("panel_url", normalized)
            .apply()
        runOnUiThread {
            webView.loadUrl(normalized)
        }
    }

    private fun extractDeepLinkUrl(intent: Intent?): String? {
        val data = intent?.data ?: return null
        if (data.scheme == "kashinet" && data.host == "connect") {
            return data.getQueryParameter("url")
        }
        return null
    }

    private inner class NativeBridge {
        @JavascriptInterface
        fun getSavedUrl(): String = savedBaseUrl

        @JavascriptInterface
        fun getClipboardUrl(): String {
            val cm = getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return ""
            val text = cm.primaryClip?.getItemAt(0)?.text?.toString()?.trim() ?: return ""
            if (text.startsWith("kashinet://connect")) {
                return Uri.parse(text).getQueryParameter("url") ?: ""
            }
            if (text.startsWith("http://") || text.startsWith("https://")) {
                return text
            }
            return ""
        }

        @JavascriptInterface
        fun connect(url: String) {
            if (url.isNotBlank()) saveAndOpenUrl(url)
        }

        @JavascriptInterface
        fun openSaved() {
            if (savedBaseUrl.isNotBlank()) {
                runOnUiThread { webView.loadUrl(savedBaseUrl) }
            }
        }
    }
}
