import axios from 'axios'

const http = axios.create({ baseURL: '/api/v1', timeout: 30000 })

export interface TrainingQuestion {
  id: string
  source_type: string
  source_question_id?: string
  source_topic_id?: string
  from_kg: boolean
  question_type: string
  difficulty: string
  stem: string
  options?: Record<string, string>
  answer: string
  solution?: string
  rationale?: string
  topic_names?: string[]
  created_at: number
  answer_count: number
  last_correct?: boolean | null
  has_image: boolean
}

export interface TrainingRecord {
  id: number
  training_question_id: string
  wrong_question_id?: string
  user_answer: string
  answer_image_path?: string
  is_correct: boolean
  judge_method: string
  duration_ms: number
  created_at: number
}

export interface TrainingQuestionDetail extends TrainingQuestion {
  records: TrainingRecord[]
  source_question_stem?: string
  source_topic_name?: string
}

export interface AnswerResult {
  is_correct: boolean
  correct_answer: string
  solution?: string
  judge_method: string
  mastered: boolean
  suggestion: string
}

export interface GenerateTaskResult {
  question_ids: string[]
  from_kg: number
  from_ai: number
}

// 生成训练题（异步任务，返回 task_id）
export async function generateTraining(
  sourceType: 'question' | 'topic',
  sourceId: string,
  count = 3,
): Promise<string> {
  const { data } = await http.post<{ task_id: string }>('/training/generate', {
    source_type: sourceType,
    source_id: sourceId,
    count,
  })
  return data.task_id
}

// 训练题列表
export async function listTrainingQuestions(params: {
  source_question_id?: string
  source_topic_id?: string
  page?: number
  page_size?: number
}): Promise<{ items: TrainingQuestion[]; total: number }> {
  const { data } = await http.get('/training/questions', { params })
  return data
}

// 训练题详情
export async function getTrainingQuestion(id: string): Promise<TrainingQuestionDetail> {
  const { data } = await http.get(`/training/questions/${id}`)
  return data
}

// 提交作答
export async function answerTrainingQuestion(
  id: string,
  input: { user_answer: string; duration_ms: number; self_correct?: boolean; answer_image_path?: string },
): Promise<AnswerResult> {
  const { data } = await http.post(`/training/questions/${id}/answer`, input)
  return data
}

// 训练记录列表
export async function listTrainingRecords(page = 1): Promise<{ items: TrainingRecord[]; total: number }> {
  const { data } = await http.get('/training/records', { params: { page } })
  return data
}

// 上传作答图片（拍照/相册），返回可直接访问的路径
export async function uploadAnswerImage(file: Blob): Promise<string> {
  const form = new FormData()
  form.append('image', file, 'answer.jpg')
  const { data } = await http.post<{ name: string; path: string }>('/images/upload', form, {
    headers: { 'Content-Type': 'multipart/form-data' },
    timeout: 60000,
  })
  return data.path
}
