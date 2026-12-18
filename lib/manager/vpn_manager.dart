import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:gobox/common/common.dart';
import 'package:gobox/enum/enum.dart';
import 'package:gobox/providers/providers.dart';
import 'package:gobox/state.dart';

import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

class VpnManager extends ConsumerStatefulWidget {
  final Widget child;

  const VpnManager({super.key, required this.child});

  @override
  ConsumerState<VpnManager> createState() => _VpnContainerState();
}

class _VpnContainerState extends ConsumerState<VpnManager> {
  void _syncNotificationTitle({bool force = false}) {
    if (!globalState.isStart) return;
    unawaited(globalState.appController.syncNotificationTitleNow(force: force));
  }

  @override
  void initState() {
    super.initState();
    ref.listenManual(vpnStateProvider, (prev, next) {
      // Skip tip
      if (prev == null || prev == next) return;

      final prevProps = prev.vpnProps;
      final nextProps = next.vpnProps;

      // Check
      final onlySmartAutoStopChanged =
          prevProps.copyWith(
            smartAutoStop: nextProps.smartAutoStop,
            smartAutoStopNetworks: nextProps.smartAutoStopNetworks,
          ) ==
          nextProps;

      final onlyQuickResponseChanged =
          prevProps.copyWith(quickResponse: nextProps.quickResponse) ==
          nextProps;

      final onlyNetworkSpeedChanged =
          prevProps.copyWith(
            networkSpeedNotification: nextProps.networkSpeedNotification,
          ) ==
          nextProps;

      final onlyHighPriorityNotificationChanged =
          prevProps.copyWith(
            highPriorityNotification: nextProps.highPriorityNotification,
          ) ==
          nextProps;

      if (onlySmartAutoStopChanged ||
          onlyQuickResponseChanged ||
          onlyNetworkSpeedChanged ||
          onlyHighPriorityNotificationChanged) {
        return; // No tip needed
      }

      showTip();
    });
    ref.listenManual(currentProfileProvider.select((state) => state?.label), (
      prev,
      next,
    ) {
      if (prev != next) _syncNotificationTitle();
    });
    ref.listenManual(patchClashConfigProvider.select((state) => state.mode), (
      prev,
      next,
    ) {
      if (prev != null && prev != next) _syncNotificationTitle();
    });
    ref.listenManual(selectedMapProvider, (prev, next) {
      if (prev != null && !mapEquals(prev, next)) _syncNotificationTitle();
    });
    ref.listenManual(
      vpnSettingProvider.select((state) => state.networkSpeedNotification),
      (prev, next) {
        if (prev != null && prev != next) _syncNotificationTitle(force: true);
      },
    );
  }

  void showTip() {
    debouncer.call(FunctionTag.vpnTip, () {
      if (ref.read(runTimeProvider.notifier).isStart) {
        globalState.showNotifier(
          appLocalizations.vpnTip,
          onAction: () async {
            await globalState.appController.restartCore();
            globalState.showNotifier(appLocalizations.success);
          },
          actionLabel: appLocalizations.restart,
          showCountdown: true,
        );
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    return widget.child;
  }
}
