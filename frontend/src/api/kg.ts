import axios from 'axios'
import type { QuestionItem } from './questions'

const http = axios.create({ baseURL: '/api/v1', timeout: 30000 })

// 知识点节点
export interface KgTopic {
  topic_id: string
  subject: string
  name: string
  domain: string
  grade: number
  semester: string
  chapter: string
  topic_type: string
  description: string
  mastery_criteria?: string[]
  root_reason?: string
  is_custom: boolean
}

// 错题知识点关联（带名称）
export interface QuestionTopic {
  topic_id: string
  name: string
  relation: 'target' | 'gap' | 'prereq_gap'
}

export interface SubjectSummary {
  subject: string
  version: string
  topic_count: number
  edge_count: number
  question_count: number
  custom_count: number
  updated_at: number
}

export interface KgEdgeInfo {
  topic_id: string
  prerequisite_id: string
  strength: 'hard' | 'soft'
  reason: string
  topic_name: string
  topic_grade: number
}

export interface KgTopicDetail extends KgTopic {
  prereqs: KgEdgeInfo[]
  prereq_of: KgEdgeInfo[]
  question_count: number
  wrong_count: number
  standards_text: { id: string; stage: string; text: string; page_or_ref?: string }[]
}

export interface RootCause {
  topic_id: string
  name: string
  depth: number
  weight: number
  wrong_count: number
  path: { topic_id: string; name: string }[]
}

export interface WeaknessItem {
  topic_id: string
  name: string
  subject: string
  grade: number
  domain: string
  is_custom: boolean
  wrong_count: number
  gap_count: number
  last_wrong_at: number
}

// ---- 体系化知识图谱（领域 → 学期 → 单元 → 知识点）----

// 图谱体系叶子知识点
export interface KgMapTopic {
  topic_id: string
  name: string
  description?: string
  semester?: string
  question_count: number
}

// 课本单元（二级：领域之下的教学组织）
export interface KgMapChapter {
  name: string
  topics: KgMapTopic[]
}

// 学期分组
export interface KgMapSemester {
  name: string
  chapters: KgMapChapter[]
}

// 学科领域（一级：课标四大领域）
export interface KgMapDomain {
  name: string
  count: number
  semesters: KgMapSemester[]
}

// 体系化知识图谱：领域（学科逻辑）→ 学期 → 单元（课本组织）→ 知识点
export async function getKnowledgeMap(grade: number, subject = 'math'): Promise<KgMapDomain[]> {
  const { data } = await http.get<{ domains: KgMapDomain[] }>('/kg/map', {
    params: { grade, subject },
  })
  return data.domains
}

// 图谱学科概览
export async function getSubjects(): Promise<{ subjects: SubjectSummary[]; loaded: boolean; topics: number }> {
  const { data } = await http.get('/kg/subjects')
  return data
}

// 搜索知识点
export async function searchTopics(params: {
  keyword?: string
  subject?: string
  grade?: number
  page?: number
  page_size?: number
}): Promise<{ items: KgTopic[]; total: number }> {
  const { data } = await http.get('/kg/topics', { params })
  return data
}

// 知识点详情
export async function getTopicDetail(id: string): Promise<KgTopicDetail> {
  const { data } = await http.get(`/kg/topics/${id}`)
  return data
}

// 先修回溯
export async function backtraceTopics(topicIds: string[], depth = 3): Promise<{ roots: RootCause[] }> {
  const { data } = await http.get(`/kg/topics/${topicIds[0] || '-'}/backtrace`, {
    params: { topics: topicIds.join(','), depth },
  })
  return data
}

// 按错题回溯
export async function backtraceQuestion(questionId: string, depth = 3): Promise<{ roots: RootCause[] }> {
  const { data } = await http.get(`/kg/topics/-/backtrace`, {
    params: { question_id: questionId, depth },
  })
  return data
}

// 薄弱知识点看板
export async function getWeakness(): Promise<{ items: WeaknessItem[] }> {
  const { data } = await http.get('/kg/weakness')
  return data
}

// 重新导入内置图谱
export async function reimportKG(): Promise<{ results: unknown[]; topics: number }> {
  const { data } = await http.post('/kg/import')
  return data
}

// 触发 AI 错因分析
export async function analyzeQuestion(id: string): Promise<{ task_id: string; status: string }> {
  const { data } = await http.post(`/questions/${id}/analyze`)
  return data
}

// 类型重导出（列表页使用）
export type { QuestionItem }
