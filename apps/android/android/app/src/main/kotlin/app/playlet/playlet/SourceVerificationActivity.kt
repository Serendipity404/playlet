package app.playlet.playlet

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast

class SourceVerificationActivity : Activity() {
    private lateinit var webView: WebView
    private lateinit var targetUrl: String

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        targetUrl = intent.getStringExtra("url") ?: "https://supjav.com/zh/"
        val root =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                layoutParams =
                    ViewGroup.LayoutParams(
                        ViewGroup.LayoutParams.MATCH_PARENT,
                        ViewGroup.LayoutParams.MATCH_PARENT,
                    )
            }
        val notice =
            TextView(this).apply {
                text = "完成 SupJav 官网人机验证后，点右侧“我已完成验证”"
                setPadding(28, 20, 28, 20)
                textSize = 15f
            }
        val done =
            Button(this).apply {
                text = "我已完成验证"
                setOnClickListener { finishWithCookies() }
            }
        val bar =
            LinearLayout(this).apply {
                orientation = LinearLayout.HORIZONTAL
                addView(notice, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
                addView(done)
            }
        webView =
            WebView(this).apply {
                settings.javaScriptEnabled = true
                settings.domStorageEnabled = true
                settings.cacheMode = WebSettings.LOAD_DEFAULT
                settings.mediaPlaybackRequiresUserGesture = false
                webViewClient = WebViewClient()
            }
        val cookies = CookieManager.getInstance()
        cookies.setAcceptCookie(true)
        cookies.setAcceptThirdPartyCookies(webView, true)
        root.addView(bar)
        root.addView(webView, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        setContentView(root)
        webView.loadUrl(targetUrl)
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
            Toast.makeText(this, "尚未取得验证 Cookie，请先等待官网验证完成", Toast.LENGTH_LONG).show()
            return
        }
        val result =
            Intent()
                .putExtra("cookie", cookie)
                .putExtra("userAgent", webView.settings.userAgentString ?: "")
                .putExtra("url", targetUrl)
        setResult(RESULT_OK, result)
        finish()
    }

    override fun onDestroy() {
        webView.stopLoading()
        webView.destroy()
        super.onDestroy()
    }
}
