# AI错题本 · Windows 桌面版打包指南

Electron 壳 + Go 后端。产物为一键安装的 NSIS 安装包，双击桌面「AI错题本」即用。

## 目录结构

```
desktop/
├── main.js              # Electron 主进程（拉起后端、窗口、权限、生命周期）
├── package.json         # electron-builder 配置
├── build/icon.ico       # 应用图标（原创绘制，无版权风险）
├── bin/cuotiben-server.exe  # Go 后端（make build-windows 产出，勿提交）
└── release/             # 打包产物（勿提交）
```

## 打包步骤

### 1. 交叉编译 Windows 后端（任意机器，Mac 即可）

```bash
# 项目根目录：构建前端 + 交叉编译后端到 desktop/bin/
make build-windows VERSION=0.1.0
```

### 2. 在 Windows 机器上打安装包

前置：Windows 10 x64 + [Node.js 20+](https://nodejs.org/)。

```powershell
# 把整个 cuotiben 目录拷到 Windows 机器（或 git clone）
cd desktop
npm install          # 首次；国内网络可加 --registry=https://registry.npmmirror.com
npm run dist         # 产出 release/AI错题本 Setup 0.1.0.exe
```

### 3. 发布

把 `release/AI错题本 Setup 0.1.0.exe` 发给用户即可：
- 双击安装（无需管理员权限，装到当前用户目录）
- 桌面出现「AI错题本」图标，双击启动
- 首次启动生成 `%APPDATA%\cuotiben\config.yaml`，填入 API Key（或启动后在设置页填写）

## 运行时行为

| 项 | 说明 |
|---|---|
| 数据目录 | `%APPDATA%\cuotiben\`（data.db / images / uploads / logs / config.yaml） |
| 后端端口 | 自动从 18080 选取（`config.yaml` server.port 可指定），只监听 127.0.0.1 |
| 进程生命周期 | Electron 壳 spawn 后端子进程；关窗/崩溃后端自动退出（stdin 保活双保险），无孤儿进程 |
| 摄像头 | 回环地址为安全上下文，壳内放行 media 权限，拍照可用 |
| 卸载 | 程序目录卸载；数据目录保留（卸载器不删用户数据） |

## 常见问题

- **SmartScreen 警告**（未签名应用首次运行）：点「更多信息」→「仍要运行」。后续可购买代码签名证书消除。
- **双击没反应**：看日志 `%APPDATA%\cuotiben\logs\cuotiben.log`；重复双击会聚焦已开窗口（单实例）。
- **换 AI 服务商**：编辑 `%APPDATA%\cuotiben\config.yaml` 的 `ai` 段（OpenAI 兼容协议：智谱/DeepSeek/通义/Kimi 均可），改完重启应用。

## 开发调试（macOS 也可跑壳）

```bash
make build-windows                          # Windows 后端
cp backend/dist/cuotiben-darwin-arm64 desktop/bin/cuotiben-server  # Mac 后端（本地验证）
cd desktop && npm install && npm start
```

环境变量 `CUOTIBEN_SERVER_BIN` 可强制指定后端路径。
