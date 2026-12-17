-- 0010_paper.sql · 错题组卷与打印
-- papers：试卷（标题、学科、年级、创建时间）
-- paper_questions：试卷题目（顺序 + 冗余 question_id；题目内容实时读 wrong_questions，不复制快照）
-- paper_answers：试卷作答回填（每题对错，计入错题作答历史）

CREATE TABLE IF NOT EXISTS papers (
  id         TEXT    PRIMARY KEY,       -- p_ 前缀
  title      TEXT    NOT NULL,
  subject    TEXT    NOT NULL DEFAULT 'math',
  grade      INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_papers_created ON papers(created_at DESC);

CREATE TABLE IF NOT EXISTS paper_questions (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  paper_id     TEXT    NOT NULL,
  question_id  TEXT    NOT NULL,
  order_index  INTEGER NOT NULL,
  score        REAL    NOT NULL DEFAULT 0,
  created_at   INTEGER NOT NULL,
  UNIQUE(paper_id, question_id),
  FOREIGN KEY (paper_id) REFERENCES papers(id) ON DELETE CASCADE,
  FOREIGN KEY (question_id) REFERENCES wrong_questions(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_pq_paper ON paper_questions(paper_id, order_index);

CREATE TABLE IF NOT EXISTS paper_answers (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  paper_id    TEXT    NOT NULL,
  question_id TEXT    NOT NULL,
  is_correct  INTEGER NOT NULL,
  created_at  INTEGER NOT NULL,
  FOREIGN KEY (paper_id) REFERENCES papers(id) ON DELETE CASCADE,
  FOREIGN KEY (question_id) REFERENCES wrong_questions(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_pa_paper ON paper_answers(paper_id);
CREATE INDEX IF NOT EXISTS idx_pa_question ON paper_answers(question_id);
