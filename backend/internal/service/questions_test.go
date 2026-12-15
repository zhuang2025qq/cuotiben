package service

import (
	"testing"

	"cuotiben/internal/ai"
)

// stubInferGrade 替换包级年级推断注入，返回恢复函数。
func stubInferGrade(f func(names []string, subject string) (int, bool)) func() {
	old := InferGradeByTopics
	InferGradeByTopics = f
	return func() { InferGradeByTopics = old }
}

// TestValidateGradeInference 年级未填时按知识点图谱推断兜底。
func TestValidateGradeInference(t *testing.T) {
	restore := stubInferGrade(func(names []string, subject string) (int, bool) {
		if len(names) == 1 && names[0] == "通分" && subject == "math" {
			return 5, true
		}
		return 0, false
	})
	defer restore()

	in := QuestionInput{Stem: "计算 $\\frac{1}{2}+\\frac{1}{3}$", CandidateTopics: []string{"通分"}}
	if err := in.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if in.Grade != 5 {
		t.Errorf("年级应推断为 5，got %d", in.Grade)
	}
}

// TestValidateGradeFallback 推断失败回退默认 7 年级；已填年级不覆盖。
func TestValidateGradeFallback(t *testing.T) {
	restore := stubInferGrade(func(names []string, subject string) (int, bool) {
		return 0, false
	})
	defer restore()

	in := QuestionInput{Stem: "x", CandidateTopics: []string{"任意"}}
	if err := in.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if in.Grade != 7 {
		t.Errorf("推断失败应回退默认 7 年级，got %d", in.Grade)
	}

	filled := QuestionInput{Stem: "x", Grade: 3, CandidateTopics: []string{"任意"}}
	if err := filled.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if filled.Grade != 3 {
		t.Errorf("已填年级不应被覆盖，got %d", filled.Grade)
	}
}

// TestApplyGradeInference 图谱命中覆盖 AI 粗判年级，未命中保持原值。
func TestApplyGradeInference(t *testing.T) {
	restore := stubInferGrade(func(names []string, subject string) (int, bool) {
		if subject == "math" {
			return 5, true
		}
		return 0, false
	})
	defer restore()

	// 命中：覆盖 AI 粗判的 7 年级
	hit := &ai.ExtractResult{Subject: "math", Grade: 7, CandidateTopics: []string{"通分"}}
	applyGradeInference(hit, "math")
	if hit.Grade != 5 {
		t.Errorf("命中应覆盖为图谱年级 5，got %d", hit.Grade)
	}

	// AI 学科为空：回退入参学科后命中
	noSub := &ai.ExtractResult{Grade: 7, CandidateTopics: []string{"通分"}}
	applyGradeInference(noSub, "math")
	if noSub.Grade != 5 {
		t.Errorf("空学科应回退入参学科并覆盖，got %d", noSub.Grade)
	}

	// 学科不匹配（english）：保持 AI 判断
	miss := &ai.ExtractResult{Subject: "english", Grade: 6, CandidateTopics: []string{"whatever"}}
	applyGradeInference(miss, "math")
	if miss.Grade != 6 {
		t.Errorf("未命中应保持 AI 判断，got %d", miss.Grade)
	}

	// 空结果不 panic
	applyGradeInference(nil, "math")
}
