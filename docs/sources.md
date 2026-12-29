# 站源管理与热更新

Playlet 1.0 使用独立设计的站源运行时和分发协议。站源源码、离线样例、签名目录位于独立仓库 [playlet-sources](https://github.com/Serendipity404/playlet-sources)（MIT）。

## 运行时与文件

- 核心在 Go 内嵌 JavaScript 沙箱（Goja）中同步执行 `main.js`；脚本不能访问文件系统、定时器或非白名单网络。
- 每个模块包含 `manifest.json`（清单）与 `main.js`。清单字段：`id`、`name`、`version`、`apiVersion`、`minAppVersion`、`adult`、`continuousFeed`、`description`、`hosts`、`capabilities`。回调：`categories`、`list`、`search`、`detail`、`resolve`，可选 `danmaku`、`account`、`login`、`logout`。
- dns/重定向/播放网关均按 `hosts` 白名单校验；`danmaku` 能力要求解析返回 `danmakuId`，`continuousFeed` 声明开启竖屏刷剧。播放解析可返回多线路 `routes`、清晰度 `qualities`、字幕/弹幕 ID 或 `cencKey`。
- 默认公开快照包含 6 个非限制级站源：`guipian`、`hanxiaoquan`、`hongguo`（1.3.0）、`ikanbot`、`sorani`、`taiquan`；另有核心内置的 `playlet` 放映室。限制级目录单独含 15 个标记 `adult: true` 的站源，包含 Jable 与 SupJav。红果模块 v1.1.0 起通过 App 接口获取完整剧集/多清晰度线路（支持逐线路 `cencKey`、逐页弹幕），公开页仅作为降级路径；1.3.0 增加换批与连续翻页去重；韩小圈 v1.0.2 修复多播放线路分集串线；青空 v1.0.1 支持无后缀 HLS 与备用线路。
- 当前签名目录的 `updatedAt` 为 `2026-12-29T14:24:58Z`，可用性阶段记录与 1.0.6 验收结果见站源仓库的 [tests/availability.md](https://github.com/Serendipity404/playlet-sources/blob/main/tests/availability.md)。
- 需要人机验证的站源（如 SupJav）在未通过验证时返回 `challenge_required`。客户端提供应用内 WebView 验证入口或手动 Cookie/User-Agent 入口，验证会话按站源保存在本机，只自动附加到该站源清单允许的主机；不会写入日志、同步或发送到其他域名。
- 宿主 `crypto` 除通用摘要/编码/AES 外还提供字节安全的十六进制原语（`md5Hex`、`sha256Hex`、`sha512Hex`、`sm3Hex`、`hexToUtf8`、`utf8ToHex`、`base64ToHex`、`hexToBase64`、`aesCbcEncryptRawHex`、`aesCbcDecryptRawHex`）；不增加网络权限，所有请求仍受白名单约束。

## 签名目录与更新流程

- 目录入口：`https://raw.githubusercontent.com/Serendipity404/playlet-sources/main/catalogs/public.json` 与 `.../adult.json`。
- 目录是 Ed25519 签名的封装：`{payload, signature}`；核心用内置公钥验签后才解析。每个条目包含文件相对路径、`sha256`（`main.js`）与 `manifestSha256`（`manifest.json`）。
- 更新顺序：下载 `public.json` → 验签 → 下载条目文件到临时目录 → 核对摘要与清单合法性 → 原子替换。任一文件失败保留旧模块，不影响其它模块；便携安装与更新均受 `minAppVersion` 约束。
- 更新检查在「站源管理」手动触发，也可在启动后按设置检查；更新无需重装客户端。限制级目录只在个人版且管理员设置本地成人 PIN 并解锁后展示，且必须逐个确认安装；家庭版在核心层拒绝该目录的模块，也禁用自定义 MacCMS 源、自建站源仓库、ZIP 导入导出与站源账号登录。
- 播放默认清晰度与默认倍速保存在本机偏好条目（`preference` 类型，键 `quality` / `speed`），在「设置 → 播放偏好」修改。
- 本地 ZIP 安装、单模块导入/导出供个人版调试与备份（家庭版禁用）；ZIP 仍按清单大小限制与路径规则校验。重新安装/更新后模块版本与状态持久化，内置模块被卸载后不会在重启时自动重装；需要找回时在「站源管理」点击「恢复内置站源」，会重新安装已移除的内置模块并启用已停用的内置模块，不影响已安装的第三方模块。

## 编写站源

参考站源仓库的 `spec/source-api-v1.md`、`sdk/playlet-sdk.js` 与离线测试 harness：

1. 在 `modules/<频道>/<id>/` 创建 `manifest.json`、`main.js` 与 `CHANGELOG.md`。
2. 用 `node tests/harness.mjs modules/public/<id> tests/fixtures/<id>.json` 跑离线样例；沙箱只提供 `http`、`crypto`、`cookie`、`cache`、`text`、`host` 等宿主对象。
3. 修改版本号、更新 fixture 与 CHANGELOG 后运行 `python3 tests/run_fixtures.py` 和 `python3 scripts/build_catalog.py`。目录签名需要仓库外的私钥，由发布者在可信环境执行 `PLAYLET_SIGNING_KEY=... python3 scripts/sign_catalog.py`。

真实站点可用性会随网络、风控、账号要求变化；离线 fixture 通过只代表解析逻辑覆盖，不代表站点当前可访问。已知公开站源实测见站源仓库 `tests/availability.md`。

## 安全边界

- 脚本上限 2 MiB、清单 64 KiB；回调总时限 20 秒，请求体 1 MiB、响应体 8 MiB，并限制重定向目标。
- 仅允许 `http(s)`；URL 中禁止内嵌凭据；域名白名单含通配符规则，运行时新增域名必须声明 `dynamicHosts`。
- 禁止执行远程代码；客户端不信任网络下载的模块，必须先验签、核对摘要。家庭版不会加载限制级模块。
