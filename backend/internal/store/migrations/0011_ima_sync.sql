-- 0011_ima_sync.sql · 腾讯 IMA 云资料库双向同步
-- 出站：错题本学习报告推送为 IMA 笔记（记录本地键 → note_id 映射，后续追加而非重复新建）
-- 入站：按知识点关键词从 IMA 知识库搜索资料，缓存到本地供 AI 答疑/诊断引用

CREATE TABLE IF NOT EXISTS ima_notes (
  local_key  TEXT PRIMARY KEY,   -- 本地映射键（如 subject:math）
  note_id    TEXT NOT NULL,      -- IMA 平台笔记 ID
  title      TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS ima_knowledge (
  id                TEXT PRIMARY KEY,
  media_id          TEXT NOT NULL,
  title             TEXT NOT NULL,
  snippet           TEXT NOT NULL DEFAULT '',
  knowledge_base_id TEXT NOT NULL,
  keyword           TEXT NOT NULL DEFAULT '',  -- 触发命中的知识点关键词
  synced_at         INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ima_knowledge_keyword ON ima_knowledge(keyword);

CREATE TABLE IF NOT EXISTS ima_sync_logs (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  direction  TEXT NOT NULL,             -- outbound（项目→IMA）| inbound（IMA→项目）
  status     TEXT NOT NULL,             -- success | failed
  summary    TEXT NOT NULL,
  error      TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
