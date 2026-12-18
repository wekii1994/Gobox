part of '../controller.dart';

extension AppControllerRuntime on AppController {
  Future<void> updateRunTime() async {
    if (globalState.backgroundMode.value) return;
    final startTime = globalState.startTime;
    if (startTime == null) {
      if (_ref.read(runTimeProvider) != null) {
        _ref.read(runTimeProvider.notifier).value = null;
      }
      return;
    }

    final startTimeStamp = startTime.millisecondsSinceEpoch;
    final nowTimeStamp = DateTime.now().millisecondsSinceEpoch;
    final elapsed = nowTimeStamp - startTimeStamp;

    _ref.read(runTimeProvider.notifier).value = elapsed;
  }

  Future<bool> _shouldUpdateDashboardTick() async {
    return dashboardRefreshManager.isActive();
  }

  String getPhysicalOutboundTitle({String? fallbackLabel}) {
    final mode = _ref.read(
      patchClashConfigProvider.select((state) => state.mode),
    );
    final currentProfileId = _ref.read(currentProfileIdProvider);
    final profiles = _ref.read(profilesProvider);
    final profile = profiles.where((e) => e.id == currentProfileId).firstOrNull;
    final resolvedFallback = (fallbackLabel != null && fallbackLabel.isNotEmpty)
        ? fallbackLabel
        : (profile?.label ?? AppIdentity.displayName);
    return resolvePhysicalOutboundTitle(
      mode: mode,
      groups: _ref.read(groupsProvider),
      selectedMap: _ref.read(selectedMapProvider),
      mainGroupName: _ref.read(currentMainGroupNameProvider),
      fallbackLabel: resolvedFallback,
    );
  }

  Future<void> _pushNotificationUpdate(String title, Traffic traffic) async {
    final service = vpn_service.service;
    if (service == null) return;
    final enableSpeed = _ref.read(vpnSettingProvider).networkSpeedNotification;
    if (enableSpeed) {
      await service.updateNotificationSpeed(title, traffic.toString());
    } else {
      await service.updateNotificationTitle(title);
    }
  }

  Future<void> syncNotificationTitleNow({bool force = false}) async {
    if (!system.isAndroid || globalState.startTime == null) return;
    if (!force && !globalState.isScreenOn) return;
    final service = vpn_service.service;
    if (service == null) return;
    final title = getPhysicalOutboundTitle();
    if (!force && !service.needsNotificationTitleSync(title)) {
      return;
    }
    try {
      await service.updateNotificationNode(title);
    } catch (e) {
      commonPrint.warn('Failed to sync notification title: $e');
    }
  }

  Future<void> syncNotificationOnScreenWake() async {
    if (!system.isAndroid || !globalState.isStart) return;
    if (_isSyncingNotificationOnWake) return;
    _isSyncingNotificationOnWake = true;
    try {
      final isInit = await clashCore.isInit;
      if (!isInit) return;
      await updateGroups();
      await syncNotificationTitleNow(force: true);
    } catch (e) {
      commonPrint.warn('Failed to sync notification on screen wake: $e');
    } finally {
      _isSyncingNotificationOnWake = false;
    }
  }

  String? _notificationTitleToSync() {
    if (!system.isAndroid || !globalState.isScreenOn) {
      return null;
    }
    final service = vpn_service.service;
    if (service == null) return null;
    final title = getPhysicalOutboundTitle();
    final enableSpeed = _ref.read(vpnSettingProvider).networkSpeedNotification;
    final needsSync = service.needsNotificationTitleSync(
      title,
      speedEnabled: enableSpeed,
    );
    return needsSync ? title : null;
  }

  Future<void> updateTraffic() async {
    final shouldUpdateDashboard = await _shouldUpdateDashboardTick();
    final notificationTitle = _notificationTitleToSync();
    final enableTraySpeed =
        system.isMacOS && _ref.read(vpnSettingProvider).enableTraySpeed;

    if (!shouldUpdateDashboard &&
        notificationTitle == null &&
        !enableTraySpeed) {
      return;
    }

    final snapshot = await clashCore.getTrafficSnapshot();
    _ref.read(totalTrafficProvider.notifier).value = snapshot.total;

    final traffic = snapshot.now;

    if (shouldUpdateDashboard) {
      _ref.read(trafficsProvider.notifier).addTraffic(traffic);
    }

    if (enableTraySpeed) {
      await tray.updateSpeed(traffic);
    }

    if (notificationTitle != null) {
      await _pushNotificationUpdate(notificationTitle, traffic);
    }
  }

  void addLog(Log log) {
    _pendingLogs.add(log);
    throttler.call(
      FunctionTag.logs,
      _flushLogs,
      duration: const Duration(milliseconds: 300),
    );
  }

  void _flushLogs() {
    if (_pendingLogs.isEmpty) return;
    final logs = List.of(_pendingLogs);
    _pendingLogs.clear();
    _ref.read(logsProvider.notifier).addLogs(logs);
  }

  void startWakelockAutoRecovery() {
    _wakelockSyncTimer?.cancel();
    _wakelockSyncTimer = Timer.periodic(const Duration(seconds: 168), (
      _,
    ) async {
      try {
        final userEnabled = _ref.read(wakelockStateProvider);

        if (!userEnabled) {
          stopWakelockAutoRecovery();
          return;
        }

        await syncWakelockIfNeeded();
      } catch (_) {}
    });
  }

  void stopWakelockAutoRecovery() {
    _wakelockSyncTimer?.cancel();
    _wakelockSyncTimer = null;
  }

  Future<void> holdWakelock(bool hold) async {
    try {
      if (hold) {
        await WakelockPlus.enable();
      } else if (!_ref.read(wakelockStateProvider)) {
        await WakelockPlus.disable();
      }
    } catch (e) {
      commonPrint.warn('Update wake lock failed: $e');
    }
  }

  Future<void> syncWakelockIfNeeded() async {
    final userEnabled = _ref.read(wakelockStateProvider);
    if (!userEnabled) {
      stopWakelockAutoRecovery();
      return;
    }
    final actualState = await WakelockPlus.enabled;
    if (actualState) {
      return;
    }
    await WakelockPlus.enable();
  }

  Future<bool> exportLogs() async {
    final logsRaw = _ref
        .read(filteredLogsProvider)
        .logs
        .map((item) => item.line)
        .toList();
    final data = await Isolate.run<List<int>>(() async {
      final logsRawString = logsRaw.join('\n');
      return utf8.encode(logsRawString);
    });
    return await picker.saveFile(utils.logFile, Uint8List.fromList(data)) !=
        null;
  }
}
