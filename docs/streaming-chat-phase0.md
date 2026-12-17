# Bot 对话重构 Phase 0：技术验证结论（2026-12-16）

分支 `spike/streaming-chat`。验证代码在临时目录（Go 验证服务、协议测试、River 测试），App 内是隐藏路由 `mobile/app/spike-chat.tsx`（`mosaic://spike-chat?flavor=github`）。

## 结论汇总

| 项                                           | 结果                         | 关键数据 / 发现                                                                                                                                                                |
| -------------------------------------------- | ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Go + go-sse 输出 AI SDK UI Message Stream v1 | 通过                         | `ai@7.1.7` 的 `DefaultChatTransport` + `readUIMessageStream` 解析 5 个场景全过：完整流、结束后 204、断开后完整回放无重复、`Last-Event-ID` 续传、首 chunk 立即到达              |
| `statusRecorder` 缺 `Unwrap()`               | 已证实是阻断项               | 包一层不带 `Unwrap` 的 ResponseWriter，SSE 直接 500                                                                                                                            |
| openai-go v3 流式                            | 通过（模拟流）               | `ChatCompletionAccumulator` 按 index 拼出 2 个分片 tool_calls、finish_reason、usage。`reasoning_content` 在 `ExtraFields` 里但 `Valid()` 为 false，要从 `delta.RawJSON()` 解析 |
| River v0.51                                  | 通过                         | 事务回滚不留 run 和任务；`UniqueOpts.ByArgs` 去重；`JobCancel` 110ms 停止并保留部分进度；模拟崩溃后卡住任务 2s 内被救援                                                        |
| nginx 缓冲                                   | 通过                         | 文档示例 / 推荐配置、带或不带 `X-Accel-Buffering` 四种组合都逐步推送（首 chunk 2–26ms）。空闲超时未测                                                                          |
| `useChat` + `expo/fetch`                     | iOS / Android Release 均通过 | 首 token 25–31ms；中途断开文字停住（Android 断开后 4s 不再增长）；续传恢复完整 63 字符、无重复消息；不需要额外 polyfill                                                        |
| `react-native-enriched-markdown` 1.2.0       | iOS 通过，Android 待真机     | iOS 流式 ~740 帧 0 慢帧、最长 22ms；`flavor="github"` 才渲染表格，淡入照常                                                                                                     |
| LegendList 3.9                               | 通过                         | `alignItemsAtEnd` + `maintainScrollAtEnd` 底部跟随正常                                                                                                                         |
| `@assistant-ui/react-native`                 | 不引入                       | 0.1.x，自带状态层并依赖 assistant-cloud，与 `useChat` 重复                                                                                                                     |

## 对计划的修订

1. **markdown 流式 API**：没有 `createMarkdownStream`。做法是把不断变长的 `markdown` 字符串传给 `EnrichedMarkdownText`，加 `streamingAnimation`；bot 回复用 `flavor="github"`，用 `streamingConfig` 控制表格 / 代码块 / 媒体的未完成状态。
2. **go-sse 用法**：用 `Joe` + 自定义 Postgres `Replayer`。Last-Event-ID 为空时从 run 开头完整回放（AI SDK 续传约定），数字 ID 时从该 seq 之后回放；订阅客户端包一层，写完 `[DONE]` 后取消 ctx 结束连接。
3. **思考字段**：openai-go 适配器从 `delta.RawJSON()` 读 `reasoning_content`。
4. **依赖安装**：`react-native-enriched-markdown` 的 postinstall 会下载 tree-sitter 语法和 RaTeX，需要加入根 `trustedDependencies`（不需要数学公式时可在 package.json 的 `enriched-markdown` 块里关闭）。
5. **Android 构建**：依赖变多后 R8 在 2 GB 堆下 OOM，`org.gradle.jvmargs` 需要提到 `-Xmx6g`。`mobile/android` 是生成目录，要通过 Expo config plugin（已有 `plugins/withProguardRules` 可以参考）或 `expo-build-properties` 固化。
6. **聊天 UI 原语**：不用 assistant-ui，直接 `useChat` + 自己的组件。

## 线上配置

provider `openai`（OpenAI 兼容），base URL `api.ppio.com`，模型 `tencent/hy4-flash`，支持视觉和思考，maxTokens 4096。

## 还没验证的

- **真实 provider 的流式格式**：需要一个 API key（服务端只返回 key 后四位），确认 `tencent/hy4-flash` 的思考字段名和 tool_calls 分片格式。
- **真机帧率**：Android 模拟器没开 GPU（软件渲染下滚动首页本身就 81% 卡顿帧），数据无效；iOS 只测了 JS 线程。需要真机上用 Perf Monitor / Instruments 测原生 UI 线程。
- **代理空闲超时**：工具调用或长时间思考下，`proxy_read_timeout` 60s 是否会断，靠 15s 心跳规避，部署后实测。
- **线上反向代理**：实际用的是哪种代理、是否有 CDN / gzip。

## 清理项（进入 Phase 1 前）

- 删除 `mobile/app/spike-chat.tsx`。
- 本地 `mobile/android` 的 `usesCleartextTraffic` 是验证用的临时改动（gitignore，不提交）；Gradle 堆内存要改为通过插件固化。
- 临时 Postgres 容器 `mosaic-spike-pg`、nginx 容器、Go 验证服务进程可以停掉。
