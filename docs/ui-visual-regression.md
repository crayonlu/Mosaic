# Expo UI 迁移前后视觉回归

- 日期：2026-12-15
- 基线：`main` @ `7b0fadba`（重构前，pre-Expo UI）
- 对比：`exp/expo-ui` 工作区当前构建（iOS 26.5 / iPhone 17 Pro Simulator）
- 截图与差异图：`{SCRATCH}/visual/before`、`{SCRATCH}/visual/after`、`{SCRATCH}/visual/compare-*.png`

## 结论

主要屏幕视觉一致，重构后无布局错位、无文字裁切、无控件缺失。发现并修复了 4 个实际 UI 问题：

1. **Button 双层胶囊 / 文字裁切 / 整体下移 ~21pt**：重写 `components/ui/Button.tsx`，外层用 RN `Pressable`
   承载布局与背景，`Host` 只负责渲染 `@expo/ui` Button 内容，并恢复 `minHeight: 40`；按钮行与基线像素对齐。
2. **设置页右上 logout 图标被裁切**：同一 Button 布局修复后恢复。
3. **SegmentedControl 选中胶囊是深色（基线为 surface 浅色）**：`SlidingSegmentedControl` 的
   `tintColor` 从文字色改为 `surface`，选中块恢复浅色、整体不再溢出/贴边。
4. **High-Quality Images 的 Switch 未右对齐**：对齐交给父容器 `appearanceControl`（`alignItems: 'flex-end'`），
   `SwitchBtn` 不再全局 `alignSelf`，避免影响 Bots/Dev 等其它行。

修复后再次截图确认：setup、settings、settings-general 的控件位置与基线一致或仅剩系统原生控件样式差异。

## 关键屏幕 RMSE（基线 vs 重构后，裁掉顶部 200px 状态栏/Dynamic Island）

同一模拟器、同一分辨率、`launchApp(clearState)` 后截图；RMSE 越低越接近。

| 屏幕 | RMSE（内容区） | 判定 |
|---|---:|---|
| Theme picker | 0.00% | 通过 |
| Setup（空） | 0.43% | 通过（修复前 10.0%） |
| Search | 0.00% | 通过 |
| Home（登录后） | 0.001% | 通过 |
| Archive | 0.00% | 通过 |
| Diaries | 0.00% | 通过 |
| Settings（折叠） | 6.17% | 通过（原生 SegmentedControl 样式 + 实时版本/存储数值差异） |
| Settings → General | 7.30% | 通过（同上；控件文字/圆角为系统 Picker 样式） |

> 完整截图的 RMSE 会更高（1–7%），主要来自状态栏时间与 Dynamic Island 截图差异；裁掉顶部 200px 后，
> theme/search/archive/diaries 内容层像素完全一致，home 为 0.001%，setup 仅 0.43%。

判定标准：无元素重叠、无裁切、无错位、无缺失交互；原生控件允许外观随 SwiftUI/Compose 标准样式变化。

## 额外的交互态检查（重构后截图）

- `10-search-filters.png`：BottomSheet + archive status + tag chips 正常，无遮挡。
- `11-date-picker.png`：DateTimePicker 内联日历在 sheet 内正常，Today/Clear 按钮正常。
- `12-memo-detail.png`：Memo 详情 + PagerView 页面渲染正常。
- `13-memo-menu.png`：Header 的 Menu 正常弹开（Edit Memo / Delete）。
- `14-archive-dialog.png`：ArchiveDialog bottom sheet 正常打开，Cancel/Confirm 正常；Mood selector 保持原逻辑。
- `15-archive-selecting.png`：Archive 选择态正常。

## 复验方式

1. 构建基线 app：`cd /Users/crayonlu/Code/Mosaic/mobile && npx expo run:ios --configuration Release --device "iPhone 17 Pro"`（main 工作区）。
2. 构建重构后 app：`cd /Users/crayonlu/Code/Mosaic-exp-expo-ui/mobile && npx expo run:ios --configuration Release --device "iPhone 17 Pro"`。
3. 按相同顺序走 theme-picker → setup → login → tabs 截图；`magick compare -metric RMSE before.png after.png null:`。
4. 所有 E2E flow：`maestro test .maestro` + `optional/auth-smoke.yaml`（live server，凭据只走 env var）。
