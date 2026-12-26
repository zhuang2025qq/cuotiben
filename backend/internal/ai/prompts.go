package ai

import (
	_ "embed"
	"strings"
	"text/template"
)

//go:embed prompts/extract.tmpl
var extractTmplStr string

//go:embed prompts/diagnose.tmpl
var diagnoseTmplStr string

//go:embed prompts/generate.tmpl
var generateTmplStr string

//go:embed prompts/teacher_chat.tmpl
var teacherChatTmplStr string

var tmplFuncs = template.FuncMap{
	"join": strings.Join,
}

var extractTmpl = template.Must(template.New("extract").Parse(extractTmplStr))

var diagnoseTmpl = template.Must(template.New("diagnose").Funcs(tmplFuncs).Parse(diagnoseTmplStr))

var generateTmpl = template.Must(template.New("generate").Funcs(tmplFuncs).Parse(generateTmplStr))

var teacherChatTmpl = template.Must(template.New("teacher_chat").Parse(teacherChatTmplStr))

// teacherChatPromptData 数学老师答疑提示词数据。
type teacherChatPromptData struct {
	SubjectName string
	GradeHint   string
	Context     string
	Profile     string
	Reference   string
}

// BuildTeacherChatPrompt 渲染数学老师答疑提示词。
func BuildTeacherChatPrompt(data teacherChatPromptData) (string, error) {
	if data.SubjectName == "" {
		data.SubjectName = "数学"
	}
	var b strings.Builder
	if err := teacherChatTmpl.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

type extractPromptData struct {
	SubjectName string
	SubjectCode string
	GradeHint   string
}

// BuildExtractPrompt 渲染提取提示词。
func BuildExtractPrompt(subject string, grade int) (string, error) {
	if subject == "" {
		subject = "math"
	}
	data := extractPromptData{
		SubjectName: SubjectName(subject),
		SubjectCode: subject,
		GradeHint:   GradeHint(grade),
	}
	var b strings.Builder
	if err := extractTmpl.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

// TopicContext 诊断时的知识点上下文。
type TopicContext struct {
	Name            string
	Description     string
	MasteryCriteria []string
	Prereqs         []string
}

type diagnosePromptData struct {
	SubjectName   string
	Grade         int
	QuestionType  string
	Stem          string
	StudentAnswer string
	CorrectAnswer string
	Solution      string
	Topics        []TopicContext
	Profile       string
	Reference     string
}

// questionTypeName 题型代码转中文。
func questionTypeName(code string) string {
	switch code {
	case "choice":
		return "选择题"
	case "numeric":
		return "数值填空题"
	case "short":
		return "简答题"
	case "proof":
		return "证明题"
	case "application":
		return "应用题"
	default:
		return code
	}
}

// BuildDiagnosePrompt 渲染错因分析提示词。
func BuildDiagnosePrompt(data diagnosePromptData) (string, error) {
	if data.SubjectName == "" {
		data.SubjectName = "数学"
	}
	if data.QuestionType != "" {
		data.QuestionType = questionTypeName(data.QuestionType)
	}
	var b strings.Builder
	if err := diagnoseTmpl.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

type generatePromptData struct {
	SubjectName string
	Count       int
	// 按原题生成（Stem 非空）
	Stem            string
	QuestionType    string
	Difficulty      string
	StudentAnswer   string
	TopicNames      []string
	ErrorCategories []string
	// 按知识点生成（Stem 为空）
	TopicName        string
	Grade            int
	TopicDescription string
	MasteryCriteria  []string
}

// BuildGeneratePrompt 渲染同类题生成提示词。
func BuildGeneratePrompt(data generatePromptData) (string, error) {
	if data.SubjectName == "" {
		data.SubjectName = "数学"
	}
	if data.Count <= 0 {
		data.Count = 3
	}
	if data.Stem != "" && data.QuestionType != "" {
		data.QuestionType = questionTypeName(data.QuestionType)
	} else {
		data.QuestionType = ""
	}
	var b strings.Builder
	if err := generateTmpl.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

// SubjectName 学科代码转中文名。
func SubjectName(code string) string {
	switch code {
	case "math":
		return "数学"
	case "english":
		return "英语"
	case "physics":
		return "物理"
	case "chemistry":
		return "化学"
	case "chinese":
		return "语文"
	default:
		return code
	}
}

// GradeHint 年级提示文案。
func GradeHint(grade int) string {
	if grade <= 0 {
		return "未知（请按图片内容判断）"
	}
	switch {
	case grade >= 1 && grade <= 6:
		return "小学阶段（1-6 年级）"
	case grade >= 7 && grade <= 9:
		return "初中阶段（7-9 年级）"
	case grade >= 10:
		return "高中阶段"
	}
	return "未知（请按图片内容判断）"
}
