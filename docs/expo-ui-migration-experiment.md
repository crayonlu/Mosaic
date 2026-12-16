# Expo UI 迁移实验报告（Expo SDK 58 / @expo/ui 58.1.2）

- 日期：2026-12-15
- 分支：`exp/expo-ui`（从 `main` 的 `7b0fadba22bc6bf6bdd708e9d89911bdc232e32d` 开出）
- Worktree：`/Users/crayonlu/Code/Mosaic-exp-expo-ui`
- 范围：`mobile/` app 的控件层
- 依赖：`mobile/package.json` 新增 `"@expo/ui": "~58.1.2"`，`bun.lock` 已更新（实际安装 `@expo/ui@58.1.2`）

> 版本说明：`expo@58.0.17` 的 `bundledNativeModules.json` 写的是 `@expo/ui ~58.0.22`，而 docs 当前
> Recommended version 是 `~58.1.2`。实验装的是 `58.1.2`（`bun add @expo/ui@~58.1.2`）。
> 前提：New Architecture 已开（`android/gradle.properties` 的 `newArchEnabled=true`），
> `react-native-worklets@0.13.0` 已在依赖里。

## 结果摘要

前序评估的候选清单全部落地：**10 / 10 在范围内的候选 MIGRATED，0 个 in-scope blocked**。
实测扩散面：**15 个源文件 import `@expo/ui`**（13 个 TSX + 2 个 TS）——
占 65 个 TSX 文件的 **23.1%**，占 15,807 行 TSX 的 **18.2%**（2,882 行，含两个 hook 文件）。
相对 main 的净差异：17 files changed, +224 / -778（不含本报告与新增测试）。

局限：没有 iOS/Android 模拟器，原生渲染无法真机验证；验证只到 JS/类型/Metro 打包层
（`bun run typecheck`、`bun test`、`npx expo export --platform ios`）。详见“限制”。

## 候选台账：MIGRATED

| # | 候选 | 新实现 | 改动文件 | 说明 |
|---|---|---|---|---|
| 1 | `@gorhom/bottom-sheet` → `@expo/ui/community/bottom-sheet` | 三个文件 3 处导入 | `app/_layout.tsx`（BottomSheetModalProvider）、`components/archive/ArchiveDialog.tsx`、`components/search/SearchFilters.tsx` | 删除 unsupported 的 `BottomSheetBackdrop`（import、`renderBackdrop`、`backdropComponent`）；再删掉 drop-in 类型里不存在的 `enableBlurKeyboardOnGesture`、`android_keyboardInputMode`。`BottomSheetScrollView`/`BottomSheetTextInput`/`BottomSheetModal`/`BottomSheetModalProvider` 兼容保留。`backgroundStyle`/`handleIndicatorStyle`/`keyboardBehavior` 等 API 兼容但原生无效，保留不报错。依赖已从 package.json 移除 |
| 2 | `react-native-pager-view` → `@expo/ui/community/pager-view` | 4 个文件 | `app/memo/[id].tsx`、`components/ui/media/MediaPreviewModal.tsx`、`hooks/usePagerJumpAnimation.ts`、`hooks/usePagerScrollGuard.ts` | ref 类型 `PagerView` → `PagerViewRef`（drop-in 不带同名类型）。注意事项：web 上会抛错（项目有 web platform）；iOS `onPageScroll`/`onPageScrollStateChanged` 仅 iOS 18+；不支持 vertical。依赖已从 package.json 移除 |
| 3 | `@react-native-masked-view/masked-view` → `@expo/ui/community/masked-view` | `components/memo/MemoCard.tsx` | 仅改 import 为 `{ MaskedView }`；props（`maskElement`/style）兼容 | 依赖已从 package.json 移除 |
| 4 | 自研 `DatePickerSheet` → `@expo/ui/community/datetime-picker` | `components/ui/DatePickerSheet.tsx` | 自研月历网格（~317 行）重写为 `DateTimePicker`（`display="inline"`, `presentation="inline"`, `accentColor`），保留原 props 接口，3 个调用方零改动；保留 Today/Clear 两个快捷按钮 | 去掉了原生日历上的 Reanimated FadeIn 和月份切换（原生控件自带） |
| 5 | 自研 `HeaderActionMenu` → `@expo/ui/community/menu` (`MenuView`) | `components/ui/HeaderActionMenu.tsx` | `items` → `MenuAction[]`（`attributes.destructive`）；`onPressAction` 用 `id=index` 回查 `onPress` | `icon`（lucide ReactNode）不转发：原生命令的 `image` 只收 SF Symbol 名/图片源，不能传 React 元素。改用系统 `Menu`/`DropdownMenu` 自带外观 |
| 6 | 自研 `SlidingSegmentedControl` → `@expo/ui/community/segmented-control` | `components/ui/SlidingSegmentedControl.tsx` | `values`/`selectedIndex`/`onValueChange`；`tintColor` 传 `textColor` | 保留原 props 接口（`surfaceMuted`/`surface`/`textMuted`/`radius` 只为 API 兼容，原生控件自己管样式）；去掉了 Reanimated 滑块 |
| 7 | 自研 `MoodDragBar` → `@expo/ui/community/slider` | `components/diary/MoodDragBar.tsx` | `minimumValue`/`maximumValue`/`step=1`/`onValueChange`（Math.round） | 去掉了 Gesture Handler + Reanimated 的手势实现；`maximumTrackTintColor`/`thumbTintColor` 仅 Android 生效 |
| 8 | `Button` 封装 → universal `@expo/ui` | `components/ui/Button.tsx` | `<Host seedColor={theme.primary}>` + `Button`（`variant` 映射 filled/outlined/text）+ `Row` + `Text`；loading 用 `ActivityIndicator` 作 children | 保留原 `ButtonProps` 全部字段（title/variant/size/disabled/loading/fullWidth/style/leftIcon/rightIcon）；15 个调用方零改动。去掉了 Pressable 的按压 Reanimated 缩放 |
| 9 | `Input` 封装 → universal `@expo/ui` TextInput | `components/ui/Input.tsx` | `<Host>` + `TextInput`；`value` 用 `useNativeState(value ?? '')` 并 useEffect 同步；`onChangeText` 写回 state + 回调 | 保留 label/error/showPasswordToggle + 原有调用用到的 props（placeholder/value/onChangeText/secureTextEntry/autoCapitalize/autoCorrect/keyboardType/editable/multiline/numberOfLines/autoComplete）。10 个调用方零改动 |
| 10 | `SwitchBtn` 封装 → universal `@expo/ui` Switch | `components/ui/SwitchBtn.tsx` | `<Host matchContents seedColor={theme.primary}>` + `Switch` | 保留本地乐观状态 `localValue` 逻辑；3 个调用方零改动 |

> 上述 8/9/10 三个封装被 `app/(tabs)/settings.tsx`（Button×3、Input×2、SwitchBtn×2、SlidingSegmentedControl×2）
> 与 `app/setup.tsx`（Input×3、Button×2）等屏幕直接消费，屏幕本身未改一行，只通过封装享受到 Expo UI。
> 也就是说 “settings/setup forms run on @expo/ui” 是通过这三个 wrapper 达成的。

2026-12-16 回退：#5 `HeaderActionMenu` 恢复为自研 `Modal` 菜单（`components/ui/HeaderActionMenu.tsx`），不再使用
`@expo/ui/community/menu`。原因是 iOS 26 系统 `Menu` 的阴影只有左右两侧可见、上下被裁掉；自研菜单使用居中阴影
（`shadowOffset {0,0}`）且不加 `overflow: hidden`，四边阴影对称。`icon` 也随自研菜单恢复。其余 7 项 MIGRATED 不变。

## 候选台账：BLOCKED（未迁移，含原因）

| 候选 | 状态 | 具体 blocker |
|---|---|---|
| `ScreenHeader` | BLOCKED | 没有 universal header 组件；`@expo/ui/swift-ui` 的 NavigationStack/Toolbar 仅 iOS，且需要整棵 SwiftUI 容器；它还要接任意 ReactNode 插槽 |
| `Badge` | BLOCKED | Badge 只有 `@expo/ui/jetpack-compose`（Android-only），无 SwiftUI/universal 版本 |
| `Loading` / `ActivityIndicator`（13 处） | BLOCKED | 无 universal 进度指示组件；只有 iOS `ProgressView` 和 Android `LoadingIndicator`，平台分叉 |
| `Toast` | BLOCKED | 无 toast 原语（Android 只有 Snackbar，iOS 没有）；现有 Toast 是 zustand + Reanimated |
| `Skeleton` | BLOCKED | 无 skeleton 原语；现有实现靠 Reanimated shimmer |
| `Modal`（11 处） | BLOCKED | 没有通用 modal 原语；只有平台 Alert/AlertDialog 这类对话框 |
| `ScrollView`（19 处） | BLOCKED | universal ScrollView 存在，但它的子节点必须是 Host 内原生树（里面没有 Yoga）；要改会把整棵布局树改成 Row/Column，属于整屏重写 |
| `FlatList`（3 处） | BLOCKED | universal `List` 是另一套 API（没有 data/renderItem，要用 `List.ForEach`），不是 drop-in，需整段重写 |
| `RefreshControl`（3 处） | BLOCKED | 只能通过 `List.onRefresh` 使用；依赖上面 FlatList→List 的重写 |
| RN `Text`（232 处） | BLOCKED | universal `Text` 不支持嵌套 Text，且每个文本节点都要在 Host 内 → 全树布局重写 |
| `Pressable` / `TouchableOpacity`（118 处） | BLOCKED | 它们是通用按压容器，不是 Button；转 universal Button 要重排布局（无 StyleSheet），还要逐处做无障碍映射 |
| 直接使用的 RN `TextInput`（11 处） | BLOCKED | 只迁了 `Input` 封装；`components/editor/*`、`components/search/SearchInput.tsx`、`components/diary/DayPageView.tsx` 里的直接用法需逐个加 Host + `useNativeState` 重写 |
| `TagInput`（386 行） | BLOCKED | 复合组件：Reanimated 建议列表 + TextInput，非单一控件 |
| `MemoInput` / `SearchInput` | BLOCKED | TextInput + Reanimated 键盘动画，不是独立控件 |
| 整屏转换（11 个路由页） | BLOCKED | 屏幕全是 StyleSheet/Yoga + Reanimated 布局；Expo UI 无 flexbox/无主题；本次只迁控件层（settings/setup 已通过 wrapper 用上 Expo UI） |
| `MoodHeatMap`（378 行） | BLOCKED | react-native-svg 自绘热力图，无对应原语 |
| `MarkdownRenderer`（486 行） | BLOCKED | markdown-it 渲染到 RN Text，无对应组件 |
| `FullScreenEditor` 及 editor 组件 | BLOCKED | Reanimated + Modal + RN TextInput 组合 |
| media 预览（ImagePreviewContent / VideoPreviewContent / MediaPreviewModal 其余部分） | BLOCKED | Reanimated + gesture-handler + expo-video；只有 PagerView 换掉 |
| `DiaryPagerScreen` / `DayPageView` | BLOCKED | `react-native-infinite-pager` 无 drop-in，且全部 Reanimated |
| `BotThreadSheet` / `BotReply*` | BLOCKED | Reanimated + Modal + 长列表 |
| `theme-picker` | BLOCKED | Reanimated 入场动画 + 自定义卡片 |
| `expo-image` 的 `Image`（17 处） | BLOCKED | universal 无对应图片组件（SwiftUI/Compose Image 只支持 SF Symbol/本地资源，不支持 url+auth headers） |
| `expo-linear-gradient` / `react-native-svg` / `expo-video` / `react-native-webview` | BLOCKED | 无 Expo UI 等价物 |
| `react-native-draggable-grid` | BLOCKED | 无 drop-in，gesture 驱动的拖拽重排 |
| `Select` / `ModelCombobox` | BLOCKED（dead code） | 仓库内无任何导入，未迁 |
| SwiftUI-only 47 项 / Jetpack-Compose-only 52 项 | 未采用 | 项目 `platforms` 含 web，且要求一套 tree；用平台专属组件会分裂成两套平台树（不在本实验范围） |

## 实测覆盖（measured coverage）

| 指标 | 数值 |
|---|---:|
| 迁移前 TSX 文件 / 行 | 65 / 16,346 |
| 迁移后 TSX 文件 / 行 | 65 / 15,807 |
| import `@expo/ui` 的源文件 | 15（13 TSX + 2 TS） / 65 TSX = 23.1% |
| 这些文件的代码行 | 2,882 / 15,807 = 18.2% |
| 候选清单完成度 | 10 / 10 in-scope MIGRATED；BLOCKED 已逐条列在上表 |
| 依赖 diff | +`@expo/ui@58.1.2`；−`@gorhom/bottom-sheet`、−`react-native-pager-view`、−`@react-native-masked-view/masked-view` |
| 相对 main 的 diff | 17 files changed, +224 / -778（不含本报告、新增测试） |

导入分布（`grep -rho "from '@expo/ui[^']*'" ... | sort | uniq -c`）：
`@expo/ui` ×3 文件(4 行)、`@expo/ui/community/bottom-sheet` ×3、`@expo/ui/community/pager-view` ×4、
`datetime-picker` ×1、`masked-view` ×1、`menu` ×1、`segmented-control` ×1、`slider` ×1。

## 复验命令（re-check）

在 worktree 的 `mobile/` 下：

```sh
cd /Users/crayonlu/Code/Mosaic-exp-expo-ui/mobile
bun run typecheck                      # exit 0
bun test                               # 14 pass (9 baseline + 5 migration audit)
npx expo export --platform ios \
  --output-dir <SCRATCH>/expo-ios-export   # exit 0, 产出 .hbc bundle
```

结构性审计（可选）：

```sh
grep -rl "from '@expo/ui" app components hooks | wc -l          # 15
grep -rn "@gorhom/bottom-sheet\|react-native-pager-view\|@react-native-masked-view/masked-view" app components hooks   # 无输出
grep -rn "BottomSheetBackdrop" app components | wc -l            # 0
grep -rn "<Host" app components | wc -l                          # >= 3 (Button / Input / SwitchBtn)
```

隔离验证：

```sh
git -C /Users/crayonlu/Code/Mosaic worktree list --porcelain   # 含 /Users/crayonlu/Code/Mosaic-exp-expo-ui [exp/expo-ui]
git -C /Users/crayonlu/Code/Mosaic-exp-expo-ui branch --show-current   # exp/expo-ui
git -C /Users/crayonlu/Code/Mosaic status --short               # 仍只有原有的 untracked AGENTS.md、android/
```

## 限制 / 未验证

- 没有模拟器/真机：原生 `Host` 渲染、SwiftUI/Compose 实际样式、手势行为只能由 JS 层检查（typecheck + export）推断。
  未做 `pod install` / 原生构建（worktree 里 `mobile/android`、`mobile/ios` 不在 git 中，无法构建）。
- `npx expo export --platform web` 在 baseline 就失败（`codegenNativeCommands is not a function`），
  与本实验无关；且 `@expo/ui/community/pager-view` 在 web 会抛错。不用 web 导出做 gate。
- 新实现为行为等价 + 主题色近似：原生控件外观由系统决定（如 iOS `Menu`、`DateTimePicker`），无法保持原来自定义像素级样式；
  `HeaderActionMenu` 的 icon、`DatePickerSheet` 的 month 切换 / 入场动画被丢弃。
- 安装 `@expo/ui`（含原生模块）后需在 dev-client 重新构建原生工程才可运行真机。
