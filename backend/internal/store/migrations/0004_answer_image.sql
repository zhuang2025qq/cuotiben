-- 0004_answer_image.sql · 训练作答支持拍照提交
-- 学生的书面解答拍照上传后，图片路径随作答记录保存。

ALTER TABLE training_records ADD COLUMN answer_image_path TEXT;
