import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:gobox/enum/enum.dart';
import 'package:gobox/models/models.dart';
import 'package:gobox/plugins/service.dart';
import 'package:gobox/providers/state.dart';
import 'package:gobox/state.dart';

Proxy _proxy(String name, {String? now}) =>
    Proxy(name: name, type: 'Shadowsocks', now: now);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('resolvePhysicalOutboundTitle', () {
    const fallback = 'Gobox';

    test('Mode.direct 模式下返回 Direct', () {
      final title = resolvePhysicalOutboundTitle(
        mode: Mode.direct,
        groups: [],
        selectedMap: const {},
        fallbackLabel: fallback,
      );
      expect(title, 'Direct');
    });

    test('单层 Selector 选中普通代理节点时解析为物理节点名', () {
      final groups = [
        Group(
          type: GroupType.Selector,
          name: 'PROXY',
          now: '🇩🇪 德国·移联01',
          all: [_proxy('🇩🇪 德国·移联01'), _proxy('🇸🇬 新加坡·移联02')],
        ),
      ];

      final title = resolvePhysicalOutboundTitle(
        mode: Mode.rule,
        groups: groups,
        selectedMap: const {'PROXY': '🇩🇪 德国·移联01'},
        mainGroupName: 'PROXY',
        fallbackLabel: fallback,
      );
      expect(title, '🇩🇪 德国·移联01');
    });

    test('嵌套自动策略组（URL-Test）自动切换时能正确穿透解析到活跃叶子节点', () {
      // 场景：主策略组 PROXY 指向自动策略组 Auto
      // 初始状态：Auto 选中 🇩🇪 德国·移联01
      final groupsGermany = [
        Group(
          type: GroupType.Selector,
          name: 'PROXY',
          now: 'Auto',
          all: [_proxy('Auto')],
        ),
        Group(
          type: GroupType.URLTest,
          name: 'Auto',
          now: '🇩🇪 德国·移联01',
          all: [_proxy('🇩🇪 德国·移联01'), _proxy('🇸🇬 新加坡·移联02')],
        ),
      ];

      final titleBefore = resolvePhysicalOutboundTitle(
        mode: Mode.rule,
        groups: groupsGermany,
        selectedMap: const {'PROXY': 'Auto'},
        mainGroupName: 'PROXY',
        fallbackLabel: fallback,
      );
      expect(titleBefore, '🇩🇪 德国·移联01');

      // 后台测速触发切换：Auto 策略组的活跃节点变更至 🇸🇬 新加坡·移联02
      final groupsSingapore = [
        Group(
          type: GroupType.Selector,
          name: 'PROXY',
          now: 'Auto',
          all: [_proxy('Auto')],
        ),
        Group(
          type: GroupType.URLTest,
          name: 'Auto',
          now: '🇸🇬 新加坡·移联02',
          all: [_proxy('🇩🇪 德国·移联01'), _proxy('🇸🇬 新加坡·移联02')],
        ),
      ];

      final titleAfter = resolvePhysicalOutboundTitle(
        mode: Mode.rule,
        groups: groupsSingapore,
        selectedMap: const {'PROXY': 'Auto'},
        mainGroupName: 'PROXY',
        fallbackLabel: fallback,
      );
      expect(titleAfter, '🇸🇬 新加坡·移联02');
    });

    test('嵌套故障转移策略组（Fallback）生效时正确解析为有效活跃节点', () {
      final groups = [
        Group(
          type: GroupType.Selector,
          name: 'GLOBAL',
          now: 'Fallback-Group',
          all: [_proxy('Fallback-Group')],
        ),
        Group(
          type: GroupType.Fallback,
          name: 'Fallback-Group',
          now: '🇸🇬 新加坡·移联02',
          all: [_proxy('🇩🇪 德国·移联01'), _proxy('🇸🇬 新加坡·移联02')],
        ),
      ];

      final title = resolvePhysicalOutboundTitle(
        mode: Mode.global,
        groups: groups,
        selectedMap: const {'GLOBAL': 'Fallback-Group'},
        mainGroupName: 'GLOBAL',
        fallbackLabel: fallback,
      );
      expect(title, '🇸🇬 新加坡·移联02');
    });

    test('多级策略组嵌套（Selector -> Selector -> URLTest -> Leaf）深度穿透解析', () {
      final groups = [
        Group(
          type: GroupType.Selector,
          name: 'PROXY',
          now: 'Region-Asia',
          all: [_proxy('Region-Asia')],
        ),
        Group(
          type: GroupType.Selector,
          name: 'Region-Asia',
          now: 'Auto-SG',
          all: [_proxy('Auto-SG')],
        ),
        Group(
          type: GroupType.URLTest,
          name: 'Auto-SG',
          now: '🇸🇬 新加坡·移联02',
          all: [_proxy('🇸🇬 新加坡·移联01'), _proxy('🇸🇬 新加坡·移联02')],
        ),
      ];

      final title = resolvePhysicalOutboundTitle(
        mode: Mode.rule,
        groups: groups,
        selectedMap: const {'PROXY': 'Region-Asia', 'Region-Asia': 'Auto-SG'},
        mainGroupName: 'PROXY',
        fallbackLabel: fallback,
      );
      expect(title, '🇸🇬 新加坡·移联02');
    });

    test('无主策略组且策略组为空时回退至 fallbackLabel', () {
      final title = resolvePhysicalOutboundTitle(
        mode: Mode.rule,
        groups: [],
        selectedMap: const {},
        mainGroupName: null,
        fallbackLabel: 'MyCustomFallback',
      );
      expect(title, 'MyCustomFallback');
    });

    test('showHiddenItems 控制是否选用隐藏主策略组', () {
      final groups = [
        Group(
          type: GroupType.Selector,
          name: 'HiddenGroup',
          hidden: true,
          now: 'Hidden-Node',
          all: [_proxy('Hidden-Node')],
        ),
        Group(
          type: GroupType.Selector,
          name: 'PROXY',
          now: 'Visible-Node',
          all: [_proxy('Visible-Node')],
        ),
      ];

      expect(
        resolvePhysicalOutboundTitle(
          mode: Mode.rule,
          groups: groups,
          selectedMap: const {},
          showHiddenItems: false,
          fallbackLabel: fallback,
        ),
        'Visible-Node',
      );
      expect(
        resolvePhysicalOutboundTitle(
          mode: Mode.rule,
          groups: groups,
          selectedMap: const {},
          showHiddenItems: true,
          fallbackLabel: fallback,
        ),
        'Hidden-Node',
      );
    });
  });

  group('Service 统一通知同步状态检查', () {
    test('needsNotificationSync 正确校验标题、网速开关及启停重置', () {
      final s = Service();

      // 初始或重置后未同步，任意节点都需要同步
      s.setNotificationSyncCache();
      expect(
        s.needsNotificationSync('🇩🇪 德国·移联01', enableSpeed: false),
        isTrue,
      );

      // 同步完成后，相同节点与相同网速开关不需要重复同步
      s.setNotificationSyncCache(
        title: '🇩🇪 德国·移联01',
        speedEnabled: false,
      );
      expect(
        s.needsNotificationSync('🇩🇪 德国·移联01', enableSpeed: false),
        isFalse,
      );

      // 节点或网速开关任一变动都需要同步
      expect(
        s.needsNotificationSync('🇸🇬 新加坡·移联02', enableSpeed: false),
        isTrue,
      );
      expect(
        s.needsNotificationSync('🇩🇪 德国·移联01', enableSpeed: true),
        isTrue,
      );

      // 缓存重置后再次需要同步
      s.setNotificationSyncCache();
      expect(
        s.needsNotificationSync('🇩🇪 德国·移联01', enableSpeed: false),
        isTrue,
      );
    });

    test('syncNotification 统一同步节点名与网速开关并在原位去重', () async {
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
      s.setNotificationSyncCache();

      // 1. 开启网速模式：触发 syncNotification(enableSpeed: true)
      expect(
        s.needsNotificationSync('🇩🇪 德国·移联01', enableSpeed: true),
        isTrue,
      );
      await s.syncNotification('🇩🇪 德国·移联01', enableSpeed: true);
      expect(s.notificationTitle, '🇩🇪 德国·移联01');
      expect(s.notificationSpeedEnabled, isTrue);
      expect(calls.single.method, 'syncNotification');
      expect(calls.single.arguments, {
        'title': '🇩🇪 德国·移联01',
        'enableSpeed': true,
      });

      // 2. 相同节点与网速开关不再重复推送（实时网速由 Kotlin 协程轮询）
      expect(
        s.needsNotificationSync('🇩🇪 德国·移联01', enableSpeed: true),
        isFalse,
      );

      // 3. 节点切换时仅推送新标题并维持 enableSpeed: true
      calls.clear();
      await s.syncNotification('🇸🇬 新加坡·移联02', enableSpeed: true);
      expect(s.notificationTitle, '🇸🇬 新加坡·移联02');
      expect(s.notificationSpeedEnabled, isTrue);
      expect(calls.single.arguments, {
        'title': '🇸🇬 新加坡·移联02',
        'enableSpeed': true,
      });

      // 4. 关闭网速模式：同一入口切换为纯节点标题模式
      calls.clear();
      expect(
        s.needsNotificationSync('🇸🇬 新加坡·移联02', enableSpeed: false),
        isTrue,
      );
      await s.syncNotification('🇸🇬 新加坡·移联02', enableSpeed: false);
      expect(s.notificationTitle, '🇸🇬 新加坡·移联02');
      expect(s.notificationSpeedEnabled, isFalse);
      expect(calls.single.arguments, {
        'title': '🇸🇬 新加坡·移联02',
        'enableSpeed': false,
      });
      expect(
        s.needsNotificationSync('🇸🇬 新加坡·移联02', enableSpeed: false),
        isFalse,
      );

      // 5. stopVpn 会清空缓存，确保下次启动必同步
      await s.stopVpn();
      expect(s.notificationTitle, isNull);
      expect(s.notificationSpeedEnabled, isNull);
      expect(
        s.needsNotificationSync('🇸🇬 新加坡·移联02', enableSpeed: false),
        isTrue,
      );
    });
  });

  group('GlobalState isScreenOn 状态流转与后台休眠保护', () {
    test('灭屏与亮屏正确更新 isScreenOn 状态', () async {
      globalState.isScreenOn = true;
      expect(globalState.isScreenOn, isTrue);

      // 灭屏
      await globalState.handleScreenStateChanged(false);
      expect(globalState.isScreenOn, isFalse);

      // 亮屏
      await globalState.handleScreenStateChanged(true);
      expect(globalState.isScreenOn, isTrue);

      // 回到前台同样确保 isScreenOn 为 true
      globalState.isScreenOn = false;
      globalState.handleForeground();
      expect(globalState.isScreenOn, isTrue);
    });
  });
}
