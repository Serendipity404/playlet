package app.playlet.playlet

import android.content.Intent
import android.net.Uri
import android.os.Build
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

class MainActivity : FlutterActivity() {
    private var verifyResult: MethodChannel.Result? = null

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "app.playlet/background")
            .setMethodCallHandler { call, result ->
                if (call.method != "downloads") {
                    result.notImplemented()
                    return@setMethodCallHandler
                }
                try {
                    val intent = Intent(this, DownloadService::class.java)
                    if (Build.VERSION.SDK_INT >= 26) startForegroundService(intent) else startService(intent)
                    result.success(null)
                } catch (_: RuntimeException) {
                    result.error("background", "系统限制后台下载，请保持应用在前台", null)
                }
            }
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "app.playlet/source_verify")
            .setMethodCallHandler { call, result ->
                if (call.method != "open") {
                    result.notImplemented()
                    return@setMethodCallHandler
                }
                val url = call.argument<String>("url") ?: ""
                if (!allowedVerifyUrl(url)) {
                    result.error("invalid_url", "仅支持打开 SupJav 官网验证页", null)
                    return@setMethodCallHandler
                }
                if (verifyResult != null) {
                    result.error("busy", "验证页已打开", null)
                    return@setMethodCallHandler
                }
                verifyResult = result
                try {
                    startActivityForResult(
                        Intent(this, SourceVerificationActivity::class.java).putExtra("url", url),
                        VERIFY_REQUEST,
                    )
                } catch (_: RuntimeException) {
                    verifyResult = null
                    result.error("webview", "无法打开官网验证页", null)
                }
            }
    }

    private fun allowedVerifyUrl(url: String): Boolean {
        val parsed = Uri.parse(url)
        return parsed.scheme == "https" && (parsed.host == "supjav.com" || parsed.host == "www.supjav.com")
    }

    @Deprecated("Deprecated in Android")
    override fun onActivityResult(
        requestCode: Int,
        resultCode: Int,
        data: Intent?,
    ) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != VERIFY_REQUEST) return
        val result = verifyResult ?: return
        verifyResult = null
        if (resultCode != RESULT_OK || data == null) {
            result.error("cancelled", "已取消官网验证", null)
            return
        }
        val cookie = data.getStringExtra("cookie") ?: ""
        if (cookie.isEmpty()) {
            result.error("no_cookie", "尚未取得验证 Cookie，请完成人机验证后重试", null)
            return
        }
        result.success(
            mapOf(
                "cookie" to cookie,
                "userAgent" to (data.getStringExtra("userAgent") ?: ""),
                "url" to (data.getStringExtra("url") ?: ""),
            ),
        )
    }

    companion object {
        private const val VERIFY_REQUEST = 4107
    }
}
