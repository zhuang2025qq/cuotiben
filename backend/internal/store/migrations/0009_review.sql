-- 0009_review.sql · 复习闭环（三轮间隔重复）
-- wrong_questions 已有 review_due_at（下次到期时间戳，NULL 表示无需复习）。
-- review_stage 记录当前复习轮次：0=初始（刚入库/待复习），1=已过第 1 轮，2=已过第 2 轮；
-- 第 3 轮答对后 status 置为 mastered，不再安排复习。
-- review_correct 记录最近一次复习是否答对（用于「今日复习」展示与统计）。

ALTER TABLE wrong_questions ADD COLUMN review_stage INTEGER NOT NULL DEFAULT 0;
ALTER TABLE wrong_questions ADD COLUMN review_correct INTEGER;

-- 待复习查询：deleted_at IS NULL AND review_due_at <= now ORDER BY review_due_at
CREATE INDEX IF NOT EXISTS idx_wq_review_due ON wrong_questions(review_due_at);

-- 已确认错题默认安排复习：刚入库即到期（当天可复习）
UPDATE wrong_questions SET review_due_at = created_at
  WHERE deleted_at IS NULL AND status = 'confirmed' AND review_due_at IS NULL;
