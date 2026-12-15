-- 0008_teacher_chat.sql · AI 数学老师答疑会话
-- 数学老师数字员工（答疑闭环）：多轮苏格拉底式引导对话。
-- teacher_sessions 为会话（可选关联一道错题或一个知识点作为求助背景），
-- teacher_messages 为会话内消息（user 学生提问 / assistant 老师回复）。

CREATE TABLE IF NOT EXISTS teacher_sessions (
    id          TEXT PRIMARY KEY,      -- ts_ 前缀
    subject     TEXT NOT NULL DEFAULT 'math',
    grade       INTEGER NOT NULL,      -- 年级（课纲限制依据）
    title       TEXT NOT NULL DEFAULT '新对话',
    question_id TEXT NOT NULL DEFAULT '',  -- 可选：关联错题 id（上下文注入）
    topic_id    TEXT NOT NULL DEFAULT '',  -- 可选：关联知识点 id（上下文注入）
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    deleted_at  INTEGER                -- 软删除
);
CREATE INDEX IF NOT EXISTS idx_tsession_updated ON teacher_sessions(updated_at DESC);

CREATE TABLE IF NOT EXISTS teacher_messages (
    id         TEXT PRIMARY KEY,       -- tm_ 前缀
    session_id TEXT NOT NULL,
    role       TEXT NOT NULL,          -- user | assistant
    content    TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tmessage_session ON teacher_messages(session_id, created_at);
