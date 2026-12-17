package service

import (
	"database/sql"
	"fmt"
	"time"
)

// 复习三轮间隔（天）：第 1 轮答对后 +1 天，第 2 轮答对后 +3 天，第 3 轮答对即掌握。
var reviewIntervals = []int{1, 3}

// ReviewItem 今日复习列表项（今日到期错题）。
type ReviewItem struct {
	QuestionItem
	ReviewStage   int   `json:"review_stage"`   // 当前轮次（0=初始 1=过1轮 2=过2轮）
	ReviewDueAt   int64 `json:"review_due_at"`  // 到期时间戳（毫秒）
	ReviewCorrect *bool `json:"review_correct"` // 最近一次复习是否答对
}

// ReviewResult 提交复习作答的结果。
type ReviewResult struct {
	Correct   bool   `json:"correct"` // 本次是否答对
	Stage     int    `json:"review_stage"`
	Mastered  bool   `json:"mastered"`      // 第 3 轮通过 → 已掌握
	NextDueAt int64  `json:"review_due_at"` // 下次到期时间（0 表示已掌握/不再安排）
	Message   string `json:"message"`
}

// ListDueReviews 今日待复习错题（到期时间 <= now，按到期先后排序）。
// subject/grade 可选过滤。
func ListDueReviews(db *sql.DB, subject string, grade int, limit int) ([]ReviewItem, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	now := time.Now().UnixMilli()

	where := []string{
		"wq.deleted_at IS NULL",
		"wq.status != 'mastered'",
		"wq.review_due_at IS NOT NULL",
		"wq.review_due_at <= ?",
	}
	args := []any{now}
	if subject != "" {
		where = append(where, "wq.subject = ?")
		args = append(args, subject)
	}
	if grade > 0 {
		where = append(where, "wq.grade = ?")
		args = append(args, grade)
	}
	whereSQL := where[0]
	for _, w := range where[1:] {
		whereSQL += " AND " + w
	}

	var total int
	if err := db.QueryRow(`SELECT COUNT(*) FROM wrong_questions wq WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	query := `SELECT wq.id, wq.subject, wq.grade, wq.question_type, wq.stem, wq.difficulty,
		wq.status, wq.source, wq.original_image_path, wq.created_at,
		COALESCE(wq.review_stage, 0), COALESCE(wq.review_due_at, 0), wq.review_correct
		FROM wrong_questions wq WHERE ` + whereSQL + `
		ORDER BY wq.review_due_at ASC LIMIT ?`
	args = append(args, limit)

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []ReviewItem{}
	for rows.Next() {
		var it ReviewItem
		var difficulty, source, imagePath sql.NullString
		var correct sql.NullInt64
		if err := rows.Scan(&it.ID, &it.Subject, &it.Grade, &it.QuestionType, &it.Stem,
			&difficulty, &it.Status, &source, &imagePath, &it.CreatedAt,
			&it.ReviewStage, &it.ReviewDueAt, &correct); err != nil {
			return nil, 0, err
		}
		it.Difficulty = difficulty.String
		it.Source = source.String
		it.HasImage = imagePath.String != ""
		if correct.Valid {
			b := correct.Int64 == 1
			it.ReviewCorrect = &b
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	for i := range items {
		items[i].Topics, _ = queryTopics(db, items[i].ID)
	}
	return items, total, nil
}

// ReviewAnswerInput 提交复习作答（学生自评对/错）。
type ReviewAnswerInput struct {
	Correct bool `json:"correct"`
}

// AnswerReview 记录一次复习作答：
//   - 答对：轮次 +1；未到第 3 轮则按间隔安排下次复习，到第 3 轮则标记已掌握；
//   - 答错：轮次归零，立即重新到期（今天继续复习）。
func AnswerReview(db *sql.DB, questionID string, in ReviewAnswerInput) (*ReviewResult, error) {
	now := time.Now()

	var status string
	var stage int
	var dueAt sql.NullInt64
	err := db.QueryRow(`SELECT status, COALESCE(review_stage, 0), review_due_at
		FROM wrong_questions WHERE id = ? AND deleted_at IS NULL`, questionID).Scan(&status, &stage, &dueAt)
	if err == sql.ErrNoRows {
		return nil, sql.ErrNoRows
	}
	if err != nil {
		return nil, err
	}

	correctInt := 0
	if in.Correct {
		correctInt = 1
	}

	if in.Correct {
		stage++
		// 已有 3 轮（stage >= 3）→ 掌握
		if stage >= 3 {
			if _, err := db.Exec(`UPDATE wrong_questions
				SET review_stage = ?, review_due_at = NULL, review_correct = ?, status = ?, updated_at = ?
				WHERE id = ?`, stage, correctInt, StatusMastered, now.UnixMilli(), questionID); err != nil {
				return nil, fmt.Errorf("更新复习状态: %w", err)
			}
			return &ReviewResult{
				Correct:   true,
				Stage:     stage,
				Mastered:  true,
				NextDueAt: 0,
				Message:   "第 3 轮复习通过，该错题已掌握！",
			}, nil
		}
		// 安排下次复习时间：第 1 轮后 +1 天，第 2 轮后 +3 天
		days := reviewIntervals[stage-1]
		next := now.AddDate(0, 0, days).UnixMilli()
		if _, err := db.Exec(`UPDATE wrong_questions
			SET review_stage = ?, review_due_at = ?, review_correct = ?, updated_at = ?
			WHERE id = ?`, stage, next, correctInt, now.UnixMilli(), questionID); err != nil {
			return nil, fmt.Errorf("更新复习计划: %w", err)
		}
		return &ReviewResult{
			Correct:   true,
			Stage:     stage,
			NextDueAt: next,
			Message:   fmt.Sprintf("回答正确，已安排 %d 天后再次复习", days),
		}, nil
	}

	// 答错：回到初始轮次，今天继续复习
	if _, err := db.Exec(`UPDATE wrong_questions
		SET review_stage = 0, review_due_at = ?, review_correct = ?, updated_at = ?
		WHERE id = ?`, now.UnixMilli(), correctInt, now.UnixMilli(), questionID); err != nil {
		return nil, fmt.Errorf("重置复习计划: %w", err)
	}
	return &ReviewResult{
		Correct:   false,
		Stage:     0,
		NextDueAt: now.UnixMilli(),
		Message:   "答错了，今天再复习一遍这道题",
	}, nil
}

// ResetReviewForQuestion 错题重新打开/手动改错后重置复习计划（供后续扩展用）。
func ResetReviewForQuestion(db *sql.DB, questionID string) error {
	_, err := db.Exec(`UPDATE wrong_questions SET review_stage = 0, review_due_at = ?, review_correct = NULL
		WHERE id = ? AND deleted_at IS NULL`, time.Now().UnixMilli(), questionID)
	return err
}
