# Playlet 1.0.5 验证记录

验证日期：2026-12-29（本地时间）。本记录对应 `release/v1.0.5/` 中的待交付安装包，源码目录为 `playlet` 与 `playlet-sources`。1.0.5 包含：可撤销的登录状态恢复、逐帧弹幕、发现页自动续页、红果官网排行榜与“换一批”推荐。

## 版本与站源目录

| 项目 | 值 |
| --- | --- |
| 应用版本 | `1.0.5`（Android `versionName 1.0.5`，`versionCode 11`） |
| 核心通道 | `personal` / `family` 分别编译，Android、Linux、Windows 均产出两套包 |
| 站源目录 `updatedAt` | `2026-12-29T12:38:22Z` |
| 公开目录 `public.json` | 6 个：`guipian 1.0.0`、`hanxiaoquan 1.0.2`、`hongguo 1.2.0`、`ikanbot 1.0.0`、`sorani 1.0.1`、`taiquan 1.0.1` |
| 限制级目录 `adult.json` | 13 个，全部 `adult: true`，版本 `1.0.0`，不进入公开快照 |
| 签名与文件摘要 | `playlet-sources/scripts/verify_catalog.py` 通过：公开、限制级目录签名、42 个站源文件及 `SHA256SUMS` 全部一致 |
| 红果 1.2.0 榜单 | 热搜榜、真人剧榜、漫剧榜、AI 剧榜；每榜 20 条/页，分页取第 2 页得到第 21–40 名，无重复 |

## 自动化检查

- Go 核心：`go test ./...` 全部 8 个包通过（`engine`、`media`、`netx`、`service`、`source`、`sources/maccms`、`store`、`sync`），`go vet ./...` 无错误。
- Flutter：`flutter analyze` 无问题，34 项测试通过（含登录恢复与登出撤销、恢复凭据绑定安装、弹幕逐帧时钟、发现页自动续页、家庭版拒绝限制级、红果榜单与换批）。
- 桌面：前端 52 项测试通过，`npm run build` 成功；Cargo 4 项测试通过。
- 站源：19 个模块离线 fixture 全部通过；红果真实站点冒烟验证分类列表、搜索、详情、四榜单与翻页、推荐换批、CJS+CENC 播放解析和弹幕。
- 待交付安装包：`release/v1.0.5/SHA256SUMS` 中 6 个文件逐一 `sha256sum -c` 通过。

## 平台验收

| 平台 / 包 | 安装与启动 | 功能验收结果 |
| --- | --- | --- |
| Android 个人版 APK | 已构建 `1.0.5`（`versionCode 11`，arm64-v8a 与 x86_64 均内嵌 `libplaylet.so`），SHA-256 校验通过 | 构建产物与双端共享核心；功能由 34 项 Flutter 测试与核心 Go 测试覆盖。本机 Windows 模拟器 ADB 未授权，未完成 1.0.5 APK 的模拟器界面回归 |
| Android 家庭版 APK | 已构建家庭通道包（独立包名/标识），SHA-256 校验通过 | 家庭通道单元测试确认隐藏限制级入口、核心拒绝加载及安装 `adult: true` 模块 |
| Linux 个人版 deb | `sudo apt install ./Playlet-1.0.5-linux-amd64.deb` 从已安装的 1.0.4 升级成功，`dpkg-query` 显示 `playlet 1.0.5 install ok installed` | 待交付 Linux 个人版在隔离 Xvfb 桌面启动：启动恢复 `Upgrade105` 登录态进入发现页；红果首页自动续页 24 → 48 → 72 条；点击“换一批”后首页首条由《归国千金不好惹》变为《失踪八年回归，妻子全家装富护我》，新首屏继续下滑自动加载到 48 条；导航含“排行榜”入口 |
| Linux 家庭版 deb | `playlet-family 1.0.5 install ok installed`（独立包名，可与个人版并存） | 家庭通道核心与界面测试通过，限制级入口隐藏并拒绝限制级模块 |
| Windows 个人版 setup | 用 `cargo-xwin` 交叉构建 NSIS 安装包；将同源打包目录在 Windows 主机启动，`playlet.exe` 7 秒内保持运行（WebView2 可用） | Windows 原生核心 DLL 冒烟通过：7 个站源条目、红果 4 个榜单、恢复/撤销登录；WebView2 媒体探测完成 360p MP4、360p HLS、540p MP4 首帧与进度（约 6 秒） |
| Windows 家庭版 setup | 同源家庭打包目录在 Windows 主机启动，`playlet-family.exe` 7 秒内保持运行 | 家庭核心冒烟通过：7 个站源条目、红果 4 个榜单、恢复/撤销登录；拒绝限制级模块 |

说明：Windows 安装包本次验证了打包后的可执行目录与核心库，未在本机执行 NSIS 安装向导；Linux 家庭版未单独截图。

## 安装包校验值

在 `release/v1.0.5/` 执行 `sha256sum -c SHA256SUMS`：

```text
Playlet-1.0.5-android-arm64-x64.apk: OK
Playlet-1.0.5-family-android-arm64-x64.apk: OK
Playlet-1.0.5-linux-amd64.deb: OK
Playlet-1.0.5-family-linux-amd64.deb: OK
Playlet-1.0.5-windows-x64-setup.exe: OK
Playlet-1.0.5-family-windows-x64-setup.exe: OK
```

升级与回退提示：登录恢复凭据绑定当前安装；主动退出登录或管理员停用账号会立即撤销恢复凭据。家庭版与个人版数据目录隔离，不会共享登录状态或限制级站源。
