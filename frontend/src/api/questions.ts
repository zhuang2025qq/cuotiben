import axios from 'axios'

const http = axios.create({ baseURL: '/api/v1', timeout: 30000 })

// ---------- 类型 ----------

export interface TopicItem {
  topic_id: string
  name: string
  relation: string
}

export interface QuestionItem {
  id: string
  subject: string
  grade: number
  question_type: string
  stem: string
  difficulty: string
  status: string
  source: string
  has_image: boolean
  topics: TopicItem[]
  created_at: number
}

export interface QuestionDetail extends QuestionItem {
  options: Record<string, string> | null
  student_answer: string
  correct_answer: string
  solution: string
  original_image_path?: string
  // AI 归因结果
  error_categories?: string[]
  root_cause?: string
  specific_mistake?: string
  suggestion?: string
  ai_confidence?: number
}

export interface QuestionInput {
  subject: string
  grade: number
  question_type: string
  stem: string
  options: Record<string, string>
  student_answer: string
  correct_answer: string
  solution: string
  difficulty: string
  candidate_topics: string[]
  source: string
  keep_image: boolean
  upload_name: string
}

export interface ListParams {
  subject?: string
  grade?: number
  question_type?: string
  difficulty?: string
  status?: string
  keyword?: string
  topic_id?: string
  page: number
  page_size: number
}

export interface ListResult {
  items: QuestionItem[]
  total: number
  page: number
  page_size: number
}

// ---------- 接口 ----------

export async function uploadQuestion(file: Blob, subject = 'math', grade = 7): Promise<string> {
  const form = new FormData()
  form.append('image', file, 'photo.jpg')
  form.append('subject', subject)
  form.append('grade', String(grade))
  const { data } = await http.post<{ task_id: string }>('/questions/upload', form, {
    headers: { 'Content-Type': 'multipart/form-data' },
    timeout: 60000,
  })
  return data.task_id
}

export async function listQuestions(params: ListParams): Promise<ListResult> {
  const { data } = await http.get<ListResult>('/questions', { params })
  return data
}

export async function getQuestion(id: string): Promise<QuestionDetail> {
  const { data } = await http.get<QuestionDetail>(`/questions/${id}`)
  return data
}

export async function createQuestion(input: QuestionInput): Promise<QuestionDetail> {
  const { data } = await http.post<QuestionDetail>('/questions', input)
  return data
}

export async function updateQuestion(id: string, input: QuestionInput): Promise<QuestionDetail> {
  const { data } = await http.put<QuestionDetail>(`/questions/${id}`, input)
  return data
}

export async function deleteQuestion(id: string): Promise<void> {
  await http.delete(`/questions/${id}`)
}

// ---------- 通用 ----------

export const QUESTION_TYPES: Record<string, string> = {
  choice: '选择题',
  numeric: '填空题',
  short: '简答题',
  proof: '证明题',
  application: '应用题',
}

export const DIFFICULTIES: Record<string, string> = {
  basic: '基础',
  standard: '中等',
  advanced: '较难',
}

export const STATUSES: Record<string, string> = {
  pending_analysis: '待分析',
  confirmed: '已确认',
  training: '训练中',
  mastered: '已掌握',
}

export const SUBJECTS: Record<string, string> = { math: '数学', english: '英语' }

export function formatTime(ts: number): string {
  const d = new Date(ts)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}
