package com.wekii.gobox.plugins

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.TelephonyNetworkSpecifier
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.os.SystemClock
import android.telephony.SubscriptionManager
import android.telephony.TelephonyManager
import android.widget.Toast
import androidx.core.content.getSystemService
import com.wekii.gobox.GoboxApplication
import com.wekii.gobox.GlobalState
import com.wekii.gobox.R
import com.wekii.gobox.RunState
import com.wekii.gobox.core.Core
import com.wekii.gobox.extensions.awaitResult
import com.wekii.gobox.extensions.asSocketAddressText
import com.wekii.gobox.extensions.trafficSpeedInfo
import com.wekii.gobox.extensions.resolveDns
import com.wekii.gobox.models.StartForegroundParams
import com.wekii.gobox.models.VpnOptions
import com.wekii.gobox.modules.SmartAutoStop
import com.wekii.gobox.modules.SuspendModule
import com.wekii.gobox.services.BaseServiceInterface
import com.wekii.gobox.services.GoboxService
import com.wekii.gobox.services.GoboxVpnService
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import java.util.Collections
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import java.net.Inet4Address
import java.net.InetSocketAddress
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.concurrent.withLock

data object VpnPlugin {
    @Volatile
    private var goBoxService: BaseServiceInterface? = null
    @Volatile
    private var options: VpnOptions? = null

    @Volatile
    private var isBind = false
    private val isBinding = AtomicBoolean(false)

    val isConnecting: Boolean get() = isBinding.get() || goBoxService != null

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var lastStartForegroundParams: StartForegroundParams? = null
    private val uidPageNameMap = ConcurrentHashMap<Int, String>()
    private var suspendModule: SuspendModule? = null

    private const val SPEED_TICK_INTERVAL_MS = 2000L
    private const val SPEED_IDLE_POLL_INTERVAL_MS = 5000L

    private var speedTickerJob: Job? = null
    private val speedTickerLock = Any()
    private val speedWakeSignal = Channel<Unit>(Channel.CONFLATED)
    private val speedResetFlag = AtomicBoolean(false)
    private val readTrafficWarned = AtomicBoolean(false)

    private var defaultNetwork: Network? = null
    private var defaultNetworkTracked = false
    @Volatile
    private var defaultNetworkChangedAt = 0L
    @Volatile
    private var tunStartedAt = 0L
    @Volatile
    private var quickResponseAt = 0L
    private var lastDns = ""
    private var lastNetworkKey = ""
    private val networkUpdateLock = Any()

    val networks: MutableSet<Network> = Collections.newSetFromMap(ConcurrentHashMap())

    private val connectivity by lazy {
        GoboxApplication.getAppContext().getSystemService<ConnectivityManager>()
    }

    private var bindTimeoutJob: Job? = null
    private val networkCallbackRegistered = AtomicBoolean(false)

    private val connection = object : ServiceConnection {
        override fun onServiceConnected(className: ComponentName, service: IBinder) {
            bindTimeoutJob?.cancel()
            bindTimeoutJob = null
            isBind = true
            isBinding.set(false)
            goBoxService = when (service) {
                is GoboxVpnService.LocalBinder -> service.getService()
                is GoboxService.LocalBinder -> service.getService()
                else -> throw Exception("invalid binder")
            }
            handleStartService()
        }

        override fun onServiceDisconnected(arg: ComponentName) {
            isBind = false
            isBinding.set(false)
            goBoxService = null
            if (GlobalState.currentRunState == RunState.START) {
                ServicePlugin.appWarn("VpnPlugin", "Service disconnected while running")
                GlobalState.updateRunState(RunState.STOP)
                ServicePlugin.notifyVpnStartFailed()
                ServicePlugin.notifyRunStateChanged(RunState.STOP)
            }
        }
    }

    fun attach() {
        registerNetworkCallback()
        scope.launch {
            var dns = when {
                lastDns.isNotBlank() -> lastDns
                else -> getCurrentDns()
            }
            if (dns.isBlank()) {
                delay(1000)
                dns = getCurrentDns()
                if (dns.isNotBlank()) lastDns = dns
            }
            Core.setDns(dns)
        }

        if (GlobalState.currentRunState == RunState.START && goBoxService == null) {
            android.util.Log.d("VpnPlugin", "VPN is running but service connection lost, rebinding...")
            options?.let { bindService() }
        }
    }

    fun hasPhysicalNetwork(): Boolean = getActivePhysicalNetworks().isNotEmpty()

    private fun getActivePhysicalNetworks(): Set<Network> {
        val current = networks
        if (current.isNotEmpty()) return current

        val cm = connectivity ?: return emptySet()
        val isPhysical: (Network) -> Boolean = { net ->
            cm.getNetworkCapabilities(net)?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == false
        }

        val available = cm.allNetworks.filter(isPhysical).toSet()
        if (available.isNotEmpty()) return available

        return cm.activeNetwork?.takeIf(isPhysical)?.let { setOf(it) } ?: emptySet()
    }

    private fun getLanNetworks(): List<Network> {
        val cm = connectivity ?: return emptyList()
        return getActivePhysicalNetworks().filter { network ->
            cm.getNetworkCapabilities(network)?.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) == false
        }
    }

    fun getLocalIpAddresses(): List<String> = runCatching {
        getLanNetworks().flatMap { network ->
            connectivity?.getLinkProperties(network)
                ?.linkAddresses
                ?.mapNotNull { it.address }
                ?.filter { !it.isLoopbackAddress && it.hostAddress?.contains(":") == false }
                ?.mapNotNull { it.hostAddress }
                ?: emptyList()
        }
    }.getOrElse {
        android.util.Log.e("VpnPlugin", "getLocalIpAddresses error: ${it.message}")
        emptyList()
    }

    fun getLocalGateways(): List<String> = runCatching {
        getLanNetworks().flatMap { network ->
            connectivity?.getLinkProperties(network)
                ?.routes
                ?.filter { it.isDefaultRoute() }
                ?.mapNotNull { it.gateway }
                ?.filter {
                    !it.isLoopbackAddress && !it.isAnyLocalAddress &&
                        it.hostAddress?.contains(":") == false
                }
                ?.mapNotNull { it.hostAddress }
                ?: emptyList()
        }
    }.getOrElse {
        android.util.Log.e("VpnPlugin", "getLocalGateways error: ${it.message}")
        emptyList()
    }

    private val physicalTransports = listOf(
        NetworkCapabilities.TRANSPORT_ETHERNET to "Ethernet",
        NetworkCapabilities.TRANSPORT_WIFI to "Wi-Fi",
        NetworkCapabilities.TRANSPORT_CELLULAR to "Cellular",
    )

    private fun getDefaultPhysicalNetwork(): Network? {
        val cm = connectivity ?: return null
        val active = cm.activeNetwork
        val activeCaps = active?.let { cm.getNetworkCapabilities(it) }
        if (active != null && activeCaps?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == false) {
            return active
        }
        defaultNetwork?.takeIf {
            cm.getNetworkCapabilities(it)?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == false
        }?.let { return it }
        return getActivePhysicalNetworks().maxByOrNull { network ->
            val caps = cm.getNetworkCapabilities(network) ?: return@maxByOrNull -1
            val index = physicalTransports.indexOfFirst { caps.hasTransport(it.first) }
            var score = if (index < 0) 0 else physicalTransports.size - index
            if (caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)) score += 4
            if (index >= 0 && activeCaps?.hasTransport(physicalTransports[index].first) == true) score += 8
            score
        }
    }

    fun getNetworkInfo(): Map<String, Any> = runCatching {
        val cm = connectivity
        val network = getDefaultPhysicalNetwork()
        val caps = network?.let { cm?.getNetworkCapabilities(it) }
        val link = network?.let { cm?.getLinkProperties(it) }
        val addresses = link?.linkAddresses
            ?.map { it.address }
            ?.filter { !it.isLoopbackAddress && !it.isLinkLocalAddress }
            .orEmpty()
        val gateway = link?.routes
            ?.filter { it.isDefaultRoute() }
            ?.mapNotNull { it.gateway }
            ?.firstOrNull { it is Inet4Address && !it.isAnyLocalAddress }
        mapOf(
            "type" to (physicalTransports.firstOrNull { caps?.hasTransport(it.first) == true }?.second ?: ""),
            "interface" to (link?.interfaceName ?: ""),
            "ip" to ((addresses.firstOrNull { it is Inet4Address } ?: addresses.firstOrNull())?.hostAddress ?: ""),
            "gateway" to (gateway?.hostAddress ?: ""),
            "dns" to link?.dnsServers?.mapNotNull { it.hostAddress }.orEmpty(),
        )
    }.getOrElse {
        android.util.Log.e("VpnPlugin", "getNetworkInfo error: ${it.message}")
        emptyMap()
    }

    fun handleStart(options: VpnOptions): Boolean {
        onUpdateNetwork()
        if (options.enable != this.options?.enable) {
            this.goBoxService = null
        }
        this.options = options
        handleStartService()
        return true
    }

    fun requestGc() {
        scope.launch { Core.gc() }
    }

    fun onUpdateNetwork() = synchronized(networkUpdateLock) {
        val dns = getCurrentDns()
        if (dns != lastDns) {
            lastDns = dns
            Core.setDns(dns)
        }
        val key = getNetworkKey()
        if (key != lastNetworkKey) {
            lastNetworkKey = key
            Core.setNetworkKey(key)
        }
    }

    private fun getNetworkKey(): String = runCatching {
        val cm = connectivity ?: return ""
        val network = getDefaultPhysicalNetwork() ?: return ""
        val caps = cm.getNetworkCapabilities(network)
        if (caps?.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) == true) {
            val operator = getCellularOperator(caps)
            return if (operator.isEmpty()) "" else "cell:$operator"
        }
        val link = cm.getLinkProperties(network) ?: return ""
        val gateway = link.routes
            .filter { it.isDefaultRoute() }
            .mapNotNull { it.gateway }
            .firstOrNull { it is Inet4Address && !it.isAnyLocalAddress && !it.isLoopbackAddress }
            ?.hostAddress
        if (!gateway.isNullOrEmpty()) return "gw:$gateway"
        val dns = link.dnsServers.mapNotNull { it.hostAddress }.sorted()
        if (dns.isEmpty()) "" else "dns:${dns.joinToString(",")}"
    }.getOrElse {
        android.util.Log.e("VpnPlugin", "getNetworkKey error: ${it.message}")
        ""
    }

    private fun getCellularOperator(caps: NetworkCapabilities): String {
        val telephony = GoboxApplication.getAppContext().getSystemService<TelephonyManager>() ?: return ""
        val specified = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            (caps.networkSpecifier as? TelephonyNetworkSpecifier)?.subscriptionId
                ?.takeIf { it != SubscriptionManager.INVALID_SUBSCRIPTION_ID }
        } else {
            null
        }
        val subscriptionId = specified ?: SubscriptionManager.getDefaultDataSubscriptionId()
        val manager = if (subscriptionId == SubscriptionManager.INVALID_SUBSCRIPTION_ID) {
            telephony
        } else {
            telephony.createForSubscriptionId(subscriptionId)
        }
        return manager.networkOperator.orEmpty().ifEmpty { manager.simOperator.orEmpty() }
    }

    fun notifyScreenStateChanged(isOn: Boolean) {
        Core.screenStateChanged(isOn)
        ServicePlugin.notifyScreenStateChanged(isOn)
    }

    fun updateSpeedTicker(isScreenOn: Boolean) {
        if (isScreenOn) {
            onScreenWake(resetSpeed = false)
        } else {
            speedResetFlag.set(true)
            speedWakeSignal.trySend(Unit)
        }
    }

    fun isSpeedTickerActive(): Boolean = synchronized(speedTickerLock) {
        speedTickerJob?.isActive == true
    }

    fun onScreenWake(resetSpeed: Boolean = true) {
        if (resetSpeed) {
            speedResetFlag.set(true)
        }
        ensureSpeedTicker()
        speedWakeSignal.trySend(Unit)
    }

    fun getCurrentDns(): String {
        val defaultDns = getDefaultPhysicalNetwork()?.let { connectivity?.resolveDns(it) }.orEmpty()
        val dnsSet = when {
            defaultDns.isNotEmpty() -> defaultDns
            networkDnsMap.isNotEmpty() -> networkDnsMap.values.flatMap { it }
            else -> emptyList()
        }.toSet()
        return when {
            dnsSet.isNotEmpty() -> dnsSet.joinToString(",")
            else -> getAllNetworksDns()
        }
    }

    private fun getAllNetworksDns(): String {
        return runCatching {
            getActivePhysicalNetworks().flatMap { network ->
                connectivity?.resolveDns(network) ?: emptyList()
            }.filter { it.isNotBlank() }.toSet().joinToString(",")
        }.getOrElse { "" }
    }

    private val networkDnsMap = ConcurrentHashMap<Network, List<String>>()

    private val callback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            networks.add(network)
            SmartAutoStop.check()
        }

        override fun onLost(network: Network) {
            networks.remove(network)
            networkDnsMap.remove(network)
            onUpdateNetwork()
            SmartAutoStop.check()
        }

        override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) {
            val dnsList = linkProperties.dnsServers.map { it.asSocketAddressText(53) }
            networkDnsMap[network] = dnsList
            onUpdateNetwork()
        }
    }

    private val request = NetworkRequest.Builder().apply {
        addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
        addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
        addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_RESTRICTED)
    }.build()

    private val defaultNetworkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            handleDefaultNetworkChanged(network)
        }

        override fun onLost(network: Network) {
            if (network == defaultNetwork) defaultNetwork = null
        }
    }

    private fun registerNetworkCallback() {
        if (!networkCallbackRegistered.compareAndSet(false, true)) return
        runCatching {
            networks.clear()
            connectivity?.registerNetworkCallback(request, callback)
        }.onFailure {
            networkCallbackRegistered.set(false)
            android.util.Log.e("VpnPlugin", "Failed to register network callback: ${it.message}")
            return
        }
        registerDefaultNetworkCallback()
    }

    private fun registerDefaultNetworkCallback() {
        val cm = connectivity ?: return
        val handler = Handler(Looper.getMainLooper())
        defaultNetwork = null
        defaultNetworkTracked = false
        runCatching {
            when {
                Build.VERSION.SDK_INT >= Build.VERSION_CODES.S ->
                    cm.registerBestMatchingNetworkCallback(request, defaultNetworkCallback, handler)
                Build.VERSION.SDK_INT >= Build.VERSION_CODES.P ->
                    cm.requestNetwork(request, defaultNetworkCallback, handler)
                Build.VERSION.SDK_INT >= Build.VERSION_CODES.O ->
                    cm.registerDefaultNetworkCallback(defaultNetworkCallback, handler)
                else -> cm.registerDefaultNetworkCallback(defaultNetworkCallback)
            }
        }.onFailure {
            android.util.Log.e("VpnPlugin", "Failed to register default network callback: ${it.message}")
        }
    }

    private fun unRegisterNetworkCallback() {
        if (!networkCallbackRegistered.compareAndSet(true, false)) return
        runCatching {
            connectivity?.unregisterNetworkCallback(defaultNetworkCallback)
        }
        runCatching {
            connectivity?.unregisterNetworkCallback(callback)
        }.onFailure {
            android.util.Log.e("VpnPlugin", "Failed to unregister network callback: ${it.message}")
        }.also {
            networks.clear()
            networkDnsMap.clear()
            onUpdateNetwork()
        }
    }

    private fun handleDefaultNetworkChanged(network: Network) {
        val changed = defaultNetworkTracked && network != defaultNetwork
        defaultNetwork = network
        defaultNetworkTracked = true
        onUpdateNetwork()
        if (!changed) return

        defaultNetworkChangedAt = SystemClock.elapsedRealtime()
        ServicePlugin.notifyNetworkChanged()
        SmartAutoStop.check(defaultChanged = true)
    }

    fun handleQuickResponse() {
        if (GlobalState.currentRunState != RunState.START) return
        if (defaultNetworkChangedAt <= maxOf(tunStartedAt, quickResponseAt)) return
        quickResponseAt = SystemClock.elapsedRealtime()
        android.util.Log.d("VpnPlugin", "Quick Response: Default network changed")
        scope.launch { Core.onNetworkChanged() }
    }

    fun requestSmartAutoStopCheck() = SmartAutoStop.check()

    private suspend fun startForeground() {
        val shouldUpdate = GlobalState.runLock.withLock {
            GlobalState.currentRunState == RunState.START || GlobalState.isSmartStopped
        }
        if (!shouldUpdate) return

        try {
            goBoxService?.startForeground()
        } catch (e: Exception) {
            android.util.Log.e("VpnPlugin", "startForeground error: ${e.message}")
        }
        ensureSpeedTicker()
    }

    fun updateNotificationIcon() {
        scope.launch {
            runCatching {
                val context = GoboxApplication.getAppContext()
                val notificationManager = context.getSystemService(android.app.NotificationManager::class.java)
                notificationManager?.cancel(GlobalState.NOTIFICATION_ID)
                goBoxService?.resetNotificationBuilder()
                goBoxService?.startForeground()
            }.onFailure {
                android.util.Log.e("VpnPlugin", "updateNotificationIcon error: ${it.message}")
            }
        }
    }

    private fun readCurrentSpeedInfo(): String {
        val trafficPair = LongArray(2)
        return if (Core.readTraffic(trafficPair)) {
            readTrafficWarned.set(false)
            trafficSpeedInfo(trafficPair[0], trafficPair[1])
        } else {
            if (readTrafficWarned.compareAndSet(false, true)) {
                android.util.Log.w("VpnPlugin", "Core.readTraffic returned false")
            }
            "0.00B↑ 0.00B↓"
        }
    }

    /**
     * Synchronizes notification title and live-speed mode idempotently from Dart or native start paths.
     */
    fun syncNotification(title: String, enableSpeed: Boolean) {
        val normalizedTitle = title.trim().ifEmpty { GlobalState.currentProfileName }
        if (normalizedTitle.isNotEmpty()) {
            GlobalState.currentProfileName = normalizedTitle
        }
        GlobalState.isSpeedNotificationEnabled = enableSpeed
        if (enableSpeed) {
            val resolvedTitle = normalizedTitle.ifEmpty {
                GoboxApplication.getAppContext().getString(R.string.core_connected)
            }
            updateNotificationSpeed(resolvedTitle, readCurrentSpeedInfo())
            ensureSpeedTicker()
        } else {
            stopSpeedTicker()
            if (normalizedTitle.isNotEmpty()) {
                updateNotificationTitle(normalizedTitle)
            } else {
                restoreNotification()
            }
        }
    }

    private fun isInteractive(): Boolean =
        GoboxApplication.getAppContext().getSystemService<PowerManager>()?.isInteractive != false

    private fun ensureSpeedTicker() {
        synchronized(speedTickerLock) {
            if (!GlobalState.isSpeedNotificationEnabled) return
            if (GlobalState.currentRunState != RunState.START) return
            if (speedTickerJob?.isActive == true) return
            speedTickerJob = scope.launch {
                val trafficPair = LongArray(2)
                var lastUp = -1L
                var lastDown = -1L
                var lastProfile = ""
                var wasInteractive = isInteractive()
                while (isActive) {
                    if (!GlobalState.isSpeedNotificationEnabled ||
                        GlobalState.currentRunState == RunState.STOP
                    ) {
                        break
                    }
                    if (!isInteractive()) {
                        wasInteractive = false
                        speedResetFlag.set(true)
                        // Pause traffic/notify while screen is off without exiting the loop so dropped
                        // or deferred screen-on broadcasts can never leave the ticker permanently dead.
                        withTimeoutOrNull(SPEED_IDLE_POLL_INTERVAL_MS) {
                            speedWakeSignal.receive()
                        }
                        continue
                    }
                    if (!wasInteractive || speedResetFlag.compareAndSet(true, false)) {
                        wasInteractive = true
                        lastUp = -1L
                        lastDown = -1L
                        lastProfile = ""
                    }
                    if (GlobalState.currentRunState == RunState.START && goBoxService != null) {
                        if (Core.readTraffic(trafficPair)) {
                            readTrafficWarned.set(false)
                            val up = trafficPair[0]
                            val down = trafficPair[1]
                            val profileName = GlobalState.currentProfileName
                            if (up != lastUp || down != lastDown || profileName != lastProfile) {
                                lastUp = up
                                lastDown = down
                                lastProfile = profileName
                                applyNotificationSpeed(profileName, trafficSpeedInfo(up, down))
                            }
                        } else if (readTrafficWarned.compareAndSet(false, true)) {
                            android.util.Log.w("VpnPlugin", "Core.readTraffic returned false in ticker")
                        }
                    }
                    withTimeoutOrNull(SPEED_TICK_INTERVAL_MS) {
                        speedWakeSignal.receive()
                    }
                }
            }
        }
    }

    private fun stopSpeedTicker() {
        synchronized(speedTickerLock) {
            speedTickerJob?.cancel()
            speedTickerJob = null
        }
    }

    private suspend fun applyNotificationSpeed(profileName: String, speedInfo: String) {
        runCatching {
            goBoxService?.updateNotificationSpeed(profileName, speedInfo)
        }.onFailure {
            android.util.Log.e("VpnPlugin", "updateNotificationSpeed error: ${it.message}")
        }
    }

    private fun dispatchNotificationUpdate(
        label: String,
        block: suspend (BaseServiceInterface) -> Unit
    ) {
        // Dispatchers.Main.immediate enters Mutex queues synchronously on the platform thread so
        // rapid toggle transitions preserve FIFO call order.
        scope.launch(Dispatchers.Main.immediate) {
            runCatching {
                goBoxService?.let { block(it) }
            }.onFailure {
                android.util.Log.e("VpnPlugin", "$label error: ${it.message}")
            }
        }
    }

    private fun updateNotificationTitle(profileName: String) {
        dispatchNotificationUpdate("updateNotificationTitle") {
            it.updateNotificationTitle(profileName)
        }
    }

    private fun updateNotificationSpeed(profileName: String, speedInfo: String) {
        dispatchNotificationUpdate("updateNotificationSpeed") {
            it.updateNotificationSpeed(profileName, speedInfo)
        }
    }

    private fun restoreNotification() {
        GlobalState.isSpeedNotificationEnabled = false
        stopSpeedTicker()
        dispatchNotificationUpdate("restoreNotification") {
            it.restoreNotification()
        }
    }

    fun setHighPriorityNotification(enabled: Boolean) {
        GlobalState.isNotificationHighPriority = enabled
        goBoxService?.resetNotificationBuilder()
        if (GlobalState.currentRunState == RunState.START) {
            scope.launch {
                startForeground()
            }
        }
    }

    fun getStatus(): Boolean {
        return GlobalState.runLock.withLock {
            GlobalState.currentRunState == RunState.START && goBoxService != null
        }
    }

    private fun handleStartService() {
        if (GlobalState.isCurrentlyStopping()) {
            android.util.Log.w("VpnPlugin", "VPN is in stopping state, delay start request")
            scope.launch {
                repeat(10) {
                    delay(100)
                    if (!GlobalState.isCurrentlyStopping()) {
                        handleStartService()
                        return@launch
                    }
                }
                GlobalState.updateRunState(RunState.STOP)
                ServicePlugin.notifyVpnStartFailed()
            }
            return
        }
        if (goBoxService == null) {
            bindService()
            return
        }

        scope.launch {
            try {
                val currentOptions = options
                var wasSmartStopped = false
                val startAllowed = GlobalState.runLock.withLock {
                    if (GlobalState.currentRunState == RunState.START) {
                        android.util.Log.d("VpnPlugin", "Service already running, refreshing notification")
                        scope.launch { startForeground() }
                        return@withLock false
                    }
                    if (currentOptions == null) {
                        ServicePlugin.appError("VpnPlugin", "Start failed, no options")
                        GlobalState.updateRunState(RunState.STOP)
                        return@withLock false
                    }
                    wasSmartStopped = GlobalState.isSmartStopped
                    GlobalState.isSmartStopped = false
                    GlobalState.smartStopOverride = wasSmartStopped
                    GlobalState.updateRunState(RunState.START)
                    lastStartForegroundParams = null
                    true
                }

                if (!startAllowed || currentOptions == null) return@launch

                val started = performStartCore(
                    currentOptions,
                    retry = true,
                    notifyOnFailure = true,
                )
                if (!started) return@launch
                requestSmartAutoStopCheck()
                if (wasSmartStopped) {
                    ServicePlugin.notifyNetworkChanged()
                }
            } catch (e: Exception) {
                ServicePlugin.appError("VpnPlugin", "Start failed: ${e.message}")
                GlobalState.updateRunState(RunState.STOP)
            }
        }
    }

    private suspend fun performStartCore(
        currentOptions: VpnOptions,
        retry: Boolean,
        notifyOnFailure: Boolean,
    ): Boolean {
        resumeCore()
        var fd: Int? = 0
        try {
            fd = goBoxService?.start(currentOptions)
        } catch (e: Exception) {
            android.util.Log.e("VpnPlugin", "First start attempt failed: ${e.message}")
        }

        if (currentOptions.enable && (fd == null || fd <= 0)) {
            val prepareIntent = runCatching {
                android.net.VpnService.prepare(GoboxApplication.getAppContext())
            }.getOrNull()
            if (prepareIntent != null) {
                var wasBound = false
                val shouldHandle = GlobalState.runLock.withLock {
                    if (GlobalState.currentRunState != RunState.START) {
                        false
                    } else {
                        GlobalState.updateRunState(RunState.STOP)
                        wasBound = isBind
                        isBind = false
                        goBoxService = null
                        true
                    }
                }
                if (wasBound) {
                    runCatching {
                        GoboxApplication.getAppContext().unbindService(connection)
                    }.onFailure {
                        android.util.Log.e("VpnPlugin", "unbindService error: ${it.message}")
                    }
                }
                if (!shouldHandle) return false
                val appPlugin = if (notifyOnFailure) GlobalState.getCurrentAppPlugin() else null
                if (appPlugin != null) {
                    withContext(Dispatchers.Main) {
                        appPlugin.requestVpnPermission {
                            val granted = runCatching {
                                android.net.VpnService.prepare(GoboxApplication.getAppContext())
                            }.getOrNull() == null
                            if (granted) handleStartService() else ServicePlugin.notifyVpnStartFailed()
                        }
                    }
                    return false
                }
                ServicePlugin.appWarn("VpnPlugin", "VPN permission required")
                if (notifyOnFailure) {
                    ServicePlugin.notifyVpnStartFailed()
                }
                return false
            }
        }

        if (fd == null || (currentOptions.enable && fd <= 0)) {
            if (retry) {
                android.util.Log.w("VpnPlugin", "VPN establish failed, retrying...")
                delay(300)
                try {
                    fd = goBoxService?.start(currentOptions)
                } catch (e: Exception) {
                    android.util.Log.e("VpnPlugin", "Retry start failed: ${e.message}")
                }
            }
        }

        if (fd == null || (currentOptions.enable && fd <= 0)) {
            ServicePlugin.appError("VpnPlugin", "Establish VPN failed after retry")
            GlobalState.runLock.withLock { GlobalState.updateRunState(RunState.STOP) }
            if (notifyOnFailure) {
                ServicePlugin.notifyVpnStartFailed()
            }
            return false
        }

        val canStart = GlobalState.runLock.withLock {
            if (GlobalState.currentRunState != RunState.START) {
                goBoxService?.stop()
                false
            } else true
        }
        if (!canStart) return false

        tunStartedAt = SystemClock.elapsedRealtime()
        val tunStarted = com.wekii.gobox.core.Core.startTun(
            fd = fd ?: 0,
            protect = this@VpnPlugin::protect,
            resolverProcess = this@VpnPlugin::resolverProcess,
        )
        if (!tunStarted) {
            ServicePlugin.appError("VpnPlugin", "Start TUN failed")
            GlobalState.runLock.withLock { GlobalState.updateRunState(RunState.STOP) }
            if (notifyOnFailure) {
                ServicePlugin.notifyVpnStartFailed()
            }
            return false
        }

        val started = GlobalState.runLock.withLock {
            if (GlobalState.currentRunState != RunState.START) {
                Core.stopTun()
                return@withLock false
            }
            scope.launch {
                startForeground()
                startStickyService()
            }
            Core.screenStateChanged(isInteractive())
            if (currentOptions.dozeSuspend) {
                suspendModule?.uninstall()
                suspendModule = SuspendModule(GoboxApplication.getAppContext())
                suspendModule?.install()
            }
            true
        }
        onUpdateNetwork()
        if (started) ServicePlugin.notifyRunStateChanged(RunState.START)
        return started
    }

    private fun startStickyService() {
        GlobalState.runLock.withLock {
            if (GlobalState.currentRunState != RunState.START) return
            if (goBoxService !is GoboxVpnService) return
            val context = GoboxApplication.getAppContext()
            runCatching {
                context.startService(Intent(context, GoboxVpnService::class.java))
            }.onFailure {
                android.util.Log.w("VpnPlugin", "startService error: ${it.message}")
            }
        }
    }

    private fun protect(fd: Int): Boolean {
        var retries = 0
        while (retries < 5) {
            val success = runCatching {
                (goBoxService as? GoboxVpnService)?.protect(fd) == true
            }.getOrDefault(false)
            
            if (success) return true
            
            retries++
            if (retries < 5) {
                Thread.sleep(60)
            }
        }
        android.util.Log.e("VpnPlugin", "protect failed for fd $fd after retries")
        return false
    }

    private fun resolverProcess(
        protocol: Int,
        source: InetSocketAddress,
        target: InetSocketAddress,
        uid: Int,
    ): String = runCatching {
        val nextUid = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            connectivity?.getConnectionOwnerUid(protocol, source, target) ?: -1
        } else {
            uid
        }
        if (nextUid == -1) {
            return@runCatching ""
        }
        uidPageNameMap.getOrPut(nextUid) {
            GoboxApplication.getAppContext().packageManager?.getPackagesForUid(nextUid)
                ?.firstOrNull() ?: ""
        }
    }.getOrElse {
        android.util.Log.e("VpnPlugin", "resolverProcess error: ${it.message}")
        ""
    }

    fun handleStop(force: Boolean = false) {
        val serviceRef: BaseServiceInterface?
        val wasBound: Boolean
        val shouldForceStop: Boolean
        GlobalState.runLock.withLock {
            if (!force && GlobalState.currentRunState == RunState.STOP) return
            GlobalState.isSmartStopped = false
            GlobalState.smartStopOverride = false
            GlobalState.updateIsStopping(true)
            GlobalState.updateRunState(RunState.STOP)
            if (!force) {
                ServicePlugin.notifyRunStateChanged(RunState.STOP)
            }
            serviceRef = goBoxService
            wasBound = isBind
            shouldForceStop = force || goBoxService == null
        }

        stopSpeedTicker()
        GlobalState.isSpeedNotificationEnabled = false
        GlobalState.currentProfileName = ""
        suspendModule?.uninstall()
        suspendModule = null
        Core.stopTun()
        serviceRef?.stop()

        runCatching {
            if (wasBound) {
                GoboxApplication.getAppContext().unbindService(connection)
                isBind = false
            }
            goBoxService = null
        }.onFailure {
            android.util.Log.e("VpnPlugin", "unbindService error: ${it.message}")
        }

        val context = GoboxApplication.getAppContext()
        if (shouldForceStop) {
            context.stopService(Intent(context, GoboxVpnService::class.java))
            context.stopService(Intent(context, GoboxService::class.java))
        }

        runCatching {
            context.getSystemService<android.app.NotificationManager>()
                ?.cancel(GlobalState.NOTIFICATION_ID)
        }.onFailure {
            android.util.Log.e("VpnPlugin", "cancel notification error: ${it.message}")
        }

        scope.launch {
            delay(300)
            GlobalState.updateIsStopping(false)
            delay(200)
            withContext(Dispatchers.Main) {
                releaseIdleNetworkCallback()
            }
        }
    }

    private fun releaseIdleNetworkCallback() {
        if (GlobalState.flutterEngine != null) return
        if (GlobalState.currentRunState != RunState.STOP || GlobalState.isSmartStopped) return
        unRegisterNetworkCallback()
    }

    fun handleSmartStop() {
        GlobalState.runLock.withLock {
            if (GlobalState.currentRunState == RunState.STOP) return
            GlobalState.updateRunState(RunState.STOP)
            GlobalState.isSmartStopped = true
        }
        stopSpeedTicker()
        suspendModule?.uninstall()
        suspendModule = null
        Core.stopTun()
        Core.suspended(true)
        goBoxService?.resetNotificationBuilder()
        scope.launch {
            startForeground()
        }
        scope.launch(Dispatchers.Main) {
            Toast.makeText(GoboxApplication.getAppContext(), "Gobox Suspended", Toast.LENGTH_SHORT).show()
        }
        ServicePlugin.notifyNetworkChanged()
    }

    fun handleSmartResume(options: VpnOptions): Boolean {
        scope.launch {
            val startAllowed = GlobalState.runLock.withLock {
                if (GlobalState.currentRunState == RunState.START) return@withLock false
                GlobalState.isSmartStopped = false
                this@VpnPlugin.options = options

                if (goBoxService == null) {
                    bindService()
                    return@withLock false
                }

                GlobalState.updateRunState(RunState.START)
                lastStartForegroundParams = null
                true
            }
            if (!startAllowed) return@launch

            goBoxService?.resetNotificationBuilder()
            performStartCore(options, retry = false, notifyOnFailure = false)
            withContext(Dispatchers.Main) {
                Toast.makeText(GoboxApplication.getAppContext(), "Gobox Connected", Toast.LENGTH_SHORT).show()
            }
            ServicePlugin.notifyNetworkChanged()
        }
        return true
    }

    fun resumeCore() {
        Core.suspended(false)
    }

    private fun bindService() {
        if (!isBinding.compareAndSet(false, true)) return

        bindTimeoutJob?.cancel()
        bindTimeoutJob = scope.launch {
            delay(10_000L)
            if (isBinding.compareAndSet(true, false)) {
                ServicePlugin.appWarn("VpnPlugin", "Bind service timeout")
                GlobalState.runLock.withLock {
                    if (GlobalState.currentRunState == RunState.PENDING) {
                        GlobalState.updateRunState(RunState.STOP)
                    }
                }
            }
        }

        try {
            if (isBind) {
                GoboxApplication.getAppContext().unbindService(connection)
                isBind = false
            }
            val intent = Intent(
                GoboxApplication.getAppContext(),
                if (options?.enable == true) GoboxVpnService::class.java else GoboxService::class.java
            )
            val res = GoboxApplication.getAppContext().bindService(intent, connection, Context.BIND_AUTO_CREATE)
            if (!res) {
                isBinding.set(false)
                bindTimeoutJob?.cancel()
                bindTimeoutJob = null
                ServicePlugin.appError("VpnPlugin", "Bind service rejected")
            }
        } catch (e: Exception) {
            isBinding.set(false)
            bindTimeoutJob?.cancel()
            bindTimeoutJob = null
            ServicePlugin.appError("VpnPlugin", "Bind service failed: ${e.message}")
        }
    }
}