# 许可与第三方依赖

Playlet 自身代码按 [MIT](LICENSE) 许可发布。站源脚本位于独立仓库 [playlet-sources](https://github.com/Serendipity404/playlet-sources)，同样按 MIT 发布。

以下列出主要第三方运行时依赖及其许可证；完整许可文本由各依赖包随附或见其项目官方仓库。构建时请遵守各依赖的许可与署名要求。

## Go 核心

| 依赖 | 用途 | 许可 |
| --- | --- | --- |
| github.com/dop251/goja | JavaScript 沙箱 | MIT |
| modernc.org/sqlite | 本地 SQLite | BSD-3-Clause |
| golang.org/x/crypto | Ed25519、AES、密码哈希等 | BSD-3-Clause |
| golang.org/x/sys | 系统调用 | BSD-3-Clause |
| 其余 `go.mod` 直接/间接依赖 | 标准库补充 | 见各模块 LICENSE |

Go 工具链按 BSD-3-Clause 许可使用（仅作构建工具，不随应用再分发运行时）。

## Android

| 依赖 | 用途 | 许可 |
| --- | --- | --- |
| Flutter / Dart | UI 运行时 | BSD-3-Clause |
| AndroidX Media3 / ExoPlayer | 播放器 | Apache-2.0 |
| video_player / file_picker / path_provider / url_launcher / ffi | Flutter 插件 | BSD-3-Clause / MIT 等，见各包 LICENSE |
| Android SDK / NDK | 构建与平台运行时 | Apache-2.0 等 |

## 桌面

| 依赖 | 用途 | 许可 |
| --- | --- | --- |
| Tauri 2（Rust） | 桌面壳与打包 | MIT / Apache-2.0 |
| Vue 3 | 界面框架 | MIT |
| Vite、TypeScript、Vitest、vue-tsc | 构建与测试 | MIT / Apache-2.0 |
| hls.js | Web HLS 播放 | Apache-2.0 |
| lucide-vue-next | 图标 | ISC |
| Rust crates（`Cargo.lock`） | Tauri、HTTP、序列化等 | MIT / Apache-2.0 / BSD 等，见各 crate |
| WebKitGTK、GStreamer、FFmpeg | Linux 系统运行/解码依赖 | LGPL / GPL 等，由系统分发，需按发行版要求遵守 |

## 字体与素材

应用内使用系统默认字体。测试媒体「天光之间」为本项目自行生成的原创无声样片，随仓库与安装包分发。
