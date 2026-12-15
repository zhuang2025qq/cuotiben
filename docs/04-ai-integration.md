# 04 · AI 集成方案

本文档定义错题本应用的 AI 能力抽象、Provider 实现、提示词工程、模型选型与隐私策略。

## 1. AI 能力清单

应用共需 4 类 AI 能力，均通过统一的 `AIProvider` 接口暴露：

| 能力 | 编号 | 多模态 | 调用时机 | 输出 |
| --- | --- | --- | --- | --- |
| 图像理解 + 结构化提取 | A1-extract | ✅ 需要 | 拍照录入 | 题干/选项/答案/解答/候选知识点 JSON |
| 错因分析与归因 | A2-diagnose | ❌ 文本即可 | 入库后或手动触发 | 错因分类/根因知识点/先修薄弱点 JSON |
| 同类题生成 | A3-generate | ❌ 文本即可 | 单题或知识点出题 | 1–3 道变式题 JSON |
| 自由问答（讲解） | A4-explain | ❌ 文本即可 | 错题详情"讲解一下" | 解题思路文本（MVP 可选） |

## 2. Provider 抽象层

### 2.1 接口定义（Go 伪代码）

```go
type AIProvider interface {
    Name() string                          // "cloud" | "local-cli"
    Capabilities() Capabilities            // 是否支持多模态、最大并发等
    HealthCheck(ctx) error                 // 连通性测试
    Extract(ctx, ExtractRequest) (*ExtractResult, error)   // A1
    Diagnose(ctx, DiagnoseRequest) (*DiagnoseResult, error) // A2
    Generate(ctx, GenerateRequest) (*GenerateResult, error) // A3
    Explain(ctx, ExplainRequest) (*ExplainResult, error)    // A4（可选）
}
```

### 2.2 Provider 注册与切换

- 启动时根据配置实例化默认 Provider；
- 配置变更后热重载（无需重启服务）；
- 支持按能力路由：如"提取用云端、生成用本地"（高级配置）。

## 3. 云端 Provider（Cloud）

### 3.1 协议

兼容 OpenAI Chat Completions API（`/v1/chat/completions`），支持 `messages` 中 `image_url` 字段（多模态）。可对接：

- OpenAI 官方（GPT-4o / GPT-4o-mini）
- Azure OpenAI
- Anthropic Claude（通过兼容网关）
- Google Gemini（通过兼容网关）
- 国内兼容服务（如 Moonshot、智谱 GLM-4V、通义千问 VL、DeepSeek 等 OpenAI 兼容端点）

### 3.2 配置项

```yaml
ai:
  cloud:
    enabled: true
    base_url: "https://api.openai.com/v1"
    api_key: "${ENCRYPTED}"          # 本地 AES 加密存储
    model_extract: "gpt-4o"          # 提取用模型（需多模态）
    model_diagnose: "gpt-4o-mini"    # 错因分析用模型（文本即可，省成本）
    model_generate: "gpt-4o-mini"    # 生成用模型
    timeout_seconds: 60
    max_retries: 2
    rate_limit_rpm: 50               # 每分钟最大请求数
    temperature_extract: 0.2
    temperature_generate: 0.7
```

### 3.3 调用流程

```
构建 messages（system + user[文本+图片base64]）
   ↓
HTTP POST /v1/chat/completions（response_format: json_object）
   ↓
解析 choices[0].message.content 为 JSON
   ↓
Schema 校验 + 字段兜底（缺失字段填默认值）
   ↓
返回结构化结果
```

### 3.4 错误处理

- HTTP 4xx：认证/参数错误 → 直接抛出，提示用户检查配置；
- HTTP 429：限流 → 指数退避重试（最多 `max_retries` 次）；
- HTTP 5xx / 超时 → 重试，仍失败则降级（A1 保留原图标记 `pending_analysis`）；
- JSON 解析失败 → 尝试从纯文本中抽取 JSON 块（容错），仍失败则记录原始响应供排查。

## 4. 本地 Provider（Local CLI · CodeFree-O）

### 4.1 集成思路

CodeFree-O 是可在本地拉起的 AI CLI。本应用通过子进程方式调用，与其交互完成健全，并选择支持多模态的模型。

### 4.2 健全流程（首次配置）

```
应用检测 CodeFree-O CLI 路径
   ↓
   ├─ 未找到 → 引导用户安装（提供文档链接）
   └─ 找到 → 检查版本兼容性
            ↓
            启动 CLI 交互健全（按 CLI 实际 onboarding 流程）
            ↓
            列出可用模型 → 过滤出"支持图像输入"的模型
            ↓
            用户选择默认多模态模型
            ↓
            发送测试请求（一张简单图片 + "图中是什么"）
            ↓
            成功 → 保存配置；失败 → 提示排查
```

### 4.3 调用方式

两种可选实现（按 CLI 能力选择）：

**方案 A：CLI 子进程单次调用**
- 每次任务启动一个 CLI 子进程，通过 stdin 传入图片路径 + 指令，stdout 接收结构化输出；
- 优点：简单、无状态；缺点：启动开销大。

**方案 B：CLI 常驻 + 通信管道**（推荐）
- 应用启动时拉起一个常驻 CLI 子进程（如 CLI 支持 `--serve` 模式），通过 stdin/stdout 或本地 HTTP 端口通信；
- 任务通过消息队列串行投递（避免并发冲突）；
- 空闲超时（如 10 分钟）自动停止，下次调用按需重启；
- 优点：低延迟、可复用上下文；缺点：需 CLI 支持常驻模式。

### 4.4 进程管理

```go
type LocalCLIProvider struct {
    cliPath    string
    model      string
    mu         sync.Mutex
    proc       *os.Process
    queue      chan job
    idleTimer  *time.Timer
}
// 提交任务 → 入队 → 工作协程串行执行 → 返回结果
// 空闲超时 → 优雅停止子进程
// 崩溃 → 自动重启，连续 3 次失败则禁用本地模式并通知用户
```

### 4.5 降级与回退

- 本地 CLI 不可用 → 自动提示切换到云端模式；
- 用户可设置"主用本地、备用云端"：本地失败自动回退云端（需用户显式授权两套配置）。

## 5. 提示词工程

### 5.1 提示词模板管理

- 内置模板存于 `internal/ai/prompts/`，编译时嵌入二进制（`go:embed`）；
- 模板支持变量插值：`{{stem}}`、`{{student_answer}}`、`{{correct_answer}}`、`{{candidate_topics}}`、`{{subject}}`、`{{grade}}`；
- 用户可在设置中编辑模板副本（存于数据目录），优先级高于内置；
- 模板带版本号，便于回滚。

### 5.2 A1 · 提取提示词（核心）

```
你是一位中小学{subject}老师，擅长从学生错题照片中提取结构化信息。
请仔细观察图片，提取以下信息，并以严格 JSON 输出（不要输出 JSON 以外的内容）。

学科：{subject}
年级：{grade}

输出 Schema：
{
  "subject": "math|english|physics|...",
  "grade": 数字,
  "question_type": "choice|numeric|short|proof|application",
  "stem": "题干，公式用 LaTeX",
  "options": {"A":"...","B":"...","C":"...","D":"..."},  // 非选择题留空
  "figures": [{"caption":"图1","latex":"\\triangle ABC"}],
  "student_answer": "学生作答原文（若可识别）",
  "correct_answer": "正确答案",
  "solution": "参考解答步骤",
  "candidate_topics": ["知识点名称1","知识点名称2"],  // 从下列候选中选，或自行推断
  "difficulty": "basic|standard|advanced",
  "multi_question": false,
  "confidence": 0.0~1.0
}

候选知识点（仅从这些中匹配 candidate_topics，若无匹配返回空数组）：
{candidate_topics_list}

注意事项：
1. 公式一律用 LaTeX，行内 $...$，行间 $$...$$；
2. 图片中若有多个独立题目，设 multi_question=true 并把每题放入 questions 数组；
3. 无法识别的字段留空字符串或空数组，不要编造；
4. confidence 反映你对整体识别的把握。
```

### 5.3 A2 · 错因分析提示词

```
你是中小学{subject}教学诊断专家。请基于以下信息分析学生错题的根因。

题干：{stem}
学生答案：{student_answer}
正确答案：{correct_answer}
参考解答：{solution}
候选知识点上下文：
{topic_context}   // 知识点名称 + 掌握标准 + 先修点名称

输出严格 JSON：
{
  "error_categories": ["概念混淆"],   // 从预设枚举中选 1-3 个
  "root_cause": "用 2-3 句话说明根本原因",
  "knowledge_gaps": ["知识点名称"],   // 学生未掌握的目标知识点
  "prerequisite_gaps": ["先修知识点名称"],
  "specific_mistake": "具体错在哪一步",
  "suggestion": "针对性的复习与练习建议",
  "confidence": 0.0~1.0
}

预设错因枚举：
概念混淆 / 计算失误 / 审题不清 / 方法选择错误 / 知识缺失 / 表达不规范 / 时间不足
```

### 5.4 A3 · 同类题生成提示词

```
你是中小学{subject}命题老师。请基于以下原题，生成 {count} 道同类变式题。

原题：
题干：{stem}
题型：{question_type}
难度：{difficulty}
涉及知识点：{topic_names}
学生错因：{error_categories}

要求：
1. 题型与原题一致；
2. 难度梯度：第 1 题比原题略易，第 2 题与原题相当，第 3 题略难；
3. 考查同一知识点，但更换情境/数值/条件，不要照抄；
4. 数值题答案需可由你内部验证；
5. 每题给出参考解答。

输出严格 JSON：
{
  "variants": [
    {
      "stem":"...","options":{...},"answer":"...","solution":"...",
      "difficulty":"basic|standard|advanced",
      "topic_ids":["知识点名称"],
      "rationale":"这道题的训练意图"
    }
  ]
}
```

### 5.5 上下文裁剪

- `candidate_topics_list`：按学生年级 + 学科过滤知识点，避免把高中知识点给小学生题；
- `topic_context`：只传入候选知识点及其直接先修点（1 层），控制 token；
- 长题干超长时截断并标注 `[已截断]`。

## 6. 模型选型建议

| 任务 | 推荐（云端） | 最低要求 | 备注 |
| --- | --- | --- | --- |
| A1 提取 | GPT-4o / Gemini 2.0 Flash / Claude 3.5 Sonnet | 支持图像 + JSON 模式 | 精度优先 |
| A2 错因 | GPT-4o-mini / Gemini Flash / GLM-4-Flash | 文本 + JSON 模式 | 成本优先 |
| A3 生成 | GPT-4o-mini / Gemini Flash | 文本 + JSON 模式 | 创造性适中 |
| A4 讲解 | GPT-4o-mini | 文本 | 可选 |

> 本地 CLI 模式下，模型取决于用户本机已下载的多模态模型；应用在健全时列出并标注是否支持图像。

## 7. 隐私与安全

### 7.1 数据流向明示

- 首次配置云端模式时，弹窗明示："你的错题图片与文本将被发送至 {base_url} 进行 AI 分析，请确认你信任该服务。"
- 用户需勾选"我已知晓"才能保存云端配置；
- 本地 CLI 模式：明示"数据仅在本地处理，不上传"。

### 7.2 敏感信息保护

- API Key 使用系统密钥库或本地 AES-256 加密存储（密钥派生自用户主密码，可选）；
- 日志中禁止打印 API Key、完整图片 base64、完整题干（仅打印前 50 字符 + 哈希）；
- 备份文件中的 API Key 默认不导出（脱敏）。

### 7.3 数据最小化

- 调用 AI 时只发送必要字段（如 A2 错因分析不发送原图，只发送提取后的文本）；
- 候选知识点列表只发送名称与 id，不发送完整图谱。

## 8. 成本控制

- A2/A3 默认用小模型（如 gpt-4o-mini），成本约为 GPT-4o 的 1/30；
- 提供用量统计：本月调用次数、估算 token、估算费用（按用户填入的单价）；
- 超过用户设置的月度上限 → 暂停 AI 调用并提示（不影响浏览/手动录入）。

## 9. 可观测性

- 每次 AI 调用记录到 `ai_calls` 表：任务类型、provider、模型、耗时、token、状态、错误信息、关联错题 id；
- 设置页可查看最近 100 条调用日志；
- 失败调用支持"查看原始响应"用于排障（敏感信息脱敏）。
