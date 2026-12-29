# Playlet 1.0.4 验证记录

验证日期：2026-12-29（本地时间）。本记录对应待交付的 1.0.4 安装包；源码目录为 `playlet`（`native/service/service.go` 版本 1.0.4）和 `playlet-sources`。

## 版本与目录

| 项目 | 值 |
| --- | --- |
| 应用版本 | `1.0.4`（Android versionName `1.0.4`，versionCode `10`） |
| 核心通道 | `personal` / `family` 分别编译，桌面家庭版使用独立标识与名称 |
| 站源目录 `updatedAt` | `2026-12-29T00:39:00Z` |
| 公开目录 `public.json` | 6 个：`guipian 1.0.0`、`hanxiaoquan 1.0.2`、`hongguo 1.1.0`、`ikanbot 1.0.0`、`sorani 1.0.1`、`taiquan 1.0.1` |
| 限制级目录 `adult.json` | 13 个，全部 `adult: true`，版本 `1.0.0` |
| 签名与摘要 | `playlet-sources` 的 `verify_catalog.py` 通过，42 个文件与 `SHA256SUMS` 一致 |

## 自动化检查

- Go 核心：`go test ./...` 全部 8 个包通过（含 `source`、`media`、`service`），`go vet` 无错误。
- Flutter：`flutter analyze` 无问题，28 项测试通过。
- 桌面：前端 46 项测试通过，`npm run build` 成功；Cargo 4 项测试通过。
- 站源：19 个模块的离线 fixture 全通过（`run_fixtures.py`），`verify_catalog.py` 通过。
- 待交付安装包 `release/SHA256SUMS`：6 个文件逐一 `sha256sum -c` 通过。

## 平台验收

| 平台 / 包 | 安装与启动 | 媒体与界面结果 |
| --- | --- | --- |
| Android 个人版 APK | 在小米 M2012K11C（Android，1080×2400）覆盖安装 1.0.3 → 1.0.4 成功；`versionName=1.0.4`，`versionCode=10`；保留账号/片库与续播进度 | 红果短剧列表加载封面，进入《一品布衣5：入蜀篇》详情显示 99 集，第 1 集通过回环网关播放 CENC 解密后的 MP4，退出后首页显示“继续观看 00:30”；韩小圈《第二个信号》显示 8 集（修复多线路重复），第 1 集 HLS 首帧成功，续播显示 04:26；登录页、首页、详情页、播放页与“我的”页均可用 |
| Android 家庭版 APK | 与个人版不同包名，可同机安装；启动页显示“Playlet 家庭版”，使用独立数据目录 | 公开站源与个人版隔离；核心渠道测试确认拒绝限制级模块加载（界面不显示限制级入口） |
| Linux 个人版 deb | `playlet 1.0.4` 安装并在 Xvfb 显示环境启动，完成登录与首页加载 | 首页加载红果短剧 6 张封面；站源菜单显示 6 个公开站源；韩小圈《第二个信号》详情显示 8 集，HLS 在播放器中实际播放并显示画面与侧边选集；默认清晰度/倍速设置项可见 |
| Linux 家庭版 deb | 包名 `playlet-family`，版本 `1.0.4`，独立安装元数据 | 与个人版通道隔离；核心家庭渠道拒绝限制级模块 |
| Windows 个人版 / 家庭版 setup | 已通过 `cargo-xwin` 交叉构建 NSIS 安装包；PE/NSIS 格式有效，内嵌 `1.0.4` 与 `Playlet` / `Playlet Family` 版本标识 | 本机为 Linux，未在 Windows 实机运行安装器；Windows 运行时界面/媒体验收未在本轮完成，保留为未验证项 |

## 界面截图

截图来自上述待交付包：Android 个人版 APK 与 Linux 个人版 deb。完整图片见 [docs/assets](assets)。

- Android 首页：[`android-home.png`](assets/android-home.png)
- Android 红果详情：[`android-detail.png`](assets/android-detail.png)
- Android 播放页：[`android-player.png`](assets/android-player.png)
- Android 设置（默认清晰度/倍速）：[`android-settings.png`](assets/android-settings.png)
- Linux 桌面首页：[`desktop-home.png`](assets/desktop-home.png)
- Linux 桌面详情：[`desktop-detail.png`](assets/desktop-detail.png)
- Linux 桌面播放：[`desktop-player.png`](assets/desktop-player.png)
