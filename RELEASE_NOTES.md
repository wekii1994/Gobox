## 🚀 Gobox v1.20.6-2 更新说明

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

---

## 📜 历史版本

### 🚀 Gobox v1.20.6-1 更新说明
- 同步合并上游 Bettbox 官方正式版 `v1.20.6`（`95850991`），完成 Android VPN 底层网络（`UnderlyingNetworkMode`）适配、`core/` 子包重组适配与 CI 覆盖升级。

### 🚀 Gobox v1.20.5-7 更新说明
- 将代理内核与调度路径彻底对齐上游 Bettbox `v1.20.5`，并修复全局页面缩放（`pageScale`）在低倍率下的手机断点误判问题。
