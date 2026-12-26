package ai

import "context"

// TaskType AI 任务类型。
const (
	TaskExtract     = "extract"
	TaskDiagnose    = "diagnose"
	TaskGenerate    = "generate"
	TaskTeacherChat = "teacher_chat"
)

// ExtractRequest 结构化提取请求。
type ExtractRequest struct {
	ImageJPEG []byte // 处理后的 JPEG 图片字节
	Subject   string // 学科：math 等
	Grade     int    // 年级参考（0 表示未知）
}

// Figure 图示描述。
type Figure struct {
	Caption string `json:"caption"`
	Latex   string `json:"latex,omitempty"`
}

// ExtractResult 结构化提取结果（与前端确认表单字段一致）。
type ExtractResult struct {
	Subject         string            `json:"subject"`
	Grade           int               `json:"grade"`
	QuestionType    string            `json:"question_type"`
	Stem            string            `json:"stem"`
	Options         map[string]string `json:"options,omitempty"`
	Figures         []Figure          `json:"figures,omitempty"`
	StudentAnswer   string            `json:"student_answer"`
	CorrectAnswer   string            `json:"correct_answer"`
	Solution        string            `json:"solution"`
	CandidateTopics []string          `json:"candidate_topics"`
	Difficulty      string            `json:"difficulty"`
	MultiQuestion   bool              `json:"multi_question"`
	Confidence      float64           `json:"confidence"`
	Usage           Usage             `json:"-"` // 本次调用 token 用量（仅内部计量）
}

// Provider AI 提供方接口。
type Provider interface {
	Name() string
	// Extract 从图片提取错题结构化信息。
	Extract(ctx context.Context, req ExtractRequest) (*ExtractResult, error)
	// Diagnose 分析错题根因。
	Diagnose(ctx context.Context, req DiagnoseRequest) (*DiagnoseResult, error)
	// Generate 生成同类变式训练题。
	Generate(ctx context.Context, req GenerateRequest) (*GenerateResult, error)
	// TeacherChat 数学老师答疑（苏格拉底式多轮引导）。
	TeacherChat(ctx context.Context, req TeacherChatRequest) (*TeacherChatResult, error)
}

// ChatMessage 答疑对话消息。
type ChatMessage struct {
	Role    string `json:"role"` // user | assistant
	Content string `json:"content"`
}

// TeacherChatRequest 数学老师答疑请求。
type TeacherChatRequest struct {
	Subject   string        // 学科
	Grade     int           // 年级（课纲限制依据）
	History   []ChatMessage // 历史消息（旧→新，调用方已裁剪）
	Context   string        // 求助背景（错题/知识点上下文），可为空
	Profile   string        // 学生过往学习画像（跨会话，可为空）
	Reference string        // 云资料库参考资料片段（来自 IMA 资料库，可为空）
}

// TeacherChatResult 答疑回复。
type TeacherChatResult struct {
	Content string `json:"content"`
	Usage   Usage  `json:"-"` // 本次调用 token 用量（仅内部计量）
}

// GenerateRequest 同类题生成请求：按原题（Stem 非空）或按知识点（TopicName 非空）。
type GenerateRequest struct {
	Subject          string
	Grade            int
	Count            int
	Stem             string // 原题题干（按错题生成）
	QuestionType     string
	Difficulty       string
	StudentAnswer    string
	TopicNames       []string
	ErrorCategories  []string
	TopicName        string // 知识点名称（按知识点生成）
	TopicDescription string
	MasteryCriteria  []string
}

// GeneratedQuestion AI 生成的单道训练题。
type GeneratedQuestion struct {
	QuestionType string            `json:"question_type"`
	Difficulty   string            `json:"difficulty"`
	Stem         string            `json:"stem"`
	Figure       string            `json:"figure,omitempty"`
	Options      map[string]string `json:"options"`
	Answer       string            `json:"answer"`
	Solution     string            `json:"solution"`
	TopicNames   []string          `json:"topic_names"`
	Rationale    string            `json:"rationale"`
}

// GenerateResult 生成结果。
type GenerateResult struct {
	Questions []*GeneratedQuestion `json:"questions"`
	Usage     Usage                `json:"-"` // 本次调用 token 用量（仅内部计量）
}

// DiagnoseRequest 错因分析请求。
type DiagnoseRequest struct {
	Subject       string
	Grade         int
	QuestionType  string
	Stem          string
	StudentAnswer string
	CorrectAnswer string
	Solution      string
	Topics        []TopicContext // 关联知识点上下文
	Profile       string         // 学生过往学习画像（跨会话，可为空）
	Reference     string         // 云资料库参考资料片段（来自 IMA 资料库，可为空）
}

// DiagnoseResult 错因分析结果（A2 提示词输出）。
type DiagnoseResult struct {
	ErrorCategories  []string `json:"error_categories"`
	RootCause        string   `json:"root_cause"`
	KnowledgeGaps    []string `json:"knowledge_gaps"`
	PrerequisiteGaps []string `json:"prerequisite_gaps"`
	SpecificMistake  string   `json:"specific_mistake"`
	Suggestion       string   `json:"suggestion"`
	Confidence       float64  `json:"confidence"`
	Usage            Usage    `json:"-"` // 本次调用 token 用量（仅内部计量）
}

// Usage 单次调用用量。
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	Model            string
}
