package com.fahmialfareza.sakdulur.plugin

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage

/**
 * Push notifications from the API (Firebase Cloud Messaging). With the app in the background Android shows them
 * itself (channel "notifications", the icon in the manifest) and a tap opens the app with the message's data (url,
 * id) as extras; in the foreground they arrive here and are shown the same way. The token needs no handling here:
 * the app sends its current one on every start (push_register).
 */
class PushMessagingService : FirebaseMessagingService() {
    override fun onMessageReceived(message: RemoteMessage) {
        val notification = message.notification ?: return
        Push.show(this, notification.title, notification.body, message.data["url"], message.data["id"], notification.tag)
    }

    override fun onNewToken(token: String) {}
}

object Push {
    const val CHANNEL = "notifications"
    const val EXTRA_URL = "url"
    const val EXTRA_ID = "id"

    fun ensureChannel(context: Context) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val manager = context.getSystemService(NotificationManager::class.java) ?: return
        val name = context.getString(R.string.sakdulur_notification_channel)
        manager.createNotificationChannel(NotificationChannel(CHANNEL, name, NotificationManager.IMPORTANCE_HIGH))
    }

    fun show(context: Context, title: String?, body: String?, url: String?, id: String?, tag: String?) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            return
        }
        ensureChannel(context)
        val open = context.packageManager.getLaunchIntentForPackage(context.packageName)?.apply {
            addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
            url?.let { putExtra(EXTRA_URL, it) }
            id?.let { putExtra(EXTRA_ID, it) }
        } ?: return
        val key = tag ?: id ?: url ?: ""
        val pending = PendingIntent.getActivity(
            context, key.hashCode(), open, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val notification = NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.sakdulur_notification)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setAutoCancel(true)
            .setContentIntent(pending)
            .build()
        try {
            NotificationManagerCompat.from(context).notify(key, 0, notification)
        } catch (_: SecurityException) {
            // The permission was withdrawn meanwhile.
        }
    }
}
