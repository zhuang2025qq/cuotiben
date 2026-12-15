import axios from 'axios'

const http = axios.create({ baseURL: '/api/v1', timeout: 30000 })

// 诊断计划项（可诊断的知识点）
export interface DiagnoseTopicPlan {
  topic_id: string
  name: string
  chapter?: string
  domain?: string
  semester?: string
}

// 诊断题（不含答案）
export interface DiagnoseQuestion {
  id: string
  question_type: string
  difficulty?: string
  stem: string
  figure_svg?: string
  options?: Record<string, string>
  from_ai?: boolean // AI 生成的知识图谱诊断题（已入库复用）
}

// 会话内单个知识点诊断状态（每知识点 3-5 题，逐题打平）
export interface DiagnoseItem {
  topic_id: string
  topic_name: string
  status: 'pending' | 'correct' | 'wrong'
  index: number // 知识点内题序（1-based）
  count: number // 该知识点总题数
  user_answer?: string
  duration_ms?: number
  question?: DiagnoseQuestion | null
}

export interface DiagnoseSession {
  id: string
  subject: string
  grade: number
  created_at: number
  current: number
  items: DiagnoseItem[]
}

export interface DiagnoseAnswerResult {
  is_correct: boolean
  correct_answer: string
  solution?: string
  judge_method: string
  current?: DiagnoseItem
  next?: DiagnoseQuestion
  done: boolean
}

export interface DiagnosePathNode {
  topic_id: string
  name: string
}

// 报告内单题明细
export interface DiagnoseReportQuestion {
  index: number
  stem: string
  figure_svg?: string
  status: 'correct' | 'wrong'
  user_answer?: string
  correct_answer: string
  solution?: string
  from_ai?: boolean
}

// 报告内知识点聚合（3-5 题判定掌握：过半答对为掌握）
export interface DiagnoseReportTopic {
  topic_id: string
  name: string
  status: 'mastered' | 'weak'
  correct: number
  total: number
  path?: DiagnosePathNode[]
  questions: DiagnoseReportQuestion[]
}

export interface DiagnoseReport {
  total: number
  mastered: number
  topics: DiagnoseReportTopic[]
  advice?: string
  // 存档信息（报告完成即按时间存档）
  id?: string
  subject?: string
  grade?: number
  duration_ms?: number
  created_at?: number
  finished_at?: number
}

// 历史诊断报告摘要（列表项）
export interface DiagnoseReportSummary {
  id: string
  subject: string
  grade: number
  total: number
  mastered: number
  weak: number
  correct: number
  answered: number
  duration_ms: number
  created_at: number
  finished_at: number
}

// 诊断计划：某年级学科可诊断的知识点清单
export async function getDiagnosePlan(grade: number, subject = 'math'): Promise<DiagnoseTopicPlan[]> {
  const { data } = await http.get<{ items: DiagnoseTopicPlan[] }>('/diagnose/plan', {
    params: { grade, subject },
  })
  return data.items
}

// 创建诊断会话（所选知识点含题库无题的缺口时，AI 组合生成综合诊断题，
// 每次最多 5 道并入库复用，可能耗时 30-90 秒）
export async function createDiagnoseSession(
  grade: number,
  topicIds: string[],
  subject = 'math',
): Promise<DiagnoseSession> {
  const { data } = await http.post<DiagnoseSession>(
    '/diagnose/sessions',
    { grade, topic_ids: topicIds, subject },
    { timeout: 120000 },
  )
  return data
}

// 查询会话
export async function getDiagnoseSession(id: string): Promise<DiagnoseSession> {
  const { data } = await http.get<DiagnoseSession>(`/diagnose/sessions/${id}`)
  return data
}

// 提交当前题作答
export async function answerDiagnose(
  id: string,
  payload: { user_answer: string; self_correct?: boolean; duration_ms: number },
): Promise<DiagnoseAnswerResult> {
  const { data } = await http.post<DiagnoseAnswerResult>(`/diagnose/sessions/${id}/answer`, payload)
  return data
}

// 诊断报告
export async function getDiagnoseReport(id: string): Promise<DiagnoseReport> {
  const { data } = await http.get<DiagnoseReport>(`/diagnose/sessions/${id}/report`)
  return data
}

// 历史诊断报告列表（按完成时间倒序）
export async function listDiagnoseReports(limit = 50): Promise<DiagnoseReportSummary[]> {
  const { data } = await http.get<{ items: DiagnoseReportSummary[] }>('/diagnose/reports', {
    params: { limit },
  })
  return data.items
}

// 题库更新任务状态（异步，前端轮询；生成失败的知识点保留旧题）
export interface DiagnoseBankRefreshJob {
  running: boolean
  subject: string
  grade: number
  total: number
  done: number
  failed: number
  current_topic?: string
  started_at: number
  finished_at?: number
  errors?: string[]
}

// 更新诊断题库：为知识点重新生成 AI 诊断题并替换旧题
// （topic_ids 传该年级学科全部知识点即为全量更新，慎用）
export async function startDiagnoseBankRefresh(payload: {
  subject: string
  grade: number
  topic_ids: string[]
  count?: number
}): Promise<DiagnoseBankRefreshJob> {
  const { data } = await http.post<DiagnoseBankRefreshJob>('/diagnose/bank/refresh', payload, {
    timeout: 60000,
  })
  return data
}

// 题库更新任务进度（无任务时返回 null）
export async function getDiagnoseBankRefreshStatus(): Promise<DiagnoseBankRefreshJob | null> {
  const { data } = await http.get<DiagnoseBankRefreshJob | null>('/diagnose/bank/refresh/status')
  return data
}
