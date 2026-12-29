# Playlet

个人影视库与播放器。Android 使用 Flutter 和 Media3，Windows / Linux 使用 Tauri 2、Vue 3、TypeScript 与 HLS.js；两端通过进程内动态库调用 Go 核心。账号、片库、同步与代理配置保存在本机，无需自建服务端。

本项目按 [MIT](LICENSE) 许可发布。站源使用独立设计的 API v1 与本地 JavaScript 沙箱，通过签名目录热更新；站源仓库见 [Serendipity404/playlet-sources](https://github.com/Serendipity404/playlet-sources)。

## 版本与下载

已发布的版本可在 [GitHub Releases](https://github.com/Serendipity404/playlet/releases/latest) 下载。1.0.6 的本地安装包位于 `release/v1.0.6/`，包含两个构建通道和三个平台。

| 文件 | 平台 | 通道 |
| --- | --- | --- |
| `Playlet-1.0.6-android-arm64-x64.apk` | Android 7.0+（arm64-v8a / x86_64） | 个人版 |
| `Playlet-1.0.6-windows-x64-setup.exe` | Windows 10/11 x64（需要 WebView2 Runtime，未签名） | 个人版 |
| `Playlet-1.0.6-linux-amd64.deb` | Debian/Ubuntu x64 | 个人版 |
| `Playlet-1.0.6-family-android-arm64-x64.apk` | Android 7.0+ | 家庭版 |
| `Playlet-1.0.6-family-windows-x64-setup.exe` | Windows 10/11 x64 | 家庭版 |
| `Playlet-1.0.6-family-linux-amd64.deb` | Debian/Ubuntu x64 | 家庭版 |

在安装包所在目录运行 `sha256sum -c SHA256SUMS` 校验文件。Linux 可用 `sudo apt install ./Playlet-1.0.6-linux-amd64.deb` 安装程序和所需的系统依赖。

1.0.6 新增限制级站源 Jable 与 SupJav（限制级目录共 15 个），并在双端加入 SupJav 的站源验证会话：内嵌 WebView 完成官网人机验证或手动粘贴 Cookie/UA，保存后自动附加到该站源白名单请求并重试。红果短剧升级至 1.3.0，刷新换批更不容易重复，翻页会自动续页；旧 1.0.5 客户端的调用方式仍兼容。站源与平台验收见 [1.0.6 验证记录](docs/verification-1.0.6.md) 和 [站源实测表](https://github.com/Serendipity404/playlet-sources/blob/main/tests/availability.md)。

## 界面预览

以下截图取自 1.0.4 的个人版安装包（Android APK 与 Linux deb）。

**Android 个人版**

<img src="docs/assets/android-home.png" width="24%" alt="Android 首页：Playlet 放映室、继续观看与红果短剧推荐封面"> <img src="docs/assets/android-detail.png" width="24%" alt="Android 详情页：红果短剧共 99 集，可续播与选集"> <img src="docs/assets/android-player.png" width="24%" alt="Android 播放页：红果短剧竖屏画面"> <img src="docs/assets/android-settings.png" width="24%" alt="Android 我的页面：默认清晰度、默认倍速与局域网同步">

**Linux 桌面个人版**

<img src="docs/assets/desktop-home.png" width="49%" alt="桌面首页：放映室、红果短剧推荐与侧边导航"> <img src="docs/assets/desktop-detail.png" width="49%" alt="桌面详情弹窗：韩小圈共 8 集与选集列表">

<img src="docs/assets/desktop-player.png" width="100%" alt="桌面播放页：韩小圈 HLS 播放与右侧选集">

## 两个构建通道

同一份源码通过 `-X playlet/service.Channel=<personal|family>` 编译成两个完全独立的应用：

- **个人版 `personal`**：完整功能。默认内置并在线更新 6 个非限制级站源（Playlet 放映室 + guipian、hanxiaoquan、hongguo、ikanbot、sorani、taiquan）；在「站源管理」中需先设置并输入本地成人 PIN 解锁，解锁后可查看限制级目录，逐个核对、确认后安装 15 个限制级站源。限制级模块不会随包内置，退出/锁定后隐藏且当前账号无法调用。
- **家庭版 `family`**：核心直接拒绝限制级站源的安装、启用和目录加载，隐藏限制级入口；同时禁用自定义 MacCMS 源、自定义站源仓库、ZIP 导入导出和站源账号登录，只接受官方公开目录的签名热更新，适合给家人或朋友安装。

给家人朋友发**家庭版安装包**，自己装**个人版**即可，无需账号或服务器开关。两个通道使用不同的应用标识（Android `app.playlet.playlet.family` / 桌面 `app.playlet.desktop.family`），可以装在同一台设备上；家庭版使用独立名称与数据目录。

## 站源热更新

站源仓库固定为 `https://raw.githubusercontent.com/Serendipity404/playlet-sources/main`，应用只信任内置 Ed25519 公钥签名（`Zb7jgKVUVnEd/UYwetSTBrUsDYVewV2L3G2zveuiMtc=`）的目录：

- 公开目录：`catalogs/public.json`，6 个非限制级站源；内置快照保证首次离线可用。
- 限制级目录：`catalogs/adult.json`，15 个站源；仅在个人版显示，按需逐个安装；目录与下载文件同样必须验签、核对 SHA-256。
- 在「站源管理」中点击刷新/检查更新即可获取新版目录与模块，无需重装应用；已安装模块也可导入、导出 ZIP 或从本地 ZIP 安装。清单、回调和宿主 API 见 [站源 API](https://github.com/Serendipity404/playlet-sources/blob/main/spec/source-api-v1.md) 与 [docs/sources.md](docs/sources.md)。

## 代理

「设置 → 代理」支持 HTTP、HTTPS、SOCKS5、SOCKS4，账号密码可选；支持「测试代理」。可设置全局默认代理，也可给每个站源单独指定代理或强制直连。配置保存在本机，进入代理的请求包括站源 API、封面、播放流与下载；回环播放网关始终绕过代理，避免本机流量死循环。详见 [使用指南](docs/guide.md#代理)。

## 从源码构建

以下命令从仓库根目录执行。核心固定 Go 1.26.10（启用 CGO），客户端使用 Flutter 3.47.6 / Dart 3.13.5 / JDK 17 / Android SDK 36 / NDK 28.2.13676358、Node 26 / npm 11、稳定版 Rust。首次构建需要联网获取依赖，请保留锁文件。

### Android

设置 `ANDROID_HOME`、`JAVA_HOME`，将 `keytool` 和 `flutter` 加入 `PATH`。NDK 默认读取 `$ANDROID_HOME/ndk/28.2.13676358`，可用 `ANDROID_NDK_HOME` 指定。

```sh
python3 scripts/build_core.py android android-x64 --channel personal
python3 scripts/android_signing.py
cd apps/android
flutter pub get
flutter analyze
flutter test
flutter build apk --release --target-platform android-arm64,android-x64
```

家庭版将 `--channel personal` 换成 `--channel family` 重新构建核心，并在 Flutter 命令追加 `--dart-define=CHANNEL=family`；产物位于 `apps/android/build/app/outputs/flutter-apk/app-release.apk`。签名脚本首次运行会生成 `~/.config/playlet/playlet.p12` 与 `apps/android/android/key.properties`，请私密备份；可用 `PLAYLET_SIGNING_DIR` 指定另一绝对路径。签名材料不随源码分发。

### Linux

```sh
sudo apt install build-essential pkg-config libwebkit2gtk-4.1-dev libssl-dev libxdo-dev librsvg2-dev libayatana-appindicator3-dev patchelf gstreamer1.0-libav gstreamer1.0-plugins-good gstreamer1.0-plugins-bad fonts-noto-cjk
python3 scripts/build_core.py linux --channel personal
cd apps/desktop
npm ci
npm test
npm run build
cargo test --manifest-path src-tauri/Cargo.toml
npm run tauri build -- --bundles deb
```

产物在 `apps/desktop/src-tauri/target/release/bundle/deb/`（若设置了 `CARGO_TARGET_DIR`，在对应目录查找）。家庭版把通道换成 `family` 后重新执行核心构建，并运行 `npm run tauri build -- --config src-tauri/tauri.family.conf.json --bundles deb`。

### Windows

x64 Windows 需要 WebView2、Visual Studio C++ 构建工具与 Windows SDK、Rust MSVC、Node.js 和 Python；核心用 x64 MinGW-w64 GCC 编译，也可在 Linux 安装 `gcc-mingw-w64-x86-64` 交叉生成 `apps/desktop/src-tauri/binaries/playlet.dll` 后把桌面工程复制到 Windows。

```powershell
python scripts/build_core.py windows --channel personal
Set-Location apps/desktop
npm.cmd ci
npm.cmd test
npm.cmd run build
cargo test --manifest-path src-tauri/Cargo.toml
npm.cmd run tauri build -- --bundles nsis
```

家庭版将核心构建改为 `--channel family`，并运行 `npm.cmd run tauri build -- --config src-tauri/tauri.family.conf.json --bundles nsis`。安装包位于 `apps/desktop/src-tauri/target/release/bundle/nsis/`。在 Linux 交叉构建时，先生成 DLL，再运行 `npm run tauri build -- --target x86_64-pc-windows-msvc --runner cargo-xwin --bundles nsis`。

## 测试

```sh
# 核心（会从 ../playlet-sources 同步并校验 6 个公开站源）
python3 scripts/sync_sources.py
cd native && go test ./... && go test -race ./...

# 客户端
cd apps/android && flutter analyze && flutter test
cd apps/desktop && npm test && npm run build && cargo test --manifest-path src-tauri/Cargo.toml

# 站源仓库（独立目录，使用固定公钥验签，不需要私钥）
cd ../playlet-sources && python3 scripts/verify_catalog.py && python3 tests/run_fixtures.py
```

`scripts/sync_sources.py` 读取 `../playlet-sources` 的已签名公开目录，校验 Ed25519 签名和全部文件摘要，再生成 `native/source/bundled/`。`scripts/build_core.py` 自动调用该脚本，并从 `native/bridge` 编译动态库。

核心布局：`native/netx` 代理与 HTTP、`native/source` 站源沙箱与签名目录、`native/builtin` 内置放映室与 MacCMS、`native/media` 回环播放网关与 CENC 解密、`native/covers` 封面转码与缓存、`native/engine` 业务门面、`native/service` 会话/权限/下载/投屏/同步、`native/store` SQLite 迁移。详见 [架构与契约](contracts/README.md)、[使用指南](docs/guide.md)、[站源管理](docs/sources.md) 与 [变更记录](CHANGELOG.md)。

## 许可与依赖

项目代码按 [MIT](LICENSE) 提供。使用的第三方开源库（Goja、SQLite、Flutter、Media3、Tauri、Vue、hls.js 等）及其许可见 [THIRD_PARTY.md](THIRD_PARTY.md)。
