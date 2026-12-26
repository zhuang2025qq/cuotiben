<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import Mascot from '../components/Mascot.vue'
import {
  getImaConfig,
  getImaStatus,
  syncImaInbound,
  syncImaOutbound,
  testIma,
  updateImaConfig,
  type ImaKnowledgeBase,
  type ImaStatus,
  type ImaSyncResult,
} from '../api/ima'

const loading = ref(true)
const saving = ref(false)
const testing = ref(false)
const syncingIn = ref(false)
const syncingOut = ref(false)

const configured = ref(false)
const savedKeyMasked = ref('')
const kbs = ref<ImaKnowledgeBase[]>([])
const status = ref<ImaStatus | null>(null)
const lastResult = ref<ImaSyncResult | null>(null)
const inKeywords = ref('')

const form = reactive({
  client_id: '',
  api_key: '',
  knowledge_base_id: '',
  note_folder: '错题本',
})

const knowledge = computed(() => status.value?.knowledge || [])
const logs = computed(() => status.value?.logs || [])

function errMsg(e: unknown): string {
  const err = e as { response?: { data?: { message?: string } }; message?: string }
  return err.response?.data?.message || err.message || '未知错误'
}

function fmtTime(ms: number): string {
  return new Date(ms).toLocaleString('zh-CN', { hour12: false })
}

async function refreshStatus(): Promise<void> {
  try {
    status.value = await getImaStatus()
  } catch (e) {
    ElMessage.error('加载同步状态失败: ' + errMsg(e))
  }
}

async function load(): Promise<void> {
  loading.value = true
  try {
    const cfg = await getImaConfig()
    form.client_id = cfg.client_id || ''
    form.api_key = ''
    form.knowledge_base_id = cfg.knowledge_base_id || ''
    form.note_folder = cfg.note_folder || '错题本'
    configured.value = cfg.configured
    savedKeyMasked.value = cfg.api_key
  } catch (e) {
    ElMessage.error('读取 IMA 配置失败: ' + errMsg(e))
  } finally {
    loading.value = false
  }
  await refreshStatus()
}

async function save(): Promise<void> {
  if (!form.client_id.trim()) {
    ElMessage.warning('请填写 Client ID')
    return
  }
  saving.value = true
  try {
    await updateImaConfig({
      client_id: form.client_id.trim(),
      api_key: form.api_key.trim(),
      knowledge_base_id: form.knowledge_base_id.trim(),
      note_folder: form.note_folder.trim() || '错题本',
    })
    ElMessage.success('IMA 配置已保存')
    await load()
  } catch (e) {
    ElMessage.error('保存失败: ' + errMsg(e))
  } finally {
    saving.value = false
  }
}

async function test(): Promise<void> {
  testing.value = true
  try {
    const res = await testIma()
    if (res.ok) {
      kbs.value = res.knowledge_bases || []
      ElMessage.success(`连接成功，可写入 ${kbs.value.length} 个知识库`)
    } else {
      ElMessage.error('连通失败: ' + (res.error || '未知错误'))
    }
  } catch (e) {
    ElMessage.error('连通失败: ' + errMsg(e))
  } finally {
    testing.value = false
  }
}

async function pushOutbound(): Promise<void> {
  syncingOut.value = true
  try {
    const res = await syncImaOutbound()
    lastResult.value = res
    ElMessage.success(res.summary)
    await refreshStatus()
  } catch (e) {
    ElMessage.error('推送失败: ' + errMsg(e))
  } finally {
    syncingOut.value = false
  }
}

async function pullInbound(): Promise<void> {
  syncingIn.value = true
  try {
    const kws = inKeywords.value
      .split(/[,，、\s]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    const res = await syncImaInbound(kws)
    lastResult.value = res
    ElMessage.success(res.summary)
    await refreshStatus()
  } catch (e) {
    ElMessage.error('拉取失败: ' + errMsg(e))
  } finally {
    syncingIn.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="ima" v-loading="loading">
    <div class="hero">
      <Mascot :size="76" mood="happy" />
      <div class="hero-text">
        <h2>☁️ 云资料库 · IMA</h2>
        <p>
          把腾讯 IMA 当作云端资料库：<b>拉取资料</b>（教材 / 课标 / 讲解等）到本地，供「问老师」「错因诊断」自动参考；
          <b>推送错题总结</b>把各学科学习报告写入 IMA 笔记，在手机 / 电脑的 IMA 客户端随时查看。
        </p>
      </div>
    </div>

    <div class="section">
      <h3>1. 连接配置</h3>
      <p class="tip">
        凭证在
        <a href="https://ima.qq.com/agent-interface" target="_blank" rel="noopener">ima.qq.com/agent-interface</a>
        申请（Client ID + API Key，只显示一次请及时保存）；密钥仅保存在本机 config.yaml。
      </p>
      <el-form label-position="top" class="form" v-if="!loading">
        <div class="row">
          <el-form-item label="Client ID">
            <el-input v-model="form.client_id" placeholder="IMA 开放接口 Client ID" />
          </el-form-item>
          <el-form-item :label="configured ? `API Key（已保存 ${savedKeyMasked}，留空沿用）` : 'API Key'">
            <el-input v-model="form.api_key" type="password" show-password placeholder="IMA 开放接口 API Key" />
          </el-form-item>
        </div>
        <el-form-item label="资料知识库（入站拉取用）">
          <el-select
            v-model="form.knowledge_base_id"
            filterable
            allow-create
            default-first-option
            placeholder="先点「测试连通」刷新可选知识库，或直接粘贴知识库 ID"
            style="width: 100%"
          >
            <el-option v-for="kb in kbs" :key="kb.id" :label="kb.name || kb.id" :value="kb.id" />
            <el-option
              v-if="form.knowledge_base_id && !kbs.some((kb) => kb.id === form.knowledge_base_id)"
              :label="form.knowledge_base_id"
              :value="form.knowledge_base_id"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="笔记本名称（出站笔记写入）">
          <el-input v-model="form.note_folder" placeholder="错题本" />
        </el-form-item>
        <div class="actions">
          <el-button type="primary" :loading="saving" @click="save">保存配置</el-button>
          <el-button :loading="testing" @click="test">测试连通 / 刷新知识库</el-button>
        </div>
      </el-form>
    </div>

    <div class="section">
      <h3>2. 双向同步</h3>
      <div class="sync-grid">
        <div class="sync-card">
          <h4>📥 拉取资料（IMA → 本地）</h4>
          <p>按错题涉及的知识点在资料知识库中搜索，缓存到本地；「问老师」与「错因诊断」会自动引用命中的资料片段。</p>
          <el-input
            v-model="inKeywords"
            placeholder="补充关键词，逗号分隔（留空 = 自动取错题知识点）"
            clearable
            size="small"
          />
          <el-button type="primary" :loading="syncingIn" :disabled="!configured" class="sync-btn" @click="pullInbound">
            拉取资料
          </el-button>
        </div>
        <div class="sync-card">
          <h4>📤 推送错题总结（本地 → IMA）</h4>
          <p>按学科生成错题本学习报告（错题概况、薄弱知识点、错题清单），写入 IMA 笔记；首次新建，之后追加最新快照。</p>
          <div class="sync-spacer"></div>
          <el-button type="primary" :loading="syncingOut" :disabled="!configured" class="sync-btn" @click="pushOutbound">
            推送到 IMA
          </el-button>
        </div>
      </div>
      <el-alert v-if="lastResult" type="success" :closable="false" class="result">
        <template #title>{{ lastResult.summary }}</template>
        <ul v-if="lastResult.details?.length" class="result-details">
          <li v-for="(d, i) in lastResult.details" :key="i">{{ d }}</li>
        </ul>
      </el-alert>
    </div>

    <div class="section">
      <h3>3. 已缓存的参考资料 <span class="count">{{ status?.knowledge_count ?? 0 }}</span></h3>
      <el-table v-if="knowledge.length" :data="knowledge" size="small">
        <el-table-column prop="title" label="资料标题" min-width="170" show-overflow-tooltip />
        <el-table-column label="片段" min-width="260" show-overflow-tooltip>
          <template #default="{ row }">{{ row.snippet || '（无摘要）' }}</template>
        </el-table-column>
        <el-table-column label="命中知识点" width="130">
          <template #default="{ row }">
            <el-tag size="small">{{ row.keyword }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="同步时间" width="150">
          <template #default="{ row }">{{ fmtTime(row.synced_at) }}</template>
        </el-table-column>
      </el-table>
      <el-empty v-else description="还没有缓存的资料，完成配置后点击「拉取资料」" :image-size="70" />
    </div>

    <div class="section" v-if="logs.length">
      <h3>同步历史</h3>
      <el-table :data="logs" size="small">
        <el-table-column label="时间" width="150">
          <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="方向" width="90">
          <template #default="{ row }">
            {{ row.direction === 'outbound' ? '推送' : '拉取' }}
          </template>
        </el-table-column>
        <el-table-column label="状态" width="80">
          <template #default="{ row }">
            <el-tag :type="row.status === 'success' ? 'success' : 'danger'" size="small">
              {{ row.status === 'success' ? '成功' : '失败' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="summary" label="摘要" min-width="220" show-overflow-tooltip />
        <el-table-column prop="error" label="错误" min-width="160" show-overflow-tooltip />
      </el-table>
    </div>
  </div>
</template>

<style scoped>
.ima {
  max-width: 1000px;
  margin: 0 auto;
  padding: 0 16px 32px;
}
.hero {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 18px 20px;
  border-radius: 18px;
  background: linear-gradient(120deg, #eaf4ff, #f3fbf6 60%, #fff9e8);
  border: 1.5px solid #dbeafc;
  margin-bottom: 18px;
}
.hero-text h2 {
  margin: 0 0 6px;
  font-size: 20px;
  color: #2c5a8c;
}
.hero-text p {
  margin: 0;
  font-size: 14px;
  line-height: 1.7;
  color: #4a5a70;
}
.section {
  background: #fff;
  border: 1.5px solid #e6eef8;
  border-radius: 16px;
  padding: 16px 18px;
  margin-bottom: 16px;
  box-shadow: 0 4px 16px rgba(77, 157, 248, 0.06);
}
.section h3 {
  margin: 0 0 10px;
  font-size: 16px;
  color: #2c5a8c;
}
.section h3 .count {
  display: inline-block;
  margin-left: 6px;
  padding: 0 9px;
  border-radius: 999px;
  background: #e8f3ff;
  color: #4d9df8;
  font-size: 12px;
  line-height: 20px;
}
.tip {
  margin: 0 0 12px;
  font-size: 13px;
  color: #7a869a;
}
.tip a {
  color: #4d9df8;
}
.row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 16px;
}
.actions {
  display: flex;
  gap: 10px;
}
.sync-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 14px;
}
.sync-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 14px;
  border-radius: 14px;
  background: #f7fbff;
  border: 1.5px dashed #cfe4fb;
}
.sync-card h4 {
  margin: 0;
  font-size: 15px;
  color: #2c5a8c;
}
.sync-card p {
  margin: 0;
  font-size: 13px;
  line-height: 1.6;
  color: #5c6b80;
  min-height: 62px;
}
.sync-spacer {
  flex: 1;
}
.sync-btn {
  align-self: flex-start;
  margin-top: 4px;
}
.result {
  margin-top: 12px;
  border-radius: 12px;
}
.result-details {
  margin: 6px 0 0;
  padding-left: 18px;
  font-size: 13px;
  line-height: 1.7;
}
@media (max-width: 720px) {
  .row,
  .sync-grid {
    grid-template-columns: 1fr;
  }
}
</style>
