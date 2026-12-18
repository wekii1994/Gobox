## 🚀 Gobox v1.20.5-1 更新说明

本版本同步合并上游 Bettbox 官方正式版 `v1.20.5` 全部更新，并将 Gobox 专属增强功能完整适配到新拆分的 Dart 与 Go 核心架构上，确保行为一致、无冲突回归。

### 🌟 同步上游正式版 v1.20.5 新特性
1. **智能选优与延迟历史（Smart Takeover / SmartPick / Delay History）**
   - 新增延迟历史采集（`delay.db`）、稳定性排行榜（`delayStability`）与一键智能接管模式（`smartTakeover`）、智能切换灵敏度调节及延迟图表显示模式切换。
   - 新增网络感知重测（`smartNetwork`）、恢复默认测速 URL 覆写开关与测速并发/超时优化。
2. **内核与网络路径增强**
   - 升级 Mihomo 内核、引入 `sing-tun` 与 `mipstack` 优化分支，新增异步 Relay 与 UDP 批处理收发路径，提升高并发转发吞吐与稳定性。
   - 优化核心配置解析、节点计数缓存、规则集加载与 Windows/Linux TUN 相关处理，启用 MetaCubeX Go 1.26 (`GOEXPERIMENT=nogreenteagc`) 工具链构建。
3. **Android 与交互体验改进**
   - 完善 Android VPN 启动权限延迟请求与重试逻辑；Smart Auto Stop 挂起状态下支持持久化维持核心挂起。
   - 优化配置列表节点计数、节点批量删除、流量计费用量单行样式与自动识别、TV 端焦点与物理网段二维码导出、弹窗子菜单滑动过渡、无障碍语义与桌面端退出看门狗等诸多细节。

### 🛠️ Gobox 同步适配与关键修复
1. **桥接 SmartPick 与故障转移 / Android 通知栏推送**
   - 在 `URLTest.fast()` 中抽象公共 `recordFastSwitch` 路径，修复上游 `SmartPick` 选路提前返回时绕过 `OnGroupNowChanged` / `OnGroupSelectionChanged` 回调的问题，确保切换节点时故障转移事件、陈旧连接清理与 Android 通知栏标题同步正常工作。
   - `resetSmartPicks()` 对齐使用 `isGroupNotificationPushEnabled()` 判定，保持锁屏与后台状态下的节点通知一致性。
2. **Smart Auto Stop 挂起状态同步网络探测**
   - 对齐上游 `v1.20.5` 配置重载期间保留挂起状态的新机制，在 `enterSuspend()` 与 `enterDozeSuspend()` 中同步调用 `setNetworkProbeSuspended(true)`，防止挂起态下误触发故障转移探测。
3. **Android 原生桥接与 Dart 模块拆分迁移**
   - 对齐 `com.wekii.gobox` 包名升级 JNI `updateNetworkKey` / `startListener` 导出与 `VpnPlugin` 延迟授权流程，保留网速通知与物理出口节点队列同步。
   - 将通知栏同步、屏幕唤醒刷新与备份恢复兼容逻辑（同时兼容 `.gobox_marker` 与 `.bettbox_marker`）完整迁移至 `lib/state/*` 与 `lib/controller/*` 拆分目录，并保留 `ThemeProps.pageScale` 与 `ActionStyle.capsule` 双字段共存。

### 🛡️ Gobox 专属增强功能完整保留
1. **被动故障转移检测与快速故障倒换（Passive Failover）**
2. **故障转移统计看板（Failover Stats）**
3. **网络重置全并发节点健康嗅探**
4. **Android 通知栏出口物理节点实时同步与亮屏刷新**
5. **全局页面缩放（Page Scaling，60%–120%）**
6. **应用内安全更新器（修订版与 `sha256sums.txt` 校验）**

---

## 📜 历史版本

### 🚀 Gobox v1.20.4-2 更新说明
- 消除 Android 通知栏网速与物理节点同步双定时器冲突，新增息屏护栏。
- 收敛订阅健康检查参数改写，尊重订阅显式配置。
- 移除启动阻塞与废弃字段，统一更新器校验逻辑。

### 📋 Gobox v1.20.4-1 基础同步要点
- 同步上游正式版 v1.20.4，保留故障转移、页面缩放、通知栏节点同步与包名对齐。
