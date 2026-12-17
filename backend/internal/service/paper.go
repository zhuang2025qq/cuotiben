package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// MaxPaperQuestions 单张试卷题目上限。
const MaxPaperQuestions = 50

// PaperCreateInput 组卷入参：指定题目 ID 或按条件随机抽题。
type PaperCreateInput struct {
	Title        string   `json:"title"`
	Subject      string   `json:"subject"`
	Grade        int      `json:"grade"`
	QuestionIDs  []string `json:"question_ids"` // 指定题目（按给定顺序）；为空时按条件抽题
	TopicID      string   `json:"topic_id"`     // 知识点筛选（图谱 id 或名称）
	Difficulty   string   `json:"difficulty"`
	QuestionType string   `json:"question_type"`
	Count        int      `json:"count"` // 抽题数量，默认 10
}

// PaperItem 试卷题目项（含题干/选项/答案，供打印与作答回填）。
type PaperItem struct {
	ID                string            `json:"id"`
	OrderIndex        int               `json:"order_index"`
	Score             float64           `json:"score"`
	QuestionType      string            `json:"question_type"`
	Difficulty        string            `json:"difficulty"`
	Stem              string            `json:"stem"`
	Options           map[string]string `json:"options,omitempty"`
	CorrectAnswer     string            `json:"correct_answer"`
	Solution          string            `json:"solution,omitempty"`
	OriginalImagePath string            `json:"original_image_path,omitempty"`
	Topics            []TopicItem       `json:"topics"`
}

// PaperDetail 试卷详情。
type PaperDetail struct {
	ID        string      `json:"id"`
	Title     string      `json:"title"`
	Subject   string      `json:"subject"`
	Grade     int         `json:"grade"`
	CreatedAt int64       `json:"created_at"`
	Items     []PaperItem `json:"items"`
}

// PaperListItem 试卷列表项。
type PaperListItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Subject   string `json:"subject"`
	Grade     int    `json:"grade"`
	Count     int    `json:"count"`
	CreatedAt int64  `json:"created_at"`
}

// CreatePaper 创建试卷：按 QuestionIDs 顺序，或按条件随机抽题。
func CreatePaper(db *sql.DB, in PaperCreateInput) (*PaperDetail, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		in.Title = "错题试卷"
	}
	if in.Subject == "" {
		in.Subject = "math"
	}

	var ids []string
	if len(in.QuestionIDs) > 0 {
		// 指定题目：过滤不存在/已删除的题，保持顺序去重
		seen := make(map[string]bool, len(in.QuestionIDs))
		for _, id := range in.QuestionIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			var exists int
			if err := db.QueryRow(`SELECT COUNT(*) FROM wrong_questions WHERE id = ? AND deleted_at IS NULL`, id).Scan(&exists); err == nil && exists > 0 {
				ids = append(ids, id)
			}
		}
	} else {
		count := in.Count
		if count <= 0 {
			count = 10
		}
		if count > MaxPaperQuestions {
			count = MaxPaperQuestions
		}
		where := []string{"wq.deleted_at IS NULL"}
		args := []any{}
		if in.Subject != "" {
			where = append(where, "wq.subject = ?")
			args = append(args, in.Subject)
		}
		if in.Grade > 0 {
			where = append(where, "wq.grade = ?")
			args = append(args, in.Grade)
		}
		if in.Difficulty != "" {
			where = append(where, "wq.difficulty = ?")
			args = append(args, in.Difficulty)
		}
		if in.QuestionType != "" {
			where = append(where, "wq.question_type = ?")
			args = append(args, in.QuestionType)
		}
		join := ""
		if in.TopicID != "" {
			join = `JOIN question_topics qt ON qt.question_id = wq.id AND qt.relation = 'target'`
			where = append(where, "qt.topic_id = ?")
			args = append(args, resolveTopicID(in.TopicID))
		}
		args = append(args, count)
		rows, err := db.Query(`SELECT wq.id FROM wrong_questions wq `+join+`
			WHERE `+strings.Join(where, " AND ")+`
			ORDER BY RANDOM() LIMIT ?`, args...)
		if err != nil {
			return nil, fmt.Errorf("抽题: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	if len(ids) == 0 {
		return nil, fmt.Errorf("没有可组卷的错题（请放宽筛选条件或先录入错题）")
	}

	now := time.Now().UnixMilli()
	paperID := "p_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	tx, err := db.Begin()
	if err != nil {
		return nil, fmt.Errorf("开始事务: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`INSERT INTO papers(id, title, subject, grade, created_at) VALUES (?,?,?,?,?)`,
		paperID, in.Title, in.Subject, in.Grade, now); err != nil {
		return nil, fmt.Errorf("写入试卷: %w", err)
	}
	for i, qid := range ids {
		if _, err := tx.Exec(`INSERT INTO paper_questions(paper_id, question_id, order_index, score, created_at)
			VALUES (?,?,?,?,?)`, paperID, qid, i+1, 0, now); err != nil {
			return nil, fmt.Errorf("写入试卷题目: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交试卷: %w", err)
	}
	return GetPaper(db, paperID)
}

// GetPaper 获取试卷详情（题目实时读 wrong_questions）。
func GetPaper(db *sql.DB, id string) (*PaperDetail, error) {
	p := &PaperDetail{}
	if err := db.QueryRow(`SELECT id, title, subject, grade, created_at FROM papers WHERE id = ?`, id).
		Scan(&p.ID, &p.Title, &p.Subject, &p.Grade, &p.CreatedAt); err != nil {
		return nil, err
	}

	rows, err := db.Query(`
		SELECT pq.order_index, pq.score, wq.id, wq.question_type, COALESCE(wq.difficulty,''),
		       wq.stem, COALESCE(wq.options,''), COALESCE(wq.correct_answer,''), COALESCE(wq.solution,''),
		       COALESCE(wq.original_image_path,'')
		FROM paper_questions pq
		JOIN wrong_questions wq ON wq.id = pq.question_id AND wq.deleted_at IS NULL
		WHERE pq.paper_id = ? ORDER BY pq.order_index`, id)
	if err != nil {
		return nil, fmt.Errorf("查询试卷题目: %w", err)
	}
	defer rows.Close()

	p.Items = []PaperItem{}
	for rows.Next() {
		var it PaperItem
		var options string
		if err := rows.Scan(&it.OrderIndex, &it.Score, &it.ID, &it.QuestionType, &it.Difficulty,
			&it.Stem, &options, &it.CorrectAnswer, &it.Solution, &it.OriginalImagePath); err != nil {
			return nil, err
		}
		if options != "" && options != "null" {
			_ = json.Unmarshal([]byte(options), &it.Options)
		}
		p.Items = append(p.Items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range p.Items {
		p.Items[i].Topics, _ = queryTopics(db, p.Items[i].ID)
	}
	return p, nil
}

// ListPapers 试卷列表（新→旧）。
func ListPapers(db *sql.DB, limit int) ([]PaperListItem, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := db.Query(`
		SELECT p.id, p.title, p.subject, p.grade, p.created_at,
		       (SELECT COUNT(*) FROM paper_questions pq WHERE pq.paper_id = p.id) AS cnt
		FROM papers p ORDER BY p.created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []PaperListItem{}
	for rows.Next() {
		var it PaperListItem
		if err := rows.Scan(&it.ID, &it.Title, &it.Subject, &it.Grade, &it.CreatedAt, &it.Count); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// DeletePaper 删除试卷及关联（级联）。
func DeletePaper(db *sql.DB, id string) error {
	res, err := db.Exec(`DELETE FROM papers WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// PaperAnswerInput 单题作答结果。
type PaperAnswerInput struct {
	QuestionID string `json:"question_id"`
	Correct    bool   `json:"correct"`
}

// PaperResultSummary 回填结果汇总。
type PaperResultSummary struct {
	Total        int      `json:"total"`
	CorrectCount int      `json:"correct_count"`
	Mastered     []string `json:"mastered"` // 本次回填后变为已掌握的错题
}

// RecordPaperResults 回填试卷作答结果：
//   - 写 paper_answers；
//   - 更新错题状态：最近 2 次作答（试卷 + 训练记录合并）全对 → mastered；
//     最近一次答错且当前为 mastered → 退回 training。
func RecordPaperResults(db *sql.DB, paperID string, answers []PaperAnswerInput) (*PaperResultSummary, error) {
	var exists int
	if err := db.QueryRow(`SELECT COUNT(*) FROM papers WHERE id = ?`, paperID).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, sql.ErrNoRows
	}
	now := time.Now().UnixMilli()
	sum := &PaperResultSummary{Total: len(answers), Mastered: []string{}}
	for _, a := range answers {
		c := 0
		if a.Correct {
			c = 1
			sum.CorrectCount++
		}
		if _, err := db.Exec(`INSERT INTO paper_answers(paper_id, question_id, is_correct, created_at)
			VALUES (?,?,?,?)`, paperID, a.QuestionID, c, now); err != nil {
			return nil, fmt.Errorf("写入试卷结果: %w", err)
		}
		// 合并最近 2 次作答（训练记录 + 试卷作答）判断掌握
		rows, err := db.Query(`
			SELECT is_correct FROM (
				SELECT is_correct, created_at, id FROM training_records WHERE wrong_question_id = ?
				UNION ALL
				SELECT is_correct, created_at, id FROM paper_answers WHERE question_id = ?
			) ORDER BY created_at DESC, id DESC LIMIT 2`, a.QuestionID, a.QuestionID)
		if err != nil {
			return nil, err
		}
		allCorrect, n := true, 0
		for rows.Next() {
			var ic int
			if err := rows.Scan(&ic); err != nil {
				rows.Close()
				return nil, err
			}
			n++
			if ic != 1 {
				allCorrect = false
			}
		}
		rows.Close()
		if n >= 2 && allCorrect {
			res, err := db.Exec(`UPDATE wrong_questions SET status = ?, updated_at = ?
				WHERE id = ? AND status != ?`, StatusMastered, now, a.QuestionID, StatusMastered)
			if err != nil {
				return nil, err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				sum.Mastered = append(sum.Mastered, a.QuestionID)
			}
		} else if !a.Correct {
			if _, err := db.Exec(`UPDATE wrong_questions SET status = CASE WHEN status = ? THEN ? ELSE status END, updated_at = ?
				WHERE id = ?`, StatusMastered, StatusTraining, now, a.QuestionID); err != nil {
				return nil, err
			}
		}
	}
	return sum, nil
}
