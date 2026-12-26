package service

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"cuotiben/internal/store"
)

// setupProfileTestDB 打开一个空的内存库并执行迁移（不预置任何错题数据）。
func setupProfileTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("打开内存库: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db); err != nil {
		t.Fatalf("执行迁移: %v", err)
	}
	return db
}

func TestBuildLearnerProfileEmpty(t *testing.T) {
	db := setupProfileTestDB(t)
	got, err := BuildLearnerProfile(context.Background(), db, "math", 4, nil)
	if err != nil {
		t.Fatalf("空库不应报错: %v", err)
	}
	if got != "" {
		t.Errorf("无错题时应返回空画像，实际: %s", got)
	}
}

func TestBuildLearnerProfileSummary(t *testing.T) {
	db := setupProfileTestDB(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()

	// 图谱知识点名称
	if _, err := db.Exec(`INSERT INTO kg_topics(topic_id, subject, name, grade, kg_version, imported_at)
		VALUES ('t_fraction', 'math', '同分母分数加法', 4, 'test', 1)`); err != nil {
		t.Fatalf("插入知识点: %v", err)
	}

	// 两道数学错题（一道近 7 天、一道更早），一道其他学科不参与统计
	if _, err := db.Exec(`INSERT INTO wrong_questions
		(id, subject, grade, question_type, stem, status, error_categories, created_at, updated_at)
		VALUES ('q1', 'math', 4, 'numeric', '题1', 'confirmed', '["计算失误","概念混淆"]', ?, ?)`,
		now-3600000, now-3600000); err != nil {
		t.Fatalf("插入 q1: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO wrong_questions
		(id, subject, grade, question_type, stem, status, error_categories, created_at, updated_at)
		VALUES ('q2', 'math', 4, 'numeric', '题2', 'confirmed', '["计算失误"]', ?, ?)`,
		now-30*86400000, now-30*86400000); err != nil {
		t.Fatalf("插入 q2: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO wrong_questions
		(id, subject, grade, question_type, stem, status, created_at, updated_at)
		VALUES ('q_eng', 'english', 4, 'choice', 'English', 'confirmed', ?, ?)`, now, now); err != nil {
		t.Fatalf("插入英语错题: %v", err)
	}
	// 两道数学错题都关联同一知识点 → 同分母分数加法×2
	for _, qid := range []string{"q1", "q2"} {
		if _, err := db.Exec(`INSERT INTO question_topics(question_id, topic_id, relation, is_confirmed, created_at)
			VALUES (?, 't_fraction', 'target', 1, ?)`, qid, now); err != nil {
			t.Fatalf("插入关联: %v", err)
		}
	}
	// 训练记录：近 7 天 3 对；更早 1 对 2 错 → 总 4/6 = 66%，趋势上升 67 个百分点
	records := [][2]int64{
		{1, now - 1000}, {1, now - 2000}, {1, now - 3000},
		{1, now - 20*86400000}, {0, now - 21*86400000}, {0, now - 22*86400000},
	}
	for i, r := range records {
		if _, err := db.Exec(`INSERT INTO training_questions(id, stem, answer, created_at)
			VALUES (?, '题', '答', 1)`, "tq"+string(rune('a'+i))); err != nil {
			t.Fatalf("插入训练题: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO training_records(training_question_id, is_correct, created_at)
			VALUES (?, ?, ?)`, "tq"+string(rune('a'+i)), r[0], r[1]); err != nil {
			t.Fatalf("插入训练记录: %v", err)
		}
	}

	got, err := BuildLearnerProfile(ctx, db, "math", 4, []string{"同分母分数加法"})
	if err != nil {
		t.Fatalf("构建画像失败: %v", err)
	}
	for _, want := range []string{
		"学生画像（数学 · 4 年级",
		"累计 2 道错题",
		"近 7 天新增 1 道",
		"计算失误×2",
		"概念混淆×1",
		"填空题×2",
		"同分母分数加法×2",
		"本次涉及知识点此前出错：同分母分数加法×2",
		"最近 6 题正确率 66%",
		"提升 67 个百分点",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("画像应包含 %q，实际:\n%s", want, got)
		}
	}
	if strings.Contains(got, "英语") {
		t.Errorf("画像不应包含其他学科数据:\n%s", got)
	}
}
