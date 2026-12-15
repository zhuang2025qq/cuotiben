-- 0002_kg_solution.sql · kg_questions 补充参考解答列
-- 训练闭环需要题目解答对照；上游 questions.json 的 explanation 字段此前未落库。

ALTER TABLE kg_questions ADD COLUMN solution TEXT;
