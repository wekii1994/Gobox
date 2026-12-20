## 🚀 Gobox v1.20.5-7 更新说明

本版本将代理内核与调度路径彻底对齐上游 Bettbox `v1.20.5`（官方原生智能接管与切网重测），消除底层分叉与长期同步冲突负担，同时修复全局页面缩放的断点误判问题：

### 🛠️ 核心调整与修复
1. **内核与 Go 调度完全对齐上游 `v1.20.5`**
   - 将 `core/Clash.Meta/`（除品牌 UA 外）以及 `delays`、`smart_pick`、`smart_network`、`hub`、`lib_android` 等核心调度文件完整还原为上游原版实现，由上游自带的延迟历史（`delay.db`）、稳定性评分、智能接管与切网重测负责节点优选与切换。
   - 移除被动故障检测、`network_probe`、`connections` 强制踢连与“故障转移统计”模块及页面，仅保留轻量化、无核心侵入的 `core/patch.go` 配置默认补丁（如默认 `expected-status: "200-204"`、节点排除过滤与规则覆盖）。
2. **修复全局页面缩放（`pageScale`）在低倍率下的手机断点误判**
   - 引入 `PageScaleScope` 与未缩放逻辑宽度计算，使 `viewModeProvider`、`isMobileViewProvider`、抽屉/弹窗与上下文菜单子菜单在 `50%–65%` 缩放下仍保持移动端单栏与底部弹出交互，不再被误切为平板/桌面侧边栏模式。
   - 修正 `ThemeManager` 状态栏保护阈值在缩放下的双倍放大偏差，调整 `MessageManager` 置于 `ThemeManager` 内层以继承缩放，并为 `OverflowAwareLayoutDelegate` 补齐防 `.clamp` 越界保护。

---

## 📜 历史版本

### 🚀 Gobox v1.20.5-6 更新说明

本版本基于 `v1.20.5-5` 完成一轮全链路健壮性审查与修复，重点消除 Go 核心探测/故障转移竞态、Dart 更新校验与版本比较边界问题，以及 CI 签名验证脚本缺陷：

### 🛠️ 核心修复
1. **Go 内核与故障转移健壮性**
   - 修复嵌套 `URLTest` 在智能快照刷新后仍读到旧 `fastSingle` 缓存的问题（`OnHealthCheckCompleted` 后补调 `resetPick()`）。
   - 修复 `expectedStatus` 状态码不匹配污染全局节点健康状态的问题（引入局部 `statusMismatch` / `probeDelay`，仍对外返回错误），并修复 `ctx` 取消竞态下返回 `(t, nil)` 的漏洞。
   - 为 `Selector` / `Fallback` 的 `selected` 补齐 `selectedMu sync.RWMutex` 读写锁保护；新增 `Fallback.peekNow()` 避免测活前或取消时清空固定节点。
   - 修复 `max-failed-times > 16` 时软故障转移永久失效的问题，补充 `%s` 拼接后的 `"context canceled"` 过滤，并修正触发日志打印实际失败次数。
   - `handleSuspend(0)` 将 `coreSuspended.Store(false)` 下移至恢复逻辑完成后；`handleShutdown()` 停止 `smartPick` / `smartNetwork` 定时器。
   - `testSmartGroups()` 纳入 `networkProbeInFlight`、`WithProbeRound` 缓存与取消控制，挂起切网时清空过期智能快照；`beginResetNetwork` 与 `probeProvidersFallback` 增加整轮超时（75s / 30s）；重试仅针对失败的 `primaryGroups`，存在 `secondaryGroups` 时不再提前取消重测。
   - `patch.go` 严格校验数值标量（支持 `json.Number`、拒绝小数截断与溢出）并保留显式 `tolerance: 0`；`handleResetFailoverStats()` 落盘失败时回滚内存快照；闲置组节点真死亡时仍关闭滞留连接；`scheduleGroupRecheck()` 改用 `isGroupNotificationPushEnabled()`。
2. **Dart、生成文件与 CI**
   - `AppUpdater` 下载复用已缓存安装包前校验 sha256、`_fetchChecksum` 支持取消、`parseChecksum` 校验 64 位 hex。
   - 修复版本号比较仅剥离前导 `v`、数字后缀改用 `BigInt` 且 `1.20.1-0 < 1.20.1`。
   - `FailoverStatsPage` 补 `context.mounted` 校验、加载中禁用操作按钮、策略组徽章防溢出；对齐 `config.g.dart` 中 `disclaimerAccepted` 默认值。
   - 修复 `.github/workflows/build.yaml` 自定义 `KEYSTORE` 分支下 `keytool` 验证逻辑，以及 `flutter clean` 执行目录。

### 🚀 Gobox v1.20.5-5 更新说明

本版本将 Android 通知栏相关代码完整回退并对齐上游 Bettbox `v1.20.5` 原版实现，降低维护复杂度并减少后续同步上游时的冲突：

### 🛠️ 核心调整
1. **通知栏完全对齐上游 `v1.20.5`**
   - 移除自定义 `ServiceNotificationHelper`、`syncNotification`、`resolvePhysicalOutboundTitle` 及相关息屏/解锁/前台自愈补丁。
   - 恢复上游原版 `GoboxVpnService`、`GoboxService`、`VpnPlugin`、`ServicePlugin`、`ColdStart` 及 Dart 侧 `Service` / `runtime` / `vpn_manager` / `global_tasks` / `other_setting` 通知逻辑（开启网速显示时展示当前配置名与实时网速，关闭时恢复为“已连接 / 服务运行中”）。
2. **保留包名与非通知栏专属修复**
   - 完整保留 `com.wekii.gobox` 包名、应用标识、`SuspendModule` 的 Android 13+ `RECEIVER_NOT_EXPORTED` 标志，以及其余所有 Gobox 专属功能。

### 🚀 Gobox v1.20.5-4 更新说明

本版本彻底根治 Android 通知栏网速在灭屏/息屏唤醒或长时间后台后不再刷新的问题：

### 🛠️ 核心修复
1. **常驻自愈测速协程（不再随灭屏退出）**
   - 移除 `VpnPlugin.ensureSpeedTicker()` 中在灭屏（`!isInteractive()`）和 `ACTION_SCREEN_OFF` 时直接 `break` / 取消协程的逻辑，改为息屏期间低开销挂起等待（零 JNI 读取、零 `notify()` 调用）。
   - 接入 `Channel` 立即唤醒机制与 `5s` 兜底检测，即使系统丢弃/延迟了亮屏或解锁广播（如 AOD、Doze、定制 ROM 节电策略），亮屏后仍可自动恢复每秒/每 2 秒网速刷新。
2. **新增 `DisplayManager.DisplayListener` 硬件亮屏监听**
   - 仅在 `Display.DEFAULT_DISPLAY` 从非亮屏切换为 `STATE_ON` 时触发唤醒，避开亮度/刷新率变化带来的无效信号。
3. **补充异常诊断日志与消除 Kotlin 警告**
   - 在 `Core.readTraffic` 返回 `false` 时记录单次警告日志，方便排查异常情况；顺带清理 `ServiceNotificationHelper` 两处冗余 `!!` 警告。

### 🚀 Gobox v1.20.5-3 更新说明

本版本针对 Android 通知栏网速冻结/不刷新问题完成深度精简重构与底层修复：

### 🛠️ 核心修复与优化
1. **统一通知栏同步接口与状态收敛**
   - 将 Dart ↔ Android 原生通知同步收口为单一幂等接口 `syncNotification(title, enableSpeed)`，移除多入口与双端冗余镜像状态，降低状态失步概率。
2. **修复锁屏/解锁及回前台后网速卡死不刷新**
   - 在 `ServiceNotificationHelper` 统一管理 VPN 与普通模式屏幕广播接收器，补齐 `ACTION_USER_PRESENT`（解锁）拉起测速协程的漏链，并在 `ACTION_SCREEN_ON` 唤醒时短暂等待 `isInteractive()` 就绪后立即采集首帧网速。
   - 在 `resumeForegroundUpdates()` 切回前台时主动校准通知状态与原生测速任务，确保异常中断后可自动恢复。
3. **规避高版本 Android 高频通知限流与广播合规**
   - 将后台测速刷新节奏调整为 `2000ms`，避开 `targetSdk = 36` 在 Android 14–16 及定制系统上的 `NotificationManager.notify()` 限频丢包；补充 `SuspendModule` 在 Android 13+ 的 `RECEIVER_NOT_EXPORTED` 标志。

### 🚀 Gobox v1.20.5-2 更新说明

本版本在 `v1.20.5-1` 同步上游 Bettbox 官方正式版 `v1.20.5` 的基础上，围绕**核心测活协同、Android 通知同步减负与全局页面缩放体验**完成深度优化与缺陷修复：

### 🛠️ 核心协同与性能重构
1. **SmartPick 快照同步与切网探活去重协同**
   - 抽取 `runHealthCheckContext` 共享 `URLTest` / `Fallback` 上下文测活路径，并在 `URLTest` 完成测活后通过 `OnHealthCheckCompleted`（`syncSmartPickNow`）同步刷新智能选路快照，消除旧版防抖导致的快照滞后与二次晃动。
   - 协调 `network_probe` 切网快速探活与 `smart_network` 5 秒重测：`primaryGroups` 探活成功后通过 `markSmartNetworkHandled()` 避免重复测试；探活失败时调度补测，并将 `testSmartGroups()` 改为复用 `probeGroupsConcurrently` 与 `markNetworkProbing` 保护（支持 `constant.URLTest`），防止切网重测误记故障转移统计；引入原子级 `coreSuspended` 避免挂起态下误挂定时器。
2. **Android 通知栏事件驱动同步 & 息屏护栏**
   - 移除每秒流量回调里的冗余通知标题轮询，改为在应用启动、VPN 状态恢复以及配置/模式/选点/网速开关变更时按需调用 `syncNotificationTitleNow()`，修复网速开关切换后通知标题状态衔接异常。
   - Go 核心新增 `androidScreenOn` / `handleSetScreenState` 护栏，Android 后台息屏期间暂缓策略组变更推送，亮屏时统一补刷，减少无效跨通道唤醒。
3. **全局页面缩放下限扩展与弹窗坐标对齐**
   - 将全局页面缩放范围从 `60%–120%` 扩展至 **`50%–120%`**（`minPageScale = 0.5`），并将页面缩放设置项接入工具搜索；修复 `showContextMenu`、弹窗锚点与嵌套子菜单在非 `1.0` 缩放比例下的坐标系偏差。
   - 增强 `CommonSlider`（新增 `onChangeEnd` 回调）并统一替代主题页内冗余滑块组件，减少重复 UI 代码。
4. **测试加固**
   - 新增息屏通知护栏、SmartNetwork 切网与挂起保护、`OnHealthCheckCompleted` 执行时序、网速开关通知状态机与 `showContextMenu` 缩放坐标单元测试；`flutter analyze` 与 Go `-race` 测试全量通过。

---

### 📋 v1.20.5-1 基础同步要点
- 同步合并上游 Bettbox 官方正式版 `v1.20.5`（延迟历史 `delay.db`、稳定性评分 `delayStability`、智能接管 `smartTakeover`、`smartNetwork` 切网重测、Mihomo 内核与网络数据路径优化及 Android 权限/挂起机制）。
- 完整桥接 Gobox 专属功能：**被动故障检测与自动故障倒换**、**故障转移统计看板**、**切网并发健康嗅探**、**Android 通知栏物理节点实时同步**、**全局页面缩放（现支持 50%–120%）** 与 **应用内安全更新器**。

### 🚀 Gobox v1.20.4-2 更新说明
- 消除 Android 通知栏网速与物理节点同步双定时器冲突，新增息屏护栏。
- 收敛订阅健康检查参数改写，尊重订阅显式配置。
- 移除启动阻塞与废弃字段，统一更新器校验逻辑。

### 📋 Gobox v1.20.4-1 基础同步要点
- 同步上游正式版 v1.20.4，保留故障转移、页面缩放、通知栏节点同步与包名对齐。
