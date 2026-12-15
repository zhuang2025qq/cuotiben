-- 0005_diagnose_questions.sql · 知识图谱诊断题库（AI 生成，落库复用）
-- 知识诊断时若所选知识点在内置题库无题（自定义知识点/新学科扩展），
-- 由 AI 生成综合诊断题并入库；后续诊断相同知识点直接复用，
-- 不再请求大模型，节约 token。每次会话 AI 补题不超过 5 道。

CREATE TABLE IF NOT EXISTS diagnose_questions (
    id            TEXT PRIMARY KEY,
    topic_ids     TEXT NOT NULL,             -- 关联知识点 id（JSON 数组，支持组合题）
    subject       TEXT NOT NULL DEFAULT 'math',
    grade         INTEGER,
    question_type TEXT NOT NULL,             -- choice | numeric | short
    difficulty    TEXT,
    stem          TEXT NOT NULL,
    options       TEXT,                      -- 选择题选项（JSON [{key,text}]）
    answer        TEXT NOT NULL,
    solution      TEXT,
    ai_provider   TEXT,
    ai_model      TEXT,
    created_at    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_dgq_created ON diagnose_questions(created_at);
