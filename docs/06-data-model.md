# 06 · 数据模型与数据库设计

本文档定义错题本应用的数据库选型、表结构、索引、容量估算与备份策略。

## 1. 数据库选型

### 1.1 候选对比

| 数据库 | 类型 | 跨平台 | 部署 | 性能（10万行） | 适用性 |
| --- | --- | --- | --- | --- | --- |
| **SQLite** | 嵌入式关系型 | ✅ 单文件 | 零配置 | ✅ 良好 | ⭐ 推荐 |
| DuckDB | 嵌入式分析型 | ✅ 单文件 | 零配置 | ✅ OLAP 强 | 偏分析，事务弱 |
| BerkeleyDB | KV | ✅ | 零配置 | ✅ | 无 SQL，开发成本高 |
| PostgreSQL | C/S | 需独立服务 | 需安装 | ✅ | 违背"轻量级" |
| Embedded PostgreSQL | 嵌入式 | 复杂 | 重 | ✅ | 体积大，跨平台难 |

### 1.2 选定方案：**SQLite + WAL 模式**

**理由**：
1. **轻量**：单文件、零配置、零运维，满足"轻量级"要求；
2. **跨平台**：数据库文件跨 macOS/Linux/Windows 一致，便于备份迁移；
3. **容量充足**：SQLite 单库支持 281TB，10 万乃至 100 万条错题毫无压力；
4. **性能达标**：合理索引下 10 万行筛选 < 100ms；
5. **生态成熟**：Go 驱动完善（modernc 纯 Go / mattn CGO），工具链丰富；
6. **事务可靠**：ACID 完整，WAL 模式支持并发读 + 单写，适合单用户场景。

**驱动选择**：`modernc.org/sqlite`（纯 Go，CGO_ENABLED=0，跨平台编译最省心）。

### 1.3 启用配置

```sql
PRAGMA journal_mode = WAL;       -- 并发读写
PRAGMA synchronous = NORMAL;     -- 性能与安全平衡
PRAGMA foreign_keys = ON;        -- 外键约束
PRAGMA cache_size = -65536;      -- 64MB 缓存
PRAGMA temp_store = MEMORY;      -- 临时表入内存
PRAGMA mmap_size = 268435456;    -- 256MB 内存映射
```

## 2. 表结构设计

### 2.1 错题主表 `wrong_questions`

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `id` | TEXT | PK | UUID |
| `subject` | TEXT | NOT NULL | 学科：math/english/... |
| `grade` | INTEGER | NOT NULL | 年级 |
| `question_type` | TEXT | NOT NULL | choice/numeric/short/proof/application |
| `stem` | TEXT | NOT NULL | 题干（含 LaTeX） |
| `options` | TEXT | | JSON，选择题选项 |
| `figures` | TEXT | | JSON，图示描述数组 |
| `student_answer` | TEXT | | 学生作答原文 |
| `correct_answer` | TEXT | | 正确答案 |
| `solution` | TEXT | | 参考解答 |
| `difficulty` | TEXT | | basic/standard/advanced |
| `source` | TEXT | | 来源：photo/manual/import/ai_generate |
| `original_image_path` | TEXT | | 原图相对路径（若保留） |
| `status` | TEXT | NOT NULL DEFAULT 'confirmed' | pending_analysis/confirmed/training/mastered/deleted |
| `error_categories` | TEXT | | JSON 数组，错因一级分类 |
| `root_cause` | TEXT | | AI 错因原文 |
| `specific_mistake` | TEXT | | 具体错误描述 |
| `suggestion` | TEXT | | 复习建议 |
| `ai_confidence` | REAL | | AI 置信度 |
| `ai_provider` | TEXT | | 生成该分析的 provider |
| `ai_model` | TEXT | | 生成该分析的模型 |
| `created_at` | INTEGER | NOT NULL | Unix 时间戳（毫秒） |
| `updated_at` | INTEGER | NOT NULL | |
| `deleted_at` | INTEGER | | 软删除时间 |
| `review_due_at` | INTEGER | | 下次复习时间（后续 SRS） |

**索引**：
- `idx_wq_subject_grade` (subject, grade)
- `idx_wq_status_created` (status, created_at DESC)
- `idx_wq_created` (created_at DESC)
- `idx_wq_difficulty` (difficulty)
- FTS5 虚拟表 `wrong_questions_fts` 建于 (stem, solution, correct_answer) 支持全文搜索

### 2.2 错题-知识点关联 `question_topics`

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `id` | INTEGER | PK AUTOINCREMENT | |
| `question_id` | TEXT | NOT NULL | FK→wrong_questions.id（ON DELETE CASCADE） |
| `topic_id` | TEXT | NOT NULL | 知识点 id（如 cnm_221） |
| `relation` | TEXT | NOT NULL DEFAULT 'target' | target（目标知识点）/ gap（未掌握）/ prereq_gap（先修薄弱） |
| `is_confirmed` | INTEGER | NOT NULL DEFAULT 1 | 用户是否确认（AI 候选未确认为 0） |
| `created_at` | INTEGER | NOT NULL | |

**索引**：`idx_qt_question` (question_id)、`idx_qt_topic` (topic_id)、UNIQUE(question_id, topic_id, relation)

### 2.3 知识点表 `kg_topics`

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `topic_id` | TEXT | PK | 如 cnm_221 |
| `subject` | TEXT | NOT NULL | |
| `name` | TEXT | NOT NULL | |
| `domain` | TEXT | | 领域 |
| `grade` | INTEGER | NOT NULL | |
| `semester` | TEXT | | 上/下/全 |
| `chapter` | TEXT | | 章节 |
| `topic_type` | TEXT | | conceptual/... |
| `description` | TEXT | | |
| `mastery_criteria` | TEXT | | JSON |
| `standards` | TEXT | | JSON 课标映射 |
| `root_reason` | TEXT | | |
| `math_links` | TEXT | | JSON，跨学科链接 |
| `edition_mappings` | TEXT | | JSON |
| `is_custom` | INTEGER | NOT NULL DEFAULT 0 | 用户自定义节点 |
| `kg_version` | TEXT | NOT NULL | 导入版本号 |
| `imported_at` | INTEGER | NOT NULL | |

**索引**：`idx_kgt_subject_grade` (subject, grade)、`idx_kgt_name` (name)

### 2.4 先修边表 `kg_dependencies`

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `id` | INTEGER | PK AUTOINCREMENT | |
| `topic_id` | TEXT | NOT NULL | 依赖方 |
| `prerequisite_id` | TEXT | NOT NULL | 被依赖方 |
| `strength` | TEXT | NOT NULL | hard/soft |
| `reason` | TEXT | | |
| `kg_version` | TEXT | NOT NULL | |
| UNIQUE | | (topic_id, prerequisite_id) | |

**索引**：`idx_kgd_topic` (topic_id)、`idx_kgd_prereq` (prerequisite_id)

### 2.5 知识图谱题库 `kg_questions`

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `question_id` | TEXT | PK | 如 cnm_221_q1 |
| `topic_id` | TEXT | NOT NULL | FK 逻辑外键 |
| `question_type` | TEXT | NOT NULL | |
| `difficulty` | TEXT | NOT NULL | |
| `stem` | TEXT | NOT NULL | |
| `answer` | TEXT | NOT NULL | |
| `verify_expr` | TEXT | | |
| `options` | TEXT | | JSON |
| `figure_svg` | TEXT | | |
| `is_percent` | INTEGER | DEFAULT 0 | |
| `kg_version` | TEXT | NOT NULL | |

**索引**：`idx_kgq_topic` (topic_id)

### 2.6 课标表 `kg_standards`

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `standard_id` | TEXT | PK | 如 cms-2022:4.NA.01 |
| `subject` | TEXT | NOT NULL | |
| `stage` | TEXT | | 学段 |
| `content` | TEXT | NOT NULL | 条目正文 |
| `verbatim` | INTEGER | DEFAULT 0 | |
| `page_or_ref` | TEXT | | |
| `kg_version` | TEXT | NOT NULL | |

### 2.7 训练题表 `training_questions`

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `id` | TEXT | PK | UUID |
| `source_question_id` | TEXT | | 关联的原错题 id |
| `source_topic_id` | TEXT | | 或关联的知识点（看板出题） |
| `stem` | TEXT | NOT NULL | |
| `options` | TEXT | | JSON |
| `answer` | TEXT | NOT NULL | |
| `solution` | TEXT | | |
| `difficulty` | TEXT | | |
| `topic_ids` | TEXT | | JSON 数组 |
| `rationale` | TEXT | | 训练意图 |
| `ai_provider` | TEXT | | |
| `ai_model` | TEXT | | |
| `feedback` | TEXT | | good/bad/report |
| `created_at` | INTEGER | NOT NULL | |

### 2.8 训练记录表 `training_records`

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `id` | INTEGER | PK AUTOINCREMENT | |
| `training_question_id` | TEXT | NOT NULL | FK→training_questions.id |
| `wrong_question_id` | TEXT | | 关联原错题 |
| `user_answer` | TEXT | | |
| `is_correct` | INTEGER | | -1 错/0 部分/1 对（自评或自动判） |
| `judge_method` | TEXT | | auto/self |
| `duration_ms` | INTEGER | | 作答耗时 |
| `created_at` | INTEGER | NOT NULL | |

**索引**：`idx_tr_tq` (training_question_id)、`idx_tr_wq` (wrong_question_id)

### 2.9 错题标签 `question_tags` / 标签字典 `tags`

- `tags(id PK, name, color, is_builtin, created_at)`
- `question_tags(id PK, question_id FK, tag_id FK, created_at)`，UNIQUE(question_id, tag_id)

### 2.10 AI 调用日志 `ai_calls`

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `id` | INTEGER | PK AUTOINCREMENT | |
| `task_type` | TEXT | NOT NULL | extract/diagnose/generate/explain |
| `provider` | TEXT | NOT NULL | cloud/local-cli |
| `model` | TEXT | | |
| `status` | TEXT | NOT NULL | success/failed/timeout |
| `duration_ms` | INTEGER | | |
| `prompt_tokens` | INTEGER | | |
| `completion_tokens` | INTEGER | | |
| `error` | TEXT | | |
| `related_question_id` | TEXT | | |
| `request_hash` | TEXT | | 用于去重/缓存 |
| `created_at` | INTEGER | NOT NULL | |

**索引**：`idx_aic_created` (created_at DESC)、`idx_aic_task` (task_type, created_at DESC)

### 2.11 知识图谱导入记录 `kg_imports`

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `id` | INTEGER | PK AUTOINCREMENT | |
| `subject` | TEXT | NOT NULL | |
| `source` | TEXT | NOT NULL | builtin/user-file |
| `version` | TEXT | NOT NULL | |
| `topic_count` | INTEGER | | |
| `edge_count` | INTEGER | | |
| `question_count` | INTEGER | | |
| `checksum` | TEXT | | |
| `imported_at` | INTEGER | NOT NULL | |

### 2.12 系统配置 `app_config`

KV 表，存非敏感配置；敏感配置（API Key）存 config.yaml 加密。

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `key` | TEXT | PK | |
| `value` | TEXT | NOT NULL | JSON |
| `updated_at` | INTEGER | NOT NULL | |

键示例：`ai_mode`、`last_backup_at`、`ui_theme`、`selected_subject`、`kg_version_math`。

### 2.13 诊断题库 `diagnose_questions`（迁移 0005）

AI 生成的知识图谱诊断题，入库复用（诊断选题 L1 层，优先随机选用）。

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `id` | TEXT | PK | `dq_` 前缀 |
| `topic_ids` | TEXT | NOT NULL | 关联知识点 id（JSON 数组，支持组合题） |
| `subject` | TEXT | NOT NULL | 默认 math |
| `grade` | INTEGER | | |
| `question_type` | TEXT | NOT NULL | choice / numeric / short |
| `difficulty` | TEXT | | basic / standard / advanced / challenge |
| `stem` | TEXT | NOT NULL | |
| `options` | TEXT | | 选择题选项 JSON `[{key,text}]` |
| `answer` | TEXT | NOT NULL | |
| `solution` | TEXT | | |
| `ai_provider` / `ai_model` | TEXT | | 来源标记 |
| `created_at` | INTEGER | NOT NULL | 毫秒 |

题库更新（`bank/refresh`）为**事务替换**：删旧题 + 插新题原子提交，生成失败保留旧题。

### 2.14 诊断报告存档 `diagnose_reports`（迁移 0006）

诊断完成即按时间存档（幂等，`INSERT OR IGNORE`）；会话过期或服务重启后回看走本表。

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| `id` | TEXT | PK | 诊断会话 id（一次诊断一份报告） |
| `subject` / `grade` | TEXT / INTEGER | NOT NULL | |
| `total` / `mastered` / `weak` | INTEGER | NOT NULL | 知识点数 / 掌握 / 薄弱 |
| `correct` / `answered` | INTEGER | NOT NULL | 总答对 / 总答题数 |
| `duration_ms` | INTEGER | NOT NULL | 作答总耗时 |
| `report_json` | TEXT | NOT NULL | 完整报告（含逐题明细） |
| `created_at` / `finished_at` | INTEGER | NOT NULL | 开始 / 完成时间（毫秒） |

索引：`idx_dgr_finished (finished_at DESC)`——历史列表倒序查询。

## 3. 容量估算（10 万错题）

| 表 | 行数估算 | 单行均大小 | 总大小 |
| --- | --- | --- | --- |
| wrong_questions | 100,000 | ~2 KB（含题干/解答/JSON） | ~200 MB |
| question_topics | 250,000（平均 2.5 点/题） | ~50 B | ~12 MB |
| training_questions | 300,000（每错题 3 变式） | ~1.5 KB | ~450 MB |
| training_records | 300,000 | ~80 B | ~24 MB |
| kg_topics（全学科） | ~2,600 | ~1 KB | ~2.6 MB |
| kg_dependencies | ~3,000 | ~60 B | ~180 KB |
| kg_questions（全学科） | ~12,000 | ~800 B | ~10 MB |
| ai_calls | ~400,000 | ~120 B | ~48 MB |
| question_tags | ~200,000 | ~40 B | ~8 MB |
| **合计** | — | — | **~750 MB** |

结论：10 万错题规模下数据库文件约 750MB–1GB，完全在 SQLite 舒适区。即使到 50 万错题也仅约 4–5GB，单文件仍可管理。

## 4. 全文搜索

使用 SQLite FTS5 虚拟表，避免引入额外搜索引擎：

```sql
CREATE VIRTUAL TABLE wrong_questions_fts USING fts5(
    stem, solution, correct_answer, tags_text,
    content='wrong_questions', content_rowid='rowid',
    tokenize='unicode61 remove_diacritics 2'
);
-- 通过触发器同步主表与 FTS 表
```

中文分词：FTS5 的 `unicode61` 对中文按字符切分（字符级），搜索可命中；如需更精准的词级分词，可集成 `simple` 分词器或自研 jieba 预处理后入库（V2 优化）。

## 5. 索引策略补充

- 时间倒序列表：`(status, created_at DESC)` 复合索引覆盖最常见查询；
- 知识点错题热度：`question_topics(topic_id)` + 对 `wrong_questions.status` 过滤；
- 避免在 JSON 字段上建索引；JSON 内查询通过应用层解析或提取关键列；
- 定期 `ANALYZE` 更新统计信息，优化查询计划。

## 6. 数据库迁移

- 采用 SQL 迁移脚本（`migrations/0001_init.sql`、`0002_add_xxx.sql` ...）；
- 启动时按序执行未应用的迁移，记录到 `schema_migrations(version, applied_at)`；
- 迁移在事务内执行，失败全回滚。

## 7. 备份与恢复

### 7.1 备份策略

- **在线备份**：使用 `PRAGMA wal_checkpoint(TRUNCATE)` + SQLite Online Backup API（`backup` 包），不停服复制 DB 文件；
- **自动备份**：按配置每日/每周生成 `.ctb`（zip 含 db + kg 快照 + 配置脱敏）；
- **保留策略**：默认保留最近 7 份日备份 + 4 份周备份；
- **加密**：可选用户主密码 AES-256 加密备份包。

### 7.2 恢复策略

- 校验 zip 完整性与 db schema 版本；
- 预览内容（错题数、时间范围、图谱版本）；
- 选择"覆盖"或"合并"（按 question_id 去重）；
- 恢复后执行未应用的迁移（若备份版本较旧）。

## 8. 数据一致性

- 外键 `ON DELETE CASCADE`：错题删除时级联删除关联的 question_topics、training_records；
- 事务包裹多表写入（如录入错题 + 关联知识点 + 写 AI 日志）；
- 知识图谱导入用事务，失败全回滚；
- 软删除：`wrong_questions.deleted_at` 非空表示已删，30 天后由清理任务物理删除。

## 9. 跨平台文件路径

| 平台 | 数据目录 |
| --- | --- |
| macOS | `~/Library/Application Support/cuotiben/`（或 `~/.cuotiben/` 简化） |
| Linux | `$XDG_DATA_HOME/cuotiben/` 或 `~/.local/share/cuotiben/` |
| Windows | `%APPDATA%\cuotiben\` |

应用内用 `os.UserConfigDir()` + `/cuotiben` 统一抽象，跨平台一致。
