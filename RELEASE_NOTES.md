## 🚀 Gobox v1.20.6-1 更新说明

本版本同步合并上游 Bettbox 官方正式版 `v1.20.6`（`95850991`）全部更新，并将 Gobox 专属调整完整适配至上游重组后的 Go 核心包与 UI 架构。

### 🌟 同步上游正式版 v1.20.6 新特性
1. **核心包重组与网络性能增强**
   - 升级 Mihomo 内核、`sing-tun`、`mipstack`、`naiveproxy-go`、`sing-mux` 等依赖，将 `core/` 拆分为 `overlay`、`platform`、`profile`、`state`、`tun` 等子包。
   - 默认 TUN 拥塞控制调整为 `bbr3`；优化 TUN/协议转发性能、代理 URI 解析、延迟排名与容差策略，修复重启后 `SmartPick` 选路与禁用策略组问题，删除节点时自动清理关联路由规则。
   - 后台状态下暂停核心推送，优化仪表盘刷新与日志流渲染、卡片与 Emoji 文本绘制性能。
2. **Android 与交互体验改进**
   - 新增 Android VPN 底层网络（`UnderlyingNetworkMode`）跟踪与离线兜底切换处理。
   - 升级备份与恢复兼容逻辑（数据目录内暂存恢复，降低跨目录失败风险）；强化并精简桌面端 Helper 服务。
   - 统一仪表盘卡片布局、合并仪表盘网络选项面板、分组整理设置页、新增大号流量用量卡片与核心状态计数，支持测速 URL HTTPS 开关、更新下载进度显示、扩展流量统计保留周期与卡片防拉伸等优化。

### 🛠️ Gobox 同步适配与修复
1. **Android 原生桥接对齐**
   - 在 [GoboxVpnService.kt](android/app/src/main/kotlin/com/wekii/gobox/services/GoboxVpnService.kt) 与 [VpnPlugin.kt](android/app/src/main/kotlin/com/wekii/gobox/plugins/VpnPlugin.kt) 完整合入 `UnderlyingNetworkMode` 与 `clearEstablishedState()` / `cancelOfflineUnderlyingCheck()`，并统一将所有新增引用对齐为 `com.wekii.gobox`、`GoboxVpnService` 与 `goBoxService`。
2. **核心补丁包适配与 CI 覆盖升级**
   - 适配 `core/` 子包重组：将 `core/Clash.Meta/config/config.go` 的 `GlobalUA` 还原对齐 Mihomo 上游，将 Gobox 品牌 UA 迁入 `core/profile/patch.go` 的 `defaultGlobalUA`。
   - 合并 `core/profile/patch.go` 中上游 `HealthCheckTimeout` 与 Gobox 的健康检查默认值/标量解析逻辑，移除 `core/profile/patch_test.go` 中已迁至 `core/tun/ipv6_test.go` 的重复 IPv6 用例。
   - 更新 `.github/workflows/build.yaml` 测试命令覆盖重组后的 `core/` 子包（`overlay`、`platform`、`profile`、`state`、`tun`）。
3. **Dart 包名与新增文件适配**
   - 完成所有冲突文件及新增文件（`lib/widgets/app_update_dialog.dart`、`test/common/archive_test.dart`）的 `package:gobox/` 导入迁移。
   - 完整保留 `pageScale`（`50%–120%`）全局缩放与移动端断点修正、兼容 `.gobox_marker` / `.bettbox_marker` 备份恢复、安全更新器 `sha256sums.txt` 校验、`BigInt` 版本号比较及 `disclaimerAccepted = true` 默认配置。

---

## 📜 历史版本

### 🚀 Gobox v1.20.5-7 更新说明
- 将代理内核与调度路径彻底对齐上游 Bettbox `v1.20.5`（移除被动故障检测与故障转移统计模块），并修复全局页面缩放（`pageScale`）在低倍率下的手机断点误判问题。

### 🚀 Gobox v1.20.5-6 更新说明
- 全链路健壮性审查与修复（`AppUpdater` sha256 校验与取消、`BigInt` 版本比较、`config.g.dart` 与 CI 签名验证脚本）。

### 🚀 Gobox v1.20.5-5 更新说明
- 将 Android 通知栏逻辑回退并对齐上游 `v1.20.5` 原版实现。
