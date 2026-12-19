## 🚀 Gobox v1.20.5-3 更新说明

本版本针对 Android 通知栏网速冻结/不刷新问题完成深度精简重构与底层修复：

### 🛠️ 核心修复与优化
1. **统一通知栏同步接口与状态收敛**
   - 将 Dart ↔ Android 原生通知同步收口为单一幂等接口 `syncNotification(title, enableSpeed)`，移除多入口与双端冗余镜像状态，降低状态失步概率。
2. **修复锁屏/解锁及回前台后网速卡死不刷新**
   - 在 `ServiceNotificationHelper` 统一管理 VPN 与普通模式屏幕广播接收器，补齐 `ACTION_USER_PRESENT`（解锁）拉起测速协程的漏链，并在 `ACTION_SCREEN_ON` 唤醒时短暂等待 `isInteractive()` 就绪后立即采集首帧网速。
   - 在 `resumeForegroundUpdates()` 切回前台时主动校准通知状态与原生测速任务，确保异常中断后可自动恢复。
3. **规避高版本 Android 高频通知限流与广播合规**
   - 将后台测速刷新节奏调整为 `2000ms`，避开 `targetSdk = 36` 在 Android 14–16 及定制系统上的 `NotificationManager.notify()` 限频丢包；补充 `SuspendModule` 在 Android 13+ 的 `RECEIVER_NOT_EXPORTED` 标志。

---

## 📜 历史版本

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
