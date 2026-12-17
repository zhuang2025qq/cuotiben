import axios from 'axios'
import type { TopicItem } from './questions'

const http = axios.create({ baseURL: '/api/v1', timeout: 30000 })

// ---------- 类型 ----------

export interface PaperItem {
  id: string
  order_index: number
  score: number
  question_type: string
  difficulty: string
  stem: string
  options?: Record<string, string>
  correct_answer: string
  solution?: string
  original_image_path?: string
  topics: TopicItem[]
}

export interface PaperDetail {
  id: string
  title: string
  subject: string
  grade: number
  created_at: number
  items: PaperItem[]
}

export interface PaperListItem {
  id: string
  title: string
  subject: string
  grade: number
  count: number
  created_at: number
}

export interface PaperCreateInput {
  title?: string
  subject?: string
  grade?: number
  question_ids?: string[]
  topic_id?: string
  difficulty?: string
  question_type?: string
  count?: number
}

export interface PaperAnswerInput {
  question_id: string
  correct: boolean
}

export interface PaperResultSummary {
  total: number
  correct_count: number
  mastered: string[]
}

// ---------- 接口 ----------

export async function createPaper(input: PaperCreateInput): Promise<PaperDetail> {
  const { data } = await http.post<PaperDetail>('/papers', input)
  return data
}

export async function listPapers(limit = 20): Promise<{ items: PaperListItem[]; total: number }> {
  const { data } = await http.get<{ items: PaperListItem[]; total: number }>('/papers', { params: { limit } })
  return data
}

export async function getPaper(id: string): Promise<PaperDetail> {
  const { data } = await http.get<PaperDetail>(`/papers/${id}`)
  return data
}

export async function deletePaper(id: string): Promise<void> {
  await http.delete(`/papers/${id}`)
}

export async function submitPaperResults(id: string, answers: PaperAnswerInput[]): Promise<PaperResultSummary> {
  const { data } = await http.post<PaperResultSummary>(`/papers/${id}/results`, { answers })
  return data
}
