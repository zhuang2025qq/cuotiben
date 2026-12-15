import axios from 'axios'

const http = axios.create({ baseURL: '/api/v1', timeout: 15000 })

export interface Task {
  task_id: string
  type: string
  status: 'pending' | 'running' | 'succeeded' | 'failed' | 'cancelled'
  progress: number
  result?: TaskResult
  error?: string
  created_at: number
  updated_at: number
}

/** 任务结果联合结构：extract 返回 draft/upload_name；generate 返回 question_ids */
export interface TaskResult {
  draft?: {
    subject: string
    grade: number
    question_type: string
    stem: string
    options?: Record<string, string>
    student_answer: string
    correct_answer: string
    solution: string
    candidate_topics: string[]
    difficulty: string
    multi_question: boolean
    confidence: number
  }
  upload_name?: string
  question_ids?: string[]
  from_kg?: number
  from_ai?: number
}

export async function getTask(id: string): Promise<Task> {
  const { data } = await http.get<Task>(`/tasks/${id}`)
  return data
}

/** 轮询任务直到终态；onUpdate 每次状态变化回调 */
export function pollTask(
  id: string,
  onUpdate: (t: Task) => void,
  intervalMs = 800,
  maxWaitMs = 180000,
): Promise<Task> {
  return new Promise((resolve, reject) => {
    const start = Date.now()
    const timer = setInterval(async () => {
      try {
        const t = await getTask(id)
        onUpdate(t)
        if (t.status === 'succeeded' || t.status === 'failed' || t.status === 'cancelled') {
          clearInterval(timer)
          resolve(t)
        } else if (Date.now() - start > maxWaitMs) {
          clearInterval(timer)
          reject(new Error('任务超时'))
        }
      } catch (e) {
        clearInterval(timer)
        reject(e)
      }
    }, intervalMs)
  })
}
