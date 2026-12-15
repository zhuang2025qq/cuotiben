package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// TrainingQuestionItem 训练题视图。
type TrainingQuestionItem struct {
	ID               string            `json:"id"`
	SourceType       string            `json:"source_type"` // question | topic
	SourceQuestionID string            `json:"source_question_id,omitempty"`
	SourceTopicID    string            `json:"source_topic_id,omitempty"`
	FromKG           bool              `json:"from_kg"` // 图谱内置题
	QuestionType     string            `json:"question_type"`
	Difficulty       string            `json:"difficulty"`
	Stem             string            `json:"stem"`
	Options          map[string]string `json:"options,omitempty"`
	Answer           string            `json:"answer"`
	Solution         string            `json:"solution,omitempty"`
	Rationale        string            `json:"rationale,omitempty"`
	TopicNames       []string          `json:"topic_names,omitempty"`
	CreatedAt        int64             `json:"created_at"`
	AnswerCount      int               `json:"answer_count"` // 作答次数（列表聚合）
	LastCorrect      *bool             `json:"last_correct"` // 最近一次对错（未答为 null）
	HasImage         bool              `json:"has_image"`    // 是否含拍照解答
}

// TrainingRecordItem 训练记录视图。
type TrainingRecordItem struct {
	ID                 int64  `json:"id"`
	TrainingQuestionID string `json:"training_question_id"`
	WrongQuestionID    string `json:"wrong_question_id,omitempty"`
	UserAnswer         string `json:"user_answer"`
	AnswerImagePath    string `json:"answer_image_path,omitempty"` // 书面解答拍照
	IsCorrect          bool   `json:"is_correct"`
	JudgeMethod        string `json:"judge_method"`
	DurationMs         int    `json:"duration_ms"`
	CreatedAt          int64  `json:"created_at"`
}

// TrainingQuestionDetail 训练题详情（含作答历史与来源信息）。
type TrainingQuestionDetail struct {
	TrainingQuestionItem
	Records            []TrainingRecordItem `json:"records"`
	SourceQuestionStem string               `json:"source_question_stem,omitempty"` // 来源错题题干（预览）
	SourceTopicName    string               `json:"source_topic_name,omitempty"`
}

// TrainingListParams 训练题列表参数。
type TrainingListParams struct {
	SourceQuestionID string
	SourceTopicID    string
	Page             int
	PageSize         int
}

// ListTrainingQuestions 训练题列表。
func ListTrainingQuestions(db *sql.DB, p TrainingListParams) ([]TrainingQuestionItem, int, error) {
	if p.Page <= 0 {
		p.Page = 1
	}
	if p.PageSize <= 0 || p.PageSize > 100 {
		p.PageSize = 20
	}
	where := []string{"1=1"}
	args := []any{}
	if p.SourceQuestionID != "" {
		where = append(where, "source_question_id = ?")
		args = append(args, p.SourceQuestionID)
	}
	if p.SourceTopicID != "" {
		where = append(where, "source_topic_id = ?")
		args = append(args, p.SourceTopicID)
	}
	whereSQL := strings.Join(where, " AND ")

	var total int
	if err := db.QueryRow(`SELECT COUNT(*) FROM training_questions WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := db.Query(`SELECT id, COALESCE(source_question_id,''), COALESCE(source_topic_id,''),
		COALESCE(ai_provider,''), question_type, COALESCE(difficulty,''), stem, options, answer,
		COALESCE(solution,''), COALESCE(rationale,''), COALESCE(topic_ids,''), created_at,
		(SELECT COUNT(*) FROM training_records r WHERE r.training_question_id = training_questions.id),
		(SELECT r.is_correct FROM training_records r WHERE r.training_question_id = training_questions.id ORDER BY r.id DESC LIMIT 1),
		EXISTS(SELECT 1 FROM training_records r WHERE r.training_question_id = training_questions.id AND r.answer_image_path IS NOT NULL)
		FROM training_questions WHERE `+whereSQL+` ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		append(args, p.PageSize, (p.Page-1)*p.PageSize)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []TrainingQuestionItem{}
	for rows.Next() {
		it, err := scanTrainingQuestion(rows)
		if err != nil {
			return nil, 0, err
		}
		it.Answer, it.Solution = "", "" // 列表不返回答案（防未答先看）
		items = append(items, *it)
	}
	return items, total, rows.Err()
}

// GetTrainingQuestion 训练题详情。
func GetTrainingQuestion(db *sql.DB, id string) (*TrainingQuestionDetail, error) {
	row := db.QueryRow(`SELECT id, COALESCE(source_question_id,''), COALESCE(source_topic_id,''),
		COALESCE(ai_provider,''), question_type, COALESCE(difficulty,''), stem, options, answer,
		COALESCE(solution,''), COALESCE(rationale,''), COALESCE(topic_ids,''), created_at,
		(SELECT COUNT(*) FROM training_records r WHERE r.training_question_id = training_questions.id),
		(SELECT r.is_correct FROM training_records r WHERE r.training_question_id = training_questions.id ORDER BY r.id DESC LIMIT 1),
		EXISTS(SELECT 1 FROM training_records r WHERE r.training_question_id = training_questions.id AND r.answer_image_path IS NOT NULL)
		FROM training_questions WHERE id = ?`, id)
	it, err := scanTrainingQuestion(row)
	if err == sql.ErrNoRows {
		return nil, sql.ErrNoRows
	}
	if err != nil {
		return nil, err
	}
	d := &TrainingQuestionDetail{TrainingQuestionItem: *it}

	// 作答历史
	rows, err := db.Query(`SELECT id, COALESCE(wrong_question_id,''), user_answer, COALESCE(answer_image_path,''),
		is_correct, judge_method, COALESCE(duration_ms,0), created_at
		FROM training_records WHERE training_question_id = ? ORDER BY id DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	d.Records = []TrainingRecordItem{}
	for rows.Next() {
		var r TrainingRecordItem
		var correct int
		if err := rows.Scan(&r.ID, &r.WrongQuestionID, &r.UserAnswer, &r.AnswerImagePath,
			&correct, &r.JudgeMethod, &r.DurationMs, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.IsCorrect = correct == 1
		r.TrainingQuestionID = id
		d.Records = append(d.Records, r)
	}
	// 从未作答过的题不返回答案与解答（防未答先看）
	if len(d.Records) == 0 {
		d.Answer, d.Solution = "", ""
	}

	// 来源信息
	if it.SourceQuestionID != "" {
		_ = db.QueryRow(`SELECT stem FROM wrong_questions WHERE id = ?`, it.SourceQuestionID).Scan(&d.SourceQuestionStem)
	}
	if it.SourceTopicID != "" && TopicNameByID != nil {
		d.SourceTopicName, _ = TopicNameByID(it.SourceTopicID)
	}
	return d, nil
}

// scanner 兼容 *sql.Row 与 *sql.Rows。
type scanner interface {
	Scan(dest ...any) error
}

func scanTrainingQuestion(row scanner) (*TrainingQuestionItem, error) {
	var it TrainingQuestionItem
	var opts, topics sql.NullString
	var aiProvider sql.NullString
	var lastCorrect sql.NullInt64
	if err := row.Scan(&it.ID, &it.SourceQuestionID, &it.SourceTopicID, &aiProvider,
		&it.QuestionType, &it.Difficulty, &it.Stem, &opts, &it.Answer,
		&it.Solution, &it.Rationale, &topics, &it.CreatedAt,
		&it.AnswerCount, &lastCorrect, &it.HasImage); err != nil {
		return nil, err
	}
	if lastCorrect.Valid {
		v := lastCorrect.Int64 == 1
		it.LastCorrect = &v
	}
	if opts.Valid && opts.String != "" && opts.String != "null" {
		_ = json.Unmarshal([]byte(opts.String), &it.Options)
	}
	if topics.Valid && topics.String != "" && topics.String != "null" {
		var ids []string
		if json.Unmarshal([]byte(topics.String), &ids) == nil {
			for _, id := range ids {
				if TopicNameByID != nil {
					if name, ok := TopicNameByID(id); ok {
						it.TopicNames = append(it.TopicNames, name)
						continue
					}
				}
				it.TopicNames = append(it.TopicNames, id)
			}
		}
	}
	it.FromKG = it.SourceTopicID != "" && aiProvider.String == ""
	return &it, nil
}

// ListTrainingRecords 训练记录列表。
func ListTrainingRecords(db *sql.DB, page, pageSize int) ([]TrainingRecordItem, int, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	var total int
	if err := db.QueryRow(`SELECT COUNT(*) FROM training_records`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := db.Query(`SELECT id, training_question_id, COALESCE(wrong_question_id,''), user_answer,
		COALESCE(answer_image_path,''), is_correct, judge_method, COALESCE(duration_ms,0), created_at
		FROM training_records ORDER BY id DESC LIMIT ? OFFSET ?`, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []TrainingRecordItem{}
	for rows.Next() {
		var r TrainingRecordItem
		var correct int
		if err := rows.Scan(&r.ID, &r.TrainingQuestionID, &r.WrongQuestionID, &r.UserAnswer,
			&r.AnswerImagePath, &correct, &r.JudgeMethod, &r.DurationMs, &r.CreatedAt); err != nil {
			return nil, 0, err
		}
		r.IsCorrect = correct == 1
		items = append(items, r)
	}
	return items, total, rows.Err()
}

// ---- 作答与判分 ----

// AnswerInput 作答提交。
type AnswerInput struct {
	UserAnswer      string `json:"user_answer"`
	DurationMs      int    `json:"duration_ms"`
	SelfCorrect     *bool  `json:"self_correct"`      // 简答/证明题自评结果
	AnswerImagePath string `json:"answer_image_path"` // 书面解答拍照路径（可选）
}

// AnswerResult 判分结果。
type AnswerResult struct {
	IsCorrect     bool   `json:"is_correct"`
	CorrectAnswer string `json:"correct_answer"`
	Solution      string `json:"solution,omitempty"` // 参考解答（作答后返回）
	JudgeMethod   string `json:"judge_method"`       // choice | numeric | self
	Mastered      bool   `json:"mastered"`           // 本次作答后关联错题是否达成「已掌握」
	Suggestion    string `json:"suggestion"`         // 仍错时的练习建议
}

// AnswerTrainingQuestion 提交作答：判分 → 写记录 → 掌握度闭环。
func AnswerTrainingQuestion(db *sql.DB, id string, in AnswerInput) (*AnswerResult, error) {
	var qType, answer, sourceQuestionID string
	err := db.QueryRow(`SELECT question_type, answer, COALESCE(source_question_id,'')
		FROM training_questions WHERE id = ?`, id).Scan(&qType, &answer, &sourceQuestionID)
	if err == sql.ErrNoRows {
		return nil, sql.ErrNoRows
	}
	if err != nil {
		return nil, err
	}

	res := &AnswerResult{CorrectAnswer: answer}
	// 作答后才返回参考解答
	var solution sql.NullString
	_ = db.QueryRow(`SELECT solution FROM training_questions WHERE id = ?`, id).Scan(&solution)
	res.Solution = solution.String
	res.IsCorrect, res.JudgeMethod = JudgeAnswer(qType, answer, in.UserAnswer, in.SelfCorrect)

	// 写训练记录
	var wrongID any
	if sourceQuestionID != "" {
		wrongID = sourceQuestionID
	}
	var correct int
	if res.IsCorrect {
		correct = 1
	}
	var imgPath any
	if in.AnswerImagePath != "" {
		imgPath = in.AnswerImagePath
	}
	if _, err := db.Exec(`INSERT INTO training_records(training_question_id, wrong_question_id, user_answer, answer_image_path, is_correct, judge_method, duration_ms, created_at)
		VALUES (?,?,?,?,?,?,?,?)`,
		id, wrongID, in.UserAnswer, imgPath, correct, res.JudgeMethod, in.DurationMs, time.Now().UnixMilli()); err != nil {
		return nil, fmt.Errorf("写入训练记录: %w", err)
	}

	// 掌握度闭环：关联错题最近 2 次训练记录全对 → mastered
	if sourceQuestionID != "" {
		rows, err := db.Query(`SELECT is_correct FROM training_records
			WHERE wrong_question_id = ? ORDER BY id DESC LIMIT 2`, sourceQuestionID)
		if err == nil {
			allCorrect, n := true, 0
			for rows.Next() {
				var c int
				_ = rows.Scan(&c)
				n++
				if c != 1 {
					allCorrect = false
				}
			}
			rows.Close()
			if n >= 2 && allCorrect {
				if _, err := db.Exec(`UPDATE wrong_questions SET status = ?, updated_at = ? WHERE id = ? AND status != ?`,
					StatusMastered, time.Now().UnixMilli(), sourceQuestionID, StatusMastered); err == nil {
					res.Mastered = true
				}
			}
		}
		// 仍错：给出建议
		if !res.IsCorrect {
			res.Suggestion = "仍出现错误：建议查看本题先修回溯，巩固基础知识点后再练一轮。"
		}
	} else if !res.IsCorrect {
		res.Suggestion = "仍出现错误：建议回看参考解答，并从「薄弱看板」回溯该知识点的先修基础。"
	}
	return res, nil
}

// JudgeAnswer 自动判分。
// choice：选项字母比对；numeric：数值序列容差比对；其余：自评。
func JudgeAnswer(qType, answer, userAnswer string, selfCorrect *bool) (bool, string) {
	switch qType {
	case "choice":
		return strings.EqualFold(firstOptionLetter(answer), firstOptionLetter(userAnswer)), "choice"
	case "numeric":
		return NumericEqual(answer, userAnswer), "numeric"
	default:
		if selfCorrect != nil {
			return *selfCorrect, "self"
		}
		return strings.TrimSpace(answer) != "" &&
			strings.EqualFold(strings.TrimSpace(answer), strings.TrimSpace(userAnswer)), "self"
	}
}

// firstOptionLetter 提取首个选项字母（A-F）。
func firstOptionLetter(s string) string {
	for _, r := range strings.ToUpper(strings.TrimSpace(s)) {
		if r >= 'A' && r <= 'F' {
			return string(r)
		}
	}
	return ""
}

// numTokenRe 匹配数字 token：整数/小数/分数（含负号）。
var numTokenRe = regexp.MustCompile(`-?\d+(?:\.\d+)?(?:\s*/\s*\d+(?:\.\d+)?)?`)

// NumericEqual 数值判分：提取双方全部数字 token，逐一容差比较（支持分数 a/b、多个值、中英文逗号分隔）。
func NumericEqual(answer, userAnswer string) bool {
	a := strings.TrimSpace(answer)
	u := strings.TrimSpace(userAnswer)
	if a == "" || u == "" {
		return false
	}
	if strings.EqualFold(a, u) {
		return true // 快路径：文本一致
	}
	ans := parseFloats(a)
	usr := parseFloats(u)
	if len(ans) == 0 || len(ans) != len(usr) {
		return false
	}
	for i := range ans {
		if math.Abs(ans[i]-usr[i]) > 1e-6 {
			return false
		}
	}
	return true
}

// parseFloats 提取字符串中的全部数值（分数按除法折算）。
func parseFloats(s string) []float64 {
	s = strings.ReplaceAll(s, "−", "-") // Unicode 负号
	var out []float64
	for _, m := range numTokenRe.FindAllString(s, -1) {
		if strings.Contains(m, "/") {
			parts := strings.SplitN(m, "/", 2)
			num, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			den, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			if err1 == nil && err2 == nil && den != 0 {
				out = append(out, num/den)
			}
			continue
		}
		if v, err := strconv.ParseFloat(m, 64); err == nil {
			out = append(out, v)
		}
	}
	return out
}
