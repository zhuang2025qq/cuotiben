import axios from 'axios'
import type { QuestionItem } from './questions'

const http = axios.create({ baseURL: '/api/v1', timeout: 30000 })

// ---------- 类型 ----------

export interface ReviewItem extends QuestionItem {
  review_stage: number // 当前轮次（0=初始 1=过1轮 2=过2轮）
  review_due_at: number // 到期时间戳（毫秒）
  review_correct: boolean | null // 最近一次复习是否答对
}

export interface ReviewAnswerResult {
  correct: boolean
  review_stage: number
  mastered: boolean
  review_due_at: number
  message: string
}

// ---------- 接口 ----------

export async function listDueReviews(params?: {
  subject?: string
  grade?: number
  limit?: number
}): Promise<{ items: ReviewItem[]; total: number }> {
  const { data } = await http.get<{ items: ReviewItem[]; total: number }>('/review/due', { params })
  return data
}

export async function answerReview(id: string, correct: boolean): Promise<ReviewAnswerResult> {
  const { data } = await http.post<ReviewAnswerResult>(`/review/${id}/answer`, { correct })
  return data
}
