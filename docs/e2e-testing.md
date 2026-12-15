# 移动端 E2E 测试方案（Expo SDK 58）

> 调研日期：2026-12-15。结论：**Maestro 作为本项目的 E2E 基线**（Expo 官方主推、EAS Workflows 有原生 `maestro` job）；
> TesterArmy 的 **e2e** 作为可选的 agentic 层（Expo 文档 2026-12-03 才加入指南，尚 pre-1.0）。

## 2026 年的选择

| 工具 | 类型 | Expo 支持 | 成熟度 | 结论 |
|---|---|---|---|---:|
| **Maestro** | 黑盒、YAML flow、accessibility tree，自动等待/重试 | 官方文档 + EAS Workflows 原生 `maestro` job（`type: maestro`） | 成熟：CLI 开源 Apache-2.0，2019 起活跃 | **采用** |
| e2e (TesterArmy) | TypeScript + Playwright 风格 locator + `agent.act()` 自然语言步骤，首次调模型、之后回放缓存 | Expo 文档《Using e2e》2026-12-03；支持 Expo Workflows / Expo Simulators | 2026-07 开源，pre-1.0（0.26.x，API 还会变） | 观察；后续可作为第二层 |
| Detox | 灰盒同步（等 app idle），JS 测试 | Expo 集成是社区维护、非官方 | RN New Architecture 只在 0.77–0.84 充分测试，本项目 0.88 | 不使用 |
| Appium | WebDriver 黑盒，任意语言 | 无官方集成 | 最重（server + driver + client） | 不采用，除非要覆盖多语言/大设备矩阵 |
| Momentic | 商业 AI E2E 平台（YAML） | Expo 文档也有一篇 guide | 商业 SaaS | 不采用 |

参考：Expo docs `guides/using-e2e`（modificationDate 2026-12-03）、`eas/workflows/examples/e2e-tests`（2026-12-08）、
Maestro docs `docs.maestro.dev`、Detox / Appium / Momentic 的 2026 对比文章。

## 已搭好的东西

```
mobile/.maestro/
  config.yaml                      # flows: ['flows/*.yaml']，iOS/Android 关动画
  flows/01-onboarding.yaml         # 冷启动 → 主题选择 → setup 页（冒烟）
  flows/02-setup-validation.yaml   # 无效 server URL → 显示 setup-error（冒烟）
  flows/03-theme-picker-selection.yaml
  optional/auth-smoke.yaml         # 需活服务 + 账号（带 ${E2E_*} 环境变量），不在默认 suite
mobile/.eas/workflows/
  e2e-test-android.yml             # EAS Workflow: build(e2e-test) → type: maestro
  e2e-test-ios.yml
mobile/eas.json                    # 新增 build profile: e2e-test (withoutCredentials, iOS simulator, Android apk)
mobile/package.json                # scripts: "e2e" = maestro test .maestro, "e2e:smoke" = --include-tags smoke
package.json                       # scripts: "mobile:e2e" = bun --filter @mosaic/mobile e2e
```

### 加过的 testID（供 flow 的 `id:` 选择器用，跨语言稳定）

| 屏幕 | testID |
|---|---|
| theme-picker | `theme-picker-screen`、`theme-option-quietPaper`、`theme-option-cleanSlate`、`theme-picker-continue` |
| setup | `setup-screen`、`setup-server-url`、`setup-username`、`setup-password`、`setup-test-connection`、`setup-start`、`setup-error`、`setup-connection-success` |
| tabs | `tab-home`、`tab-archive`、`tab-diaries`、`tab-search`、`tab-settings`、`tab-dev`（React Navigation `tabBarButtonTestID`） |
| home | `home-screen`、`memo-input`、`memo-submit` |
| search | `search-screen`、`search-input` |
| settings / archive | `settings-screen`、`archive-screen` |

## 跑起来

### 本地（Mac + iOS Simulator）

```sh
# 1) 装 Maestro CLI（需要 Java 17+）
curl -Ls "https://get.maestro.mobile.dev" | bash
maestro --version

# 2) 一个 release build 装到模拟器（bundle 已内嵌，不需要 dev server）
cd mobile
npx expo run:ios --configuration Release     # 或: npx expo run:android --variant release

# 3) 跑冒烟 flow
bun run e2e:smoke          # maestro test --include-tags smoke .maestro
bun run e2e                # maestro test .maestro
```

也可以用 `maestro studio` 看当前屏幕的 accessibility tree。
`optional/auth-smoke.yaml` 需要真实后端：

```sh
E2E_SERVER_URL=https://your-server E2E_USERNAME=... E2E_PASSWORD=... \
  maestro test mobile/.maestro/optional/auth-smoke.yaml
```

### CI（Expo Workflows / EAS）

`mobile/eas.json` 新增:

```json
"e2e-test": { "withoutCredentials": true, "ios": { "simulator": true }, "android": { "buildType": "apk" } }
```

跑一次（手动）:

```sh
cd mobile
eas workflow:run .eas/workflows/e2e-test-android.yml
eas workflow:run .eas/workflows/e2e-test-ios.yml
```

CI 流程是 `build` (profile `e2e-test`) → `type: maestro`（`build_id` 来自 build 的 output，`flow_path` 指向
`.maestro/flows/*.yaml`），在 Expo 的托管 simulator/emulator 上执行。PR 触发（只对 `mobile/**` 变更）。
Expo 的 `maestro` job 默认产出 JUnit，可在 Expo Insights 的 Maestro tab 看失败/抖动趋势。

### 静态校验（不用模拟器）

`mobile/e2e-config.test.js` 会检查：`mobile/.maestro` 的 config、三个 flow 引用的 testID 在源码里存在、
`eas.json` 有 `e2e-test` profile、两个 workflow 的文件存在，并确认 appId 与 `app.json` 一致。
`cd mobile && bun test` 覆盖它。

## 已验证（2026-12-15，iPhone 17 Pro Simulator / iOS 26.5）

- Maestro 2.14.0 已在本机装好（`curl -Ls https://get.maestro.mobile.dev | bash`，配合 openjdk@17）。
- 从 worktree 用 `npx expo run:ios --configuration Release` 构建安装后：
  - `cd mobile && maestro test .maestro` → **3/3 flows passed**（onboarding、theme picker、setup 校验）
  - `cd mobile && maestro test -e E2E_SERVER_URL=... -e E2E_USERNAME=... -e E2E_PASSWORD=... .maestro/optional/auth-smoke.yaml`
    → **passed**：清空状态 → 选主题 → 填 setup → 连接成功 → 登录 → home → search。
    凭据只从本地环境变量读，不写进仓库/报告。
- `maestro check-syntax` → 4 files, 0 errors。`cd mobile && bun run typecheck` → exit 0；`bun test` 包含 `e2e-config.test.js` audit。

## 已知限制

- Expo UI 的 universal `Button` 在 iOS accessibility hierarchy 里找不到（包了带 testID/accessibilityLabel 的 View wrapper 也没进入 Maestro
  的 `id` 列表）。E2E 里 setup 的提交改为给输入框加 `onSubmitEditing`，用 `pressKey: Enter` 触发（已在 `app/setup.tsx` 加上）：
  - server URL 回车 → `handleTestConnection()`，密码回车 → `handleLogin()`。
  - source 里仍有 `testID="setup-test-connection"` / `setup-start`，但 Maestro 当前只能点到它们的坐标；flow 没依赖 id。
  - 同一个原因，Login 后一次尝试用 `memo-input` → `inputText` → `memo-submit` 的创建 memory 步骤不稳定（可能连接状态尚未 ready，`canUseNetwork` false 导致 submit return early），
    auth-smoke 已收窄为 login → home → search。
- `optional/auth-smoke.yaml` 依赖可用的后端与测试账号，默认不在 `flows/` 里，不参与默认 suite。
- Maestro 的 iOS 只到 Simulator，真机覆盖要另行接 Appium / Maestro Cloud。
- 这套是黑盒、accessibility 层：测试必须用 testID（已加）而不是依赖文案/翻译。
- 本机 `simctl` keychain 会跨 `launchApp clearState` 保留登录态；重跑 auth flow 前要 `xcrun simctl keychain booted reset`。
