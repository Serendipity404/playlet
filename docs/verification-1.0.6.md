# Playlet 1.0.6 验证记录

验证日期：2026-12-29。核心版本 `1.0.6`，Android 与桌面版本 `1.0.6`；签名目录 `updatedAt` 为 `2026-12-29T14:24:58Z`，公开目录 6 个站源（红果短剧 `1.3.0`），限制级目录 15 个站源（新增 `jable`、`supjav`），共 21 个模块。

## 自动化检查

| 检查 | 结果 |
| --- | --- |
| 站源目录验签与文件摘要 `python3 scripts/verify_catalog.py` | 通过，公开 6、限制级 15，全部文件摘要一致 |
| 站源离线样例 `python3 tests/run_fixtures.py` | 通过，21 个模块全部通过 |
| Go 核心 `cd native && go test ./...` | 全部包通过，含站源会话、验证码、渠道隔离和媒体检查 |
| Android `flutter analyze && flutter test` | 静态检查通过，34 项测试通过 |
| 桌面 `npm test && npm run build` | 52 项测试通过，前端构建成功 |
| 桌面 `cargo test` | 5 项测试通过 |

## 站源验证

- **红果短剧 1.3.0**：实时热播榜、新剧榜、真人剧热播榜、漫剧热播榜各 20 条，第二页从第 21 名继续；分类“全部”首屏混合真人剧、漫剧、AI 剧，连续刷新首批不同；翻页按 ID 去重，到末尾 `hasMore=false`；旧 1.0.5 的 `page=1 → page=2 → 刷新` 调用仍可用。详情、多清晰度解析、CENC 播放线路和弹幕契约由离线样例及既有真机基线覆盖。
- **Jable 1.0.0**：离线样例通过；真实站点 `categories` 可取得「最近更新」「热门」，但本轮最终 `list` 请求返回 `upstream_changed`（入口或 Cloudflare 拒绝），未验证搜索、详情、播放。未将 Jable 标记为真实可用，详见站源仓库 `tests/availability.md`。
- **SupJav 1.0.0**：离线样例覆盖 `challenge_required`、列表、搜索、详情、`data-link` 反转、302 跳转与 `urlPlay` 解析并通过；核心在隔离配置中通过本地签名目录解锁安装成功，未验证请求返回 `challenge_required`；会话保存、状态读取、仅允许主机注入和清除全部通过核心测试。Android 与桌面已加入应用内 WebView 验证入口、手动 Cookie/User-Agent 入口及成功后自动重试，组件测试覆盖验证错误和保存流程。

SupJav 的真实 Cloudflare 人机验证及验证后的官网列表/播放需要用户在实际 WebView 中手动完成；当前非交互环境无法代替人工点击验证，因此本记录不宣称该站点已在真机播放通过。验证会话只保存在本机，不写入日志或同步，只附加到该站源清单允许的主机。

## 安装包与平台

`release/v1.0.6/SHA256SUMS` 包含以下 6 个文件，`sha256sum -c SHA256SUMS` 通过：

- `Playlet-1.0.6-android-arm64-x64.apk` / `Playlet-1.0.6-family-android-arm64-x64.apk`
- `Playlet-1.0.6-linux-amd64.deb` / `Playlet-1.0.6-family-linux-amd64.deb`
- `Playlet-1.0.6-windows-x64-setup.exe` / `Playlet-1.0.6-family-windows-x64-setup.exe`

| 平台 | 本轮结果 |
| --- | --- |
| Linux 个人版 deb | 从已安装的 1.0.5 升级安装成功，`dpkg-query` 显示 `playlet 1.0.6 install ok installed` |
| Linux 家庭版 deb | 从已安装的 1.0.5 升级安装成功，`dpkg-query` 显示 `playlet-family 1.0.6 install ok installed` |
| Android 个人版/家庭版 APK | 构建成功并签名；本轮环境没有连接中的 Android 设备，未重新执行安装与界面检查 |
| Windows 个人版/家庭版安装包 | 通过 `cargo-xwin` 交叉构建 NSIS 安装包成功；未在 Windows 图形环境执行安装器 |

## 已知限制

- Jable 的真实站点列表在最终检查时返回 `upstream_changed`，需要后续站点适配。
- SupJav 的真实人机验证与验证后播放待用户在实际网络中通过应用内 WebView 完成；`cf_clearance` 绑定出口 IP 与 User-Agent 且会过期。
- Windows 安装包未代码签名；Android 仅包含 arm64-v8a 与 x86_64。
