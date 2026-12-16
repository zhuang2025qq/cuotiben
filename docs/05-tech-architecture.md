# 05 · 技术架构

本文档定义错题本应用的整体架构、技术栈选型、跨平台打包方案与目录结构。

## 1. 整体架构

```
┌─────────────────────────────────────────────────────────┐
│                      浏览器（用户终端）                     │
│  Vue 3 SPA  ·  Pinia  ·  Vue Router  ·  KaTeX  ·  ECharts │
└────────────────────────┬────────────────────────────────┘
                         │ HTTP/JSON (localhost:{port})
┌────────────────────────▼────────────────────────────────┐
│                  本地后端服务（单进程）                     │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐  │
│  │ REST API │  │ AI 引擎  │  │ 图谱引擎 │  │ 任务队列 │  │
│  │ (Gin)    │  │ Provider │  │ (DAG)    │  │ (async)  │  │
│  └────┬─────┘  └────┬─────┘  └────┬─────┘  └────┬─────┘  │
│       │             │             │             │        │
│       └─────────────┴─────────────┴─────────────┘        │
│                         │                                │
│  ┌──────────────────────▼──────────────────────────────┐ │
│  │           存储层 (SQLite + 嵌入资源)                  │ │
│  │  错题/训练/图谱/配置/日志  ·  ~/.cuotiben/           │ │
│  └─────────────────────────────────────────────────────┘ │
└──────────────────────────────────────────────────────────┘
          │                              │
   ┌──────▼──────┐              ┌────────▼────────┐
   │ 云端 AI API │              │ 本地 CodeFree-O │
   │ (OpenAI兼容)│              │   CLI 子进程    │
   └─────────────┘              └─────────────────┘
```

## 2. 技术栈选型

### 2.1 后端

| 组件 | 选型 | 理由 |
| --- | --- | --- |
| 语言 | **Go 1.22+** | 用户指定；单文件可执行、跨平台编译、并发友好、无运行时依赖 |
| Web 框架 | **Gin** | 轻量、生态成熟、性能好；也可用标准库 `net/http` + `chi` |
| ORM/SQL | **sqlc + database/sql** | 生成类型安全代码，避免 ORM 反射开销；SQLite 友好 |
| 数据库 | **SQLite (mattn/go-sqlite3 或 modernc.org/sqlite)** | 见 06 数据模型选型 |
| 配置 | **viper** 或 自研 YAML+env | 支持文件 + 环境变量 |
| 日志 | **zap** | 结构化、高性能 |
| 任务队列 | **自研轻量队列（channel + goroutine）** | 单机无需 Kafka/RabbitMQ |
| 图片处理 | **disintegration/imaging** + **golang.org/x/image** | 缩放、格式转换、HEIC 解码 |
| LaTeX 渲染 | 后端不渲染，前端 KaTeX | 公式以 LaTeX 文本存储 |
| 嵌入资源 | **go:embed** | 前端 dist + 内置知识图谱 JSON 编译进二进制 |

> SQLite 驱动选择：优先 `modernc.org/sqlite`（纯 Go，跨平台编译更省心，CGO_FREE）；若需更高性能可换 `mattn/go-sqlite3`（需 CGO，跨平台编译稍复杂）。**MVP 推荐 modernc 纯 Go 驱动**以简化交叉编译。

### 2.2 前端

| 组件 | 选型 | 理由 |
| --- | --- | --- |
| 框架 | **Vue 3 + TypeScript** | 用户指定；组合式 API、生态丰富 |
| 构建 | **Vite** | 快速、Vue 官方推荐 |
| 状态 | **Pinia** | Vue 3 官方状态管理 |
| 路由 | **Vue Router** | 标配 |
| UI 库 | **Element Plus** 或 **Naive UI** | 国产、中文友好、组件全；二选一，倾向 Element Plus（生态更广） |
| 公式渲染 | **KaTeX** | 轻量快速；复杂公式可降级 MathJax |
| 图表 | **ECharts** | 知识图谱错题热度、错因分布、进度统计 |
| 图谱可视化 | **Cytoscape.js**（与上游一致） | 复用上游图谱浏览交互范式 |
| HTTP | **axios** 或 **fetch** | 简单封装 |
| Markdown | **markdown-it** | 解题过程富文本 |
| i18n | **vue-i18n** | 预留多语言 |
| 摄像头 | **浏览器原生 `getUserMedia`** | 拍照录入；localhost 为安全源可直接调用，免 HTTPS、免额外依赖；详见 §5.6 |

### 2.3 跨平台打包

| 平台 | 后端 | 前端 | 安装包形式 |
| --- | --- | --- | --- |
| macOS (Intel/ARM) | `GOOS=darwin GOARCH=amd64/arm64` | Vite build → go:embed | 单文件可执行 + .app 包装 |
| Windows (x64) | `GOOS=windows GOARCH=amd64` | 同上 | 单文件 .exe |
| Linux (x64) | `GOOS=linux GOARCH=amd64` | 同上 | 单文件 + systemd/桌面快捷方式 |

**关键：CGO_ENABLED=0** + modernc 纯 Go SQLite 驱动 → 真正的静态单文件，无运行时依赖。

可选增强：用 **Wails** 或 **Tauri**（Rust 后端不在本方案）打包成带窗口的桌面应用。MVP 阶段采用"单文件后端 + 浏览器访问 localhost"更简单，桌面壳作为 V2 增强。

## 3. 进程与端口

### 3.1 启动方式

```
cuotiben serve              # 默认端口 0（自动选取），写入 ~/.cuotiben/port.lock
cuotiben serve --port 8080  # 指定端口
cuotiben serve --open       # 启动后自动打开浏览器
cuotiben --version
cuotiben migrate            # 数据库迁移
cuotiben backup --out file  # 命令行备份
cuotiben import-kg --subject math --dir ./kg-data
```

### 3.2 端口策略

- 默认从 18080 起尝试，端口占用则自增直至找到空闲端口；
- 选定端口写入 `~/.cuotiben/port.lock`，桌面快捷方式/启动器据此打开浏览器；
- 仅监听 `127.0.0.1`，不对外暴露（安全）。

### 3.3 单实例锁

- 启动时检查 `~/.cuotiben/port.lock`，若已有实例运行则直接打开浏览器到该端口，不重复启动。

## 4. 目录结构

### 4.1 仓库结构

```
cuotiben/
├── docs/                          # 产品与技术文档（本目录）
├── backend/                       # Go 后端
│   ├── cmd/
│   │   └── cuotiben/main.go       # 入口
│   ├── internal/
│   │   ├── api/                   # HTTP 路由与 handler
│   │   ├── ai/                    # AI Provider（cloud / local-cli）
│   │   │   └── prompts/           # 提示词模板（go:embed）
│   │   ├── graph/                 # 知识图谱引擎（导入/回溯/索引）
│   │   ├── store/                 # 数据访问层（sqlc 生成）
│   │   ├── model/                 # 领域模型
│   │   ├── service/               # 业务逻辑（录入/归因/生成/训练）
│   │   ├── queue/                 # 轻量任务队列
│   │   ├── config/                # 配置加载与加密
│   │   ├── backup/                # 备份/恢复/导出
│   │   └── platform/              # 跨平台适配（路径/锁/浏览器打开）
│   ├── migrations/                # SQL 迁移脚本
│   ├── assets/                    # 内置知识图谱 JSON（go:embed）
│   │   └── kg/math/
│   ├── web/                       # 前端构建产物（go:embed，构建时填充）
│   ├── go.mod
│   └── go.sum
├── frontend/                      # Vue 3 前端源码
│   ├── src/
│   │   ├── views/                 # 页面
│   │   ├── components/            # 组件
│   │   ├── stores/                # Pinia
│   │   ├── api/                   # 后端接口封装
│   │   ├── composables/           # 组合式函数
│   │   ├── styles/
│   │   └── i18n/
│   ├── public/
│   ├── vite.config.ts
│   └── package.json
├── scripts/                       # 构建/打包脚本
│   ├── build-all.sh               # 交叉编译三平台
│   └── package.sh                 # 打包 .app / .exe / tar
├── Makefile
├── README.md
└── .github/workflows/             # CI（可选）
```

### 4.2 用户数据目录

```
~/.cuotiben/                       # macOS/Linux
%APPDATA%/cuotiben/                # Windows
├── data.db                        # SQLite 主库
├── data.db-wal / data.db-shm      # WAL 文件
├── images/                        # 保留的原图（按需）
│   └── 2026/11/abc123.jpg
├── kg/                            # 知识图谱数据
│   ├── math/{topics,dependencies,questions,standards}.json
│   ├── english/...
│   └── physics/...
├── backups/                       # 自动备份
├── logs/cuotiben.log
├── config.yaml                    # 用户配置（API Key 加密）
├── port.lock                      # 运行端口与单实例锁
└── cache/                         # AI 响应缓存（可选）
```

## 5. 关键模块设计

### 5.1 AI 引擎

见 `04-ai-integration.md`。要点：Provider 接口 + 双实现 + 热重载 + 异步队列。

### 5.2 知识图谱引擎

```go
type GraphEngine struct {
    topics       map[string]*Topic           // id → 节点
    adjForward   map[string][]Edge           // id → 先修边（向上）
    adjBackward  map[string][]Edge           // id → 被依赖边（向下）
    bySubject    map[string][]string         // subject → ids
    byGrade      map[int][]string            // grade → ids
    mu           sync.RWMutex
}
// 能力：导入、校验、按学科/年级过滤、回溯根因、相关节点、错题热度聚合
```

启动时从 `~/.cuotiben/kg/` 加载到内存（数学 870 节点 ~ 几 MB，全学科 ~ 2600 节点仍很小），全内存操作，避免每次查询走 DB。

### 5.3 任务队列

- 单进程内的有界队列（buffered channel）；
- AI 任务串行/低并发执行（默认 2 并发，可配）；
- 每个任务带 `task_id`，前端轮询或 SSE 获取进度；
- 支持取消、超时、重试。

### 5.4 配置加密

- API Key 等敏感字段写入 config.yaml 前用 AES-256-GCM 加密；
- 密钥派生：用户主密码 PBKDF2 → 32 字节密钥；未设主密码时用机器特征（hostname+mac 哈希）派生（弱保护，仅防误读）；
- 提供升级到主密码保护的引导。

### 5.5 摄像头拍照（前端，无后端依赖）

拍照录入采用**浏览器原生 `getUserMedia`** 方案，后端零改动（拍得的图片仍走 `POST /api/v1/questions/upload`）。

**为什么用浏览器原生而非后端调用摄像头**：
- 后端用 Go 调用摄像头需依赖系统级库（macOS AVFoundation、Linux V4L2、Windows DirectShow），跨平台成本高且与"单文件可执行"目标冲突；
- 浏览器 `getUserMedia` 在三平台行为一致，免驱动、免依赖；
- localhost 被浏览器视为安全源（secure context），可直接调用 `getUserMedia`，**无需 HTTPS**。

**实现要点**：
```ts
// 1. 列出设备，优先选外接 USB 摄像头
const devices = await navigator.mediaDevices.enumerateDevices();
const videoInputs = devices.filter(d => d.kind === 'videoinput');
const usbCam = videoInputs.find(d => /usb|uvc/i.test(d.label)) ?? videoInputs[0];

// 2. 拉流预览
const stream = await navigator.mediaDevices.getUserMedia({
  video: { deviceId: { exact: usbCam.deviceId }, width: { ideal: 1920 }, height: { ideal: 1080 } }
});
videoEl.srcObject = stream;

// 3. 拍照（canvas 抓帧 → JPEG Blob）
const canvas = document.createElement('canvas');
canvas.width = videoEl.videoWidth; canvas.height = videoEl.videoHeight;
canvas.getContext('2d').drawImage(videoEl, 0, 0);
canvas.toBlob(blob => upload(blob), 'image/jpeg', 0.9);

// 4. 立即释放摄像头
stream.getTracks().forEach(t => t.stop());
```

**设备发现与会话管理**（封装为 `useCamera` composable）：
- 监听 `navigator.mediaDevices.devicechange` 事件，USB 摄像头热插拔时实时刷新设备列表；
- 维护单例流：同一时刻只允许一个预览会话，切换设备先停旧流再开新流；
- 离开拍照页 / 组件卸载时 `stop()` 所有 track，确保摄像头指示灯熄灭、设备释放。

**权限异常处理矩阵**：

| 异常 | 处理 |
| --- | --- |
| `NotAllowedError`（用户拒绝） | 提示去浏览器地址栏摄像头图标 / 系统设置允许，并提供"改用文件上传"按钮 |
| `NotFoundError`（无设备） | 提示"未检测到摄像头"，回退文件上传 |
| `NotReadableError`（被占用） | 提示"摄像头被其它应用占用，请关闭后重试" |
| `OverconstrainedError`（分辨率不支持） | 放宽约束重试（去掉 exact 分辨率） |
| 系统级隐私拦截（macOS） | 提示"系统设置 → 隐私与安全 → 摄像头"中允许宿主程序 |

**macOS 特别说明**：
- 通过浏览器访问 `http://127.0.0.1:port` 时，宿主是浏览器（Safari/Chrome），用户需在系统设置中给**浏览器**授权摄像头；
- 若打包成 .app 用内嵌 WebView（如后续 Wails 方案），则需给该 .app 授权，并在 `Info.plist` 声明 `NSCameraUsageDescription`；
- MVP 用浏览器访问，无需 Info.plist 配置。

## 6. 启动流程

```
main.go
  ├─ 解析命令行参数
  ├─ 初始化日志
  ├─ 加载/创建配置（~/.cuotiben/config.yaml）
  ├─ 数据库迁移（migrations 按序执行）
  ├─ 加载知识图谱到内存（首次从 embedded assets 解压到 kg/）
  ├─ 实例化 AIProvider（按配置）
  ├─ 实例化 GraphEngine / Service / Queue
  ├─ 注册 Gin 路由（含静态前端 go:embed）
  ├─ 单实例锁检查 → 选取端口
  ├─ 启动 HTTP server（监听 127.0.0.1:port）
  └─ 可选 --open → 调用系统浏览器打开 http://127.0.0.1:port
```

## 7. 构建流程

```
# 1. 前端构建
cd frontend && npm run build    # 产物输出到 ../backend/web/

# 2. 后端嵌入前端 + 知识图谱 + 提示词
cd backend

# 3. 交叉编译三平台
CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -o dist/cuotiben-darwin-arm64  ./cmd/cuotiben
CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -o dist/cuotiben-darwin-amd64  ./cmd/cuotiben
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -o dist/cuotiben-linux-amd64   ./cmd/cuotiben
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o dist/cuotiben-windows-amd64.exe ./cmd/cuotiben

# 4. 打包
scripts/package.sh   # 生成 .app / .zip / .exe 安装包
```

## 7b. Windows 桌面版架构（已实现）

Electron 壳 + Go 后端子进程：

```
AI错题本.exe (NSIS 安装)
  └─ Electron 壳（单实例锁）
      ├─ spawn cuotiben-server.exe -child -config <config.yaml>
      ├─ 后端就绪协议：stdout 输出 CUOTIBEN_READY http://127.0.0.1:<port>
      │  （壳解析后 loadURL，30s 超时弹错）
      ├─ 生命周期双保险：
      │    壳退出 → 子进程 stdin EOF → 后端 SIGTERM 自动退出
      │    壳崩溃 → stdin 关闭同样触发；1.5s 兜底强杀（无孤儿）
      ├─ 摄像头：回环地址为安全上下文 + 权限 handler 放行 media
      └─ 外链 shell.openExternal（系统浏览器）
```

**关键设计**：
- `config.yaml` 是 AI 配置唯一持久层（固定模板带注释、原子写、界面保存即写回）；
- 数据目录：`%APPDATA%\cuotiben\`（data.db / images / logs / config.yaml），卸载不删；
- child 模式跳过单实例锁（桌面壳负责）；
- 跨平台统一打包：`scripts/package-desktop.sh <mac|win|linux> <arm64|amd64>` 会先按目标架构编译后端，再调用 electron-builder 生成对应安装包（避免多架构二进制错配）；发布矩阵为 macOS + Windows，Linux 仅保留本地打包能力；
  - macOS：`scripts/package-desktop.sh mac arm64` → `desktop/release/AI-Cuotiben-*-mac-arm64.dmg`
  - Windows：`scripts/package-desktop.sh win amd64` → NSIS 安装包
  - Linux（不纳入 Release，本地可选）：`scripts/package-desktop.sh linux amd64` → AppImage + deb
- 后端二进制定位：打包后 `resources/cuotiben-server`（Windows 为 `cuotiben-server.exe`），由 `desktop/main.js` 的 `serverBin()` 按平台查找；
- Windows 打包旧路径仍可用：`desktop/ && npm install && npm run dist` → `release/AI错题本 Setup x.x.x.exe`。


## 8. 安全设计

- 仅监听 `127.0.0.1`，不对外暴露；
- 请求来源校验（可选 Origin/Referer 白名单为 localhost）；
- 上传图片大小与 MIME 校验，防恶意文件；
- SQL 全部参数化（sqlc 生成，杜绝注入）；
- API Key 加密存储，日志脱敏；
- 备份文件可加密（用户主密码）。

## 9. 性能预算

| 场景 | 目标 |
| --- | --- |
| 启动到可访问 | < 2s |
| 错题列表分页（10 万条） | < 500ms |
| 复合筛选（10 万条） | < 1s |
| 图谱节点查询 | < 50ms（内存） |
| 先修回溯（3 层） | < 20ms（内存） |
| AI 提取（云端） | < 15s |
| AI 提取（本地 CLI） | < 30s |
| 备份（10 万条） | < 30s |
| 内存峰值（10 万条） | < 512MB |

## 10. 可观测性与排障

- 日志：zap 结构化日志，按天滚动，默认 INFO；
- 健康检查：`GET /api/health` 返回 DB/图谱/AI 状态；
- 调试面板：`GET /api/debug/info`（需开发模式开关）输出运行时统计；
- 用户排障包：一键导出"系统信息 + 最近日志 + 配置脱敏"为 zip。
