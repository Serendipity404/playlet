# 站源、版本提醒与播放器验收

## 安装包与自动化

| 目标 | 结果 |
| --- | --- |
| Android 个人版预览 | Release APK 构建通过 |
| Windows x64 个人版预览 | NSIS 安装包构建通过，Windows 11 使用独立应用标识复验，安装与 WebView2 启动通过 |
| Go 核心 | `go test ./...` 通过 |
| Android | `flutter analyze` 通过，`flutter test` 40 项通过 |
| 桌面 | `npm test` 57 项通过，`npm run build` 通过，Tauri 测试 6 项通过 |

Windows 包为未签名的本地预览，版本号沿用 1.0.6。GitHub 正式发布资产通过应用已有版本检查读取。

## 站源

- SupJav Android 验证改为同一个 `MainActivity` 内的全屏原生 WebView 对话框。正常进入验证时避免 Activity 切换触发生命周期 PIN 锁，真正进入后台时仍关闭验证并保留原有锁定规则。Windows 在真实 WebView2 打开、关闭官网验证窗口后保持播放页。发现、搜索、详情、播放与管理页的原请求恢复由实现及回归检查覆盖。官网挑战的人工完成与通过后的双端恢复有待端到端验收。
- 黄果 AI 抽检发现、搜索、详情响应的 `cover` 数据。检查的 `pic.efzstic.cn` 链接返回 HTTP 200 和无法识别为常见图片的字节，尝试官网 Referer 后仍相同。当前显示带剧名的占位及「封面不可用」，标准封面仍走共享路径。核心回归覆盖标准图片、缓存命中和拒绝缓存无效响应。

## 关于与检查更新

Windows 11 安装实例显示维护者、MIT、使用声明及安装包版本 1.0.6。检查真实 GitHub Release 时，1.0.6 显示已是最新，用同一实例查询 1.0.5 时匹配到正式版 1.0.6 的 Windows x64 个人版安装包。Go 回归覆盖正式版本比较、预发布、渠道和平台匹配、无对应安装包、超时和失败响应。

## 播放与手机连接

- Windows WebView2 使用 Playlet 内置原创无声短片，验证播放、画面点击暂停、视频锁、760 × 620 视口和全屏。
- Android 播放回归覆盖首次点击唤出控件、再次点击暂停、恢复播放、画质/线路/倍速快捷控件、横屏、刷剧和视频锁。
- Windows 设备管理器枚举到 `ADB Interface`，状态为 `OK`。Windows ADB、Linux ADB 的设备清单均为空，Lusor 枚举到 0 台本地手机。USB 真机上的官网验证及播放回归尚未执行。本轮保留了构建与自动化结果，设备可通过 `adb devices -l` 列为 `device` 后再用 Lusor 复验。
