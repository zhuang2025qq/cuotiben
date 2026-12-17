# 12 · 对比分析、借鉴功能计划与 GitHub 流水线

记录日期：2026-12-16  
对比对象：本项目 `cuotiben` vs 参考项目 `/Users/shanrong/wrong-notebook`（fork 自 wttwins/wrong-notebook）

---

## 1. 两项目对比结论

### 1.1 本项目优势

| 维度 | cuotiben | wrong-notebook |
| --- | --- | --- |
| 技术栈 | Go + Vue3，单二进制、无运行时依赖 | Next.js + Prisma + Node，安装包需要运行 Node |
| 知识图谱 | 870 知识点 + 先修链 + 3627 内置题的图谱引擎（`internal/kg`） | 知识点标签，无图谱结构与先修关系 |
| 知识诊断 | 逐题诊断 → 掌握报告 → 先修回溯 → AI 补题复用 | 无诊断式评估 |
| 成本控制 | 内置题库复用、每错题生成上限、图片本地预处理省 ~40% vision token | 每次举一反三调用 AI |
| 交互差异化 | 苏格拉底式多轮答疑 | 重新生成解答 |
| 部署 | 单文件 + go:embed，交叉编译极简单；安卓单机版只需内嵌 Go 二进制 | 依赖 Prisma 引擎平台绑定，安卓要内置 Node + Prisma 交叉编译 |
| 文档 | 11 份结构化文档 | 100KB README |

### 1.2 本项目落后之处（需补齐）

- **CI/CD**：此前无任何 `.github/` 配置
- **跨平台安装包**：此前只有 Windows NSIS + 三平台裸二进制
- **测试覆盖**：仅 7 个 `_test.go`，前端 0 测试
- **账号体系**：单用户 MVP（定位如此，暂不做）
- **功能面**：缺复习闭环、组卷打印、多题录入、数据导出等

---

## 2. 可借鉴功能：8 条实施计划（按优先级排序）

> 来自 wrong-notebook 的功能对照筛选，按「投入产出比 → 用户留存」排序。

### 第一梯队（建议 MVP 收尾期就做）

| # | 功能 | wrong-notebook 参考 | 本项目现状 | 改造要点 | 预估 |
| --- | --- | --- | --- | --- | --- |
| 1 | **复习闭环（SRS）** | 艾宾浩斯间隔 1/2/4/7/15/30 天、今日复习、掌握概率 | 有训练记录，无调度 | 后端加 `review_schedule` 表与调度接口；前端"今日复习"页；复用训练判分 | 2–3 天 |
| 2 | **错题组卷与打印** | 从错题/知识点组卷、A/B 卷、打印、回填结果 | 无 | 打印模板（HTML/PDF）、按知识点均衡抽题、题号 | 2–3 天 |
| 3 | **导入前人工确认** | 识别结果先在校对页确认再入库 | 有上传确认流程，可对齐 | 核对现有 `questions/upload` 流程，补齐候选知识点编辑 | 0.5–1 天 |
| 4 | **多题录入 / 自动分题** | 一张图多题、本地规则按题号分题、拼接 | 单题为主 | 本地规则优先，AI 分题兜底；后端接口扩展 | 1–2 天 |
| 5 | **图片裁剪增强** | 多题框选、多张连续录入、旋转/缩放 | 已有裁剪框选 | 补"一次多张""旋转 90°""拼接" | 1 天 |

### 第二梯队（工程能力，与流水线直接相关）

| # | 功能 | 说明 | 预估 |
| --- | --- | --- | --- |
| 6 | **安全基线** | CodeQL + dependabot（本次已补） | 已做（S2） |
| 7 | **外部知识点体系导入** | 导入 cn-math-taxonomy 全量 3300 知识点，与内置体系共存（`docs/08` P4-A 已规划） | 2–3 天 |
| 8 | **首次使用引导** | 单机版简化为"首次配置 AI Key 引导" | 0.5–1 天 |

### 明确不做（现阶段）

Docker/NAS 多形态、TTS、GeoGebra 演示、SVG 动画讲解、多用户/共享错题本、MCP 服务——成本高或偏离 MVP 定位。

---

## 3. 跨平台方案（macOS / Windows / Android）

### 3.1 macOS（✅ 本次完成）

- `desktop/package.json` 增加 `mac` 目标（`dmg` + `zip`，x64 + arm64）；
- `desktop/main.js`：`serverBin()` 支持跨平台与按架构查找；macOS 增加应用菜单；
- `mk` 目标：`make build-desktop-mac`；通过 `scripts/package-desktop.sh mac arm64|amd64` 一键打包；
- 未签名用 `identity: null`（electron-builder 25 的正确写法），首次打开需在「系统设置 → 隐私与安全性」放行；
- 验证：本机 `scripts/package-desktop.sh mac arm64` 产出 `AI-Cuotiben-0.1.0-dev-mac-arm64.dmg`（~105MB），打包内后端 `-child` 协议、`/api/v1/health`、Electron 壳加载页面均已实测通过。

### 3.2 Windows（已有，本次补便携版可选）

- 现有 NSIS 一键安装继续可用；`packages.yml` 已加入 Windows 矩阵。
- 未签名会有 SmartScreen 警告；后续可选接入 SignPath 免费开源签名。

### 3.3 Linux（暂不发布安装包）

- 需求确认：Linux 桌面安装包（AppImage/deb）与 linux 裸二进制**不纳入 GitHub Release**，已从 `packages.yml` / `release.yml` 的发布矩阵移除；
- `desktop/package.json` 的 `linux` 目标与 `scripts/package-desktop.sh linux amd64` 仍保留，需要时可本地打 Linux 包。

### 3.4 Android（S4 阶段，待做）

**方案**：安卓单机版 = 原生壳（WebView）+ 内嵌 Go 二进制。

```
APK:
  原生 Android 壳（WebView + 权限处理）
     └─ 启动 Go 服务（从 nativeLibraryDir 执行名为 libcuotiben.so 的 Go 二进制）
     └─ WebView 加载 http://127.0.0.1:<port>
```

关键点（相比 wrong-notebook 更简单——不需要 Node/Prisma）：

1. Go 交叉编译 Android 目标（`GOOS=android GOARCH=arm64`，需要 NDK 的 clang 工具链，或 gomobile）；
2. 把二进制改名为 `libcuotiben.so` 打包进 `jniLibs` / assets，运行时从 `nativeLibraryDir` 执行；
3. Android 壳需要：`CAMERA`/存储权限、`WebChromeClient.onShowFileChooser`（文件选择）、`DownloadListener`（导出）、前台 Service 保活；
4. 后端数据目录通过 `-data-dir`（新增参数）传入应用私有目录，绕开 `os.UserConfigDir()`；
5. 工作目录建议：新建 `android/` Gradle 工程，CI 用 `actions/setup-java@v4` + `gradle assembleRelease`。
6. 预估 3–5 天。

---

## 4. GitHub 流水线（S2，✅ 本次完成）

新增文件：

| 文件 | 作用 |
| --- | --- |
| `.github/workflows/ci.yml` | PR/push 门禁：gofmt 检查 + go vet + go test；前端 typecheck + build；桌面 main.js 语法与 electron-builder 配置校验 |
| `.github/workflows/release.yml` | tag `v*` 触发：裸二进制构建（darwin arm64/amd64、windows amd64；Linux 不发布）→ 汇总到 GitHub Release |
| `.github/workflows/packages.yml` | tag `v*` 或手动触发：桌面安装包矩阵（Windows NSIS / macOS arm64+x64；Linux 不发布）→ 产物 artifact → tag 时汇总上传 Release；Android 占位 job |
| `.github/workflows/codeql.yml` | CodeQL 安全扫描（go + javascript-typescript） |
| `.github/dependabot.yml` | 每周依赖更新（backend gomod、frontend npm、desktop npm、github-actions） |

**发布流程**：

```bash
# 1. 推送 tag 触发全套构建与发布
git tag v0.1.0 && git push origin v0.1.0
# 2. GitHub Release 自动附带：裸二进制 + 各平台安装包
# 3. 也可在 Actions 页面手动 Run workflow（packages.yml）做打包验证
```

**注意**：
- 仓库未签名：macOS 首次打开需系统设置放行，Windows 有 SmartScreen 警告（后续可接 SignPath）。
- 桌面打包统一走 `scripts/package-desktop.sh`，它先按目标架构编译匹配的 Go 二进制再调用 electron-builder——避免"多架构包内二进制架构错配"的问题（electron-builder 会照搬 `desktop/bin/cuotiben-server`）。
- `desktop/package.json` 的 `mac.target` / `linux.target` 不写 `arch` 列表，由脚本的 `--arm64`/`--x64` 控制单架构。

---

## 5. 后续推进计划

> 状态标记：`✅ 已完成` / `🔵 进行中` / `⬜ 待开始` / `⏸ 暂缓`

### 5.1 阶段路线（按依赖与收益排序）

| 阶段 | 目标 | 交付物 | 预估 | 状态 |
| --- | --- | --- | --- | --- |
| **S4** | Android 单机版壳 | `android/` Gradle 工程 + WebView 壳 + 内嵌 Go 二进制；CI `android` job 产出 APK | 3–5 天 | ⬜ |
| **S5-1** | 复习闭环（SRS） | `review_schedule` 表 + 调度接口 + 「今日复习」页 | 2–3 天 | ⬜ |
| **S5-2** | 错题组卷与打印 | 组卷接口 + 打印模板（HTML/PDF）+ 结果回填 | 2–3 天 | ⬜ |
| **S5-3** | 导入前人工确认对齐 | 核对 upload 流程 + 候选知识点编辑 | 0.5–1 天 | ⬜ |
| **S5-4** | 多题录入 / 自动分题 | 本地分题规则 + AI 兜底 + 接口扩展 | 1–2 天 | ⬜ |
| **S5-5** | 图片裁剪增强 | 一次多张、旋转 90°、拼接 | 1 天 | ⬜ |
| **S5-6** | 外部知识点体系导入 | cn-math-taxonomy 全量导入，多体系共存 | 2–3 天 | ⬜ |
| **S5-7** | 首次使用引导 | 首次配置 AI Key 引导 | 0.5–1 天 | ⬜ |
| **S6** | 桌面签名（可选） | Windows SignPath / macOS Developer ID | 2 天 | ⏸ |
| **S7** | 工程加固 | 真实打包冒烟 + 前端 vitest + 后端测试补齐 | 2–3 天 | ⬜ |

> 安全基线（CodeQL + dependabot）与 CI/发布流水线已完成，归入 S2，见 §4。

### 5.2 S4 · Android 壳 — 任务清单

- [ ] 新增 `-data-dir` 启动参数，允许显式指定数据目录（绕开 `os.UserConfigDir()`）
- [ ] `backend/internal/platform` 支持数据目录注入
- [ ] 新建 `android/` Gradle 工程（minSdk 26，targetSdk 35）
- [ ] Go 二进制交叉编译为 `libcuotiben.so`（`GOOS=android GOARCH=arm64`）
- [ ] WebView 壳：启动本地服务、加载 `http://127.0.0.1:<port>`、`onShowFileChooser`、`DownloadListener`、相机权限、前台 Service 保活
- [ ] `.github/workflows/packages.yml` 的 `android` job 接入构建（替换占位）
- [ ] 真机冒烟：安装、启动、拍照录入、AI 调用、退出

**验收**：APK 可在 Android 8.0+（arm64）安装运行，拍照识别、错题列表、健康检查 `ok`，卸载自动清理数据目录。

### 5.3 S5 · 借鉴功能第一梯队 — 验收标准

| 条目 | 验收标准 |
| --- | --- |
| 复习闭环 SRS | 按 1/2/4/7/15/30 天间隔调度；「今日复习」列出到期题；做对进下一轮、做错从头开始；掌握状态随作答更新 |
| 组卷与打印 | 按错题/知识点组卷、可选题数与分值；打印 HTML/PDF；录入结果回写原题作答历史 |
| 导入前人工确认 | AI 识别结果先落草稿，校对页可改题干/知识点，确认后才入库；可关闭 |
| 多题录入 | 一张图多题可拆分；无题号时可选 AI 分题；失败可单独重试 |
| 图片裁剪增强 | 一次可选多张连续录入；支持旋转 90° 与多段拼接 |

### 5.4 依赖与风险

- **S4 Android**：依赖 NDK 交叉编译工具链（CI Runner 自带）与 `-data-dir` 参数；风险点在于执行权限（`nativeLibraryDir` 下的 `.so` 需可执行）与 WebView 媒体权限。
- **S5 功能**：依赖现有训练判分与训练记录（已具备）；组卷打印依赖前端打印 CSS，需避免与现有 KaTeX 渲染冲突。
- **S6 签名**：需外部账号与证书管理（Windows SignPath 免费开源可先试点），不阻塞前序阶段。

### 5.5 GitHub 侧配置待办（需仓库 Settings 操作）

- [ ] 仓库 Settings → Actions → Workflow permissions 确认允许读取（默认只读，写权限由各 job 单独声明，已满足）
- [ ] 如需桌面签名：配置外置 secrets（SignPath / Apple Developer ID），不要写进仓库
- [ ] 限制 Dependabot 噪声（可选）：对 major 升级设置 `ignore` 或降低 `open-pull-requests-limit`

---

## 6. 相关文件索引

- 打包脚本：`scripts/build-desktop-server.sh`、`scripts/package-desktop.sh`
- 构建入口：`Makefile`（`build-desktop-mac` / `build-windows`；`build-desktop-linux` 仅本地使用）
- 桌面配置：`desktop/main.js`、`desktop/package.json`
- 参考项目：`/Users/shanrong/wrong-notebook`（`packaging/` + `.github/workflows/`）
