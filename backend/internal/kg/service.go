package kg

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strconv"
)

// Service 图谱查询服务：组合内存引擎与数据库统计。
type Service struct {
	db     *sql.DB
	engine *Engine
}

// NewService 创建图谱服务。
func NewService(db *sql.DB, engine *Engine) *Service {
	return &Service{db: db, engine: engine}
}

// Engine 返回底层引擎（main 装配用）。
func (s *Service) Engine() *Engine { return s.engine }

// SubjectSummary 学科概览。
type SubjectSummary struct {
	Subject       string `json:"subject"`
	Version       string `json:"version"`
	TopicCount    int    `json:"topic_count"`
	EdgeCount     int    `json:"edge_count"`
	QuestionCount int    `json:"question_count"`
	CustomCount   int    `json:"custom_count"`
	UpdatedAt     int64  `json:"updated_at"`
}

// Summaries 各学科导入概览。
func (s *Service) Summaries(ctx context.Context) ([]*SubjectSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.subject, i.version, i.topic_count, i.edge_count, i.question_count, i.imported_at,
		       (SELECT COUNT(*) FROM kg_topics t WHERE t.subject = i.subject AND t.is_custom = 1)
		FROM kg_imports i
		WHERE i.id IN (SELECT MAX(id) FROM kg_imports GROUP BY subject)`)
	if err != nil {
		return nil, fmt.Errorf("查询概览: %w", err)
	}
	defer rows.Close()
	var out []*SubjectSummary
	for rows.Next() {
		var m SubjectSummary
		if err := rows.Scan(&m.Subject, &m.Version, &m.TopicCount, &m.EdgeCount, &m.QuestionCount, &m.UpdatedAt, &m.CustomCount); err != nil {
			return nil, err
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

// ListTopicsParams 列表查询参数。
type ListTopicsParams struct {
	Subject  string
	Grade    int
	Keyword  string
	Page     int
	PageSize int
}

// ListTopics 分页列出/搜索知识点。
func (s *Service) ListTopics(ctx context.Context, p ListTopicsParams) ([]*Topic, int, error) {
	if p.Page <= 0 {
		p.Page = 1
	}
	if p.PageSize <= 0 || p.PageSize > 100 {
		p.PageSize = 20
	}
	list, total := s.engine.Search(p.Subject, p.Grade, p.Keyword, (p.Page-1)*p.PageSize, p.PageSize)
	return list, total, nil
}

// EdgeInfo 带对端信息的边。
type EdgeInfo struct {
	Edge
	TopicName  string `json:"topic_name"`
	TopicGrade int    `json:"topic_grade"`
}

// StandardText 课标条目（含正文）。
type StandardText struct {
	ID      string `json:"id"`
	Stage   string `json:"stage"`
	Text    string `json:"text"`
	PageRef string `json:"page_or_ref,omitempty"`
}

// TopicDetail 节点详情。
type TopicDetail struct {
	Topic
	Prereqs       []EdgeInfo     `json:"prereqs"`
	PrereqOf      []EdgeInfo     `json:"prereq_of"`      // 依赖它的后继知识点
	QuestionCount int            `json:"question_count"` // 图谱题库数量
	WrongCount    int            `json:"wrong_count"`    // 用户错题数
	StandardsText []StandardText `json:"standards_text"`
}

// TopicDetail 查询节点详情（引擎 + DB 统计）。
func (s *Service) TopicDetail(ctx context.Context, id string) (*TopicDetail, error) {
	t, ok := s.engine.Get(id)
	if !ok {
		return nil, fmt.Errorf("知识点不存在: %s", id)
	}
	d := &TopicDetail{Topic: *t}

	toInfo := func(edges []Edge, usePrereq bool) []EdgeInfo {
		out := make([]EdgeInfo, 0, len(edges))
		for _, e := range edges {
			info := EdgeInfo{Edge: e}
			peer := e.PrerequisiteID
			if !usePrereq {
				peer = e.TopicID
			}
			if t, ok := s.engine.Get(peer); ok {
				info.TopicName, info.TopicGrade = t.Name, t.Grade
			}
			out = append(out, info)
		}
		return out
	}
	d.Prereqs = toInfo(s.engine.PrereqsOf(id), true)      // 对端 = 先修点
	d.PrereqOf = toInfo(s.engine.DependentsOf(id), false) // 对端 = 后继点

	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM kg_questions WHERE topic_id = ?`, id).Scan(&d.QuestionCount); err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM question_topics qt JOIN wrong_questions wq ON wq.id = qt.question_id
		 WHERE qt.topic_id = ? AND wq.deleted_at IS NULL`, id).Scan(&d.WrongCount); err != nil {
		return nil, err
	}

	// 课标正文
	if len(t.Standards) > 0 {
		ids := make([]string, 0, len(t.Standards))
		for _, ref := range t.Standards {
			ids = append(ids, ref.ID)
		}
		rows, err := s.db.QueryContext(ctx,
			`SELECT standard_id, stage, content, page_or_ref FROM kg_standards WHERE standard_id IN (`+
				placeholders(len(ids))+`)`, anySlice(ids)...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var st StandardText
			var page sql.NullString
			if err := rows.Scan(&st.ID, &st.Stage, &st.Text, &page); err != nil {
				return nil, err
			}
			st.PageRef = page.String
			d.StandardsText = append(d.StandardsText, st)
		}
	}
	return d, nil
}

// WeaknessItem 薄弱知识点条目。
type WeaknessItem struct {
	TopicID     string `json:"topic_id"`
	Name        string `json:"name"`
	Subject     string `json:"subject"`
	Grade       int    `json:"grade"`
	Domain      string `json:"domain"`
	IsCustom    bool   `json:"is_custom"`   // 不在图谱中（自定义知识点）
	WrongCount  int    `json:"wrong_count"` // relation=target 的错题数
	GapCount    int    `json:"gap_count"`   // 被分析标记为知识缺口的次数
	LastWrongAt int64  `json:"last_wrong_at"`
}

// WeaknessBoard 薄弱知识点看板：聚合用户错题按知识点统计。
func (s *Service) WeaknessBoard(ctx context.Context) ([]*WeaknessItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT qt.question_id, qt.topic_id, qt.relation, wq.subject, wq.created_at
		FROM question_topics qt
		JOIN wrong_questions wq ON wq.id = qt.question_id
		WHERE wq.deleted_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("聚合薄弱点: %w", err)
	}
	defer rows.Close()
	resolved, err := s.resolveRows(ctx, rows)
	if err != nil {
		return nil, err
	}

	// 聚合（解析归一后的知识点）
	// 同题同节点去重：多个名称解析到同一节点时只计一次（wrong/gap 分别去重）
	type agg struct {
		it     *WeaknessItem
		lastAt int64
	}
	board := map[string]*agg{}
	seen := map[string]bool{}
	for _, r := range resolved {
		var kind string
		switch r.Relation {
		case "target":
			kind = "w"
		case "gap", "prereq_gap":
			kind = "g"
		default:
			continue
		}
		k := kind + "|" + r.QuestionID + "|" + r.TopicID
		if seen[k] {
			if r.CreatedAt > board[r.TopicID].lastAt {
				board[r.TopicID].lastAt = r.CreatedAt
				board[r.TopicID].it.LastWrongAt = r.CreatedAt
			}
			continue
		}
		seen[k] = true
		a := board[r.TopicID]
		if a == nil {
			a = &agg{it: &WeaknessItem{TopicID: r.TopicID}}
			board[r.TopicID] = a
			// 图谱节点信息（未解析名称则标记自定义）
			if t, ok := s.engine.Get(r.TopicID); ok {
				a.it.Name, a.it.Subject, a.it.Grade, a.it.Domain = t.Name, t.Subject, t.Grade, t.Domain
				a.it.IsCustom = t.IsCustom
			} else {
				a.it.Name = r.TopicID // 未解析的名称式/自定义知识点
				a.it.IsCustom = true
			}
		}
		switch kind {
		case "w":
			a.it.WrongCount++
		case "g":
			a.it.GapCount++
		}
		if r.CreatedAt > a.lastAt {
			a.lastAt = r.CreatedAt
			a.it.LastWrongAt = r.CreatedAt
		}
	}

	out := make([]*WeaknessItem, 0, len(board))
	for _, a := range board {
		out = append(out, a.it)
	}

	// 排序：错题数 → 缺口数 → 最近错误时间
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			a, b := out[i], out[j]
			if a.WrongCount < b.WrongCount ||
				(a.WrongCount == b.WrongCount && a.GapCount < b.GapCount) ||
				(a.WrongCount == b.WrongCount && a.GapCount == b.GapCount && a.LastWrongAt < b.LastWrongAt) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out, nil
}

// resolvedRow 错题关联行（含题目信息，供看板聚合）。
type resolvedRow struct {
	QuestionID string
	TopicID    string // 解析后的图谱 id（或未解析的原名称）
	Relation   string
	Subject    string
	CreatedAt  int64
}

// resolveQuestionRow 归一单行关联：图谱 id 原样保留，名称式保留原值。
// 名称→图谱节点的联合投票解析在 resolveRows 中按题批量完成。
func (s *Service) resolveRows(ctx context.Context, rows *sql.Rows) ([]resolvedRow, error) {
	// 先按题分组收集
	type qGroup struct {
		Subject   string
		CreatedAt int64
		Topics    []resolvedRow
	}
	groups := map[string]*qGroup{}
	var order []string
	for rows.Next() {
		var r resolvedRow
		if err := rows.Scan(&r.QuestionID, &r.TopicID, &r.Relation, &r.Subject, &r.CreatedAt); err != nil {
			return nil, err
		}
		g := groups[r.QuestionID]
		if g == nil {
			g = &qGroup{Subject: r.Subject, CreatedAt: r.CreatedAt}
			groups[r.QuestionID] = g
			order = append(order, r.QuestionID)
		}
		g.Topics = append(g.Topics, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// 每题：名称式关联联合投票解析到图谱节点
	out := make([]resolvedRow, 0, len(order)*2)
	for _, qid := range order {
		g := groups[qid]
		var names []string
		var idx []int // names 在 g.Topics 中的下标
		for i, t := range g.Topics {
			if _, ok := s.engine.Get(t.TopicID); !ok {
				names = append(names, t.TopicID)
				idx = append(idx, i)
			}
		}
		if len(names) > 0 {
			resolved := s.engine.ResolveNamesBest(names, g.Subject)
			for j, r := range resolved {
				g.Topics[idx[j]].TopicID = r
			}
		}
		out = append(out, g.Topics...)
	}
	return out, nil
}

// UserWrongCounts 全局知识点 → 用户错题数（回溯加权参数）。
// 名称式关联（AI 诊断的宽泛名称）已解析归一到图谱节点后聚合。
func (s *Service) UserWrongCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT qt.question_id, qt.topic_id, qt.relation, wq.subject, wq.created_at
		FROM question_topics qt
		JOIN wrong_questions wq ON wq.id = qt.question_id
		WHERE wq.deleted_at IS NULL AND qt.relation = 'target'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	resolved, err := s.resolveRows(ctx, rows)
	if err != nil {
		return nil, err
	}
	// 同题同节点去重：多个名称解析到同一节点时只计一次
	seen := map[string]bool{}
	out := make(map[string]int)
	for _, r := range resolved {
		k := r.QuestionID + "|" + r.TopicID
		if seen[k] {
			continue
		}
		seen[k] = true
		out[r.TopicID]++
	}
	return out, nil
}

// BacktraceForTopics 对一组知识点做先修回溯（带用户加权）。
func (s *Service) BacktraceForTopics(ctx context.Context, topicIDs []string, maxDepth int) ([]RootCause, error) {
	wrongCounts, err := s.UserWrongCounts(ctx)
	if err != nil {
		return nil, err
	}
	return s.engine.Backtrack(topicIDs, BacktrackOptions{
		MaxDepth:    maxDepth,
		WrongCounts: wrongCounts,
	}), nil
}

// QuestionTopicIDs 查询某错题关联的知识点 id 列表（按 relation）。
// 名称式关联（AI 诊断的宽泛名称/P1 旧数据）联合投票解析到图谱节点。
func (s *Service) QuestionTopicIDs(ctx context.Context, questionID string) (targets []string, gaps []string, err error) {
	var subject string
	if err := s.db.QueryRowContext(ctx,
		`SELECT subject FROM wrong_questions WHERE id = ?`, questionID).Scan(&subject); err != nil {
		return nil, nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT topic_id, relation FROM question_topics WHERE question_id = ?`, questionID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	type pair struct {
		id, relation string
	}
	var all []pair
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.id, &p.relation); err != nil {
			return nil, nil, err
		}
		all = append(all, p)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	// 名称式联合解析（图谱 id 原样保留）
	var names []string
	var idx []int
	for i, p := range all {
		if _, ok := s.engine.Get(p.id); !ok {
			names = append(names, p.id)
			idx = append(idx, i)
		}
	}
	if len(names) > 0 {
		resolved := s.engine.ResolveNamesBest(names, subject)
		for j, r := range resolved {
			all[idx[j]].id = r
		}
	}

	for _, p := range all {
		switch p.relation {
		case "target":
			targets = append(targets, p.id)
		case "gap", "prereq_gap":
			gaps = append(gaps, p.id)
		}
	}
	return targets, gaps, nil
}

// ---- 工具 ----

func placeholders(n int) string {
	out := ""
	for i := 0; i < n; i++ {
		if i > 0 {
			out += ","
		}
		out += "?"
	}
	return out
}

func anySlice(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// ---- 知识图谱体系视图（领域 → 学期 → 单元 → 知识点）----

// MapTopic 体系视图叶子知识点。
type MapTopic struct {
	TopicID       string `json:"topic_id"`
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	Semester      string `json:"semester,omitempty"`
	QuestionCount int    `json:"question_count"`
}

// MapChapter 课本单元（二级：学科领域之下的教学组织）。
type MapChapter struct {
	Name   string     `json:"name"`
	Topics []MapTopic `json:"topics"`
}

// MapSemester 学期分组（上/下/全学年）。
type MapSemester struct {
	Name     string       `json:"name"`
	Chapters []MapChapter `json:"chapters"`
}

// MapDomain 学科领域（一级：课标四大领域，学科自身逻辑）。
type MapDomain struct {
	Name      string        `json:"name"`
	Count     int           `json:"count"`
	Semesters []MapSemester `json:"semesters"`
}

// domainOrder 课标领域固定排序（学科主线：数学四大领域 → 英语四领域），
// 其余领域排后。
var domainOrder = map[string]int{
	"数与代数":  0,
	"图形与几何": 1,
	"统计与概率": 2,
	"综合与实践": 3,
	"语音":    10,
	"词汇":    11,
	"语法":    12,
	"话题与功能": 13,
}

// KnowledgeMap 体系化知识图谱：按领域（学科逻辑）→ 学期 → 单元
// （课本组织）两级结构返回某年级学科的全部知识点与题量。
func (s *Service) KnowledgeMap(ctx context.Context, subject string, grade int) ([]*MapDomain, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.topic_id, t.name, COALESCE(t.description,''), COALESCE(t.domain,''),
			COALESCE(t.semester,''), COALESCE(t.chapter,''),
			(SELECT COUNT(*) FROM kg_questions q WHERE q.topic_id = t.topic_id)
		FROM kg_topics t
		WHERE t.subject = ? AND t.grade = ?
		ORDER BY t.topic_id`, subject, grade)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type key struct{ domain, semester, chapter string }
	domains := make(map[string]*MapDomain)
	chapters := make(map[key]*MapChapter)
	order := make([]key, 0)
	for rows.Next() {
		var (
			tid, name, desc, domain, semester, chapter string
			qc                                         int
		)
		if err := rows.Scan(&tid, &name, &desc, &domain, &semester, &chapter, &qc); err != nil {
			return nil, err
		}
		if domain == "" {
			domain = "其他"
		}
		if semester == "" {
			semester = "全学年"
		}
		if chapter == "" {
			chapter = "（未分单元）"
		}
		// 剥离"四年级上册"式年级学期前缀（浏览页已按年级组织）
		chapter = gradePrefixRe.ReplaceAllString(chapter, "")
		d, ok := domains[domain]
		if !ok {
			d = &MapDomain{Name: domain}
			domains[domain] = d
		}
		d.Count++
		k := key{domain, semester, chapter}
		ch, ok := chapters[k]
		if !ok {
			ch = &MapChapter{Name: chapter}
			chapters[k] = ch
			order = append(order, k)
			// 挂到学期间
			var sem *MapSemester
			for i := range d.Semesters {
				if d.Semesters[i].Name == semester {
					sem = &d.Semesters[i]
					break
				}
			}
			if sem == nil {
				d.Semesters = append(d.Semesters, MapSemester{Name: semester})
				sem = &d.Semesters[len(d.Semesters)-1]
			}
			sem.Chapters = append(sem.Chapters, *ch)
		}
		for i := range d.Semesters {
			if d.Semesters[i].Name != semester {
				continue
			}
			for j := range d.Semesters[i].Chapters {
				if d.Semesters[i].Chapters[j].Name == chapter {
					d.Semesters[i].Chapters[j].Topics = append(d.Semesters[i].Chapters[j].Topics, MapTopic{
						TopicID:       tid,
						Name:          name,
						Description:   desc,
						Semester:      semester,
						QuestionCount: qc,
					})
					break
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// 领域按课标顺序、学期上→下、单元自然序
	out := make([]*MapDomain, 0, len(domains))
	for name, d := range domains {
		sort.SliceStable(d.Semesters, func(i, j int) bool {
			return semesterRank(d.Semesters[i].Name) < semesterRank(d.Semesters[j].Name)
		})
		for i := range d.Semesters {
			chs := d.Semesters[i].Chapters
			sort.SliceStable(chs, func(x, y int) bool {
				return chapterLess(chs[x].Name, chs[y].Name)
			})
		}
		_ = name
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool {
		oi, ok1 := domainOrder[out[i].Name]
		oj, ok2 := domainOrder[out[j].Name]
		if !ok1 {
			oi = 99
		}
		if !ok2 {
			oj = 99
		}
		return oi < oj
	})
	return out, nil
}

// semesterRank 学期排序值（上学期 → 下学期 → 全学年/其他）。
func semesterRank(name string) int {
	switch name {
	case "上":
		return 0
	case "下":
		return 1
	default:
		return 2
	}
}

// unitNumRe 提取单元序号（"第3单元"→3）。
var unitNumRe = regexp.MustCompile(`第\s*(\d+)\s*单元`)

// gradePrefixRe 剥离单元名的"四年级上册"式前缀（支持汉字与阿拉伯数字年级）。
var gradePrefixRe = regexp.MustCompile(`^\s*[一二三四五六七八九十\d]+\s*年级\s*[上下]?\s*册\s*`)

// chapterLess 单元自然排序：按"第N单元"数字序，无序号按字典序。
func chapterLess(a, b string) bool {
	ma := unitNumRe.FindStringSubmatch(a)
	mb := unitNumRe.FindStringSubmatch(b)
	if ma != nil && mb != nil {
		na, _ := strconv.Atoi(ma[1])
		nb, _ := strconv.Atoi(mb[1])
		if na != nb {
			return na < nb
		}
	}
	return a < b
}
