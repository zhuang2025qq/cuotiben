import axios from 'axios'

const http = axios.create({ baseURL: '/api/v1', timeout: 15000 })

// 用量汇总
export interface UsageSummary {
  calls: number
  success: number
  failed: number
  prompt_tokens: number
  completion_tokens: number
}

// 按任务类型汇总
export interface UsageByTask {
  task_type: string
  calls: number
  success: number
  prompt_tokens: number
  completion_tokens: number
  avg_duration_ms: number
}

// 按天汇总
export interface UsageDaily {
  date: string
  calls: number
  prompt_tokens: number
  completion_tokens: number
}

// 最近调用记录
export interface UsageCall {
  id: number
  task_type: string
  model: string
  status: string
  duration_ms: number
  prompt_tokens: number
  completion_tokens: number
  error: string
  created_at: number
}

export interface UsageReport {
  summary: UsageSummary
  by_task: UsageByTask[]
  daily: UsageDaily[]
  recent: UsageCall[]
}

// 查询 AI 用量报告（days 统计窗口，1-90 天）
export async function getUsageReport(days = 30): Promise<UsageReport> {
  const { data } = await http.get<UsageReport>('/ai/usage', { params: { days } })
  return data
}
