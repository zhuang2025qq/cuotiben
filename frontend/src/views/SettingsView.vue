<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { getAIConfig, updateAIConfig, testAI, type AIConfig } from '../api/ai'

const loading = ref(true)
const saving = ref(false)
const testing = ref(false)
const testResult = ref<'ok' | 'fail' | null>(null)
const testError = ref('')

const form = reactive({
  base_url: 'https://api.openai.com/v1',
  api_key: '',
  model: 'gpt-4o',
  timeout_sec: 60,
  max_retries: 1,
})

const configured = ref(false)
const savedKeyMasked = ref('')

async function load(): Promise<void> {
  try {
    const cfg: AIConfig = await getAIConfig()
    form.base_url = cfg.base_url || form.base_url
    form.model = cfg.model || form.model
    form.timeout_sec = cfg.timeout_sec || 60
    form.max_retries = cfg.max_retries ?? 1
    configured.value = cfg.configured
    savedKeyMasked.value = cfg.api_key
  } finally {
    loading.value = false
  }
}

async function save(): Promise<void> {
  saving.value = true
  try {
    // api_key 留空表示沿用已保存的 Key
    await updateAIConfig({
      base_url: form.base_url,
      api_key: form.api_key || undefined as unknown as string,
      model: form.model,
      timeout_sec: form.timeout_sec,
      max_retries: form.max_retries,
    } as Partial<AIConfig>)
    configured.value = true
    form.api_key = ''
    ElMessage.success('AI 配置已保存')
    await load()
  } catch (e) {
    ElMessage.error('保存失败: ' + (e as Error).message)
  } finally {
    saving.value = false
  }
}

async function test(): Promise<void> {
  testing.value = true
  testResult.value = null
  try {
    const res = await testAI()
    testResult.value = res.ok ? 'ok' : 'fail'
    testError.value = res.error || ''
  } catch (e) {
    testResult.value = 'fail'
    testError.value = (e as Error).message
  } finally {
    testing.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="settings" v-loading="loading">
    <h2>AI 配置</h2>
    <p class="desc">
      使用 OpenAI 兼容的多模态服务（GPT-4o / Gemini / GLM-4V / DeepSeek-VL 等兼容端点均可）。
      本地 CodeFree-O CLI 模式将在 P4 阶段上线。
    </p>
    <el-alert type="info" :closable="false" class="notice" show-icon>
      错题图片将发送至所配置的服务进行 AI 分析，请确认你信任该服务。密钥仅保存在本机数据库。
    </el-alert>

    <el-form label-position="top" class="form" v-if="!loading">
      <el-form-item label="Base URL">
        <el-input v-model="form.base_url" placeholder="https://api.openai.com/v1" />
      </el-form-item>
      <el-form-item :label="configured ? `API Key（已保存 ${savedKeyMasked}，留空沿用）` : 'API Key'">
        <el-input v-model="form.api_key" type="password" show-password placeholder="sk-..." />
      </el-form-item>
      <el-form-item label="模型名（需支持图像输入）">
        <el-input v-model="form.model" placeholder="gpt-4o" />
      </el-form-item>
      <div class="row">
        <el-form-item label="超时（秒）">
          <el-input-number v-model="form.timeout_sec" :min="10" :max="300" />
        </el-form-item>
        <el-form-item label="失败重试次数">
          <el-input-number v-model="form.max_retries" :min="0" :max="5" />
        </el-form-item>
      </div>
      <div class="actions">
        <el-button type="primary" :loading="saving" @click="save">保存配置</el-button>
        <el-button :loading="testing" :disabled="!configured" @click="test">测试连通性</el-button>
      </div>
      <el-alert
        v-if="testResult === 'ok'"
        type="success"
        title="连通正常"
        :closable="false"
        class="test-result"
      />
      <el-alert
        v-else-if="testResult === 'fail'"
        type="error"
        :title="'连通失败: ' + testError"
        :closable="false"
        class="test-result"
      />
    </el-form>
  </div>
</template>

<style scoped>
.settings { max-width: 640px; margin: 0 auto; padding: 0 16px 48px; }
.desc { color: var(--el-text-color-secondary); margin-top: 0; }
.notice { margin-bottom: 18px; }
.form { margin-top: 12px; }
.row { display: flex; gap: 24px; }
.actions { display: flex; gap: 12px; margin-top: 6px; }
.test-result { margin-top: 16px; }
</style>
