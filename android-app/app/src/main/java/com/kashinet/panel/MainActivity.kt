package com.kashinet.panel

import android.annotation.SuppressLint
import android.app.Activity
import android.app.DownloadManager
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.Color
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
import android.widget.TextView
import android.widget.Toast
import androidx.activity.OnBackPressedCallback
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.GravityCompat
import androidx.drawerlayout.widget.DrawerLayout
import androidx.swiperefreshlayout.widget.SwipeRefreshLayout
import org.json.JSONObject

class MainActivity : AppCompatActivity() {

    private lateinit var drawerLayout: DrawerLayout
    private lateinit var webView: WebView
    private lateinit var swipeRefresh: SwipeRefreshLayout
    private lateinit var topBar: LinearLayout
    private lateinit var topDivider: View
    private lateinit var tvBrand: TextView
    private lateinit var tvServerHost: TextView

    private var filePathCallback: ValueCallback<Array<Uri>>? = null
    private var savedBaseUrl: String = ""
    private var navItems: List<Pair<TextView, NavEntry>> = emptyList()

    private data class NavEntry(
        val label: String,
        val subPath: String,
        val sectionId: Int,
        val resources: List<String>,
        val actions: List<String> = listOf("read", "view"),
    )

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

        drawerLayout = findViewById(R.id.drawerLayout)
        webView = findViewById(R.id.webView)
        swipeRefresh = findViewById(R.id.swipeRefresh)
        topBar = findViewById(R.id.topBar)
        topDivider = findViewById(R.id.topDivider)
        tvBrand = findViewById(R.id.tvBrand)
        tvServerHost = findViewById(R.id.tvServerHost)

        val prefs = getSharedPreferences("kashinet_prefs", Context.MODE_PRIVATE)
        savedBaseUrl = normalizeBaseUrl(prefs.getString("panel_url", "") ?: "")
        updateServerHostLabel()

        configureWebView()
        bindDrawer()

        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (drawerLayout.isDrawerOpen(GravityCompat.START)) {
                    drawerLayout.closeDrawer(GravityCompat.START)
                } else if (webView.canGoBack() && webView.url?.startsWith("file://") == false) {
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
        settings.loadWithOverviewMode = false
        settings.textZoom = 100
        settings.mixedContentMode = WebSettings.MIXED_CONTENT_ALWAYS_ALLOW
        settings.userAgentString = settings.userAgentString + " KashiNetAndroid/1.1"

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
                val current = url ?: ""
                val isLocal = current.startsWith("file://")
                if (isLocal || isLoginUrl(current)) {
                    setPanelChromeVisible(false)
                    return
                }
                if (view != null) {
                    injectMobileFitCss(view)
                    highlightActiveNav(current)
                    fetchAdminRolePermissions(view)
                }
            }

            override fun doUpdateVisitedHistory(view: WebView?, url: String?, isReload: Boolean) {
                super.doUpdateVisitedHistory(view, url, isReload)
                val current = url ?: ""
                if (current.startsWith("file://") || isLoginUrl(current)) {
                    setPanelChromeVisible(false)
                    return
                }
                if (view != null) {
                    injectMobileFitCss(view)
                    highlightActiveNav(current)
                    fetchAdminRolePermissions(view)
                }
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

    private fun bindDrawer() {
        findViewById<Button>(R.id.btnMenu).setOnClickListener {
            drawerLayout.openDrawer(GravityCompat.START)
        }
        findViewById<Button>(R.id.btnReload).setOnClickListener { webView.reload() }

        navItems = listOf(
            findViewById<TextView>(R.id.navDashboard) to NavEntry("Dashboard", "panel/", R.id.secManagement, listOf("system")),
            findViewById<TextView>(R.id.navClients) to NavEntry("Clients", "panel/clients", R.id.secManagement, listOf("users")),
            findViewById<TextView>(R.id.navInbounds) to NavEntry("Inbounds", "panel/inbounds", R.id.secManagement, listOf("inbounds")),
            findViewById<TextView>(R.id.navGroups) to NavEntry("Groups", "panel/groups", R.id.secManagement, listOf("groups")),
            findViewById<TextView>(R.id.navAdmins) to NavEntry("Admins", "panel/admins", R.id.secReseller, listOf("admins")),
            findViewById<TextView>(R.id.navRoles) to NavEntry("Admin Roles", "panel/admin-roles", R.id.secReseller, listOf("admin_roles", "roles")),
            findViewById<TextView>(R.id.navNodes) to NavEntry("Nodes", "panel/nodes", R.id.secNetwork, listOf("nodes")),
            findViewById<TextView>(R.id.navHosts) to NavEntry("Hosts", "panel/hosts", R.id.secNetwork, listOf("hosts")),
            findViewById<TextView>(R.id.navOutbounds) to NavEntry("Outbounds", "panel/outbound", R.id.secNetwork, listOf("outbounds")),
            findViewById<TextView>(R.id.navRouting) to NavEntry("Routing", "panel/routing", R.id.secNetwork, listOf("routing")),
            findViewById<TextView>(R.id.navXray) to NavEntry("Xray Configs", "panel/xray", R.id.secNetwork, listOf("cores")),
            findViewById<TextView>(R.id.navSettings) to NavEntry("Settings", "panel/settings", 0, listOf("settings")),
        )

        for ((view, entry) in navItems) {
            view.setOnClickListener {
                drawerLayout.closeDrawer(GravityCompat.START)
                navigatePanel(entry.subPath, entry.label)
            }
        }

        findViewById<TextView>(R.id.navSwitchServer).setOnClickListener {
            drawerLayout.closeDrawer(GravityCompat.START)
            openSplash("setup")
        }
    }

    private fun highlightActiveNav(currentUrl: String) {
        val path = Uri.parse(currentUrl).path ?: ""
        var matchedLabel = "KashiNet"
        for ((view, entry) in navItems) {
            val targetSuffix = "/" + entry.subPath.trimEnd('/')
            val isActive = if (entry.subPath == "panel/") {
                path.endsWith("/panel") || path.endsWith("/panel/") || path == "/"
            } else {
                path.endsWith(targetSuffix) || path.contains("$targetSuffix/")
            }
            if (isActive) {
                view.setBackgroundResource(R.drawable.bg_nav_item_active)
                view.setTextColor(Color.WHITE)
                matchedLabel = "KashiNet • ${entry.label}"
            } else {
                view.background = null
                view.setTextColor(0xFFE2E8F0.toInt())
            }
        }
        tvBrand.text = matchedLabel
    }

    private fun injectMobileFitCss(view: WebView) {
        val js = """
            (function() {
              var vp = document.querySelector('meta[name="viewport"]');
              if (!vp) {
                vp = document.createElement('meta');
                vp.name = 'viewport';
                document.head.appendChild(vp);
              }
              vp.content = 'width=device-width, initial-scale=1.0, maximum-scale=1.0, user-scalable=no';
              var id = 'kashinet-android-fit';
              var st = document.getElementById(id);
              if (!st) {
                st = document.createElement('style');
                st.id = id;
                document.head.appendChild(st);
              }
              st.textContent = [
                'html, body { max-width: 100vw !important; overflow-x: hidden !important; -webkit-text-size-adjust: 100% !important; }',
                '.ant-sidebar, .aura-nav-host, .aura-bottom-dock-wrap, .aura-bottom-dock, .aura-sidebar, .aura-mobile-bar, .ant-layout-sider { display: none !important; }',
                '.orb-main-col, .orb-outlet-wrap, .ant-layout-content { width: 100% !important; max-width: 100vw !important; margin: 0 !important; padding-bottom: 18px !important; }',
                '.orb-topbar { margin: 8px 8px 4px 8px !important; padding: 0 12px !important; height: 48px !important; }',
                '.ant-table-wrapper, .overflow-x-auto { max-width: 100% !important; overflow-x: auto !important; -webkit-overflow-scrolling: touch !important; }',
                '.ant-modal { max-width: calc(100vw - 16px) !important; margin: 8px auto !important; }'
              ].join('\n');
            })();
        """.trimIndent()
        view.evaluateJavascript(js, null)
    }

    private fun isLoginUrl(url: String?): Boolean {
        val path = Uri.parse(url ?: "").path?.lowercase() ?: return false
        return path.contains("/login")
    }

    private fun setPanelChromeVisible(visible: Boolean) {
        topBar.visibility = if (visible) View.VISIBLE else View.GONE
        topDivider.visibility = if (visible) View.VISIBLE else View.GONE
        if (!visible && drawerLayout.isDrawerOpen(GravityCompat.START)) {
            drawerLayout.closeDrawer(GravityCompat.START)
        }
        drawerLayout.setDrawerLockMode(
            if (visible) DrawerLayout.LOCK_MODE_UNLOCKED else DrawerLayout.LOCK_MODE_LOCKED_CLOSED,
        )
    }

    private fun fetchAdminRolePermissions(view: WebView) {
        val js = """
            (function() {
              try {
                var base = window.X_UI_BASE_PATH || '/';
                if (!base.endsWith('/')) base += '/';
                fetch(base + 'panel/api/admins/current', { credentials: 'include' })
                  .then(function(r) { return r.ok ? r.text() : ''; })
                  .then(function(txt) {
                    if (window.KashiNetNative && window.KashiNetNative.syncAdminRole) {
                      window.KashiNetNative.syncAdminRole(txt || '');
                    }
                  })
                  .catch(function() {
                    if (window.KashiNetNative && window.KashiNetNative.syncAdminRole) {
                      window.KashiNetNative.syncAdminRole('');
                    }
                  });
              } catch (e) {}
            })();
        """.trimIndent()
        view.evaluateJavascript(js, null)
    }

    private fun permissionValueAllowed(value: Any?): Boolean {
        return when (value) {
            is Boolean -> value
            is Number -> value.toDouble() != 0.0
            is String -> value.trim().lowercase() in setOf("true", "yes", "1", "own", "all", "2")
            is JSONObject -> permissionValueAllowed(value.opt("scope"))
            else -> false
        }
    }

    private fun applyRolePermissions(rawJson: String) {
        if (rawJson.isBlank() || isLoginUrl(webView.url)) {
            setPanelChromeVisible(false)
            return
        }
        try {
            val root = JSONObject(rawJson)
            if (!root.optBoolean("success", false)) {
                setPanelChromeVisible(false)
                return
            }
            val obj = root.optJSONObject("obj")
            if (obj == null) {
                setPanelChromeVisible(false)
                return
            }
            setPanelChromeVisible(true)
            val role = obj.optJSONObject("role")
            val isOwner = role?.optBoolean("is_owner", false) == true ||
                role?.optBoolean("ownerRole", false) == true ||
                role?.optBoolean("owner_role", false) == true

            val username = obj.optString("username", "")
            val roleName = role?.optString("name", "") ?: ""
            val host = if (savedBaseUrl.isBlank()) "" else (Uri.parse(savedBaseUrl).host ?: savedBaseUrl)
            if (username.isNotBlank()) {
                val roleLabel = if (roleName.isNotBlank()) " ($roleName)" else ""
                tvServerHost.text = "$username$roleLabel • $host"
            }

            val permsObj: JSONObject = when (val rawPerms = role?.opt("permissions") ?: obj.opt("permissions")) {
                is JSONObject -> rawPerms
                is String -> try { JSONObject(rawPerms) } catch (_: Exception) { JSONObject() }
                else -> JSONObject()
            }

            val sectionVisible = mutableMapOf(
                R.id.secManagement to false,
                R.id.secReseller to false,
                R.id.secNetwork to false,
            )

            for ((view, entry) in navItems) {
                val allowed = if (isOwner) {
                    true
                } else {
                    entry.resources.any { resKey ->
                        val resObj = permsObj.optJSONObject(resKey) ?: return@any false
                        entry.actions.any { actKey -> permissionValueAllowed(resObj.opt(actKey)) }
                    }
                }
                view.visibility = if (allowed) View.VISIBLE else View.GONE
                if (allowed && entry.sectionId != 0) {
                    sectionVisible[entry.sectionId] = true
                }
            }

            for ((secId, hasItems) in sectionVisible) {
                findViewById<TextView>(secId).visibility = if (hasItems) View.VISIBLE else View.GONE
            }
        } catch (_: Exception) {
            setPanelChromeVisible(false)
        }
    }

    private fun navigatePanel(subPath: String, label: String) {
        if (savedBaseUrl.isBlank()) {
            openSplash("setup")
            return
        }
        tvBrand.text = "KashiNet • $label"
        val base = if (savedBaseUrl.endsWith("/")) savedBaseUrl else "$savedBaseUrl/"
        webView.loadUrl(base + subPath)
    }

    private fun openSplash(mode: String) {
        topBar.visibility = View.GONE
        topDivider.visibility = View.GONE
        drawerLayout.setDrawerLockMode(DrawerLayout.LOCK_MODE_LOCKED_CLOSED)
        webView.loadUrl("file:///android_asset/splash.html?mode=$mode")
    }

    private fun normalizeBaseUrl(raw: String): String {
        var trimmed = raw.trim()
        if (trimmed.isEmpty()) return ""
        if (!trimmed.startsWith("http://") && !trimmed.startsWith("https://")) {
            trimmed = "https://$trimmed"
        }
        // Strip trailing /panel/... so drawer routes never double /panel/panel/.
        val panelIdx = trimmed.indexOf("/panel")
        if (panelIdx > 8) {
            trimmed = trimmed.substring(0, panelIdx)
        }
        return trimmed.trimEnd('/') + "/"
    }

    private fun updateServerHostLabel() {
        tvServerHost.text = if (savedBaseUrl.isBlank()) {
            "Not connected"
        } else {
            Uri.parse(savedBaseUrl).host ?: savedBaseUrl
        }
    }

    private fun saveAndOpenUrl(raw: String) {
        val normalized = normalizeBaseUrl(raw)
        savedBaseUrl = normalized
        updateServerHostLabel()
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

        @JavascriptInterface
        fun syncAdminRole(rawJson: String) {
            runOnUiThread { applyRolePermissions(rawJson) }
        }
    }
}
