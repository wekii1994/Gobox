## 🚀 Gobox v1.20.3-1 更新说明

本版本已将 Gobox 同步并适配至上游 Bettbox 正式版 `v1.20.3`（包含 `v1.20.2` 至 `v1.20.3`，基于 Flutter `3.47.9`），完整保留并适配 Gobox 专属功能：

### 🛠️ 同步适配与边界修复
1. **适配 Android 单进程 FFI 与原生 ColdStart 架构**
   - 同步上游移除 Dart 后台 `_service` isolate 及 `lib/plugins/vpn.dart`，全面接入原生 Kotlin `ColdStart` / `SmartAutoStop` 与单引擎 FFI。
   - 修正 `android/core/src/main/cpp/core.cpp` 中新增 JNI 函数符号（`releaseCodePages`、`fillTraffic`、`quickStart`、`getAndroidVpnOptions`、`updateDns`、`startListener`、`stopListener`、`forceGc`）至 `com.wekii.gobox`，并同步迁移 `ColdStart`、`SmartAutoStop`、`HomeWidgets` 等包名与组件标识。
   - 适配 `VpnPlugin.handleUpdateNotificationNode` 切换至 `Core.readTraffic` 高效轮询，同步 `GoboxService` 与 `GoboxVpnService` 的息屏/亮屏网速 Ticker 与运行态防护；在冷启动路径初始化 `GlobalState.currentProfileName` 并移除 `syncColdStart` 中的上游默认名称回退。
   - 前台与后台保活期间继续通过主引擎 `ClashManager.onGroupsChanged` 与亮屏回调驱动物理出口节点标题同步。
2. **Go 内核策略组与配置补丁边界整合**
   - 协调 `core/Clash.Meta/adapter/outboundgroup/urltest.go` 中 Gobox 被动故障切换通知（`OnGroupNowChanged` / `OnGroupSelectionChanged`）与上游 `keepDeadFastNode` 逻辑。
   - 整合 `core/patch.go` 中健康检查间隔/预期状态标准化与上游空策略组清理（`pruneFilteredEmptyGroups`）。
3. **CI 构建、多语言与专属功能保留**
   - 保留 Gobox `pageScale` 页面缩放及弹窗坐标对齐、故障转移统计（`FailoverStatsPage`）、并发网络变化探测、应用内更新校验与品牌定制；保留 Gobox Android arm64 构建与签名流程，并合入 `.fvmrc` Flutter 版本锁定及 Maven 镜像加速配置。
   - 完成 7 国语言 `arb/*.arb`、`l10n.dart` 及新增页面/模型包导入的完整合并与校验。

---

### 🌟 同步上游正式版 v1.20.2 ~ v1.20.3 新特性
1. **Android 内核服务与资源占用优化**
   - 原生 FFI 直连与原生 ColdStart/Boot/Widget 启动链路，优化网速通知每秒轮询内存分配及空闲阶段内核与代码页内存回收。
2. **组网节点与规则能力增强**
   - 新增 Tailscale / ZeroTier / EasyTier 组网节点配置、运行状态卡片及快捷分流规则添加（Lite 构建自动跳过）。
   - 支持切换代理模式自动关闭存量连接、规则进程多包名、包内成员分组脚本缓存及规则编辑种子记忆。
3. **DNS 工具与诊断增强**
   - 新增 DNS 配置查看页、DNS 解析追踪（DNS Trace）与 Traceroute 路由追踪工具，并支持可选 HWID 订阅请求头。

---

## 🚀 Gobox v1.20.1-2 更新说明

本版本在 `v1.20.1-1` 同步上游 Bettbox 官方正式版 `v1.20.1`（基于 Flutter 3.47.9）的基础上，完成 Gobox 专属功能与同步适配边界的 Code Review 及问题修复：

### 🛠️ Code Review 适配边界与功能修复
1. **修复页面缩放 (`pageScale`) 下弹出菜单与右键菜单位置偏移**
   - 在 `lib/widgets/popup.dart` 中将 `showContextMenu` 与 `CommonPopupBox` 的锚点/点击坐标统一转换到 `Transform.scale` 内部 `Navigator` 坐标系，使 60%–120% 全局缩放下各类菜单与触发点精准对齐，不改动上游业务页面。
2. **修复 Android 通知栏出口节点跨 Isolate 同步竞态与状态边界**
   - 后台服务优先依据运行中内核的实时 `group.realNow` 解析通知栏物理节点名，避免读取磁盘延迟落盘的旧 `selectedMap` 覆盖当前选择，并统一前后台 `showHiddenItems` 隐藏组解析口径。
   - 收窄 `groupsChanged` 消息匹配并增加停止态防护（`startTime == null` 时跳过通知栏节点同步），同时在亮屏重建通知时丢弃休眠前过期网速缓存，避免短暂闪现旧网速。
3. **补全故障转移统计页 (`FailoverStatsPage`) 全语言国际化**
   - 移除硬编码中英文分支，接入 7 种语言 `AppLocalizations`（`en` / `zh_CN` / `zh_TC` / `ja` / `ko` / `ru` / `fa`），解决非中文或繁体中文环境文案回退异常。
4. **完善 `compareVersions` 预发布版本比较**
   - 在保留 `1.20.1-1 > 1.20.1` 修订号比较的同时，支持 `-pre1` / `-rc1` 等非纯数字预发布后缀的规范排序，防止同补丁号预发布版本被误判为相等。

---

### 🌟 同步上游正式版 v1.20.1 新特性与修复
1. **恢复 Dart 侧订阅下载并优化性能与体验**
   - 恢复由 Dart `Request.fetchProfileSource` 处理订阅下载，简化配置参数并提升下载一致性；
   - 优化大体积配置文件在代码编辑器（CodeForge）中的加载性能；
   - 原生解码站点图标（Android `AppPlugin`），减少渲染开销。
2. **托管脚本与规则排序增强**
   - 使用 QuickJS 解析脚本配置并持久化脚本选项缓存（`js_runtime_manager`）；
   - 按规则集包含关系优化规则排序，简化非托管规则提示文案并去重路由集标签。
3. **安全与平台兼容性提升**
   - 开启允许局域网连接（Allow LAN）时自动检测本地网络权限（Android）与防火墙放行提示；
   - 上报备份恢复后应用配置失败异常，解耦内核日志推送；
   - 在关于页中展示构建标签提示，升级 Mihomo 内核（Gost Relay/Shadowsocks/XHTTP 传输更新）；
   - 同步回退至稳定的 Flutter `3.47.9` 与 AGP `9.1.1` 工具链版本，提升构建与运行稳定性。

### 🛡️ Gobox 专属增强功能完整保留
1. **被动故障转移检测与快速故障倒换（Passive Failover）**：零轮询轻量级故障感知机制，节点失效毫秒级自动倒换。
2. **故障转移统计看板（Failover Stats）**：工具箱实时可视化与历史记录追踪面板，全语言本地化完美展现。
3. **网络重置全并发节点健康嗅探**：网络切换时全并发覆盖所有策略组，毫秒级定位可用节点。
4. **Android 通知栏出口物理节点实时同步与亮屏刷新**：解耦网速与节点标题更新，后台节点变动毫秒级同步，防止瞬时采样空值误关网速开关。
5. **全局页面缩放控制（Page Scaling）**：60%–120% 自由缩放滑块，配置支持完整持久化保存与恢复。
6. **健壮的版本比较与应用内更新器**：支持修订版本（形如 `1.20.1-2`）及预发布版本安全解析，支持 `sha256sums.txt` 与 `sha256sum.txt` 自动双重回退校验。
