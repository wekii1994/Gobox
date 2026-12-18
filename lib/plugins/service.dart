import 'dart:async';
import 'dart:convert';

import 'package:gobox/common/system.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../clash/lib.dart';

typedef NativeEventCallback = Future<void> Function(
  String method,
  dynamic arguments,
);

class Service {
  static final Service _instance = Service._internal();
  final MethodChannel methodChannel = const MethodChannel('service');

  final List<NativeEventCallback> _nativeEventCallbacks = [];

  Service._internal() {
    methodChannel.setMethodCallHandler(_handleMethodCall);
  }

  factory Service() => _instance;

  Future<dynamic> _handleMethodCall(MethodCall call) async {
    for (final callback in _nativeEventCallbacks) {
      await callback(call.method, call.arguments);
    }
  }

  void addNativeEventCallback(NativeEventCallback callback) {
    _nativeEventCallbacks.add(callback);
  }

  void removeNativeEventCallback(NativeEventCallback callback) {
    _nativeEventCallbacks.remove(callback);
  }

  Future<bool?> requestNotificationsPermission() =>
      methodChannel.invokeMethod<bool>('requestNotificationsPermission');

  Future<bool?> syncColdStart(
    String data, {
    String? scriptProfile,
    String? scriptPath,
  }) {
    return methodChannel.invokeMethod<bool>('syncColdStart', {
      'data': data,
      'scriptProfile': scriptProfile,
      'scriptPath': scriptPath,
    });
  }

  Future<bool?> coldStartReady() =>
      methodChannel.invokeMethod<bool>('coldStartReady');

  Future<bool?> startVpn() async {
    _notificationTitle = null;
    _notificationSpeedEnabled = null;
    final options = await clashLib?.getAndroidVpnOptions();
    return await methodChannel.invokeMethod<bool>('startVpn', {
      'data': json.encode(options),
    });
  }

  Future<bool?> stopVpn() async {
    _notificationTitle = null;
    _notificationSpeedEnabled = null;
    return await methodChannel.invokeMethod<bool>('stopVpn');
  }


  Future<bool> isSmartStopped() async {
    return await methodChannel.invokeMethod<bool>('isSmartStopped') ?? false;
  }

  Future<void> requestSmartAutoStopCheck() =>
      methodChannel.invokeMethod<bool>('requestSmartAutoStopCheck');

  Future<String?> getCurrentDns() =>
      methodChannel.invokeMethod<String>('getCurrentDns');

  Future<bool> getStatus() async {
    return await methodChannel.invokeMethod<bool>('status') ?? false;
  }

  String? _notificationTitle;
  bool? _notificationSpeedEnabled;

  @visibleForTesting
  String? get notificationTitle => _notificationTitle;

  @visibleForTesting
  bool? get notificationSpeedEnabled => _notificationSpeedEnabled;

  @visibleForTesting
  void setNotificationSyncCache({String? title, bool? speedEnabled}) {
    _notificationTitle = title;
    _notificationSpeedEnabled = speedEnabled;
  }

  bool needsNotificationSync(String title, {required bool enableSpeed}) =>
      _notificationTitle != title || _notificationSpeedEnabled != enableSpeed;

  Future<void> syncNotification(
    String title, {
    required bool enableSpeed,
  }) async {
    await methodChannel.invokeMethod<void>('syncNotification', {
      'title': title,
      'enableSpeed': enableSpeed,
    });
    _notificationTitle = title;
    _notificationSpeedEnabled = enableSpeed;
  }

  Future<bool?> setHighPriorityNotification(bool enabled) async {
    return await methodChannel.invokeMethod<bool>(
      'setHighPriorityNotification',
      {'enabled': enabled},
    );
  }
}

Service? get service => system.isAndroid ? Service() : null;
