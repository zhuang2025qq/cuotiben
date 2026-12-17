package service

import (
	"database/sql"
	"testing"
	"time"

	"cuotiben/internal/store"
)

func setupPaperTestDB(t *testing.T) *sql.DB {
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
	for _, q := range []struct{ id, subject, qtype, stem string }{
		{"q_p1", "math", "choice", "题目1"},
		{"q_p2", "math", "numeric", "题目2"},
		{"q_p3", "english", "short", "题目3"},
	} {
		if _, err := db.Exec(`INSERT INTO wrong_questions
			(id, subject, grade, question_type, stem, options, correct_answer, solution, status, created_at, updated_at)
			VALUES (?,?,7,?,?,?,?,?, 'confirmed', ?, ?)`,
			q.id, q.subject, q.qtype, q.stem, `{"A":"1","B":"2"}`, "A", "解析", now, now); err != nil {
			t.Fatalf("插入测试错题: %v", err)
		}
	}
	return db
}

func TestCreatePaperByIDsAndGet(t *testing.T) {
	db := setupPaperTestDB(t)

	p, err := CreatePaper(db, PaperCreateInput{
		Title: "周末练习", QuestionIDs: []string{"q_p1", "q_p2", "q_p1", "q_missing"},
	})
	if err != nil {
		t.Fatalf("CreatePaper: %v", err)
	}
	if p.Title != "周末练习" || len(p.Items) != 2 {
		t.Fatalf("应生成 2 道题（去重、忽略不存在），got %+v", p)
	}
	if p.Items[0].ID != "q_p1" || p.Items[1].ID != "q_p2" {
		t.Errorf("应保持给定顺序，got %s, %s", p.Items[0].ID, p.Items[1].ID)
	}
	if p.Items[0].Options["A"] != "1" || p.Items[0].CorrectAnswer != "A" {
		t.Errorf("选项/答案未带出: %+v", p.Items[0])
	}

	// 列表
	list, err := ListPapers(db, 10)
	if err != nil || len(list) != 1 || list[0].Count != 2 {
		t.Fatalf("ListPapers: %v %+v", err, list)
	}

	// 删除
	if err := DeletePaper(db, p.ID); err != nil {
		t.Fatalf("DeletePaper: %v", err)
	}
	if _, err := GetPaper(db, p.ID); err == nil {
		t.Errorf("删除后应查不到试卷")
	}
}

func TestCreatePaperByFilter(t *testing.T) {
	db := setupPaperTestDB(t)

	p, err := CreatePaper(db, PaperCreateInput{Subject: "math", Count: 10})
	if err != nil {
		t.Fatalf("CreatePaper: %v", err)
	}
	if len(p.Items) != 2 {
		t.Errorf("math 应抽到 2 题，got %d", len(p.Items))
	}

	// 无匹配题目
	if _, err := CreatePaper(db, PaperCreateInput{Subject: "physics"}); err == nil {
		t.Errorf("无匹配题目应返回错误")
	}
}

func TestRecordPaperResults(t *testing.T) {
	db := setupPaperTestDB(t)
	p, err := CreatePaper(db, PaperCreateInput{QuestionIDs: []string{"q_p1", "q_p2"}})
	if err != nil {
		t.Fatalf("CreatePaper: %v", err)
	}

	// 第 1 次：q_p1 对、q_p2 错
	sum, err := RecordPaperResults(db, p.ID, []PaperAnswerInput{
		{QuestionID: "q_p1", Correct: true},
		{QuestionID: "q_p2", Correct: false},
	})
	if err != nil {
		t.Fatalf("RecordPaperResults: %v", err)
	}
	if sum.Total != 2 || sum.CorrectCount != 1 {
		t.Errorf("汇总异常: %+v", sum)
	}

	// 第 2 次：q_p1 再对 → 最近 2 次全对 → mastered
	sum, err = RecordPaperResults(db, p.ID, []PaperAnswerInput{{QuestionID: "q_p1", Correct: true}})
	if err != nil {
		t.Fatalf("第2次回填: %v", err)
	}
	if len(sum.Mastered) != 1 || sum.Mastered[0] != "q_p1" {
		t.Errorf("q_p1 连续两次答对应已掌握，got %+v", sum)
	}

	var status string
	if err := db.QueryRow(`SELECT status FROM wrong_questions WHERE id='q_p1'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != StatusMastered {
		t.Errorf("q_p1 状态应为 mastered，got %s", status)
	}

	// 掌握后再答错 → 退回 training
	if _, err := RecordPaperResults(db, p.ID, []PaperAnswerInput{{QuestionID: "q_p1", Correct: false}}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM wrong_questions WHERE id='q_p1'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != StatusTraining {
		t.Errorf("已掌握错题再答错应退回 training，got %s", status)
	}

	// 不存在的试卷
	if _, err := RecordPaperResults(db, "p_missing", nil); err == nil {
		t.Errorf("不存在的试卷应报错")
	}
}
