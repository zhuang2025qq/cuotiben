# 07 · API 设计

本文档定义错题本应用后端 RESTful API。所有接口仅监听 `127.0.0.1`，前缀 `/api/v1`。

## 1. 通用约定

- **协议**：HTTP/1.1，JSON 请求与响应；
- **认证**：MVP 无认证（仅本机访问）；V2 可加 token；
- **时间**：Unix 毫秒时间戳；
- **分页**：`?page=1&page_size=20`，响应含 `total`、`page`、`page_size`；
- **错误格式**：
  ```json
  { "code": "INVALID_PARAM", "message": "subject is required", "details": {...} }
  ```
- **长任务**：AI 类接口返回 `task_id`，前端轮询 `GET /tasks/{task_id}` 或订阅 SSE；
- **HTTP 状态码**：200 成功、201 创建、400 参数错、404 不存在、409 冲突、422 业务校验失败、500 服务端错、503 AI 不可用。

## 2. 接口清单

### 2.1 错题录入与管理

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/questions/upload` | 上传图片（文件上传或摄像头抓拍所得），触发 AI 提取（异步，返回 task_id） |
| POST | `/api/v1/questions` | 手动创建错题 |
| GET | `/api/v1/questions` | 错题列表（支持筛选/分页/搜索） |
| GET | `/api/v1/questions/{id}` | 错题详情 |
| PUT | `/api/v1/questions/{id}` | 更新错题（含人工修正 AI 结果） |
| DELETE | `/api/v1/questions/{id}` | 软删除错题 |
| POST | `/api/v1/questions/{id}/analyze` | 重新触发 AI 错因分析 |
| POST | `/api/v1/questions/{id}/generate` | 生成同类题（返回训练题数组） |
| POST | `/api/v1/questions/{id}/restore` | 从回收站恢复 |
| POST | `/api/v1/questions/batch-import` | 批量导入 JSON |
| POST | `/api/v1/questions/batch-tags` | 批量打标签 |

**GET /api/v1/questions 查询参数**：
```
subject, grade, topic_id, error_category, difficulty, tag_id,
status, keyword, date_from, date_to, page, page_size, sort
```

**响应示例（列表项）**：
```json
{
  "id": "q_abc123",
  "subject": "math",
  "grade": 7,
  "question_type": "choice",
  "stem": "已知 $x^2-4x+1=0$，求 $x$ 的值",
  "difficulty": "standard",
  "status": "confirmed",
  "error_categories": ["方法选择错误"],
  "topics": [{"topic_id":"cnm_221","name":"配方法","relation":"target"}],
  "tags": [{"id":"t1","name":"期中考"}],
  "created_at": 1736000000000,
  "training_count": 2,
  "mastered": false
}
```

### 2.2 知识图谱

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/kg/subjects` | 已导入学科列表及统计 |
| GET | `/api/v1/kg/topics` | 知识点列表（按学科/年级/章节过滤，支持搜索） |
| GET | `/api/v1/kg/topics/{id}` | 知识点详情（含先修、被依赖、错题热度） |
| GET | `/api/v1/kg/topics/{id}/prerequisites` | 先修回溯（返回根因路径） |
| GET | `/api/v1/kg/topics/{id}/questions` | 该知识点下错题列表 |
| GET | `/api/v1/kg/graph` | 图谱可视化数据（节点+边，按范围过滤） |
| GET | `/api/v1/kg/questions` | 知识图谱内置题库查询 |
| POST | `/api/v1/kg/import` | 导入知识图谱（上传 JSON 文件） |
| GET | `/api/v1/kg/imports` | 导入历史 |
| POST | `/api/v1/kg/topics` | 新增自定义知识点 |
| GET | `/api/v1/kg/standards` | 课标条目查询 |
| GET | `/api/v1/kg/weakness` | 薄弱知识点看板（基于错题聚合） |

**GET /api/v1/kg/graph 参数**：`subject`、`grade`、`topic_id`（中心节点）、`up`（向上层数）、`down`（向下层数）。

**薄弱看板响应**：
```json
{
  "items": [
    {
      "topic_id": "cnm_221",
      "name": "配方法",
      "subject": "math",
      "grade": 9,
      "wrong_count": 5,
      "last_wrong_at": 1736000000000,
      "mastery": 0.3,
      "prereq_weak": true,
      "root_causes": [{"topic_id":"cnm_156","name":"完全平方公式","weight":1.4}]
    }
  ]
}
```

### 2.3 训练

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/training/generate` | 生成训练题（按错题或按知识点） |
| GET | `/api/v1/training/questions` | 训练题列表 |
| GET | `/api/v1/training/questions/{id}` | 训练题详情 |
| POST | `/api/v1/training/questions/{id}/answer` | 提交作答，写入训练记录 |
| GET | `/api/v1/training/records` | 训练记录列表 |
| POST | `/api/v1/training/questions/{id}/feedback` | 题目质量反馈（good/bad） |

**生成请求**：
```json
{ "source_type": "question|topic", "source_id": "q_abc123", "count": 3 }
```

### 2.4 AI 配置

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/ai/config` | 获取当前 AI 配置（API Key 脱敏） |
| PUT | `/api/v1/ai/config` | 更新 AI 配置 |
| POST | `/api/v1/ai/test` | 连通性测试（发送最小请求） |
| GET | `/api/v1/ai/models` | 列出可用模型（本地 CLI 模式列出本机模型） |
| POST | `/api/v1/ai/local/setup` | 启动本地 CLI 健全流程 |
| GET | `/api/v1/ai/local/status` | 本地 CLI 状态 |
| GET | `/api/v1/ai/prompts` | 获取提示词模板 |
| PUT | `/api/v1/ai/prompts/{name}` | 更新提示词模板 |
| GET | `/api/v1/ai/usage` | AI 用量统计 |
| GET | `/api/v1/ai/calls` | AI 调用日志 |

### 2.5 标签

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/tags` | 标签列表 |
| POST | `/api/v1/tags` | 创建标签 |
| PUT | `/api/v1/tags/{id}` | 更新标签 |
| DELETE | `/api/v1/tags/{id}` | 删除标签 |

### 2.5b 知识诊断（已实现）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/diagnose/plan` | 诊断计划：某年级学科可诊断知识点清单（题库有题的节点，含领域/单元/学期） |
| POST | `/api/v1/diagnose/sessions` | 创建诊断会话：每个知识点 3-5 道题，三层选题（AI 题库 → 内置 → AI 补题 ≤5 道入库复用） |
| GET | `/api/v1/diagnose/sessions/{id}` | 会话查询（未完成仅暴露当前题，防偷看） |
| POST | `/api/v1/diagnose/sessions/{id}/answer` | 提交当前题作答：判分 → 前进；完成时自动存档报告 |
| GET | `/api/v1/diagnose/sessions/{id}/report` | 诊断报告：内存优先、存档回退（重启/过期可回看） |
| GET | `/api/v1/diagnose/reports` | 历史报告列表（按完成时间倒序，limit ≤ 200） |
| POST | `/api/v1/diagnose/bank/refresh` | 更新诊断题库：为知识点重新生成 AI 题并替换旧题（异步任务，1-200 个知识点，count 3-10） |
| GET | `/api/v1/diagnose/bank/refresh/status` | 题库更新进度（单任务：done/failed/当前知识点） |

**报告结构**：`{total, mastered, topics[{topic_id, name, status, correct, total, path[先修链], questions[]}], advice, id, subject, grade, duration_ms, created_at, finished_at}`

**掌握判定**：每知识点 `答对 × 2 > 总题数`（3 对 2、5 对 3）。

### 2.5c AI 数学老师答疑（已实现）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/teacher/sessions` | 创建答疑会话（`grade` 必填 1-12；可选 `question_id` / `topic_id` 二选一作为求助背景，学科年级自动取关联对象） |
| GET | `/api/v1/teacher/sessions` | 会话列表（最近更新在前，limit ≤ 100） |
| GET | `/api/v1/teacher/sessions/{id}` | 会话详情（含全部消息） |
| POST | `/api/v1/teacher/sessions/{id}/chat` | 学生提问 → 老师回复（同步，`content` ≤ 2000 字；AI 未配置返回 503 AI_NOT_READY） |
| DELETE | `/api/v1/teacher/sessions/{id}` | 软删除会话 |

**答疑策略**（提示词约束）：苏格拉底式引导，先分步提示思路不给答案；学生明确要求或引导 2 轮仍卡住时才给完整讲解；按年级限制课纲；鼓励式表达。**成本控制**：每次请求只携带最近 20 条历史，回复 max_tokens 900。**内容红线**：老师不口头编题下发，同类题巩固引导至应用内「生成同类题」。

### 2.6 备份与导出

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/v1/backup` | 创建备份（返回下载地址） |
| GET | `/api/v1/backups` | 备份列表 |
| GET | `/api/v1/backups/{id}/download` | 下载备份文件 |
| POST | `/api/v1/backup/restore` | 上传并恢复备份 |
| POST | `/api/v1/export/questions` | 按条件导出错题（JSON/CSV） |
| GET | `/api/v1/export/report` | 导出错题报告（PDF/HTML） |

### 2.7 任务（异步）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/tasks/{id}` | 查询任务状态与结果 |
| GET | `/api/v1/tasks/{id}/events` | SSE 任务进度流 |
| POST | `/api/v1/tasks/{id}/cancel` | 取消任务 |

**任务状态响应**：
```json
{
  "task_id": "t_xyz",
  "type": "extract",
  "status": "running|succeeded|failed|cancelled",
  "progress": 60,
  "result": { ... },     // succeeded 时
  "error": "...",        // failed 时
  "created_at": ..., "updated_at": ...
}
```

### 2.8 系统

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/health` | 健康检查（DB/图谱/AI 状态） |
| GET | `/api/v1/config` | 获取系统配置（UI 偏好、学科、存储位置） |
| PUT | `/api/v1/config` | 更新系统配置 |
| GET | `/api/v1/about` | 版本、数据来源、依赖声明 |
| GET | `/api/v1/logs` | 最近日志（排障用） |

## 3. 典型调用时序

### 3.1 拍照录入

摄像头抓拍与文件上传走同一接口；区别仅在前端图片来源（`getUserMedia` 抓帧 vs `<input type=file>`）。后端无需区分。

```
0.（可选，前端本地）getUserMedia 拉流 → canvas 抓帧 → JPEG Blob
        ↓ 与 <input type=file> 选得的文件一致

1. POST /questions/upload  (multipart, image)
   ← 202 { "task_id": "t1", "status": "running" }

2. GET /tasks/t1/events  (SSE)
   ← event: progress  data: {"progress":50}
   ← event: done       data: {"result": {"draft": {...提取结果...}, "candidate_topics":[...]}}

3. POST /questions  (用户确认后的完整对象)
   ← 201 { "id": "q_abc123", ... }

4. POST /questions/q_abc123/analyze  (异步触发错因分析)
   ← 202 { "task_id": "t2" }
```

### 3.2 同类题训练

```
1. POST /questions/q_abc123/generate  { "count": 3 }
   ← 201 { "training_questions": [ {id, stem, ...}, ... ] }

2. POST /training/questions/tq_001/answer  { "user_answer": "x=2±√3", "duration_ms": 120000 }
   ← 200 { "is_correct": 1, "judge_method": "auto" }
```

## 4. 速率与限制

- 上传图片：单次 ≤ 10MB；
- 批量导入：单次 ≤ 1000 条；
- AI 任务并发：默认 2（可配）；
- 列表分页：page_size ≤ 100。

## 5. 版本演进

- 路径前缀 `/api/v1`；
- 不兼容变更升 `/api/v2`，v1 保留至少 1 个版本周期；
- 兼容变更（新增字段/接口）不升版本。
