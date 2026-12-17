package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"cuotiben/internal/imgproc"
	"cuotiben/internal/platform"
)

// 错题状态常量。
const (
	StatusPendingAnalysis = "pending_analysis"
	StatusConfirmed       = "confirmed"
	StatusTraining        = "training"
	StatusMastered        = "mastered"
)

// QuestionInput 创建/更新错题入参。
type QuestionInput struct {
	Subject         string            `json:"subject"`
	Grade           int               `json:"grade"`
	QuestionType    string            `json:"question_type"`
	Stem            string            `json:"stem"`
	Options         map[string]string `json:"options"`
	StudentAnswer   string            `json:"student_answer"`
	CorrectAnswer   string            `json:"correct_answer"`
	Solution        string            `json:"solution"`
	Difficulty      string            `json:"difficulty"`
	CandidateTopics []string          `json:"candidate_topics"`
	Source          string            `json:"source"` // photo / manual
	KeepImage       bool              `json:"keep_image"`
	UploadName      string            `json:"upload_name"` // 临时上传文件名（提取流程）
}

// TopicItem 知识点关联视图。
// topic_id 优先存图谱正式 id；未匹配图谱的自定义知识点则存名称。
type TopicItem struct {
	TopicID  string `json:"topic_id"`
	Name     string `json:"name"` // 图谱名称；自定义知识点时与 topic_id 相同
	Relation string `json:"relation"`
}

// 知识点解析器（main 装配时注入 kg 引擎，避免 service 依赖 kg）。
var (
	// TopicNameByID 按 id 取名称。
	TopicNameByID func(topicID string) (string, bool)
	// TopicIDByName 按名称取 id（找不到返回原名称）。
	TopicIDByName func(name string) string
	// ResolveTopicsBest 多名称联合解析到图谱 id（AI 诊断的宽泛名称兜底连接图谱）。
	ResolveTopicsBest func(names []string, subject string) []string
	// InferGradeByTopics 由知识点名称联合推断年级（图谱众数聚合，平局取高）。
	InferGradeByTopics func(names []string, subject string) (int, bool)
)

// resolveTopicID 输入可能是图谱 id、图谱名称或自定义名称，尽量规范化为正式 id。
func resolveTopicID(s string) string {
	if TopicIDByName != nil {
		return TopicIDByName(s)
	}
	return s
}

// fillTopicName 填充知识点显示名称。
func fillTopicName(t *TopicItem) {
	if TopicNameByID != nil {
		if name, ok := TopicNameByID(t.TopicID); ok {
			t.Name = name
			return
		}
	}
	t.Name = t.TopicID // 自定义知识点：id 即名称
}

// QuestionItem 列表项。
type QuestionItem struct {
	ID            string      `json:"id"`
	Subject       string      `json:"subject"`
	Grade         int         `json:"grade"`
	QuestionType  string      `json:"question_type"`
	Stem          string      `json:"stem"`
	Difficulty    string      `json:"difficulty"`
	Status        string      `json:"status"`
	Source        string      `json:"source"`
	HasImage      bool        `json:"has_image"`
	Topics        []TopicItem `json:"topics"`
	ErrorCategory string      `json:"error_category,omitempty"`
	CreatedAt     int64       `json:"created_at"`
}

// QuestionDetail 错题详情。
type QuestionDetail struct {
	QuestionItem
	Options           map[string]string `json:"options"`
	StudentAnswer     string            `json:"student_answer"`
	CorrectAnswer     string            `json:"correct_answer"`
	Solution          string            `json:"solution"`
	OriginalImagePath string            `json:"original_image_path,omitempty"`
	// AI 归因结果
	ErrorCategories []string `json:"error_categories,omitempty"`
	RootCause       string   `json:"root_cause,omitempty"`
	SpecificMistake string   `json:"specific_mistake,omitempty"`
	Suggestion      string   `json:"suggestion,omitempty"`
	AIConfidence    float64  `json:"ai_confidence,omitempty"`
}

// ListParams 列表筛选参数。
type ListParams struct {
	Subject      string
	Grade        int
	QuestionType string
	Difficulty   string
	Status       string
	Keyword      string
	TopicID      string // 知识点筛选（图谱 id 或名称）
	Page         int
	PageSize     int
}

// Validate 校验并补全输入。
func (in *QuestionInput) Validate() error {
	if in.Stem == "" || strings.TrimSpace(in.Stem) == "" {
		return fmt.Errorf("题干不能为空")
	}
	if in.Subject == "" {
		in.Subject = "math"
	}
	if in.Grade <= 0 {
		// 年级未填：按知识点图谱推断（如「通分」→ 5 年级），失败再默认 7 年级
		if InferGradeByTopics != nil {
			if g, ok := InferGradeByTopics(in.CandidateTopics, in.Subject); ok {
				in.Grade = g
			}
		}
		if in.Grade <= 0 {
			in.Grade = 7
		}
	}
	if in.QuestionType == "" {
		in.QuestionType = "short"
	}
	if in.Source == "" {
		in.Source = "manual"
	}
	return nil
}

// CreateQuestion 创建错题：写主表 + 知识点关联；处理图片转存/删除。
func CreateQuestion(db *sql.DB, in QuestionInput) (*QuestionDetail, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	id := "q_" + uuid.NewString()[:12]

	var imagePath string
	if in.UploadName != "" {
		if in.KeepImage {
			// 读取原始上传 → 处理 → 转存正式图片目录
			upPath, err := platform.UploadPath(in.UploadName)
			if err == nil {
				if raw, err := readImageFile(upPath); err == nil {
					if jpegBytes, err := imgproc.Process(raw); err == nil {
						imagePath, _ = platform.SaveImage(jpegBytes)
					}
				}
			}
		}
		platform.DeleteUpload(in.UploadName)
	}

	optionsJSON, _ := json.Marshal(in.Options)
	if in.Options == nil {
		optionsJSON = nil
	}

	_, err := db.Exec(`INSERT INTO wrong_questions
		(id, subject, grade, question_type, stem, options, student_answer, correct_answer, solution,
		 difficulty, source, original_image_path, status, created_at, updated_at, review_due_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.Subject, in.Grade, in.QuestionType, in.Stem, string(optionsJSON),
		in.StudentAnswer, in.CorrectAnswer, in.Solution,
		in.Difficulty, in.Source, imagePath, StatusConfirmed, now, now, now)
	if err != nil {
		return nil, fmt.Errorf("写入错题失败: %w", err)
	}

	if err := replaceTopics(db, id, in.CandidateTopics); err != nil {
		return nil, err
	}
	return GetQuestion(db, id)
}

// UpdateQuestion 更新错题（含知识点重建）。
func UpdateQuestion(db *sql.DB, id string, in QuestionInput) error {
	if err := in.Validate(); err != nil {
		return err
	}
	optionsJSON, _ := json.Marshal(in.Options)
	if in.Options == nil {
		optionsJSON = nil
	}
	res, err := db.Exec(`UPDATE wrong_questions SET
		subject=?, grade=?, question_type=?, stem=?, options=?, student_answer=?, correct_answer=?,
		solution=?, difficulty=?, updated_at=? WHERE id=? AND deleted_at IS NULL`,
		in.Subject, in.Grade, in.QuestionType, in.Stem, string(optionsJSON),
		in.StudentAnswer, in.CorrectAnswer, in.Solution, in.Difficulty, time.Now().UnixMilli(), id)
	if err != nil {
		return fmt.Errorf("更新错题失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return replaceTopics(db, id, in.CandidateTopics)
}

// SoftDeleteQuestion 软删除（移入回收站）。
func SoftDeleteQuestion(db *sql.DB, id string) error {
	res, err := db.Exec(`UPDATE wrong_questions SET deleted_at=?, updated_at=? WHERE id=? AND deleted_at IS NULL`,
		time.Now().UnixMilli(), time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// GetQuestion 查询错题详情。
func GetQuestion(db *sql.DB, id string) (*QuestionDetail, error) {
	d := &QuestionDetail{}
	var options, imagePath, cats, rootCause, specific, suggestion sql.NullString
	var aiConf sql.NullFloat64
	err := db.QueryRow(`SELECT id, subject, grade, question_type, stem, options, student_answer,
		correct_answer, solution, difficulty, source, original_image_path, status, created_at,
		error_categories, root_cause, specific_mistake, suggestion, ai_confidence
		FROM wrong_questions WHERE id=? AND deleted_at IS NULL`, id).
		Scan(&d.ID, &d.Subject, &d.Grade, &d.QuestionType, &d.Stem, &options,
			&d.StudentAnswer, &d.CorrectAnswer, &d.Solution, &d.Difficulty, &d.Source,
			&imagePath, &d.Status, &d.CreatedAt,
			&cats, &rootCause, &specific, &suggestion, &aiConf)
	if err != nil {
		return nil, err
	}
	if options.Valid && options.String != "" && options.String != "null" {
		_ = json.Unmarshal([]byte(options.String), &d.Options)
	}
	if cats.Valid && cats.String != "" && cats.String != "null" {
		_ = json.Unmarshal([]byte(cats.String), &d.ErrorCategories)
	}
	d.RootCause = rootCause.String
	d.SpecificMistake = specific.String
	d.Suggestion = suggestion.String
	d.AIConfidence = aiConf.Float64
	d.OriginalImagePath = imagePath.String
	d.HasImage = imagePath.String != ""
	d.Topics, _ = queryTopics(db, id)
	return d, nil
}

// ListQuestions 分页列表（含 FTS 全文搜索）。
func ListQuestions(db *sql.DB, p ListParams) ([]QuestionItem, int, error) {
	if p.Page <= 0 {
		p.Page = 1
	}
	if p.PageSize <= 0 || p.PageSize > 100 {
		p.PageSize = 20
	}

	where := []string{"wq.deleted_at IS NULL"}
	args := []any{}
	if p.Subject != "" {
		where = append(where, "wq.subject = ?")
		args = append(args, p.Subject)
	}
	if p.Grade > 0 {
		where = append(where, "wq.grade = ?")
		args = append(args, p.Grade)
	}
	if p.QuestionType != "" {
		where = append(where, "wq.question_type = ?")
		args = append(args, p.QuestionType)
	}
	if p.Difficulty != "" {
		where = append(where, "wq.difficulty = ?")
		args = append(args, p.Difficulty)
	}
	if p.Status != "" {
		where = append(where, "wq.status = ?")
		args = append(args, p.Status)
	}

	join := ""
	if p.TopicID != "" {
		join = `JOIN question_topics qt_filter ON qt_filter.question_id = wq.id AND qt_filter.relation = 'target'`
		where = append(where, "qt_filter.topic_id = ?")
		args = append(args, resolveTopicID(p.TopicID))
	}
	if p.Keyword != "" {
		// P1 阶段用 LIKE 子串匹配：FTS5 unicode61 将整段中文视为单 token，
		// 前缀查询无法覆盖"方程"命中"一元二次方程"等场景。
		// P2 优化：迁移 FTS5 trigram tokenizer（≥3 字）+ 短词 LIKE 兜底。
		where = append(where, "(wq.stem LIKE ? ESCAPE '\\' OR wq.solution LIKE ? ESCAPE '\\' OR wq.correct_answer LIKE ? ESCAPE '\\')")
		kw := "%" + escapeLike(p.Keyword) + "%"
		args = append(args, kw, kw, kw)
	}

	whereSQL := strings.Join(where, " AND ")

	var total int
	countArgs := append([]any{}, args...)
	if err := db.QueryRow(`SELECT COUNT(*) FROM wrong_questions wq `+join+` WHERE `+whereSQL, countArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}

	query := `SELECT wq.id, wq.subject, wq.grade, wq.question_type, wq.stem, wq.difficulty,
		wq.status, wq.source, wq.original_image_path, wq.created_at
		FROM wrong_questions wq ` + join + ` WHERE ` + whereSQL + `
		ORDER BY wq.created_at DESC LIMIT ? OFFSET ?`
	args = append(args, p.PageSize, (p.Page-1)*p.PageSize)

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []QuestionItem{}
	for rows.Next() {
		var it QuestionItem
		var imagePath sql.NullString
		if err := rows.Scan(&it.ID, &it.Subject, &it.Grade, &it.QuestionType, &it.Stem,
			&it.Difficulty, &it.Status, &it.Source, &imagePath, &it.CreatedAt); err != nil {
			return nil, 0, err
		}
		it.HasImage = imagePath.String != ""
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	// 批量查知识点
	for i := range items {
		items[i].Topics, _ = queryTopics(db, items[i].ID)
	}
	return items, total, nil
}

// replaceTopics 重建错题的知识点关联（仅 target；诊断 gap/prereq_gap 由分析任务管理）。
func replaceTopics(db *sql.DB, questionID string, topics []string) error {
	if _, err := db.Exec(`DELETE FROM question_topics WHERE question_id = ? AND relation = 'target'`, questionID); err != nil {
		return err
	}
	seen := map[string]bool{}
	now := time.Now().UnixMilli()
	for _, name := range topics {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		id := resolveTopicID(name)
		if seen[id] {
			continue
		}
		seen[id] = true
		if _, err := db.Exec(`INSERT OR IGNORE INTO question_topics(question_id, topic_id, relation, is_confirmed, created_at)
			VALUES (?, ?, 'target', 1, ?)`, questionID, id, now); err != nil {
			return err
		}
	}
	return nil
}

func queryTopics(db *sql.DB, questionID string) ([]TopicItem, error) {
	rows, err := db.Query(`SELECT topic_id, relation FROM question_topics WHERE question_id = ? ORDER BY id`, questionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	topics := []TopicItem{}
	for rows.Next() {
		var t TopicItem
		if err := rows.Scan(&t.TopicID, &t.Relation); err != nil {
			return nil, err
		}
		topics = append(topics, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// 名称式关联（AI 诊断的宽泛名称）联合解析到图谱节点
	normalizeTopics(db, questionID, topics)
	// 归一后同节点同关系的条目去重（多个名称解析到同一节点只显示一条）
	dedup := topics[:0]
	type relKey struct{ topic, relation string }
	seen := map[relKey]bool{}
	for _, t := range topics {
		k := relKey{t.TopicID, t.Relation}
		if seen[k] {
			continue
		}
		seen[k] = true
		dedup = append(dedup, t)
	}
	topics = dedup
	for i := range topics {
		fillTopicName(&topics[i])
	}
	return topics, nil
}

// normalizeTopics 把名称式的知识点关联归一到图谱 id（原位修改）。
// 先做精确名称→id 归一，剩余宽泛名称（AI 诊断给的）联合投票解析；已是图谱 id 的原样保留。
func normalizeTopics(db *sql.DB, questionID string, topics []TopicItem) {
	// 精确名称归一
	for i := range topics {
		if isGraphTopic(topics[i].TopicID) {
			continue
		}
		if id := resolveTopicID(topics[i].TopicID); id != topics[i].TopicID {
			topics[i].TopicID = id
		}
	}
	// 剩余宽泛名称联合解析
	if ResolveTopicsBest == nil {
		return
	}
	var names []string
	var idx []int
	for i := range topics {
		if !isGraphTopic(topics[i].TopicID) {
			names = append(names, topics[i].TopicID)
			idx = append(idx, i)
		}
	}
	if len(names) == 0 {
		return
	}
	var subject string
	_ = db.QueryRow(`SELECT subject FROM wrong_questions WHERE id = ?`, questionID).Scan(&subject)
	resolved := ResolveTopicsBest(names, subject)
	for j, r := range resolved {
		topics[idx[j]].TopicID = r
	}
}

// isGraphTopic 是否为图谱正式 id。
func isGraphTopic(id string) bool {
	if TopicNameByID != nil {
		if _, ok := TopicNameByID(id); ok {
			return true
		}
	}
	return strings.HasPrefix(id, "cnm_") || strings.HasPrefix(id, "topic_")
}

// escapeLike 转义 LIKE 通配符。
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	return strings.ReplaceAll(s, `_`, `\_`)
}

func readImageFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}
