import axios from 'axios'

const http = axios.create({ baseURL: '/api/v1', timeout: 90000 })

export interface AIConfig {
  base_url: string
  api_key: string
  model: string
  timeout_sec: number
  max_retries: number
  configured: boolean
}

export async function getAIConfig(): Promise<AIConfig> {
  const { data } = await http.get<AIConfig>('/ai/config')
  return data
}

export async function updateAIConfig(cfg: Partial<AIConfig>): Promise<void> {
  await http.put('/ai/config', cfg)
}

export async function testAI(): Promise<{ ok: boolean; error?: string }> {
  const { data } = await http.post<{ ok: boolean; error?: string }>('/ai/test')
  return data
}
