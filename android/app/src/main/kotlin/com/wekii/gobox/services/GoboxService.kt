package com.wekii.gobox.services

import android.app.Service
import android.content.Intent
import android.os.Binder
import android.os.IBinder
import com.wekii.gobox.GlobalState
import com.wekii.gobox.core.Core
import com.wekii.gobox.models.VpnOptions
import com.wekii.gobox.plugins.VpnPlugin

class GoboxService : Service(), BaseServiceInterface {

    private val binder = LocalBinder()
    private val fairMemoryHelper = FairMemoryHelper("GoboxService")
    private val notificationHelper = ServiceNotificationHelper(this, "GoboxService")

    override fun onCreate() {
        super.onCreate()
        notificationHelper.registerScreenStateReceiver()

        fairMemoryHelper.register(
            context = this,
            onTrim = {
                VpnPlugin.requestGc()
                Core.purge(all = true)
            },
            onKill = { /* system will kill process; service has no extra state to save */ }
        )
    }

    inner class LocalBinder : Binder() {
        fun getService() = this@GoboxService
    }

    override suspend fun start(options: VpnOptions) = 0

    override fun stop() {
        if (!notificationHelper.stop()) return
        stopSelf()
    }

    override fun resetNotificationBuilder() {
        notificationHelper.resetNotificationBuilder()
    }

    override suspend fun startForeground() {
        notificationHelper.startForeground()
    }

    override suspend fun restoreNotification() {
        notificationHelper.restoreNotification()
    }

    override suspend fun updateNotificationTitle(profileName: String) {
        notificationHelper.updateNotificationTitle(profileName)
    }

    override suspend fun updateNotificationSpeed(profileName: String, speedInfo: String) {
        notificationHelper.updateNotificationSpeed(profileName, speedInfo)
    }

    override fun onTrimMemory(level: Int) {
        super.onTrimMemory(level)
        if (level == 10 || level == 15 || level >= 40) {
            VpnPlugin.requestGc()
            GlobalState.notifyLowMemory()
            Core.purge(all = false)
        }
    }

    override fun onBind(intent: Intent): IBinder = binder

    override fun onDestroy() {
        stop()
        notificationHelper.unregisterScreenStateReceiver()
        fairMemoryHelper.unregister(this)
        super.onDestroy()
    }
}
