-- 0001_init.sql · 初始化全部表结构
-- 详见 docs/06-data-model.md

-- 启用外键
PRAGMA foreign_keys = ON;

-- 错题主表
CREATE TABLE IF NOT EXISTS wrong_questions (
  id                  TEXT    PRIMARY KEY,
  subject             TEXT    NOT NULL,
  grade               INTEGER NOT NULL,
  question_type       TEXT    NOT NULL,
  stem                TEXT    NOT NULL,
  options             TEXT,
  figures             TEXT,
  student_answer      TEXT,
  correct_answer      TEXT,
  solution            TEXT,
  difficulty          TEXT,
  source              TEXT,
  original_image_path TEXT,
  status              TEXT    NOT NULL DEFAULT 'confirmed',
  error_categories    TEXT,
  root_cause          TEXT,
  specific_mistake    TEXT,
  suggestion          TEXT,
  ai_confidence       REAL,
  ai_provider         TEXT,
  ai_model            TEXT,
  created_at          INTEGER NOT NULL,
  updated_at          INTEGER NOT NULL,
  deleted_at          INTEGER,
  review_due_at       INTEGER
);

CREATE INDEX IF NOT EXISTS idx_wq_subject_grade ON wrong_questions(subject, grade);
CREATE INDEX IF NOT EXISTS idx_wq_status_created ON wrong_questions(status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_wq_created ON wrong_questions(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_wq_difficulty ON wrong_questions(difficulty);

-- 错题-知识点关联
CREATE TABLE IF NOT EXISTS question_topics (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  question_id  TEXT    NOT NULL,
  topic_id     TEXT    NOT NULL,
  relation     TEXT    NOT NULL DEFAULT 'target',
  is_confirmed INTEGER NOT NULL DEFAULT 1,
  created_at   INTEGER NOT NULL,
  UNIQUE(question_id, topic_id, relation),
  FOREIGN KEY (question_id) REFERENCES wrong_questions(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_qt_question ON question_topics(question_id);
CREATE INDEX IF NOT EXISTS idx_qt_topic ON question_topics(topic_id);

-- 知识点表
CREATE TABLE IF NOT EXISTS kg_topics (
  topic_id          TEXT    PRIMARY KEY,
  subject           TEXT    NOT NULL,
  name              TEXT    NOT NULL,
  domain            TEXT,
  grade             INTEGER NOT NULL,
  semester          TEXT,
  chapter           TEXT,
  topic_type        TEXT,
  description       TEXT,
  mastery_criteria  TEXT,
  standards         TEXT,
  root_reason       TEXT,
  math_links        TEXT,
  edition_mappings  TEXT,
  is_custom         INTEGER NOT NULL DEFAULT 0,
  kg_version        TEXT    NOT NULL,
  imported_at       INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_kgt_subject_grade ON kg_topics(subject, grade);
CREATE INDEX IF NOT EXISTS idx_kgt_name ON kg_topics(name);

-- 先修边表
CREATE TABLE IF NOT EXISTS kg_dependencies (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  topic_id        TEXT    NOT NULL,
  prerequisite_id TEXT    NOT NULL,
  strength        TEXT    NOT NULL,
  reason          TEXT,
  kg_version      TEXT    NOT NULL,
  UNIQUE(topic_id, prerequisite_id)
);
CREATE INDEX IF NOT EXISTS idx_kgd_topic ON kg_dependencies(topic_id);
CREATE INDEX IF NOT EXISTS idx_kgd_prereq ON kg_dependencies(prerequisite_id);

-- 知识图谱题库
CREATE TABLE IF NOT EXISTS kg_questions (
  question_id   TEXT    PRIMARY KEY,
  topic_id      TEXT    NOT NULL,
  question_type TEXT    NOT NULL,
  difficulty    TEXT    NOT NULL,
  stem          TEXT    NOT NULL,
  answer        TEXT    NOT NULL,
  verify_expr   TEXT,
  options       TEXT,
  figure_svg    TEXT,
  is_percent    INTEGER DEFAULT 0,
  kg_version    TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_kgq_topic ON kg_questions(topic_id);

-- 课标表
CREATE TABLE IF NOT EXISTS kg_standards (
  standard_id TEXT    PRIMARY KEY,
  subject     TEXT    NOT NULL,
  stage       TEXT,
  content     TEXT    NOT NULL,
  verbatim    INTEGER DEFAULT 0,
  page_or_ref TEXT,
  kg_version  TEXT    NOT NULL
);

-- 训练题表
CREATE TABLE IF NOT EXISTS training_questions (
  id                 TEXT    PRIMARY KEY,
  source_question_id TEXT,
  source_topic_id    TEXT,
  stem               TEXT    NOT NULL,
  options            TEXT,
  answer             TEXT    NOT NULL,
  solution           TEXT,
  difficulty         TEXT,
  topic_ids          TEXT,
  rationale          TEXT,
  ai_provider        TEXT,
  ai_model           TEXT,
  feedback           TEXT,
  created_at         INTEGER NOT NULL
);

-- 训练记录表
CREATE TABLE IF NOT EXISTS training_records (
  id                  INTEGER PRIMARY KEY AUTOINCREMENT,
  training_question_id TEXT   NOT NULL,
  wrong_question_id   TEXT,
  user_answer         TEXT,
  is_correct          INTEGER,
  judge_method        TEXT,
  duration_ms         INTEGER,
  created_at          INTEGER NOT NULL,
  FOREIGN KEY (training_question_id) REFERENCES training_questions(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_tr_tq ON training_records(training_question_id);
CREATE INDEX IF NOT EXISTS idx_tr_wq ON training_records(wrong_question_id);

-- 标签字典
CREATE TABLE IF NOT EXISTS tags (
  id         TEXT    PRIMARY KEY,
  name       TEXT    NOT NULL,
  color      TEXT,
  is_builtin INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

-- 错题-标签关联
CREATE TABLE IF NOT EXISTS question_tags (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  question_id TEXT    NOT NULL,
  tag_id      TEXT    NOT NULL,
  created_at  INTEGER NOT NULL,
  UNIQUE(question_id, tag_id),
  FOREIGN KEY (question_id) REFERENCES wrong_questions(id) ON DELETE CASCADE,
  FOREIGN KEY (tag_id) REFERENCES tags(id) ON DELETE CASCADE
);

-- AI 调用日志
CREATE TABLE IF NOT EXISTS ai_calls (
  id                  INTEGER PRIMARY KEY AUTOINCREMENT,
  task_type           TEXT    NOT NULL,
  provider            TEXT    NOT NULL,
  model               TEXT,
  status              TEXT    NOT NULL,
  duration_ms         INTEGER,
  prompt_tokens       INTEGER,
  completion_tokens   INTEGER,
  error               TEXT,
  related_question_id TEXT,
  request_hash        TEXT,
  created_at          INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_aic_created ON ai_calls(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_aic_task ON ai_calls(task_type, created_at DESC);

-- 知识图谱导入记录
CREATE TABLE IF NOT EXISTS kg_imports (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  subject        TEXT    NOT NULL,
  source         TEXT    NOT NULL,
  version        TEXT    NOT NULL,
  topic_count    INTEGER,
  edge_count     INTEGER,
  question_count INTEGER,
  checksum       TEXT,
  imported_at    INTEGER NOT NULL
);

-- 系统配置 KV
CREATE TABLE IF NOT EXISTS app_config (
  key        TEXT    PRIMARY KEY,
  value      TEXT    NOT NULL,
  updated_at INTEGER NOT NULL
);

-- 迁移版本记录
CREATE TABLE IF NOT EXISTS schema_migrations (
  version     TEXT    PRIMARY KEY,
  applied_at  INTEGER NOT NULL
);

-- 全文搜索虚拟表（FTS5）
CREATE VIRTUAL TABLE IF NOT EXISTS wrong_questions_fts USING fts5(
  stem,
  solution,
  correct_answer,
  tags_text,
  content='wrong_questions',
  content_rowid='rowid',
  tokenize='unicode61 remove_diacritics 2'
);

-- FTS 同步触发器
CREATE TRIGGER IF NOT EXISTS wq_ai_fts AFTER INSERT ON wrong_questions BEGIN
  INSERT INTO wrong_questions_fts(rowid, stem, solution, correct_answer, tags_text)
  VALUES (new.rowid, new.stem, new.solution, new.correct_answer, '');
END;
CREATE TRIGGER IF NOT EXISTS wq_ad_fts AFTER DELETE ON wrong_questions BEGIN
  INSERT INTO wrong_questions_fts(wrong_questions_fts, rowid, stem, solution, correct_answer, tags_text)
  VALUES ('delete', old.rowid, old.stem, old.solution, old.correct_answer, '');
END;
CREATE TRIGGER IF NOT EXISTS wq_au_fts AFTER UPDATE ON wrong_questions BEGIN
  INSERT INTO wrong_questions_fts(wrong_questions_fts, rowid, stem, solution, correct_answer, tags_text)
  VALUES ('delete', old.rowid, old.stem, old.solution, old.correct_answer, '');
  INSERT INTO wrong_questions_fts(rowid, stem, solution, correct_answer, tags_text)
  VALUES (new.rowid, new.stem, new.solution, new.correct_answer, '');
END;
