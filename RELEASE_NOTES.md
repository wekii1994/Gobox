## 🚀 Gobox v1.20.7-1 更新说明

本版本同步合并上游 Bettbox 官方正式版 `v1.20.7`（`1a033967`）全部更新，并将 Gobox 专属调整完整适配至最新代码库。

### 🌟 同步上游正式版 v1.20.7 新特性
1. **核心与网络稳定性增强**
   - 升级 Mihomo 内核；修复离线 TUN 恢复与日志问题，Android 端劫持全部 DNS。
   - 修复后台 VPN 启动失败、启动时端口冲突、数据库校验崩溃与损坏重建、节点切换崩溃、嵌套策略组测速、网络切换连接池重置及 Smart 节点避让等问题。
   - 智能接管（`smartTakeover`）与延迟稳定性（`delayStability`）默认开启；智能自动停止支持蜂窝网络（`cellular`）。
   - 新增节点落地/前置规则与单一节点配置（Single Node Profile），支持跨所有托管配置生效的全局规则（`globalRules`）及按配置直连更新（`directUpdate`）。
2. **界面交互与 Android 改进**
   - 工具箱合并网络查询与追踪工具，补充网络查询指引与输入格式示例；弹窗与加载底部表单动画优化。
   - 改善 Android TV 遥控焦点与方向键滑块交互（`FEATURE_LEANBACK` 检测、`CommonSlider` 方向模式）。
   - 重构免责声明与隐私说明弹窗、优化后台内存清理（`releaseCodePages` / `Core.dropCodePages()`）及无 UI 时小组件刷新。
   - 移除未使用的 NAT 增强开关；完善 `deb` 依赖、桌面端平滑滚轮与多屏窗口恢复逻辑。

### 🛠️ Gobox 同步适配与修复
1. **Android 原生桥接对齐**
   - 在 [AppPlugin.kt](android/app/src/main/kotlin/com/wekii/gobox/plugins/AppPlugin.kt) 与 [VpnPlugin.kt](android/app/src/main/kotlin/com/wekii/gobox/plugins/VpnPlugin.kt) 完整合入 `v1.20.7` 变更（`FEATURE_LEANBACK`、`releaseCodePages`、`isCellularUpstream()`、`handleStartFailed()`、统一 `performStartCore(requestPermission = ...)` 等），并对齐为 `com.wekii.gobox`、`GoboxApplication`、`goBoxService` 与 `Gobox Connected`。
2. **更新器、网络与 UI 适配**
   - 在 [http.dart](lib/common/http.dart) 将 `GoboxHttpOverrides._isLoopback` 开放为 `isLoopback`，并在 [request.dart](lib/common/request.dart) 对齐直连更新代理判断为 `GoboxHttpOverrides.isLoopback`。
   - 在 [updater.dart](lib/common/updater.dart) 合并上游 macOS 核心签名流程与 Gobox 的 `sha256sums.txt` 严格校验、缓存文件校验及 `CancelToken` 取消支持（传递至 `_fetchText`）。
   - 在 [slider.dart](lib/widgets/slider.dart) 合并 Gobox 的 `onChangeEnd` 回调与上游 Android TV `NavigationMode.directional` 支持。
   - 修复合并后 24 个新增/冲突 Dart 文件中的 `package:bett_box/` 导入及 `test/common/request_encoding_test.dart` 的测试包名；同步 7 份 ARB 与 `lib/l10n/`（保留 `pageScale`/`pageScaleDesc`，移除上游已废弃的 `applyToAllManagedDesc`，并将新增 `privacyDesc` 等文案中的 `Bettbox` 替换为 `Gobox`）。
   - 保持 `disclaimerAccepted = true` 默认免责跳过、`pageScale`（`50%–120%`）全局页面缩放及断点/弹窗坐标修正、以及 `core/profile/patch.go` 仅保留 Gobox UA 的极简补丁策略。

---

## 📜 历史版本

### 🚀 Gobox v1.20.6-2 更新说明

本版本在 `v1.20.6-1` 同步上游 Bettbox `v1.20.6` 的基础上，完成全仓库精简清理与核心配置补丁对齐，降低后续同步冲突并消除对第三方订阅测活的隐式干预：

### 🛠️ 核心与架构精简
1. **内核配置补丁对齐上游 `v1.20.6`**
   - 将 [core/profile/patch.go](core/profile/patch.go) 还原对齐上游 `v1.20.6`，仅保留品牌 UA（`defaultGlobalUA = "ClashMetaForAndroid/2.12.33 Gobox"`），移除 `expected-status: "200-204"`、`tolerance: 50`、`max-failed-times: 3`、`interval: 300` 等默认改写与相关解析辅助函数（恢复 Mihomo 原生默认行为，避免返回 `205`/`401` 等的测试端点误判失败）。
   - 同步对齐 `core/profile/patch_test.go` 并移除 `core/profile/review_patch_test.go`。
2. **清理无引用代码与多语言资源**
   - 清理 7 份 ARB、`lib/l10n/l10n.dart` 与 `lib/l10n/intl/messages_*.dart` 中 20 个未引用键（13 个故障转移残留键与 7 个托管脚本残留键），并将 `pageScaleDesc` 改为不写死旧下限数字（原写 `60% - 120%`，实际为 `50% - 120%`）的通用描述。
   - 移除 `VpnPlugin.kt` 未调用的 `updateNotificationIcon()`、`AppIdentity.isLite`、`request.dart` 重复剥离 `v` 前缀逻辑以及 `.github/workflows/build.yaml` 中未使用的 `IS_PRERELEASE` / `base_version`。
3. **收窄清理范围与文档修正**
   - 收窄 Windows 卸载与便携清理脚本（`inno_setup.iss`、`clean.bat`），移除对 `Bettbox` 网卡、注册表项、用户目录与协议的清理。
   - 修复 `core/action_test.go` 无效 UTF-8 断言过宽问题，以及 `setup.dart` 中硬编码的 `BettboxCore`（改为 `Build.coreName`）。
   - 更新 `README.md` 与 `SIGNING-POLICY.md` 以如实反映当前仅构建发布 Android `arm64-v8a` 的范围与上游署名。

### 🚀 Gobox v1.20.6-1 更新说明
- 同步合并上游 Bettbox 官方正式版 `v1.20.6`（`95850991`），完成 Android VPN 底层网络（`UnderlyingNetworkMode`）适配、`core/` 子包重组适配与 CI 覆盖升级。

### 🚀 Gobox v1.20.5-7 更新说明
- 将代理内核与调度路径彻底对齐上游 Bettbox `v1.20.5`，并修复全局页面缩放（`pageScale`）在低倍率下的手机断点误判问题。
