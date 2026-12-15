// Package kg 提供知识图谱的内置数据、导入器、内存引擎与查询服务。
//
// 内置数据来源：cn-math-taxonomy（CC BY-NC 4.0，https://github.com/xuxiong/cn-math-taxonomy），
// 仅包含数学学科子集，按学科分目录存放。
package kg

import (
	_ "embed"
	"fmt"
	"strings"
)

//go:embed assets/kg/math/topics.json
var mathTopicsJSON []byte

//go:embed assets/kg/math/dependencies.json
var mathDepsJSON []byte

//go:embed assets/kg/math/questions.json
var mathQuestionsJSON []byte

//go:embed assets/kg/math/standards.json
var mathStandardsJSON []byte

//go:embed assets/kg/english/topics.json
var englishTopicsJSON []byte

//go:embed assets/kg/english/dependencies.json
var englishDepsJSON []byte

//go:embed assets/kg/english/questions.json
var englishQuestionsJSON []byte

//go:embed assets/kg/english/standards.json
var englishStandardsJSON []byte

// 学科常量。
const (
	SubjectMath    = "math"
	SubjectEnglish = "english"
)

// 内置数据集描述。
type BuiltinDataset struct {
	Subject string
	Source  string
	Version string
	Topics  []byte
	Deps    []byte
	Quests  []byte
	Stds    []byte
}

// BuiltinDatasets 返回全部内置数据集。
func BuiltinDatasets() []*BuiltinDataset {
	return []*BuiltinDataset{
		{
			Subject: SubjectMath,
			Source:  "cn-math-taxonomy (CC BY-NC 4.0)",
			Version: VersionMath,
			Topics:  mathTopicsJSON,
			Deps:    mathDepsJSON,
			Quests:  mathQuestionsJSON,
			Stds:    mathStandardsJSON,
		},
		{
			Subject: SubjectEnglish,
			Source:  "义务教育英语课程标准（2022年版）体系自建 (ces-2022)",
			Version: VersionEnglish,
			Topics:  englishTopicsJSON,
			Deps:    englishDepsJSON,
			Quests:  englishQuestionsJSON,
			Stds:    englishStandardsJSON,
		},
	}
}

// kg 版本：随数据文件或表结构变化（需要重新导入）时手动升级。
const (
	VersionMath    = "math-v1.1"
	VersionEnglish = "english-v1.1"
)

// ---- 上游数据结构（cn-math-taxonomy JSON 字段映射） ----

// rawTopic topics.json 节点。
type rawTopic struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Domain          string   `json:"domain"`
	Grade           int      `json:"grade"`
	Semester        string   `json:"semester"`
	Chapter         string   `json:"chapter"`
	Type            string   `json:"type"`
	Description     string   `json:"description"`
	MasteryCriteria []string `json:"mastery_criteria"`
	Diagnostic      *struct {
		Question string `json:"question"`
		Answer   string `json:"answer"`
	} `json:"diagnostic_question"`
	External  bool `json:"external"`
	Standards []struct {
		ID         string `json:"id"`
		Confidence string `json:"confidence"`
	} `json:"standards"`
	RootReason string `json:"root_reason"`
}

// rawDep dependencies.json 先修边。
type rawDep struct {
	TopicID        string `json:"topicId"`
	PrerequisiteID string `json:"prerequisiteId"`
	Strength       string `json:"strength"`
	Reason         string `json:"reason"`
}

// rawQuestion questions.json 题目。
type rawQuestion struct {
	ID          string `json:"id"`
	TopicID     string `json:"topicId"`
	Type        string `json:"type"`
	Difficulty  string `json:"difficulty"`
	Prompt      string `json:"prompt"`
	Answer      string `json:"answer"`
	Explanation string `json:"explanation"`
	Verify      string `json:"verify"`
	Choices     []struct {
		Key  string `json:"key"`
		Text string `json:"text"`
	} `json:"choices"`
	Figure string `json:"figure"`
}

// rawStandard standards.json 课标条目。
type rawStandard struct {
	ID         string `json:"id"`
	Domain     string `json:"domain"`
	Section    string `json:"section"`
	Clause     string `json:"clause"`
	Text       string `json:"text"`
	PageOrRef  string `json:"page_or_ref"`
	Verbatim   bool   `json:"verbatim"`
	TextStatus string `json:"text_status"`
}

// stageFromStandardID 从课标 id 推断学段版本。
func stageFromStandardID(id string) string {
	switch {
	case strings.HasPrefix(id, "cms-2022"):
		return "义务教育课程标准（2022年版）"
	case strings.HasPrefix(id, "cms-2017"):
		return "普通高中课程标准（2017年版2020年修订）"
	case strings.HasPrefix(id, "ces-2022"):
		return "义务教育英语课程标准（2022年版）"
	default:
		return "unknown"
	}
}

// ---- 校验错误 ----

// ValidationError 聚合导入前校验发现的问题。
type ValidationError struct {
	Errors []string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("图谱数据校验失败（%d 项）：%s", len(e.Errors), strings.Join(e.Errors[:min(5, len(e.Errors))], "；"))
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func addErr(errs []string, format string, args ...any) []string {
	return append(errs, fmt.Sprintf(format, args...))
}
