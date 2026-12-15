import axios from 'axios'

const http = axios.create({ baseURL: '/api/v1', timeout: 10000 })

export interface HealthResponse {
  status: string
  db: string
  kg: string
  ai: string
  version: string
}

export async function checkHealth(): Promise<HealthResponse> {
  const { data } = await http.get<HealthResponse>('/health')
  return data
}
