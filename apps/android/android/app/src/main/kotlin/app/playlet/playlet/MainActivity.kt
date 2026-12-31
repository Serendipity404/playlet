package app.playlet.playlet

import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

class MainActivity : FlutterActivity() {
    private var verification: SourceVerificationDialog? = null
    private val mainHandler = Handler(Looper.getMainLooper())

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
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "app.playlet/about")
            .setMethodCallHandler { call, result ->
                if (call.method == "version") {
                    @Suppress("DEPRECATION")
                    val info = packageManager.getPackageInfo(packageName, 0)
                    result.success(info.versionName)
                } else {
                    result.notImplemented()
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
                if (verification != null) {
                    result.error("busy", "验证页已打开", null)
                    return@setMethodCallHandler
                }
                openVerification(url, result)
            }
    }

    private fun allowedVerifyUrl(url: String): Boolean {
        val parsed = Uri.parse(url)
        return parsed.scheme == "https" && (parsed.host == "supjav.com" || parsed.host == "www.supjav.com")
    }

    private fun openVerification(
        url: String,
        result: MethodChannel.Result,
    ) {
        val dialog = SourceVerificationDialog(this, url)
        verification = dialog
        var expired = false
        val timeout =
            Runnable {
                expired = true
                dialog.dismiss()
            }
        dialog.setOnDismissListener {
            mainHandler.removeCallbacks(timeout)
            verification = null
            dialog.dispose()
            val session = dialog.session
            when {
                expired -> result.error("timeout", "官网验证超时，请重新打开验证页", null)
                session == null -> result.error("cancelled", "已取消官网验证", null)
                else -> result.success(session)
            }
        }
        try {
            dialog.show()
            mainHandler.postDelayed(timeout, 10 * 60 * 1000L)
        } catch (_: RuntimeException) {
            dialog.setOnDismissListener(null)
            dialog.dismiss()
            dialog.dispose()
            verification = null
            result.error("webview", "无法打开官网验证页", null)
        }
    }

    override fun onPause() {
        verification?.dismiss()
        super.onPause()
    }
}
