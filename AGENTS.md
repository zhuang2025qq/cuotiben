# AGENTS.md — 错题本项目开发规范

面向 AI 助手（CodeFree-O 等）的项目级规范。本文件由 codefree-o 每次会话自动加载，所有代码任务必须遵循。

## 项目概述

中小学错题本（cuotiben）：本地运行、跨平台、隐私可控的 AI 错题本应用。Go 后端 + Vue 前端，单文件可执行。

## 技术栈

| 层 | 技术 |
| --- | --- |
| 语言 | Go 1.26（module 名 `cuotiben`，CGO_ENABLED=0） |
| Web 框架 | Gin |
| 数据库 | SQLite（modernc.org/sqlite，纯 Go 驱动；WAL 模式；FTS5） |
| 日志 | zap |
| 迁移 | 内嵌迁移系统 `backend/internal/store/migrations`（顺序编号 0001–0005） |
| 前端 | Vue 3 + TypeScript + Vite（本文件主要约束后端） |

## 常用命令（后端均在 backend/ 目录执行）

```bash
# 编译（当前平台）
make backend
# 等价于: cd backend && CGO_ENABLED=0 go build ./cmd/cuotiben

# 运行（开发模式）
make dev-backend

# 测试（任何代码改动后必须运行并全部通过）
cd backend && go test ./...

# 静态检查（必须干净）
cd backend && go vet ./...

# 格式化（提交前必须执行，确保 gofmt -l . 输出为空）
cd backend && gofmt -w .

# 单包测试（开发中快速验证）
cd backend && go test ./internal/<pkg>/...
```

**验证顺序：编码 → gofmt → go vet → go test → 提交确认。四步全绿才允许进入提交环节。**

## 代码规范（从现有代码提炼，保持一致）

### 布局与命名

- 标准布局：`cmd/cuotiben`（入口）、`internal/<pkg>`（业务包，禁止被外部引用）、`web`（前端嵌入）
- 包名简短全小写；导出标识符用 godoc 风格命名，如 `NewDiagnoseHandler`、`DiagnosePayload`
- 新业务包遵循现有分层：`internal/api`（HTTP handler）→ `internal/service`（业务逻辑）→ `internal/store`（SQL）

### 注释与文案

- 注释用中文；只为导出符号和关键逻辑写注释，普通代码不堆注释
- 面向用户的错误信息用中文，如 `fmt.Errorf("缺少题目 id")`

### 错误处理

- 一律检查 error，禁止 `_` 丢弃错误（明确无害的除外，须加注释说明）
- 包装错误用 `fmt.Errorf("动词宾语: %w", err)`，保留错误链
- 哨兵错误在包内定义，如 `errNotFound`
- API 层统一错误码在 `internal/api/resp.go`（`INVALID_PARAM` / `NOT_FOUND` / `INTERNAL_ERROR` / `AI_NOT_READY`），新增错误码先在此登记

### 数据库

- SQL 一律参数化（`?` 占位），禁止字符串拼接 SQL
- 查询用 `QueryRowContext` / `QueryContext`，带 ctx 透传取消
- 软删除遵循 `deleted_at IS NULL` 约定
- schema 变更必须新增迁移文件（`internal/store/migrations` 下一个顺序编号），禁止修改已发布的迁移

### 并发与资源

- 长任务走 `internal/queue` 任务队列模式（Handler + progress 回调）
- defer 关闭资源（rows、file、tx）

### 依赖

- 新增第三方依赖必须先征得用户确认，并按 component-vuln-check 技能审查漏洞
- 优先用标准库和现有依赖（gin / zap / sqlite / uuid）

## Git 规范（研发云）

- 提交格式：`%<工作项ID> <type>: <摘要>`，如 `%srdcloud-123456 fix: 修复缓存失效后的数据读取`
- 无关联工作项时：`<type>: <摘要>`
- type 取值：feat / fix / docs / style / refactor / perf / test / build / chore
- 提交流程遵循 git-commit 技能：确定范围 → 查询关联工作项（workitems MCP）→ 确认说明 → 提交
- **未经用户明确确认，禁止 git commit / push**

### 分支管理规范（研发云平台运营中心）

完整规范见 go-backend-dev 技能 `references/branch-management.md`（技能市场 srdcloud-branch-management v1.0.0 组织级）。

- **两常驻四临时**：master、dev 常驻保护（禁止直推）；feature/、fix/、release/、hotfix/ 临时，用完即删
- **分支流向**：feature←dev→dev｜fix←release（测试期）或 dev（开发期）→dev+release｜release←dev→master｜hotfix←master→master+dev+release（强制回流）
- **三条命名红线**：禁止裸分支名；字符白名单仅小写字母/数字/`/`/`-`/`.`；工作项分支必须带 feature/ 或 fix/ 前缀。示例：`feature/srdcloud-563655-login`
- **一切合入走 MR**：≥1 人评审 + 智能代码评审处理完毕 + CI 门禁（编译、单测强制）；默认 Merge Commit，Squash 需用户认可
- **发布靠 tag**：语义化版本 vX.Y.Z，一版一号；release/vX.Y.Z + tag 一一对应；生产制品必须来自 tag 晋级
- **hotfix 仅限生产紧急缺陷**：从 master 最新拉，打 tag 后立即删除
- **删除分支前必须确认已合入**（不可逆）；多版本并行只能靠 release/vX.Y.Z
- 分支命名：`feature/<工作项ID>-<功能简述>`

## 安全红线

任何代码改动必须满足（详见 codefree-secure-coding 技能）：

- 禁止硬编码密钥、密码、token、API key；AI 配置等敏感项从本地配置文件/环境读取
- 不信任外部输入：API 入口校验类型、长度、范围；SQL 参数化
- 日志与错误响应不泄露密钥、个人数据
- 文件路径操作校验穿越（本项目存储用户照片，路径安全必须重视）

## 领域背景（写代码时理解上下文用）

- 核心实体：错题 wrong_questions、知识点 knowledge points（870 个，图谱结构含先修链）、诊断 diagnose、训练 training
- AI 调用走 `internal/ai`（云端 OpenAI 兼容多模态 / 本地 CLI 双模式），成本敏感：内置题库/已生成题复用，禁止无谓请求大模型
- 知识图谱数据来自 cn-math-taxonomy（CC BY-NC 4.0），商用需上游授权
