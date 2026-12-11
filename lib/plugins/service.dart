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

  bool needsNotificationTitleSync(String profileName, {bool? speedEnabled}) =>
      _notificationTitle != profileName ||
      (speedEnabled != null && _notificationSpeedEnabled != speedEnabled);

  @visibleForTesting
  String? get notificationTitle => _notificationTitle;

  @visibleForTesting
  set notificationTitle(String? value) {
    _notificationTitle = value;
    if (value == null) {
      _notificationSpeedEnabled = null;
    }
  }

  Future<void> updateNotificationTitle(String profileName) async {
    await methodChannel.invokeMethod<void>('updateNotificationTitle', {
      'profileName': profileName,
    });
    _notificationTitle = profileName;
    _notificationSpeedEnabled = false;
  }

  Future<void> updateNotificationNode(String nodeName) async {
    await methodChannel.invokeMethod<void>('updateNotificationNode', {
      'nodeName': nodeName,
    });
    _notificationTitle = nodeName;
  }

  Future<void> updateNotificationSpeed(
    String profileName,
    String speedInfo,
  ) async {
    await methodChannel.invokeMethod<void>('updateNotificationSpeed', {
      'profileName': profileName,
      'speedInfo': speedInfo,
    });
    _notificationTitle = profileName;
    _notificationSpeedEnabled = true;
  }

  Future<void> restoreNotification() async {
    _notificationTitle = null;
    _notificationSpeedEnabled = null;
    await methodChannel.invokeMethod<void>('restoreNotification');
  }

  Future<bool?> setHighPriorityNotification(bool enabled) async {
    return await methodChannel.invokeMethod<bool>(
      'setHighPriorityNotification',
      {'enabled': enabled},
    );
  }

  Future<bool?> resumeCore() => methodChannel.invokeMethod<bool>('resumeCore');
}

Service? get service => system.isAndroid ? Service() : null;
