package kg

import "testing"

// newTestEngine 构造内存引擎（住宿分配应用题场景的最小图谱）。
// 同包测试直接填充私有字段，不依赖数据库。
func newTestEngine() *Engine {
	topics := map[string]*Topic{
		"cnm_041": {TopicID: "cnm_041", Subject: "math", Name: "一元一次方程的概念"},
		"cnm_043": {TopicID: "cnm_043", Subject: "math", Name: "含括号的一元一次方程"},
		"cnm_044": {TopicID: "cnm_044", Subject: "math", Name: "含分母的一元一次方程"},
		"cnm_045": {TopicID: "cnm_045", Subject: "math", Name: "列一元一次方程解应用题的步骤"},
		"cnm_091": {TopicID: "cnm_091", Subject: "math", Name: "列二元一次方程组解应用题"},
		"cnm_146": {TopicID: "cnm_146", Subject: "math", Name: "列方程解决实际问题"},
		"cnm_206": {TopicID: "cnm_206", Subject: "math", Name: "一次函数与一元一次方程"},
		"phy_001": {TopicID: "phy_001", Subject: "physics", Name: "应用题"},
	}
	byName := map[string]string{}
	for id, t := range topics {
		byName[t.Name] = id
	}
	return &Engine{topics: topics, byName: byName}
}

// TestResolveNamesBest 真实场景：AI 诊断给出的一组宽泛名称
// （四年级住宿分配应用题的实际归因）联合解析到图谱节点。
func TestResolveNamesBest(t *testing.T) {
	e := newTestEngine()
	names := []string{"一元一次方程", "应用题", "列方程解应用题", "理解应用题题意"}
	got := e.ResolveNamesBest(names, "math")

	// 联合投票后应全部聚焦到「列一元一次方程解应用题的步骤」
	const want = "cnm_045"
	for i, g := range got {
		if g != want {
			t.Errorf("名称[%d] %q 解析为 %s，期望 %s（列一元一次方程解应用题的步骤）", i, names[i], g, want)
		}
	}

	// 确定性：多次调用结果一致（防 map 遍历顺序导致的随机分配）
	for run := 0; run < 20; run++ {
		g := e.ResolveNamesBest(names, "math")
		for i := range g {
			if g[i] != got[i] {
				t.Fatalf("第 %d 次调用结果不稳定: %v", run+1, g)
			}
		}
	}
}

// TestResolveNamesBestSubjectFilter 学科过滤：其他学科的同名节点不参与解析。
func TestResolveNamesBestSubjectFilter(t *testing.T) {
	e := newTestEngine()
	got := e.ResolveNamesBest([]string{"应用题"}, "math")
	if len(got) != 1 || got[0] != "cnm_045" {
		t.Errorf("学科过滤失效: %v，期望解析到 cnm_045 而非 physics 节点", got)
	}
}

// TestResolveNamesBestUnresolvable 无法解析的名称保留原样。
func TestResolveNamesBestUnresolvable(t *testing.T) {
	e := newTestEngine()
	got := e.ResolveNamesBest([]string{"不存在的知识点xyz"}, "math")
	if len(got) != 1 || got[0] != "不存在的知识点xyz" {
		t.Errorf("未解析名称应保留原样: %v", got)
	}
}

// newGradeEngine 构造带年级的最小图谱（分数运算 + 三角形场景）。
func newGradeEngine() *Engine {
	topics := map[string]*Topic{
		"cnm_301": {TopicID: "cnm_301", Subject: "math", Name: "三角形内角和", Grade: 4},
		"cnm_201": {TopicID: "cnm_201", Subject: "math", Name: "分数的基本性质", Grade: 5},
		"cnm_202": {TopicID: "cnm_202", Subject: "math", Name: "通分", Grade: 5},
		"cnm_203": {TopicID: "cnm_203", Subject: "math", Name: "异分母分数加减法", Grade: 5},
		"cnm_701": {TopicID: "cnm_701", Subject: "math", Name: "等腰三角形", Grade: 7},
		"cne_101": {TopicID: "cne_101", Subject: "english", Name: "一般过去时", Grade: 6},
	}
	byName := map[string]string{}
	for id, t := range topics {
		byName[t.Name] = id
	}
	return &Engine{topics: topics, byName: byName}
}

// TestInferGradeSingle 用户场景：单一知识点命中直接取图谱年级（通分 → 5 年级）。
func TestInferGradeSingle(t *testing.T) {
	e := newGradeEngine()
	g, ok := e.InferGrade([]string{"通分"}, "math")
	if !ok || g != 5 {
		t.Errorf("InferGrade([通分]) = (%d, %t), want (5, true)", g, ok)
	}
}

// TestInferGradeMode 众数优先：两个 5 年级知识点 + 一个 4 年级 → 5 年级。
func TestInferGradeMode(t *testing.T) {
	e := newGradeEngine()
	g, ok := e.InferGrade([]string{"通分", "异分母分数加减法", "三角形内角和"}, "math")
	if !ok || g != 5 {
		t.Errorf("InferGrade 众数聚合 = (%d, %t), want (5, true)", g, ok)
	}
}

// TestInferGradeTie 平局取较高年级：4 年级 + 7 年级各 1 票 → 7 年级。
func TestInferGradeTie(t *testing.T) {
	e := newGradeEngine()
	g, ok := e.InferGrade([]string{"三角形内角和", "等腰三角形"}, "math")
	if !ok || g != 7 {
		t.Errorf("InferGrade 平局取高 = (%d, %t), want (7, true)", g, ok)
	}
}

// TestInferGradeSubject 学科隔离：其他学科知识点不参与推断。
func TestInferGradeSubject(t *testing.T) {
	e := newGradeEngine()
	if g, ok := e.InferGrade([]string{"一般过去时"}, "math"); ok {
		t.Errorf("跨学科命中不应参与推断: (%d, true)", g)
	}
	g, ok := e.InferGrade([]string{"一般过去时"}, "english")
	if !ok || g != 6 {
		t.Errorf("InferGrade([一般过去时], english) = (%d, %t), want (6, true)", g, ok)
	}
}

// TestInferGradeNoHit 全部未命中返回 false，调用方保持原年级。
func TestInferGradeNoHit(t *testing.T) {
	e := newGradeEngine()
	if g, ok := e.InferGrade([]string{"不存在的知识点xyz"}, "math"); ok {
		t.Errorf("未命中应返回 false: (%d, true)", g)
	}
}

// TestInferGradeEmpty 空名称返回 false。
func TestInferGradeEmpty(t *testing.T) {
	e := newGradeEngine()
	if g, ok := e.InferGrade(nil, "math"); ok {
		t.Errorf("空名称应返回 false: (%d, true)", g)
	}
}
