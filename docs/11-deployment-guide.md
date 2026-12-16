# 11 - 部署与启动指引

错题本是本地单机应用：Go 后端（内嵌前端静态资源）编译为单个可执行文件，双击/一条命令即可启动，无需安装数据库或外部服务。

## 1. 前置条件

| 场景 | 需要安装 |
|------|---------|
| 直接运行已编译产物 | 无（产物在 `backend/dist/`） |
| 从源码构建 | Go 1.26+、Node.js 18+（仅前端构建需要） |

## 2. 快速启动（日常使用）

```bash
# 方式一：编译并启动，自动打开浏览器（推荐）
make run

# 方式二：直接运行已编译的产物（macOS 为例）
./backend/dist/cuotiben-darwin-amd64 serve --open --port 18080
```

启动后访问 **http://127.0.0.1:18080**。首次使用请在「设置」页填写 AI 配置（Base URL / API Key / 模型名），拍照识别、错因诊断等功能依赖云端多模态模型。

## 3. 开发模式（源码调试）

```bash
# 后端热跑（go run，改代码后重启生效，--debug 输出详细日志）
make dev-backend

# 前端热更新（Vite dev server，/api 自动代理到后端 18080）
make dev-frontend

# 重新编译前端并嵌入后端（改前端代码后）
make build   # = frontend + backend
```

开发模式下前后端同时启动：前端默认 http://localhost:5173（以终端输出为准），后端 18080。

## 4. 服务参数

```
cuotiben serve [--port N] [--open] [--debug] [--config PATH] [-child] [-version]
```

| 参数 | 说明 |
|------|------|
| `serve` | 子命令风格；也可省略直接跟参数 |
| `--port` | 监听端口，默认 18080；`0` 表示从 18080 起自动寻找可用端口 |
| `--open` | 启动后自动打开浏览器 |
| `--debug` | 调试模式，输出更详细日志 |
| `--config` | 配置文件路径，默认 `<数据目录>/config.yaml`（不存在会自动生成） |
| `-child` | 供 Electron 桌面壳使用的子进程模式，日常不需要 |
| `-version` | 打印版本号 |

## 5. 数据目录

所有用户数据（数据库、图片、配置、日志）集中在一个目录，跨平台路径：

| 系统 | 路径 |
|------|------|
| macOS | `~/Library/Application Support/cuotiben` |
| Linux | `$XDG_DATA_HOME/cuotiben` 或 `~/.local/share/cuotiben` |
| Windows | `%APPDATA%\cuotiben` |

目录内容：

```
cuotiben/
├── data.db          # SQLite 数据库（错题、图谱、训练记录）
├── config.yaml      # 配置文件（AI 配置等，首次启动自动生成）
├── port.lock        # 单实例锁（防止重复启动，异常退出后残留可手动删除）
├── logs/
│   └── cuotiben.log # 运行日志（排障先看这里）
├── uploads/         # 提取任务临时图片（自动定期清理）
└── images/          # 已入库的错题原图、解答图片
```

**备份 = 整个目录拷走**；换电脑 = 拷贝整个目录到新机器相同位置。

## 6. 停止与重启

```bash
# 停止（找到并杀掉监听 18080 的进程）
lsof -ti:18080 | xargs kill

# 重启 = 停止后重新执行启动命令
lsof -ti:18080 | xargs kill; make run
```

启动失败提示端口被占用时：先按上述方式停止旧进程；若确认没有进程在跑（上次异常退出），删除 `<数据目录>/port.lock` 后重试。

## 7. 其它平台构建

```bash
make cross                # 交叉编译 macOS(arm64/amd64) / Linux / Windows 四平台产物到 dist/（本地全量）
make build-windows        # Windows 桌面版后端 -> desktop/bin/cuotiben-server.exe
make build-desktop-mac    # macOS 桌面版后端 -> desktop/bin/cuotiben-server（当前架构）
make build-desktop-linux  # Linux 桌面版后端 -> desktop/bin/cuotiben-server（x64）
```

### 桌面安装包（Electron 壳，macOS / Windows）

前端 + 后端 + electron-builder 一键打包（按目标架构编译匹配的后端，避免架构错配）：

```bash
scripts/package-desktop.sh mac arm64     # macOS arm64 -> desktop/release/AI-Cuotiben-*-mac-arm64.dmg
scripts/package-desktop.sh mac amd64     # macOS x64
scripts/package-desktop.sh win amd64     # Windows NSIS
scripts/package-desktop.sh linux amd64   # Linux AppImage + deb（不纳入 Release，仅本地可选）
```

### GitHub Actions 流水线

| 触发 | 工作流 | 产物 |
| --- | --- | --- |
| PR / push main | `ci.yml` | gofmt/vet/test + 前端 typecheck/build 门禁 |
| push tag `v*` | `release.yml` | macOS arm64/amd64 + Windows 裸二进制 → GitHub Release |
| push tag `v*` / 手动 | `packages.yml` | 桌面安装包矩阵（Win / macOS arm64+x64）→ artifact → Release |
| PR / push / 每周 | `codeql.yml` | 安全扫描 |
| 每周 | `dependabot.yml` | 依赖更新 PR |

```bash
# 发布：打 tag 即自动构建并发布
git tag v0.1.0 && git push origin v0.1.0
```

详见 [12 · 对比分析、借鉴功能计划与 GitHub 流水线](12-github-actions-plan.md)。

## 8. 常见问题

| 现象 | 处理 |
|------|------|
| 打开页面无响应 | 确认服务在跑：`curl -s -o /dev/null -w "%{http_code}" http://127.0.0.1:18080/` 应返回 200 |
| 拍照识别报「AI 尚未配置」 | 设置页填写 Base URL / API Key / 模型名并测试连通 |
| 摄像头打不开 | 浏览器地址栏授权摄像头权限；被其它应用占用时先关闭占用方 |
| AI 提取慢/失败 | 查看数据目录 `logs/cuotiben.log` 中 AI 调用耗时与错误；临时上传文件保留在 `uploads/`，可稍后重新分析 |
