# Playlet 客户端契约

Android（Flutter）与桌面（Tauri/Vue）客户端只通过 Go 动态库暴露的单入口同步调用核心，不直接访问数据库、站源文件或网络。

## FFI 入口

动态库导出两个 C 符号（由 `native/bridge` 生成，`c-shared` 构建）：

```c
char *PlayletRequest(const char *requestJson);
void PlayletFree(char *response);
```

- `PlayletRequest` 接收一个 UTF-8 JSON 对象，返回堆分配的 UTF-8 JSON 响应；调用方必须用 `PlayletFree` 释放（包括错误响应）。
- 请求对象是**扁平**的：`action` 加各动作自己的参数（如 `session`、`source`、`page`），不是 `{action, params}` 嵌套结构。请求上限 12 MiB（`prepareModule` 可携带 ZIP Base64）。
- 响应为 `{"ok":true,"data":...}` 或 `{"ok":false,"error":"可读错误文本"}`。
- 首次调用前客户端执行 `{"action":"initialize","root":"/abs/app/data","family":false}`，初始化 SQLite、代理配置、模块目录与封面缓存。`root` 必须是绝对路径且同一进程内不可更改；`family` 为 `true` 或内核以 `family` 通道编译时，启用家庭版限制。
- 所有调用同步执行；客户端把耗时操作放在后台 isolate/线程，搜索/封面等读取通过 `readId` 与 `cancelRead` 取消。

## 主要动作

| 分组 | 动作 |
| --- | --- |
| 启动/账号 | `initialize`、`register`、`login`、`logout`、`me`、`users`、`updateUser`、`library`、`save`、`forget`、`storage`、`clearCache` |
| 发现与媒体 | `sources`、`catalog`、`categories`、`detail`/`metadata`、`cover`、`resolve`、`fallback`、`danmaku`、`rankings`、`rankingBoards`、`suggestions`、`followCheck`、`localPlayback`、`cast`、`release` |
| 站源管理 | `modules`、`moduleIndex`/`moduleStore`、`refreshCatalog`、`moduleRepositories`、`addModuleRepository`、`removeModuleRepository`、`setModuleRepositoryEnabled`、`prepareModule`、`installModule`、`uninstallModule`、`enableModule`、`disableModule`、`exportModule`、`sourceAccount`、`sourceLogin`、`sourceLogout`、`addSource`、`removeSource`、`customSources` |
| 成人锁（个人版） | `adultStatus`、`adultSetup`、`adultUnlock`、`adultLock` |
| 代理 | `proxyState`、`saveProxy`、`deleteProxy`、`setDefaultProxy`、`setSourceProxy`、`testProxy` |
| 下载/投屏 | `downloads`、`enqueueDownloads`、`controlDownloads`（`pause`/`resume`/`remove`）、`cast` |
| 同步 | `syncStart`、`syncJoin`、`syncStatus`、`syncConfirm`、`syncCancel` |

`save`/`forget` 用于片库收藏、追剧与进度；`resolve` 返回回环网关播放地址与会话，`release`/`localPlayback` 关闭会话。具体字段以客户端 `services` 与 `native/service` 实现为准；站源回调契约见站源仓库 `spec/source-api-v1.md`。

## 频道与权限

- 核心安装/登录校验 `session` 对应的本地用户；管理操作要求管理员。家庭版额外拒绝限制级模块、自定义 MacCMS 源、自建站源仓库、ZIP 导入导出、`exportModule`、`sourceLogin` 等，错误文本为「没有此操作的权限」或具体提示。
- 个人版限制级模块需要管理员先 `adultSetup` 设置 PIN，再 `adultUnlock` 解锁；解锁状态按登录会话记录在数据库，`adultLock` 或登出立即撤销；未解锁时限制级目录、模块和站点对普通用户不可见且不可调用。

## 播放网关

`resolve`/`localPlayback` 返回本地回环地址与播放会话标识。客户端播放器只访问 `127.0.0.1` 网关；网关负责鉴权头注入、域名白名单、CENC 解密和 HLS 改写。播放会话应尽快由客户端 `release` 释放远端连接与临时文件。回环网关地址始终绕过代理。

## 版本策略

核心版本号与客户端版本号一致（1.0.3）。站源清单的 `minAppVersion` 由核心按应用版本校验；客户端与动态库需同批构建，避免 FFI 契约漂移。
