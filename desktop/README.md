# AI错题本 · 桌面版打包指南（macOS / Windows）

Electron 壳 + Go 后端。macOS 产出 DMG/ZIP，Windows 产出 NSIS 安装包。（Linux 目标保留为本地可选，不纳入 GitHub Release 发布矩阵。）

## 目录结构

```
desktop/
├── main.js              # Electron 主进程（拉起后端、窗口、权限、生命周期）
├── package.json         # electron-builder 配置（win/mac/linux）
├── build/icon.ico       # Windows 图标
├── build/icon.png       # macOS / Linux 图标（原创绘制，无版权风险）
├── bin/cuotiben-server* # Go 后端（构建脚本产出，勿提交；Windows 带 .exe）
└── release/             # 打包产物（勿提交）
```

## 一键打包（推荐）

在项目根目录执行（脚本会先构建前端、按目标架构编译后端、再调用 electron-builder）：

```bash
bash scripts/package-desktop.sh mac arm64      # macOS arm64 -> desktop/release/AI-Cuotiben-*-mac-arm64.dmg
bash scripts/package-desktop.sh mac amd64      # macOS Intel
bash scripts/package-desktop.sh win amd64      # Windows x64 NSIS
bash scripts/package-desktop.sh linux amd64    # Linux x64 AppImage + deb（本地可选，不发布）
```

或通过 npm 脚本：

```bash
cd desktop
npm run dist:mac        # macOS arm64
npm run dist:mac:x64    # macOS x64
npm run dist:win        # Windows x64
npm run dist:linux      # Linux x64（本地可选）
```

> 脚本按目标架构编译**匹配架构**的 Go 后端再打包，避免「arm64 的 dmg 里塞了 x64 后端」的错配（electron-builder 会原样拷贝 `desktop/bin/cuotiben-server`）。

## 分步构建

### 1. 编译当前平台后端

```bash
make build-desktop-mac        # macOS 当前架构 -> desktop/bin/cuotiben-server
make build-windows            # Windows -> desktop/bin/cuotiben-server.exe
make build-desktop-linux      # Linux x64 -> desktop/bin/cuotiben-server
```

### 2. 打安装包

```bash
cd desktop && npm install
npx electron-builder --mac --arm64            # macOS arm64
npx electron-builder --win nsis --x64         # Windows NSIS
npx electron-builder --linux AppImage deb --x64
```

## 运行时行为

| 项 | 说明 |
|---|---|
| 数据目录 | macOS `~/Library/Application Support/cuotiben/`；Windows `%APPDATA%\cuotiben\`；Linux `~/.config/cuotiben/`（data.db / images / uploads / logs / config.yaml） |
| 后端端口 | 自动从 18080 选取（`config.yaml` server.port 可指定），只监听 127.0.0.1 |
| 进程生命周期 | Electron 壳 spawn 后端子进程；关窗/崩溃后端自动退出（stdin 保活双保险），无孤儿进程 |
| 摄像头 | 回环地址为安全上下文，壳内放行 media 权限，拍照可用 |
| 卸载 | 程序目录卸载；数据目录保留（卸载器不删用户数据） |

## 常见问题

- **macOS 首次打开提示"无法验证开发者"**（未签名）：在「系统设置 → 隐私与安全性」点「仍要打开」，或终端 `xattr -dr com.apple.quarantine /Applications/AI错题本.app`。
- **Windows SmartScreen 警告**（未签名应用首次运行）：点「更多信息」→「仍要运行」。
- **双击没反应**：看日志 `.../cuotiben/logs/cuotiben.log`；重复双击会聚焦已开窗口（单实例）。
- **换 AI 服务商**：编辑数据目录的 `config.yaml` 的 `ai` 段（OpenAI 兼容协议：智谱/DeepSeek/通义/Kimi 均可），改完重启应用。

## 开发调试（在 macOS 上跑壳）

```bash
make build-desktop-mac        # 生成 desktop/bin/cuotiben-server
cd desktop && npm install && npm start
```

环境变量 `CUOTIBEN_SERVER_BIN` 可强制指定后端路径。
