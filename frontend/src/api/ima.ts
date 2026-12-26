import axios from 'axios'

const http = axios.create({ baseURL: '/api/v1', timeout: 30000 })

// IMA 配置（api_key 为脱敏值；保存时留空表示沿用已保存的 Key）
export interface ImaConfig {
  client_id: string
  api_key: string
  knowledge_base_id: string
  note_folder: string
  configured: boolean
}

export interface ImaKnowledgeBase {
  id: string
  name: string
}

// 连通性测试结果：成功时附带可写入的知识库列表
export interface ImaTestResult {
  ok: boolean
  error?: string
  knowledge_bases?: ImaKnowledgeBase[]
}

export interface ImaSyncResult {
  direction: string
  summary: string
  items: number
  details?: string[]
}

export interface ImaSyncLog {
  id: number
  direction: string
  status: string
  summary: string
  error: string
  created_at: number
}

export interface ImaKnowledgeItem {
  id: string
  media_id: string
  title: string
  snippet: string
  keyword: string
  synced_at: number
}

export interface ImaStatus {
  knowledge_count: number
  knowledge: ImaKnowledgeItem[]
  logs: ImaSyncLog[]
}

export async function getImaConfig(): Promise<ImaConfig> {
  const { data } = await http.get<ImaConfig>('/ima/config')
  return data
}

export async function updateImaConfig(cfg: Partial<ImaConfig>): Promise<void> {
  await http.put('/ima/config', cfg)
}

export async function testIma(): Promise<ImaTestResult> {
  const { data } = await http.post<ImaTestResult>('/ima/test')
  return data
}

// 出站同步：错题本学习报告 → IMA 笔记
export async function syncImaOutbound(): Promise<ImaSyncResult> {
  const { data } = await http.post<ImaSyncResult>('/ima/sync/outbound', {}, { timeout: 120000 })
  return data
}

// 入站同步：按关键词（为空则自动取错题知识点）从 IMA 知识库拉取资料到本地缓存
export async function syncImaInbound(keywords: string[] = []): Promise<ImaSyncResult> {
  const { data } = await http.post<ImaSyncResult>(
    '/ima/sync/inbound',
    { keywords },
    { timeout: 120000 },
  )
  return data
}

export async function getImaStatus(): Promise<ImaStatus> {
  const { data } = await http.get<ImaStatus>('/ima/status')
  return data
}
