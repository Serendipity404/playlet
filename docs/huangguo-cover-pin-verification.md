# 黄果 AI 封面解密与双端 PIN 持久解锁验证

验证日期：2026-12-31。范围：共享封面服务解密密文封面、限制级站源 PIN 持久解锁、Android 取消退后台自动锁定，以及 Windows WebView2 与 USB Android 真机验收。

## 自动化检查

| 检查 | 结果 |
| --- | --- |
| Go 核心 `cd native && go test ./...` | 全部通过；新增封面解密/无效密文/缓存回归及 `adult_access` 迁移、重启恢复、手动锁定、退出登录、禁用用户清理测试 |
| Android `flutter analyze` | 通过，无问题 |
| Android `flutter test` | 42 项通过 |
| 桌面 `npm test` | 58 项通过 |
| 桌面 `npm run build` | 构建成功 |
| 桌面 Rust `cargo test` | 通过 |

## 封面解密

- 在 `native/covers/covers.go` 的 `Transcode` 中增加 AES-128-CBC（NoPadding）转码：对长度符合块大小且不超过 `MaxBytes` 的非标准图片数据，使用黄果 AI 公开的 `crypto-image` 协议解密并再次通过 `supportedImage` 校验；失败仍返回「封面不可用」，不写入缓存，不引入新依赖，不按主机名白名单硬编码。
- 用《神瞳觉醒 第一季》和另外两个黄果条目对比 Playlet 修改前后结果：三个条目的发现、搜索与详情封面均由「封面不可用」变为正常显示。
- 合成图片覆盖正常 JPEG/PNG、加密后解密、随机密文、错误长度/解密后非图片、既有无效缓存等路径；真实封面在 Windows 与 Android 均通过同一共享核心解密并缓存。

## PIN 持久解锁

- `native/store` 数据库迁移到 v3，新增按账号保存的 `adult_access` 表；解锁写入、手动锁定删除、退出登录和禁用用户清理。`signIn` 恢复会话时按持久记录恢复限制级解锁，新建会话与 `eng.SetAdultUnlocked` 保持同步。
- Android 移除 `WidgetsBindingObserver` 的 `paused` 自动 `adultLock`；切后台、播放页返回发现页不再要求重新输入 PIN，设置页手动「锁定」与退出登录仍保持锁定语义。
- Windows 与 Android 均验证：首次解锁 → 进程重启后保持解锁且可直接发现黄果 AI → 手动锁定 → 重启后仍锁定；退出登录后限制级入口隐藏且重新登录不再保持解锁。
- 家庭版与非管理员保持不可见限制级站源，不因持久化表而绕过现有权限边界。

## Windows WebView2 验收

- 使用隔离配置目录 `%APPDATA%\app.playlet.desktop.volumeqa` 安装并运行 1.0.6 QA 构建，真实 WebView2 环境执行自动化检查；脚本与日志：`.build/cover-pin/windows-run.ps1`、`.build/cover-pin/windows-check.mjs`、`.build/cover-pin/windows-run.log`。
- 日志确认：
  - 核心解密并缓存《神瞳觉醒 第一季》及另外两个黄果条目的封面。
  - WebView2 发现页显示三个黄果 AI 样本的封面。
  - 三条目的搜索结果与详情页封面均加载成功。
  - PIN 解锁与黄果 AI 发现页封面在进程重启后保持。
  - 手动锁定后重启仍为锁定状态，限制级黄果 AI 站源不可见。
- 限制：Windows 自动化检查通过本地 DevTools 协议读取 WebView2 页面状态，未覆盖 Windows 安装器的人工点击流程；安装包未签名。

## USB Android 真机验收

- 设备：通过 USB 与 Lusor 连接的 Android 真机；安装 `release/cover-pin-preview/Playlet-cover-pin-preview-android.apk`（`app.playlet.playlet`，versionCode 16，versionName 1.0.6）。
- 黄果 AI 封面：
  - 发现页显示黄果 AI 站源及真实封面（`.build/cover-pin/android-discover-more.png`）。
  - 搜索「神瞳觉醒」得到搜索结果，4 个条目的封面均显示（`.build/cover-pin/android-search-results.png`）。
  - 打开《神瞳觉醒 第一季》及另外两个条目的详情，详情页封面正常显示（`.build/cover-pin/android-detail-sample.png`、`.build/cover-pin/android-detail-extra1.png`、`.build/cover-pin/android-detail-extra2.png`）。
- PIN 持久化：
  - 输入 PIN 解锁后，设置页显示「个人版 · 已解锁」（`.build/cover-pin/android-unlocked-manual-final.png`）。
  - `am force-stop` 后重新启动，无需输入 PIN，直接进入黄果 AI 发现页并显示封面（`.build/cover-pin/android-unlocked-restart-final2.png`）。
  - 点「锁定」后设置页显示「个人版 · 已锁定」（`.build/cover-pin/android-locked-manual-final.png`）；重启后保持锁定，仅显示「解锁」入口（`.build/cover-pin/android-locked-restart-final2.png`）。
  - 退出登录后清除持久解锁（`.build/cover-pin/android-logout-locked.png`），重新登录不会自动解锁。
- 限制：Android 验证在个人版真机进行；中文搜索词通过 Sogou 剪贴板面板输入，因为 `adb shell input text` 不经过中文输入法组合。家庭版/非管理员权限由 Go 自动化测试覆盖，未在真机重复进行。

## 预览包

- `release/cover-pin-preview/Playlet-cover-pin-preview-android.apk`（81.0M，Android，arm64-v8a/x86_64）。
- `release/cover-pin-preview/Playlet-cover-pin-preview-windows-x64-setup.exe`（9.3M，Windows x64 NSIS 安装包）。
- 两个包均为未签名预览构建；正式发布仍需按既有签名流程生成带签名的产物。

## 已知限制

- Windows 安装包使用未签名预览构建，SmartScreen 可能提示未知发布者。
- Android 仅包含 arm64-v8a 与 x86_64，未包含 armeabi-v7a。
- 黄果 AI 封面解密依赖其当前公开的 `crypto-image` 协议（AES-128-CBC/NoPadding）；若源站更换协议或密钥，需同步更新共享封面服务。
