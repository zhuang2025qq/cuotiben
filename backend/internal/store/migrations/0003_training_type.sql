-- 0003_training_type.sql · training_questions 补充题型列
-- 判分逻辑依赖题型（choice 字母比对 / numeric 数值容差 / short 自评）。

ALTER TABLE training_questions ADD COLUMN question_type TEXT NOT NULL DEFAULT 'short';
