package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"cuotiben/internal/ai"
)

// profileTextLimit 学习者画像注入提示词的最大字符数（控制 token 成本）。
const profileTextLimit = 600

// BuildLearnerProfile 汇总学生的学习画像（纯 SQL 聚合，不调用 AI，零 token 成本）。
// focusTopics 非空时额外标注这些知识点此前的出错次数（诊断/答疑定位用）。
// 该学科没有任何错题时返回空字符串（调用方不注入画像段）。
func BuildLearnerProfile(ctx context.Context, db *sql.DB, subject string, grade int, focusTopics []string) (string, error) {
	if subject == "" {
		subject = "math"
	}
	now := time.Now().UnixMilli()
	weekAgo := now - 7*86400000

	var total, recent int64
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(CASE WHEN created_at >= ? THEN 1 ELSE 0 END), 0)
		FROM wrong_questions WHERE subject = ? AND deleted_at IS NULL`, weekAgo, subject).
		Scan(&total, &recent)
	if err != nil {
		return "", fmt.Errorf("统计错题数量: %w", err)
	}
	if total == 0 {
		return "", nil
	}

	var b strings.Builder
	gradeText := "年级未知"
	if grade > 0 {
		gradeText = fmt.Sprintf("%d 年级", grade)
	}
	fmt.Fprintf(&b, "学生画像（%s · %s，累计 %d 道错题，近 7 天新增 %d 道）：\n",
		ai.SubjectName(subject), gradeText, total, recent)

	// 高频错因（error_categories 为 JSON 数组文本）
	cats, err := countErrorCategories(ctx, db, subject)
	if err != nil {
		return "", err
	}
	if len(cats) > 0 {
		b.WriteString("- 高频错因：")
		b.WriteString(strings.Join(cats, "、"))
		b.WriteString("\n")
	}

	// 常错题型
	types, err := countQuestionTypes(ctx, db, subject)
	if err != nil {
		return "", err
	}
	if len(types) > 0 {
		b.WriteString("- 常错题型：")
		b.WriteString(strings.Join(types, "、"))
		b.WriteString("\n")
	}

	// 反复出错的知识点（target 关联，按错题数降序）
	topics, err := topErrorTopics(ctx, db, subject, 5)
	if err != nil {
		return "", err
	}
	if len(topics) > 0 {
		b.WriteString("- 反复出错的知识点：")
		b.WriteString(strings.Join(topics, "、"))
		b.WriteString("\n")
	}

	// 本次涉及知识点的历史出错次数
	if len(focusTopics) > 0 {
		if focus, err := focusTopicCounts(ctx, db, subject, focusTopics, 3); err == nil && len(focus) > 0 {
			b.WriteString("- 本次涉及知识点此前出错：")
			b.WriteString(strings.Join(focus, "、"))
			b.WriteString("\n")
		}
	}

	// 近期训练正确率与趋势
	train, err := trainingAccuracy(ctx, db, now)
	if err != nil {
		return "", err
	}
	if train != "" {
		b.WriteString("- 近期训练：")
		b.WriteString(train)
		b.WriteString("\n")
	}

	return truncateRunes(b.String(), profileTextLimit), nil
}

// countErrorCategories 统计高频错因（按次数降序，取前 3）。
func countErrorCategories(ctx context.Context, db *sql.DB, subject string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT error_categories FROM wrong_questions
		WHERE subject = ? AND deleted_at IS NULL
		  AND error_categories IS NOT NULL AND error_categories != ''`, subject)
	if err != nil {
		return nil, fmt.Errorf("读取错因分类: %w", err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var cats []string
		if err := json.Unmarshal([]byte(raw), &cats); err != nil {
			continue // 历史脏数据：跳过该条
		}
		for _, c := range cats {
			c = strings.TrimSpace(c)
			if c != "" {
				counts[c]++
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return formatCounts(counts, 3), nil
}

// countQuestionTypes 统计常错题型（按次数降序，取前 3）。
func countQuestionTypes(ctx context.Context, db *sql.DB, subject string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT question_type, COUNT(*) AS cnt FROM wrong_questions
		WHERE subject = ? AND deleted_at IS NULL
		GROUP BY question_type ORDER BY cnt DESC, question_type ASC LIMIT 3`, subject)
	if err != nil {
		return nil, fmt.Errorf("统计常错题型: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var code string
		var cnt int
		if err := rows.Scan(&code, &cnt); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("%s×%d", questionTypeLabel(code), cnt))
	}
	return out, rows.Err()
}

// topErrorTopics 统计错题最集中的知识点（名称×错题数）。
func topErrorTopics(ctx context.Context, db *sql.DB, subject string, limit int) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT qt.topic_id, COUNT(DISTINCT qt.question_id) AS cnt
		FROM question_topics qt
		JOIN wrong_questions wq ON wq.id = qt.question_id
		WHERE wq.subject = ? AND wq.deleted_at IS NULL AND qt.relation = 'target'
		GROUP BY qt.topic_id ORDER BY cnt DESC, qt.topic_id ASC LIMIT ?`, subject, limit)
	if err != nil {
		return nil, fmt.Errorf("统计薄弱知识点: %w", err)
	}
	defer rows.Close()
	type row struct {
		id  string
		cnt int
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.cnt); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(list))
	for _, r := range list {
		out = append(out, fmt.Sprintf("%s×%d", topicDisplayName(ctx, db, r.id), r.cnt))
	}
	return out, nil
}

// focusTopicCounts 统计指定知识点此前的出错次数（0 次的不列出）。
func focusTopicCounts(ctx context.Context, db *sql.DB, subject string, names []string, limit int) ([]string, error) {
	var out []string
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		id := name
		if TopicIDByName != nil {
			id = TopicIDByName(name)
		}
		var cnt int
		// 兼容三种传参：图谱 id、图谱名称（引擎未注入时回落 kg_topics 按名称查）、自定义知识点名称
		err := db.QueryRowContext(ctx, `
			SELECT COUNT(DISTINCT qt.question_id)
			FROM question_topics qt
			JOIN wrong_questions wq ON wq.id = qt.question_id
			WHERE wq.subject = ? AND wq.deleted_at IS NULL
			  AND (qt.topic_id = ? OR qt.topic_id = ?
			       OR qt.topic_id IN (SELECT topic_id FROM kg_topics WHERE name = ?))`,
			subject, id, name, name).Scan(&cnt)
		if err != nil {
			return nil, err
		}
		if cnt > 0 {
			out = append(out, fmt.Sprintf("%s×%d", name, cnt))
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// trainingAccuracy 汇总近期训练正确率（最近 100 条）与近 7 天趋势。
func trainingAccuracy(ctx context.Context, db *sql.DB, now int64) (string, error) {
	weekAgo := now - 7*86400000
	rows, err := db.QueryContext(ctx, `
		SELECT is_correct, created_at FROM training_records
		WHERE is_correct IS NOT NULL
		ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		return "", fmt.Errorf("读取训练记录: %w", err)
	}
	defer rows.Close()
	var total, correct int
	var rTotal, rCorrect, eTotal, eCorrect int
	for rows.Next() {
		var isCorrect int
		var ts int64
		if err := rows.Scan(&isCorrect, &ts); err != nil {
			return "", err
		}
		total++
		if isCorrect == 1 {
			correct++
		}
		if ts >= weekAgo {
			rTotal++
			if isCorrect == 1 {
				rCorrect++
			}
		} else {
			eTotal++
			if isCorrect == 1 {
				eCorrect++
			}
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if total == 0 {
		return "", nil
	}
	text := fmt.Sprintf("最近 %d 题正确率 %d%%", total, correct*100/total)
	// 两组样本都达到 3 题才谈趋势，避免小样本误判
	if rTotal >= 3 && eTotal >= 3 {
		diff := rCorrect*100/rTotal - eCorrect*100/eTotal
		switch {
		case diff >= 5:
			text += fmt.Sprintf("，近 7 天比之前提升 %d 个百分点", diff)
		case diff <= -5:
			text += fmt.Sprintf("，近 7 天比之前下降 %d 个百分点", -diff)
		}
	}
	return text, nil
}

// formatCounts 把计数 map 格式化为「名称×次数」，按次数降序、名称升序保证稳定输出。
func formatCounts(counts map[string]int, limit int) []string {
	type kv struct {
		key string
		n   int
	}
	list := make([]kv, 0, len(counts))
	for k, v := range counts {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].key < list[j].key
	})
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]string, 0, len(list))
	for _, it := range list {
		out = append(out, fmt.Sprintf("%s×%d", it.key, it.n))
	}
	return out
}

// topicDisplayName 知识点显示名称：优先图谱引擎，其次 kg_topics 表，兜底用 id。
func topicDisplayName(ctx context.Context, db *sql.DB, topicID string) string {
	if TopicNameByID != nil {
		if name, ok := TopicNameByID(topicID); ok && name != "" {
			return name
		}
	}
	var name string
	if err := db.QueryRowContext(ctx,
		`SELECT name FROM kg_topics WHERE topic_id = ? LIMIT 1`, topicID).Scan(&name); err == nil && name != "" {
		return name
	}
	return topicID
}

// questionTypeLabel 题型代码转中文（画像展示用）。
func questionTypeLabel(code string) string {
	switch code {
	case "choice":
		return "选择题"
	case "numeric":
		return "填空题"
	case "short":
		return "简答题"
	case "proof":
		return "证明题"
	case "application":
		return "应用题"
	default:
		if code == "" {
			return "其他"
		}
		return code
	}
}
