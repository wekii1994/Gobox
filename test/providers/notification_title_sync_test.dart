import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:gobox/plugins/service.dart';
import 'package:gobox/state.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('Service speed notification sync (upstream behavior)', () {
    test('needsSpeedNotificationSync tracks profile and resets on restore', () async {
      final calls = <MethodCall>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(const MethodChannel('service'), (call) async {
            calls.add(call);
            return null;
          });
      addTearDown(() {
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
            .setMockMethodCallHandler(const MethodChannel('service'), null);
      });

      final s = Service();
      await s.restoreNotification();
      calls.clear();

      expect(s.needsSpeedNotificationSync('Profile A'), isTrue);
      await s.updateNotificationSpeed('Profile A', '↑1KB/s ↓2KB/s');
      expect(calls.single.method, 'updateNotificationSpeed');
      expect(calls.single.arguments, {
        'profileName': 'Profile A',
        'speedInfo': '↑1KB/s ↓2KB/s',
      });
      expect(s.needsSpeedNotificationSync('Profile A'), isFalse);
      expect(s.needsSpeedNotificationSync('Profile B'), isTrue);

      calls.clear();
      await s.restoreNotification();
      expect(calls.single.method, 'restoreNotification');
      expect(s.needsSpeedNotificationSync('Profile A'), isTrue);
    });
  });

  group('GlobalState isScreenOn state transitions', () {
    test('screen off, screen on, and foreground update isScreenOn', () async {
      globalState.isScreenOn = true;
      expect(globalState.isScreenOn, isTrue);

      await globalState.handleScreenStateChanged(false);
      expect(globalState.isScreenOn, isFalse);

      await globalState.handleScreenStateChanged(true);
      expect(globalState.isScreenOn, isTrue);

      globalState.isScreenOn = false;
      globalState.handleForeground();
      expect(globalState.isScreenOn, isTrue);
    });
  });
}
