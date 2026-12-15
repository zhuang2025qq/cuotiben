-- 0006_diagnose_reports.sql · 诊断报告存档（按时间保存历史报告）
-- 每次诊断完成即存档一份完整报告（含逐题明细）；
-- 会话过期（24h）或服务重启后仍可回顾历史报告与进步曲线。

CREATE TABLE IF NOT EXISTS diagnose_reports (
    id           TEXT PRIMARY KEY,      -- 诊断会话 id（一次诊断一份报告）
    subject      TEXT NOT NULL,
    grade        INTEGER NOT NULL,
    total        INTEGER NOT NULL,      -- 诊断知识点数
    mastered     INTEGER NOT NULL,      -- 掌握知识点数
    weak         INTEGER NOT NULL,      -- 薄弱知识点数
    correct      INTEGER NOT NULL,      -- 总答对题数
    answered     INTEGER NOT NULL,      -- 总答题数
    duration_ms  INTEGER NOT NULL,      -- 作答总耗时（毫秒）
    report_json  TEXT NOT NULL,         -- 完整报告 JSON（含逐题明细）
    created_at   INTEGER NOT NULL,      -- 诊断开始时间（毫秒）
    finished_at  INTEGER NOT NULL       -- 诊断完成时间（毫秒）
);
CREATE INDEX IF NOT EXISTS idx_dgr_finished ON diagnose_reports(finished_at DESC);
