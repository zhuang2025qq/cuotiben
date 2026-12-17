package service

import (
	"database/sql"
	"testing"
	"time"

	"cuotiben/internal/store"
)

// setupReviewTestDB 内存库 + 迁移 + 三道已确认错题（默认复习到期）。
func setupReviewTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("打开内存库: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db); err != nil {
		t.Fatalf("执行迁移: %v", err)
	}
	now := time.Now().UnixMilli()
	for i, id := range []string{"q_r1", "q_r2"} {
		if _, err := db.Exec(`INSERT INTO wrong_questions
			(id, subject, grade, question_type, stem, student_answer, correct_answer, status, created_at, updated_at, review_due_at)
			VALUES (?, 'math', 7, 'numeric', ?, '1', '2', 'confirmed', ?, ?, ?)`,
			id, "题目"+id, now+int64(i), now, now); err != nil {
			t.Fatalf("插入测试错题: %v", err)
		}
	}
	return db
}

// TestListDueReviews 今日到期列表：按到期时间升序、过滤已掌握。
func TestListDueReviews(t *testing.T) {
	db := setupReviewTestDB(t)

	items, total, err := ListDueReviews(db, "", 0, 50)
	if err != nil {
		t.Fatalf("ListDueReviews: %v", err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("应返回 2 条到期错题，got total=%d len=%d", total, len(items))
	}
	// 到期时间升序：q_r1 先
	if items[0].ID != "q_r1" {
		t.Errorf("应按到期时间升序，首条应为 q_r1，got %s", items[0].ID)
	}
	if items[0].ReviewStage != 0 {
		t.Errorf("初始复习轮次应为 0，got %d", items[0].ReviewStage)
	}

	// 学科 / 年级过滤
	_, total, _ = ListDueReviews(db, "english", 0, 50)
	if total != 0 {
		t.Errorf("english 应无到期，got %d", total)
	}
	_, total, _ = ListDueReviews(db, "", 8, 50)
	if total != 0 {
		t.Errorf("8 年级应无到期，got %d", total)
	}
}

// TestAnswerReviewThreeRounds 三轮复习：答对 → 1天 → 3天 → 掌握；答错归零立即到期。
func TestAnswerReviewThreeRounds(t *testing.T) {
	db := setupReviewTestDB(t)

	// 第 1 轮答对 → stage=1，下次到期 ≈ now+1 天
	res, err := AnswerReview(db, "q_r1", ReviewAnswerInput{Correct: true})
	if err != nil {
		t.Fatalf("第 1 轮: %v", err)
	}
	if res.Stage != 1 || res.Mastered {
		t.Fatalf("第 1 轮应 stage=1 未掌握，got %+v", res)
	}
	expectDay := time.Now().AddDate(0, 0, 1).UnixMilli()
	if d := res.NextDueAt - expectDay; d > 60_000 || d < -60_000 {
		t.Errorf("第 1 轮下次到期应 +1 天，偏差 %d ms", d)
	}

	// 第 2 轮答错 → stage 归 0，立即到期
	res, err = AnswerReview(db, "q_r1", ReviewAnswerInput{Correct: false})
	if err != nil {
		t.Fatalf("第 2 轮答错: %v", err)
	}
	if res.Stage != 0 || res.Correct {
		t.Fatalf("答错应归零，got %+v", res)
	}

	// 连续 3 轮答对 → stage 3 → 掌握，不再安排复习
	for i := 1; i <= 3; i++ {
		res, err = AnswerReview(db, "q_r1", ReviewAnswerInput{Correct: true})
		if err != nil {
			t.Fatalf("连续第 %d 轮: %v", i, err)
		}
	}
	if !res.Mastered || res.NextDueAt != 0 {
		t.Fatalf("第 3 轮通过应掌握且不再到期，got %+v", res)
	}

	// 状态应为 mastered，且不再出现在今日到期列表
	var status string
	if err := db.QueryRow(`SELECT status FROM wrong_questions WHERE id='q_r1'`).Scan(&status); err != nil {
		t.Fatalf("查询状态: %v", err)
	}
	if status != StatusMastered {
		t.Errorf("状态应为 mastered，got %s", status)
	}
	items, _, _ := ListDueReviews(db, "", 0, 50)
	for _, it := range items {
		if it.ID == "q_r1" {
			t.Errorf("已掌握错题不应再出现在今日到期列表")
		}
	}
}

// TestAnswerReviewNotFound 不存在的错题。
func TestAnswerReviewNotFound(t *testing.T) {
	db := setupReviewTestDB(t)
	if _, err := AnswerReview(db, "q_missing", ReviewAnswerInput{Correct: true}); err == nil {
		t.Errorf("不存在的错题应返回错误")
	}
}
