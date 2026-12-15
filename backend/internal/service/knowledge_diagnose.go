package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"cuotiben/internal/ai"
	"cuotiben/internal/kg"
)

// 知识诊断：选择年级学科的知识点 → 逐题作答 → 掌握报告。
// 会话为内存态（单机应用，进程生命周期内有效）。

// MaxAIDiagnoseFill 每次诊断会话 AI 补题上限（缺口知识点组合生成，节约 token）。
const MaxAIDiagnoseFill = 5

// 每知识点诊断题量：至少 3 道、最多 5 道（不足 3 道由 AI 补足）。
const (
	MinDiagnoseQuestions = 3
	MaxDiagnoseQuestions = 5
)

// diagnoseGap 诊断缺口：题库存量不足、待 AI 补题的知识点。
type diagnoseGap struct {
	id      string
	name    string
	deficit int // 需 AI 补足的题数（MinDiagnoseQuestions - 已有）
	owned   int // 已从题库选出的题数
}

// DiagnoseTopicPlan 诊断计划项（可诊断的知识点）。
type DiagnoseTopicPlan struct {
	TopicID  string `json:"topic_id"`
	Name     string `json:"name"`
	Chapter  string `json:"chapter,omitempty"`
	Domain   string `json:"domain,omitempty"`
	Semester string `json:"semester,omitempty"`
}

// DiagnoseQuestion 诊断题（作答前不下发答案）。
type DiagnoseQuestion struct {
	ID           string            `json:"id"`
	QuestionType string            `json:"question_type"`
	Difficulty   string            `json:"difficulty,omitempty"`
	Stem         string            `json:"stem"`
	Figure       string            `json:"figure_svg,omitempty"`
	Options      map[string]string `json:"options,omitempty"`
	FromAI       bool              `json:"from_ai"` // AI 生成的知识图谱诊断题（已入库复用）

	answer   string
	solution string
}

// PublicView 不含答案的对外视图。
func (q *DiagnoseQuestion) PublicView() *DiagnoseQuestion {
	if q == nil {
		return nil
	}
	return &DiagnoseQuestion{
		ID:           q.ID,
		QuestionType: q.QuestionType,
		Difficulty:   q.Difficulty,
		Stem:         q.Stem,
		Figure:       q.Figure,
		Options:      q.Options,
		FromAI:       q.FromAI,
	}
}

// DiagnoseItem 会话内单个知识点的诊断状态。
type DiagnoseItem struct {
	TopicID    string            `json:"topic_id"`
	TopicName  string            `json:"topic_name"`
	Status     string            `json:"status"` // pending | correct | wrong
	Index      int               `json:"index"`  // 知识点内题序（1-based）
	Count      int               `json:"count"`  // 该知识点总题数
	UserAnswer string            `json:"user_answer,omitempty"`
	DurationMs int               `json:"duration_ms,omitempty"`
	Question   *DiagnoseQuestion `json:"question"`
}

// DiagnoseSession 诊断会话。
type DiagnoseSession struct {
	ID        string          `json:"id"`
	Subject   string          `json:"subject"`
	Grade     int             `json:"grade"`
	CreatedAt int64           `json:"created_at"`
	Current   int             `json:"current"`
	Items     []*DiagnoseItem `json:"items"`
}

// Done 是否全部作答完成。
func (s *DiagnoseSession) Done() bool { return s.Current >= len(s.Items) }

// 诊断状态常量。
const (
	DiagPending  = "pending"  // 单题待答
	DiagCorrect  = "correct"  // 单题答对
	DiagWrong    = "wrong"    // 单题答错
	DiagMastered = "mastered" // 知识点掌握（聚合）
	DiagWeak     = "weak"     // 知识点薄弱（聚合）
)

// 会话仓库（内存）。
var diagnoseSessions = struct {
	sync.RWMutex
	m map[string]*DiagnoseSession
}{m: map[string]*DiagnoseSession{}}

// PlanDiagnose 诊断计划：某年级学科的全部可诊断知识点（题库有题的节点）。
func PlanDiagnose(db *sql.DB, subject string, grade int) ([]DiagnoseTopicPlan, error) {
	rows, err := db.Query(`
		SELECT DISTINCT t.topic_id, t.name, COALESCE(t.chapter,''), COALESCE(t.domain,''), COALESCE(t.semester,'')
		FROM kg_topics t
		JOIN kg_questions q ON q.topic_id = t.topic_id
		WHERE t.subject = ? AND t.grade = ?
		ORDER BY COALESCE(t.chapter,''), t.topic_id`, subject, grade)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DiagnoseTopicPlan{}
	for rows.Next() {
		var p DiagnoseTopicPlan
		if err := rows.Scan(&p.TopicID, &p.Name, &p.Chapter, &p.Domain, &p.Semester); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CreateDiagnoseSession 创建诊断会话：每个知识点选 3-5 道诊断题
// （至少 MinDiagnoseQuestions 道、最多 MaxDiagnoseQuestions 道）。
// 选题三层：AI 诊断题库（知识图谱诊断题，复用不再请求大模型）→
// 内置题库（难度从易到难）→ 仍不足 3 道的知识点由 AI 组合补足
// （每次会话最多 5 道，生成后入库标记，后续复用，节约 token）。
func CreateDiagnoseSession(ctx context.Context, db *sql.DB, mgr *ai.Manager, logger *zap.Logger,
	subject string, grade int, topicIDs []string) (*DiagnoseSession, error) {
	if len(topicIDs) == 0 {
		return nil, fmt.Errorf("请至少选择一个知识点")
	}
	if len(topicIDs) > 60 {
		topicIDs = topicIDs[:60]
	}
	s := &DiagnoseSession{
		ID:        "d_" + uuid.NewString()[:12],
		Subject:   subject,
		Grade:     grade,
		CreatedAt: time.Now().UnixMilli(),
		Items:     make([]*DiagnoseItem, 0, len(topicIDs)*MinDiagnoseQuestions),
	}
	// 缺口：题库存量不足 MinDiagnoseQuestions 的知识点（候选 AI 补题）
	var gaps []diagnoseGap
	for _, id := range topicIDs {
		name := id
		_ = db.QueryRow(`SELECT name FROM kg_topics WHERE topic_id = ?`, id).Scan(&name)
		qs, err := pickDiagnoseQuestions(db, id)
		if err != nil {
			return nil, err
		}
		owned := len(qs)
		if owned < MinDiagnoseQuestions {
			gaps = append(gaps, diagnoseGap{id: id, name: name, deficit: MinDiagnoseQuestions - owned, owned: owned})
		}
		for i, q := range qs {
			s.Items = append(s.Items, &DiagnoseItem{
				TopicID:   id,
				TopicName: name,
				Status:    DiagPending,
				Index:     i + 1,
				Count:     owned,
				Question:  q,
			})
		}
	}
	// AI 组合补题（缺口补足到至少 3 道，入库复用）
	if len(gaps) > 0 && mgr != nil {
		fillDiagnoseGaps(ctx, db, mgr, logger, s, subject, grade, gaps)
	}
	if len(s.Items) == 0 {
		return nil, fmt.Errorf("所选知识点均无诊断题")
	}
	diagnoseSessions.Lock()
	diagnoseSessions.m[s.ID] = s
	diagnoseSessions.Unlock()
	return s, nil
}

// fillDiagnoseGaps AI 组合生成缺口知识点的综合诊断题并入库。
// 每次会话最多生成 MaxAIDiagnoseFill 道，按缺口顺序分配补足到
// MinDiagnoseQuestions 道；失败静默跳过（不阻断诊断）。
func fillDiagnoseGaps(ctx context.Context, db *sql.DB, mgr *ai.Manager, logger *zap.Logger,
	s *DiagnoseSession, subject string, grade int, gaps []diagnoseGap) {
	total := 0
	for _, g := range gaps {
		total += g.deficit
	}
	if total > MaxAIDiagnoseFill {
		total = MaxAIDiagnoseFill
	}
	if total <= 0 {
		return
	}
	names := make([]string, 0, len(gaps))
	for _, g := range gaps {
		names = append(names, g.name)
	}
	req := ai.GenerateRequest{
		Subject: subject,
		Grade:   grade,
		Count:   total,
		// 组合缺口知识点出综合诊断题
		TopicName:        strings.Join(names, "、"),
		TopicDescription: "以上知识点内置题目不足，请组合这些知识点出综合诊断题，用于评估学生掌握情况",
	}
	provider, err := mgr.Provider()
	if err != nil {
		logger.Warn("诊断补题失败：AI 未配置", zap.Error(err))
		return
	}
	gen, err := provider.Generate(ctx, req)
	if err != nil || gen == nil {
		logger.Warn("诊断补题失败", zap.Error(err))
		return
	}
	// 按缺口顺序分配：g1 补足 deficit 道后轮到 g2……
	gi := 0
	used := 0 // g[gi] 已分配数
	for _, q := range gen.Questions {
		if q.Stem == "" || q.Answer == "" {
			continue
		}
		if requiresQuestionFigure(q.Stem) && strings.TrimSpace(q.Figure) == "" {
			logger.Warn("跳过缺少图示的诊断题", zap.String("stem", q.Stem))
			continue
		}
		for gi < len(gaps) && used >= gaps[gi].deficit {
			gi++
			used = 0
		}
		if gi >= len(gaps) {
			break
		}
		g := gaps[gi]
		qType := q.QuestionType
		if qType != "choice" && qType != "numeric" {
			qType = "short"
		}
		dq := &DiagnoseQuestion{
			ID:           "dq_" + uuid.NewString()[:12],
			QuestionType: qType,
			Difficulty:   q.Difficulty,
			Stem:         q.Stem,
			Figure:       q.Figure,
			Options:      q.Options,
			FromAI:       true,
			answer:       q.Answer,
			solution:     q.Solution,
		}
		if err := insertDiagnoseQuestion(db, dq.ID, []string{g.id}, subject, grade, q, provider.Name()); err != nil {
			logger.Warn("诊断题入库失败", zap.Error(err))
			continue
		}
		used++
		s.Items = append(s.Items, &DiagnoseItem{
			TopicID:   g.id,
			TopicName: g.name,
			Status:    DiagPending,
			Index:     g.owned + used,
			Count:     g.owned + g.deficit,
			Question:  dq,
		})
	}
	logger.Info("诊断补题完成",
		zap.Int("gaps", len(gaps)),
		zap.Int("generated", len(gen.Questions)))
}

// dbExecer 兼容 *sql.DB 与 *sql.Tx（事务替换题库时复用入库逻辑）。
type dbExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// insertDiagnoseQuestion AI 诊断题入库（标记为知识图谱诊断题，后续复用）。
func insertDiagnoseQuestion(db dbExecer, id string, topicIDs []string, subject string, grade int,
	q *ai.GeneratedQuestion, providerName string) error {
	topics, _ := json.Marshal(topicIDs)
	opts, _ := json.Marshal(q.Options)
	if len(q.Options) == 0 {
		opts = []byte("")
	}
	_, err := db.Exec(`INSERT INTO diagnose_questions
		(id, topic_ids, subject, grade, question_type, difficulty, stem, figure_svg, options, answer, solution, ai_provider, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, string(topics), subject, grade, q.QuestionType, q.Difficulty, q.Stem, q.Figure,
		string(opts), q.Answer, q.Solution, providerName, time.Now().UnixMilli())
	return err
}

// pickDiagnoseQuestions 为知识点选诊断题（三层，每知识点 3-5 道）：
// L1 AI 诊断题库（知识图谱诊断题，随机复用）→ L2 内置题库补足
// （难度 basic > standard > advanced > challenge；同难度可自动判分优先）。
// 两层合并后按难度从易到难排序，最多 MaxDiagnoseQuestions 道。
func pickDiagnoseQuestions(db *sql.DB, topicID string) ([]*DiagnoseQuestion, error) {
	qs := make([]*DiagnoseQuestion, 0, MaxDiagnoseQuestions)
	// L1: AI 生成的知识图谱诊断题（复用，不再请求大模型）
	rows, err := db.Query(`
		SELECT id, question_type, COALESCE(difficulty,''), stem, COALESCE(figure_svg,''), answer, COALESCE(solution,''), COALESCE(options,'')
		FROM diagnose_questions
		WHERE topic_ids LIKE ?
		ORDER BY RANDOM() LIMIT ?`, `%"`+topicID+`"%`, MaxDiagnoseQuestions)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var q DiagnoseQuestion
		var opts sql.NullString
		if err := rows.Scan(&q.ID, &q.QuestionType, &q.Difficulty, &q.Stem, &q.Figure, &q.answer, &q.solution, &opts); err != nil {
			return nil, err
		}
		q.FromAI = true
		applyDiagnoseOptions(&q, opts)
		if requiresQuestionFigure(q.Stem) && strings.TrimSpace(q.Figure) == "" {
			continue
		}
		qs = append(qs, &q)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// L2: 内置题库补足
	if len(qs) < MaxDiagnoseQuestions {
		rows2, err := db.Query(`
			SELECT question_id, question_type, COALESCE(difficulty,''), stem, COALESCE(figure_svg,''), answer, COALESCE(solution,''), COALESCE(options,'')
			FROM kg_questions
			WHERE topic_id = ?
			ORDER BY CASE difficulty WHEN 'basic' THEN 0 WHEN 'standard' THEN 1 WHEN 'advanced' THEN 2 ELSE 3 END,
				CASE question_type WHEN 'choice' THEN 0 WHEN 'numeric' THEN 1 ELSE 2 END,
				question_id
			LIMIT ?`, topicID, MaxDiagnoseQuestions-len(qs))
		if err != nil {
			return nil, err
		}
		defer rows2.Close()
		for rows2.Next() {
			var q DiagnoseQuestion
			var opts sql.NullString
			if err := rows2.Scan(&q.ID, &q.QuestionType, &q.Difficulty, &q.Stem, &q.Figure, &q.answer, &q.solution, &opts); err != nil {
				return nil, err
			}
			applyDiagnoseOptions(&q, opts)
			qs = append(qs, &q)
		}
		if err := rows2.Err(); err != nil {
			return nil, err
		}
	}
	if len(qs) == 0 {
		return nil, nil
	}
	for _, q := range qs {
		// 训练题库的 self 类型归一为 short
		if q.QuestionType == "self" {
			q.QuestionType = "short"
		}
	}
	// 难度从易到难（诊断先易后难），同难度保持题库顺序
	sort.SliceStable(qs, func(i, j int) bool {
		return diagnoseDifficultyRank(qs[i].Difficulty) < diagnoseDifficultyRank(qs[j].Difficulty)
	})
	return qs, nil
}

// requiresQuestionFigure 判断题干是否依赖配图才能作答
// （如"量出下图中角的度数"这类必须观察图示的题目）。
func requiresQuestionFigure(stem string) bool {
	visualReference := strings.Contains(stem, "下面") && strings.Contains(stem, "角") ||
		strings.Contains(stem, "下图") || strings.Contains(stem, "如图") || strings.Contains(stem, "图中")
	protractorMeasurement := strings.Contains(stem, "量角器") &&
		(strings.Contains(stem, "测量") || strings.Contains(stem, "度数") || strings.Contains(stem, "读出"))
	return visualReference || protractorMeasurement
}

// diagnoseDifficultyRank 难度排序值。
func diagnoseDifficultyRank(d string) int {
	switch d {
	case "basic":
		return 0
	case "standard":
		return 1
	case "advanced":
		return 2
	default:
		return 3
	}
}

// applyDiagnoseOptions 解析选择题选项（JSON [{key,text}] 或 {key:text}）。
func applyDiagnoseOptions(q *DiagnoseQuestion, opts sql.NullString) {
	if !opts.Valid || opts.String == "" || opts.String == "null" {
		return
	}
	// AI 诊断题：options 为 {key:text} map
	var m map[string]string
	if json.Unmarshal([]byte(opts.String), &m) == nil && len(m) > 0 {
		q.Options = m
		return
	}
	// 内置题库：options 为 [{key,text}] 数组
	var arr []struct {
		Key  string `json:"key"`
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(opts.String), &arr) == nil && len(arr) > 0 {
		q.Options = make(map[string]string, len(arr))
		for _, o := range arr {
			q.Options[o.Key] = o.Text
		}
	}
}

// GetDiagnoseSession 查询会话。
func GetDiagnoseSession(id string) (*DiagnoseSession, bool) {
	diagnoseSessions.RLock()
	defer diagnoseSessions.RUnlock()
	s, ok := diagnoseSessions.m[id]
	return s, ok
}

// DiagnoseAnswerResult 诊断作答结果（含判分与下一题）。
type DiagnoseAnswerResult struct {
	IsCorrect     bool              `json:"is_correct"`
	CorrectAnswer string            `json:"correct_answer"`
	Solution      string            `json:"solution,omitempty"`
	JudgeMethod   string            `json:"judge_method"`
	Current       *DiagnoseItem     `json:"current,omitempty"` // 刚作答的项（含状态）
	Next          *DiagnoseQuestion `json:"next,omitempty"`    // 下一题（不含答案）
	Done          bool              `json:"done"`
}

// AnswerDiagnose 提交当前题作答：判分 → 前进到下一题；完成时自动存档报告。
func AnswerDiagnose(db *sql.DB, kgSvc *kg.Service, logger *zap.Logger, id string, in AnswerInput) (*DiagnoseAnswerResult, error) {
	diagnoseSessions.Lock()
	defer diagnoseSessions.Unlock()
	s, ok := diagnoseSessions.m[id]
	if !ok {
		return nil, fmt.Errorf("诊断会话不存在或已过期")
	}
	if s.Done() {
		return nil, fmt.Errorf("诊断已完成，请查看报告")
	}
	it := s.Items[s.Current]
	q := it.Question
	ok2, method := JudgeAnswer(q.QuestionType, q.answer, in.UserAnswer, in.SelfCorrect)
	it.Status = DiagWrong
	if ok2 {
		it.Status = DiagCorrect
	}
	it.UserAnswer = in.UserAnswer
	it.DurationMs = in.DurationMs
	s.Current++

	res := &DiagnoseAnswerResult{
		IsCorrect:     ok2,
		CorrectAnswer: q.answer,
		Solution:      q.solution,
		JudgeMethod:   method,
		Current:       it,
		Done:          s.Done(),
	}
	if !s.Done() {
		res.Next = s.Items[s.Current].Question.PublicView()
		return res, nil
	}
	// 全部答完：按时间存档报告（失败不影响本次作答）
	if err := archiveDiagnoseReport(db, kgSvc, logger, s); err != nil && logger != nil {
		logger.Warn("诊断报告存档失败", zap.String("id", s.ID), zap.Error(err))
	}
	return res, nil
}

// archiveDiagnoseReport 诊断完成时把报告写入 diagnose_reports（幂等，重复提交跳过）。
func archiveDiagnoseReport(db *sql.DB, kgSvc *kg.Service, logger *zap.Logger, s *DiagnoseSession) error {
	rep, err := buildDiagnoseReport(kgSvc, s)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	var correct, answered, duration int
	for _, it := range s.Items {
		answered++
		duration += it.DurationMs
		if it.Status == DiagCorrect {
			correct++
		}
	}
	_, err = db.Exec(`INSERT OR IGNORE INTO diagnose_reports
		(id, subject, grade, total, mastered, weak, correct, answered, duration_ms, report_json, created_at, finished_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		s.ID, s.Subject, s.Grade, rep.Total, rep.Mastered, rep.Total-rep.Mastered,
		correct, answered, duration, string(raw), s.CreatedAt, time.Now().UnixMilli())
	if err == nil && logger != nil {
		logger.Info("诊断报告已存档",
			zap.String("id", s.ID),
			zap.Int("mastered", rep.Mastered), zap.Int("total", rep.Total))
	}
	return err
}

// DiagnoseReportQuestion 报告内单题明细。
type DiagnoseReportQuestion struct {
	Index         int    `json:"index"`
	Stem          string `json:"stem"`
	Figure        string `json:"figure_svg,omitempty"`
	Status        string `json:"status"` // correct | wrong
	UserAnswer    string `json:"user_answer,omitempty"`
	CorrectAnswer string `json:"correct_answer"`
	Solution      string `json:"solution,omitempty"`
	FromAI        bool   `json:"from_ai"`
}

// DiagnoseReportTopic 报告内单个知识点聚合（3-5 题判定掌握）。
type DiagnoseReportTopic struct {
	TopicID   string                   `json:"topic_id"`
	Name      string                   `json:"name"`
	Status    string                   `json:"status"` // mastered | weak
	Correct   int                      `json:"correct"`
	Total     int                      `json:"total"`
	Path      []kg.PathNode            `json:"path,omitempty"` // 薄弱点的先修链
	Questions []DiagnoseReportQuestion `json:"questions"`
}

// DiagnoseReport 诊断报告（按知识点聚合）。
type DiagnoseReport struct {
	Total    int                   `json:"total"`    // 知识点数
	Mastered int                   `json:"mastered"` // 掌握知识点数
	Topics   []DiagnoseReportTopic `json:"topics"`
	Advice   string                `json:"advice,omitempty"`
	// 存档信息（报告按时间存档；历史回看时由存档还原）
	ID         string `json:"id,omitempty"`
	Subject    string `json:"subject,omitempty"`
	Grade      int    `json:"grade,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"` // 作答总耗时
	CreatedAt  int64  `json:"created_at,omitempty"`  // 诊断开始时间
	FinishedAt int64  `json:"finished_at,omitempty"` // 诊断完成时间
}

// DiagnoseReportOf 生成诊断报告：优先内存会话实时聚合；
// 会话过期/服务重启后回退到按时间存档的历史报告。
func DiagnoseReportOf(db *sql.DB, kgSvc *kg.Service, id string) (*DiagnoseReport, error) {
	diagnoseSessions.RLock()
	s, ok := diagnoseSessions.m[id]
	diagnoseSessions.RUnlock()
	if ok {
		if !s.Done() {
			return nil, fmt.Errorf("诊断尚未完成")
		}
		return buildDiagnoseReport(kgSvc, s)
	}
	// 回退：历史存档（report_json 完整保存，重启后仍可看）
	var raw string
	err := db.QueryRow(`SELECT report_json FROM diagnose_reports WHERE id = ?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("诊断会话不存在或已过期")
	}
	if err != nil {
		return nil, err
	}
	rep := &DiagnoseReport{}
	if err := json.Unmarshal([]byte(raw), rep); err != nil {
		return nil, err
	}
	return rep, nil
}

// buildDiagnoseReport 聚合生成诊断报告（每知识点 3-5 题判定掌握：过半答对为掌握；
// 薄弱知识点附先修链与训练建议）。
func buildDiagnoseReport(kgSvc *kg.Service, s *DiagnoseSession) (*DiagnoseReport, error) {
	rep := &DiagnoseReport{
		ID:         s.ID,
		Subject:    s.Subject,
		Grade:      s.Grade,
		CreatedAt:  s.CreatedAt,
		FinishedAt: time.Now().UnixMilli(),
	}
	// 按知识点聚合（保持会话顺序）
	idxOf := make(map[string]int)
	for _, it := range s.Items {
		idx, ok2 := idxOf[it.TopicID]
		if !ok2 {
			rep.Topics = append(rep.Topics, DiagnoseReportTopic{
				TopicID: it.TopicID,
				Name:    it.TopicName,
			})
			idx = len(rep.Topics) - 1
			idxOf[it.TopicID] = idx
		}
		t := &rep.Topics[idx]
		t.Total++
		if it.Status == DiagCorrect {
			t.Correct++
		}
		t.Questions = append(t.Questions, DiagnoseReportQuestion{
			Index:         it.Index,
			Stem:          it.Question.Stem,
			Figure:        it.Question.Figure,
			Status:        it.Status,
			UserAnswer:    it.UserAnswer,
			CorrectAnswer: it.Question.answer,
			Solution:      it.Question.solution,
			FromAI:        it.Question.FromAI,
		})
	}
	for i := range rep.Topics {
		t := &rep.Topics[i]
		rep.Total++
		// 掌握判定：答对过半（3 题对 2、5 题对 3）
		if t.Correct*2 > t.Total {
			t.Status = DiagMastered
			rep.Mastered++
		} else {
			t.Status = DiagWeak
			// 薄弱点：先修链（深度 2）
			if roots, err := kgSvc.BacktraceForTopics(context.Background(), []string{t.TopicID}, 2); err == nil && len(roots) > 0 {
				for _, p := range roots[0].Path {
					t.Path = append(t.Path, kg.PathNode{TopicID: p.TopicID, Name: p.Name})
				}
			}
		}
	}
	for _, it := range s.Items {
		rep.DurationMs += int64(it.DurationMs)
	}
	weak := rep.Total - rep.Mastered
	switch {
	case weak == 0:
		rep.Advice = "全部掌握，非常棒！可进入更高年级或跨章节综合训练。"
	case weak <= 2:
		rep.Advice = "仅少量薄弱点，点开薄弱知识点做针对性训练即可。"
	default:
		rep.Advice = "薄弱点较多，建议按先修链自底向上逐个击破：先补基础，再练应用。"
	}
	return rep, nil
}

// DiagnoseReportSummary 历史诊断报告摘要（列表项）。
type DiagnoseReportSummary struct {
	ID         string `json:"id"`
	Subject    string `json:"subject"`
	Grade      int    `json:"grade"`
	Total      int    `json:"total"`
	Mastered   int    `json:"mastered"`
	Weak       int    `json:"weak"`
	Correct    int    `json:"correct"`
	Answered   int    `json:"answered"`
	DurationMs int64  `json:"duration_ms"`
	CreatedAt  int64  `json:"created_at"`
	FinishedAt int64  `json:"finished_at"`
}

// ListDiagnoseReports 历史诊断报告列表（按完成时间倒序）。
func ListDiagnoseReports(db *sql.DB, limit int) ([]DiagnoseReportSummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := db.Query(`SELECT id, subject, grade, total, mastered, weak, correct, answered, duration_ms, created_at, finished_at
		FROM diagnose_reports ORDER BY finished_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]DiagnoseReportSummary, 0, 16)
	for rows.Next() {
		var it DiagnoseReportSummary
		if err := rows.Scan(&it.ID, &it.Subject, &it.Grade, &it.Total, &it.Mastered, &it.Weak,
			&it.Correct, &it.Answered, &it.DurationMs, &it.CreatedAt, &it.FinishedAt); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// DiagnoseSessionPublic 会话对外视图（当前题不含答案）。
func DiagnoseSessionPublic(s *DiagnoseSession) *DiagnoseSession {
	cp := *s
	cp.Items = make([]*DiagnoseItem, len(s.Items))
	for i, it := range s.Items {
		ci := *it
		ci.Question = it.Question.PublicView()
		cp.Items[i] = &ci
	}
	if !s.Done() {
		// 未完成时仅暴露当前题
		for i, it := range cp.Items {
			if i != s.Current {
				it.Question = nil
			}
		}
	} else {
		// 已完成：报告可看全部题目，但答案在报告接口返回
		for _, it := range cp.Items {
			it.Question = nil
		}
	}
	return &cp
}

// CleanExpiredDiagnoseSessions 清理过期会话（24h）。
func CleanExpiredDiagnoseSessions() {
	cutoff := time.Now().Add(-24 * time.Hour).UnixMilli()
	diagnoseSessions.Lock()
	defer diagnoseSessions.Unlock()
	for id, s := range diagnoseSessions.m {
		if s.CreatedAt < cutoff {
			delete(diagnoseSessions.m, id)
		}
	}
}
