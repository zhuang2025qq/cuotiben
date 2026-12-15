package kg

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// ImportResult 一次导入的结果统计。
type ImportResult struct {
	Subject       string `json:"subject"`
	Version       string `json:"version"`
	TopicCount    int    `json:"topic_count"`
	EdgeCount     int    `json:"edge_count"`
	QuestionCount int    `json:"question_count"`
	StandardCount int    `json:"standard_count"`
	Migrated      int    `json:"migrated"` // 存量名称→id 迁移条数
	Skipped       bool   `json:"skipped"`  // checksum 相同跳过
}

// Importer 将内置图谱数据集导入数据库。
type Importer struct {
	db *sql.DB
}

// NewImporter 创建导入器。
func NewImporter(db *sql.DB) *Importer {
	return &Importer{db: db}
}

// EnsureImported 启动时调用：数据集未导入或版本变化时执行导入，否则跳过。
// 返回每个数据集的导入结果。
func (im *Importer) EnsureImported(ctx context.Context) ([]*ImportResult, error) {
	var results []*ImportResult
	for _, ds := range BuiltinDatasets() {
		res, err := im.importDataset(ctx, ds)
		if err != nil {
			return results, fmt.Errorf("导入数据集 %s: %w", ds.Subject, err)
		}
		results = append(results, res)
	}
	return results, nil
}

// importDataset 导入单个数据集（幂等：checksum 相同则跳过）。
func (im *Importer) importDataset(ctx context.Context, ds *BuiltinDataset) (*ImportResult, error) {
	topics, deps, quests, stds, err := parseDataset(ds)
	if err != nil {
		return nil, err
	}
	if err := validate(topics, deps, quests); err != nil {
		return nil, err
	}

	sum := sha256.New()
	for _, b := range [][]byte{ds.Topics, ds.Deps, ds.Quests, ds.Stds} {
		sum.Write(b)
	}
	checksum := hex.EncodeToString(sum.Sum(nil))

	// 幂等检查：该学科最近一次导入 checksum 与版本均相同则跳过
	var last, lastVer string
	err = im.db.QueryRowContext(ctx,
		`SELECT checksum, version FROM kg_imports WHERE subject = ? ORDER BY id DESC LIMIT 1`, ds.Subject).Scan(&last, &lastVer)
	if err == nil && last == checksum && lastVer == ds.Version {
		return &ImportResult{
			Subject: ds.Subject, Version: ds.Version,
			TopicCount: len(topics), EdgeCount: len(deps),
			QuestionCount: len(quests), StandardCount: len(stds),
			Skipped: true,
		}, nil
	}
	if err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("查询导入记录: %w", err)
	}

	tx, err := im.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("开启事务: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UnixMilli()

	// 清旧（保留用户自定义节点 is_custom=1）
	if _, err := tx.ExecContext(ctx, `DELETE FROM kg_topics WHERE subject = ? AND is_custom = 0`, ds.Subject); err != nil {
		return nil, fmt.Errorf("清空旧节点: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM kg_dependencies WHERE (topic_id IN (SELECT topic_id FROM kg_topics WHERE subject = ?) OR prerequisite_id IN (SELECT topic_id FROM kg_topics WHERE subject = ?))`,
		ds.Subject, ds.Subject); err != nil {
		return nil, fmt.Errorf("清空旧边: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM kg_questions WHERE question_id LIKE ?`, subjectIDPrefix(ds.Subject)+"%"); err != nil {
		return nil, fmt.Errorf("清空旧题目: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM kg_standards WHERE subject = ?`, ds.Subject); err != nil {
		return nil, fmt.Errorf("清空旧课标: %w", err)
	}

	// 写节点
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO kg_topics
		(topic_id, subject, name, domain, grade, semester, chapter, topic_type, description, mastery_criteria, standards, root_reason, is_custom, kg_version, imported_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,0,?,?)`)
	if err != nil {
		return nil, fmt.Errorf("准备节点写入: %w", err)
	}
	defer stmt.Close()
	for _, t := range topics {
		mc, _ := json.Marshal(t.MasteryCriteria)
		stdRefs, _ := json.Marshal(t.Standards)
		if _, err := stmt.ExecContext(ctx, t.ID, ds.Subject, t.Name, t.Domain, t.Grade,
			t.Semester, t.Chapter, t.Type, t.Description, string(mc), string(stdRefs),
			t.RootReason, ds.Version, now); err != nil {
			return nil, fmt.Errorf("写入节点 %s: %w", t.ID, err)
		}
	}

	// 写边
	stmtD, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO kg_dependencies (topic_id, prerequisite_id, strength, reason, kg_version) VALUES (?,?,?,?,?)`)
	if err != nil {
		return nil, fmt.Errorf("准备边写入: %w", err)
	}
	defer stmtD.Close()
	for _, d := range deps {
		if _, err := stmtD.ExecContext(ctx, d.TopicID, d.PrerequisiteID, d.Strength, d.Reason, ds.Version); err != nil {
			return nil, fmt.Errorf("写入边 %s→%s: %w", d.TopicID, d.PrerequisiteID, err)
		}
	}

	// 写题目
	stmtQ, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO kg_questions
		(question_id, topic_id, question_type, difficulty, stem, answer, verify_expr, options, figure_svg, solution, is_percent, kg_version)
		VALUES (?,?,?,?,?,?,?,?,?,?,0,?)`)
	if err != nil {
		return nil, fmt.Errorf("准备题目写入: %w", err)
	}
	defer stmtQ.Close()
	for _, q := range quests {
		opts, _ := json.Marshal(q.Choices)
		if _, err := stmtQ.ExecContext(ctx, q.ID, q.TopicID, q.Type, q.Difficulty, q.Prompt,
			q.Answer, q.Verify, string(opts), q.Figure, q.Explanation, ds.Version); err != nil {
			return nil, fmt.Errorf("写入题目 %s: %w", q.ID, err)
		}
	}

	// 写课标
	stmtS, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO kg_standards (standard_id, subject, stage, content, verbatim, page_or_ref, kg_version) VALUES (?,?,?,?,?,?,?)`)
	if err != nil {
		return nil, fmt.Errorf("准备课标写入: %w", err)
	}
	defer stmtS.Close()
	for _, s := range stds {
		v := 0
		if s.Verbatim {
			v = 1
		}
		if _, err := stmtS.ExecContext(ctx, s.ID, ds.Subject, stageFromStandardID(s.ID), s.Text, v, s.PageOrRef, ds.Version); err != nil {
			return nil, fmt.Errorf("写入课标 %s: %w", s.ID, err)
		}
	}

	// 版本记录
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO kg_imports (subject, source, version, topic_count, edge_count, question_count, checksum, imported_at)
		 VALUES (?,?,?,?,?,?,?,?)`,
		ds.Subject, ds.Source, ds.Version, len(topics), len(deps), len(quests), checksum, now); err != nil {
		return nil, fmt.Errorf("写入导入记录: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交事务: %w", err)
	}

	// 存量 question_topics 名称→id 迁移（P1 数据兼容，独立事务）
	migrated, err := im.migrateQuestionTopics(ctx, ds.Subject)
	if err != nil {
		return &ImportResult{Subject: ds.Subject, Version: ds.Version, TopicCount: len(topics),
			EdgeCount: len(deps), QuestionCount: len(quests), StandardCount: len(stds)}, fmt.Errorf("迁移存量知识点: %w", err)
	}

	return &ImportResult{
		Subject: ds.Subject, Version: ds.Version,
		TopicCount: len(topics), EdgeCount: len(deps),
		QuestionCount: len(quests), StandardCount: len(stds),
		Migrated: migrated,
	}, nil
}

// migrateQuestionTopics 将 P1 阶段按名称存储的 question_topics.topic_id 迁移为图谱正式 id。
// 未匹配到图谱的保留原名称（自定义知识点）。
func (im *Importer) migrateQuestionTopics(ctx context.Context, subject string) (int, error) {
	rows, err := im.db.QueryContext(ctx, `
		SELECT qt.id, qt.topic_id FROM question_topics qt
		WHERE NOT EXISTS (SELECT 1 FROM kg_topics kgt WHERE kgt.topic_id = qt.topic_id)`)
	if err != nil {
		return 0, fmt.Errorf("查询待迁移记录: %w", err)
	}
	type pair struct {
		rowid int64
		name  string
	}
	var pending []pair
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.rowid, &p.name); err != nil {
			rows.Close()
			return 0, err
		}
		pending = append(pending, p)
	}
	rows.Close()
	if len(pending) == 0 {
		return 0, nil
	}

	migrated := 0
	tx, err := im.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, p := range pending {
		var id string
		err := tx.QueryRowContext(ctx,
			`SELECT topic_id FROM kg_topics WHERE subject = ? AND name = ? ORDER BY grade LIMIT 1`, subject, p.name).Scan(&id)
		if err == sql.ErrNoRows {
			continue // 自定义知识点，保留名称
		}
		if err != nil {
			return migrated, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE question_topics SET topic_id = ? WHERE id = ?`, id, p.rowid); err != nil {
			// 唯一约束冲突：该错题已存在正式 id 记录，删除旧名称记录即可
			if _, derr := tx.ExecContext(ctx, `DELETE FROM question_topics WHERE id = ?`, p.rowid); derr != nil {
				return migrated, fmt.Errorf("迁移 %s→%s 失败: %w", p.name, id, err)
			}
			continue
		}
		migrated++
	}
	// 去重：同一 question 同一 topic 同一 relation 保留一条
	if _, err := tx.ExecContext(ctx, `DELETE FROM question_topics WHERE id NOT IN
		(SELECT MIN(id) FROM question_topics GROUP BY question_id, topic_id, relation)`); err != nil {
		return migrated, fmt.Errorf("去重: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return migrated, err
	}
	return migrated, nil
}

// subjectIDPrefix 学科 id 前缀（用于清理 kg_questions）。
func subjectIDPrefix(subject string) string {
	switch subject {
	case SubjectMath:
		return "cnm_"
	case SubjectEnglish:
		return "cne_"
	default:
		return subject + "_"
	}
}

// parseDataset 解析四份数据文件。
func parseDataset(ds *BuiltinDataset) (topics []*rawTopic, deps []*rawDep, quests []*rawQuestion, stds []*rawStandard, err error) {
	if err = json.Unmarshal(ds.Topics, &topics); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("解析 topics: %w", err)
	}
	if err = json.Unmarshal(ds.Deps, &deps); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("解析 dependencies: %w", err)
	}
	if err = json.Unmarshal(ds.Quests, &quests); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("解析 questions: %w", err)
	}
	if err = json.Unmarshal(ds.Stds, &stds); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("解析 standards: %w", err)
	}
	return topics, deps, quests, stds, nil
}

// validate 结构校验：id 唯一 / 边端点存在 / 无自环 / 无环 / 题目挂载点存在。
func validate(topics []*rawTopic, deps []*rawDep, quests []*rawQuestion) error {
	errs := []string{}
	ids := make(map[string]bool, len(topics))
	for _, t := range topics {
		if t.ID == "" || t.Name == "" {
			errs = addErr(errs, "节点 id/name 为空")
			continue
		}
		if ids[t.ID] {
			errs = addErr(errs, "节点 id 重复: %s", t.ID)
		}
		ids[t.ID] = true
	}

	adj := make(map[string][]string) // topicId → prerequisites（环检测用，含 soft 边）
	for _, d := range deps {
		if !ids[d.TopicID] {
			errs = addErr(errs, "边起点不存在: %s", d.TopicID)
			continue
		}
		if !ids[d.PrerequisiteID] {
			errs = addErr(errs, "边终点(先修点)不存在: %s", d.PrerequisiteID)
			continue
		}
		if d.TopicID == d.PrerequisiteID {
			errs = addErr(errs, "自环边: %s", d.TopicID)
			continue
		}
		if d.Strength != "hard" && d.Strength != "soft" {
			errs = addErr(errs, "边强度非法(%s): %s→%s", d.Strength, d.TopicID, d.PrerequisiteID)
			continue
		}
		adj[d.TopicID] = append(adj[d.TopicID], d.PrerequisiteID)
	}

	for _, q := range quests {
		if !ids[q.TopicID] {
			errs = addErr(errs, "题目挂载点不存在: %s → %s", q.ID, q.TopicID)
		}
	}

	// 环检测：三色 DFS（沿先修方向，white→gray→black）
	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := make(map[string]int, len(ids))
	var stack []string
	var dfs func(n string) bool // true = 发现环
	dfs = func(n string) bool {
		color[n] = gray
		stack = append(stack, n)
		for _, p := range adj[n] {
			switch color[p] {
			case gray:
				stack = append(stack, p)
				return true
			case white:
				if dfs(p) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[n] = black
		return false
	}
	for id := range ids {
		if color[id] == white {
			stack = stack[:0]
			if dfs(id) {
				cycle := make([]string, 0, len(stack))
				for i, s := range stack {
					_ = i
					cycle = append(cycle, s)
				}
				errs = addErr(errs, "检测到环: %v", cycle)
				break
			}
		}
	}

	if len(errs) > 0 {
		sort.Strings(errs)
		return &ValidationError{Errors: errs}
	}
	return nil
}
