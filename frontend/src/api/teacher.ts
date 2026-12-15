import axios from 'axios'

const http = axios.create({ baseURL: '/api/v1', timeout: 30000 })

// 答疑会话
export interface TeacherSession {
  id: string
  subject: string
  grade: number
  title: string
  question_id?: string
  topic_id?: string
  created_at: number
  updated_at: number
}

// 答疑消息（user 学生提问 / assistant 老师回复）
export interface TeacherMessage {
  id: string
  session_id: string
  role: 'user' | 'assistant'
  content: string
  created_at: number
}

// 创建答疑会话（可关联一道错题或一个知识点作为求助背景，二选一）
export async function createTeacherSession(payload: {
  subject?: string
  grade: number
  question_id?: string
  topic_id?: string
}): Promise<TeacherSession> {
  const { data } = await http.post<TeacherSession>('/teacher/sessions', payload)
  return data
}

// 答疑会话列表（最近更新在前）
export async function listTeacherSessions(limit = 50): Promise<TeacherSession[]> {
  const { data } = await http.get<{ items: TeacherSession[] }>('/teacher/sessions', {
    params: { limit },
  })
  return data.items
}

// 会话详情（含全部消息）
export async function getTeacherSession(
  id: string,
): Promise<{ session: TeacherSession; messages: TeacherMessage[] }> {
  const { data } = await http.get(`/teacher/sessions/${id}`)
  return data
}

// 学生提问，返回老师回复（同步等待 AI，最长约 150 秒——须大于后端 timeout_sec，
// 超时后后端仍会完成并保存回复，可轮询会话详情捞回）
export async function sendTeacherMessage(id: string, content: string): Promise<TeacherMessage> {
  const { data } = await http.post<TeacherMessage>(
    `/teacher/sessions/${id}/chat`,
    { content },
    { timeout: 150000 },
  )
  return data
}

// 删除答疑会话（软删除）
export async function deleteTeacherSession(id: string): Promise<void> {
  await http.delete(`/teacher/sessions/${id}`)
}
