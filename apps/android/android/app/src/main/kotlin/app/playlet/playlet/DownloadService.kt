package app.playlet.playlet

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.os.Build
import android.os.Handler
import android.os.Looper
import java.util.concurrent.Executors

/** Keep the same process as the FFI queue. No session or file name enters an Intent. */
class DownloadService : Service() {
    private external fun busy(): Boolean

    private val main = Handler(Looper.getMainLooper())
    private val worker = Executors.newSingleThreadExecutor()
    private var latest = 0
    private val poll =
        object : Runnable {
            override fun run() {
                val start = latest
                worker.execute {
                    val active = busy()
                    main.post {
                        if (latest == start && !worker.isShutdown) {
                            if (active) main.postDelayed(this, 2500) else stopSelf(start)
                        }
                    }
                }
            }
        }

    override fun onCreate() {
        super.onCreate()
        System.loadLibrary("playlet")
        val channel = "offline_media"
        val builder =
            if (Build.VERSION.SDK_INT >= 26) {
                getSystemService(NotificationManager::class.java).createNotificationChannel(
                    NotificationChannel(channel, "离线下载", NotificationManager.IMPORTANCE_LOW),
                )
                Notification.Builder(this, channel)
            } else {
                @Suppress("DEPRECATION")
                Notification.Builder(this)
            }
        val open =
            PendingIntent.getActivity(
                this,
                0,
                Intent(this, MainActivity::class.java)
                    .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
                PendingIntent.FLAG_IMMUTABLE,
            )
        startForeground(
            17,
            builder
                .setSmallIcon(android.R.drawable.stat_sys_download)
                .setContentTitle("Playlet 正在下载")
                .setContentText("点按返回应用管理下载队列")
                .setOngoing(true)
                .setContentIntent(open)
                .build(),
        )
    }

    override fun onStartCommand(
        intent: Intent?,
        flags: Int,
        startId: Int,
    ): Int {
        latest = startId
        main.removeCallbacks(poll)
        main.post(poll)
        return START_NOT_STICKY
    }

    override fun onTimeout(
        startId: Int,
        fgsType: Int,
    ) = stopSelf()

    override fun onBind(intent: Intent?) = null

    override fun onDestroy() {
        main.removeCallbacks(poll)
        worker.shutdown()
        super.onDestroy()
    }
}
