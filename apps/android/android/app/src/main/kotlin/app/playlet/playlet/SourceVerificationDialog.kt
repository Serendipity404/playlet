package app.playlet.playlet

import android.app.Dialog
import android.content.Context
import android.os.Bundle
import android.view.ViewGroup
import android.view.Window
import android.webkit.CookieManager
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast

class SourceVerificationDialog(
    context: Context,
    private val targetUrl: String,
) : Dialog(context, android.R.style.Theme_Material_NoActionBar) {
    private var webView: WebView? = null
    var session: Map<String, String>? = null
        private set

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        requestWindowFeature(Window.FEATURE_NO_TITLE)
        val root =
            LinearLayout(context).apply {
                orientation = LinearLayout.VERTICAL
                layoutParams =
                    ViewGroup.LayoutParams(
                        ViewGroup.LayoutParams.MATCH_PARENT,
                        ViewGroup.LayoutParams.MATCH_PARENT,
                    )
            }
        val notice =
            TextView(context).apply {
                text = "在官网完成验证后，点“我已完成验证”"
                setPadding(28, 20, 28, 20)
                textSize = 15f
            }
        val done =
            Button(context).apply {
                text = "我已完成验证"
                setOnClickListener { finishWithCookies() }
            }
        val cancel =
            Button(context).apply {
                text = "取消"
                setOnClickListener { dismiss() }
            }
        val bar =
            LinearLayout(context).apply {
                orientation = LinearLayout.HORIZONTAL
                addView(notice, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
                addView(done)
                addView(cancel)
            }
        val browser =
            WebView(context).apply {
                settings.javaScriptEnabled = true
                settings.domStorageEnabled = true
                settings.cacheMode = WebSettings.LOAD_DEFAULT
                webViewClient = WebViewClient()
            }
        webView = browser
        val cookies = CookieManager.getInstance()
        cookies.setAcceptCookie(true)
        cookies.setAcceptThirdPartyCookies(browser, true)
        root.addView(bar)
        root.addView(browser, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        setContentView(root)
        window?.setLayout(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
        browser.loadUrl(targetUrl)
    }

    private fun finishWithCookies() {
        val cookies = CookieManager.getInstance()
        val merged = LinkedHashMap<String, String>()
        for (url in listOf("https://supjav.com/", "https://www.supjav.com/")) {
            val raw = cookies.getCookie(url) ?: continue
            for (part in raw.split(";")) {
                val item = part.trim()
                if (item.isEmpty()) continue
                val name = item.substringBefore("=").trim()
                if (name.isNotEmpty()) merged[name] = item
            }
        }
        val cookie = merged.values.joinToString("; ")
        if (cookie.isEmpty()) {
            Toast.makeText(context, "尚未取得验证 Cookie，请先等待官网验证完成", Toast.LENGTH_LONG).show()
            return
        }
        session =
            mapOf(
                "cookie" to cookie,
                "userAgent" to (webView?.settings?.userAgentString ?: ""),
                "url" to targetUrl,
            )
        dismiss()
    }

    fun dispose() {
        val browser = webView ?: return
        webView = null
        browser.stopLoading()
        (browser.parent as? ViewGroup)?.removeView(browser)
        browser.destroy()
    }
}
