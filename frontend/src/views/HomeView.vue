<script setup lang="ts">
import { reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useRouter } from 'vue-router'
import { useCamera } from '../composables/useCamera'
import { uploadQuestion, createQuestion, type QuestionInput } from '../api/questions'
import { pollTask } from '../api/tasks'
import QuestionForm from '../components/QuestionForm.vue'
import ImageCropper from '../components/ImageCropper.vue'

const router = useRouter()
const activeTab = ref('capture')

// ---------- 摄像头 ----------
const cam = useCamera()
const capturing = ref(false)
const starting = ref(false)

async function startCamera(): Promise<void> {
  if (starting.value) return
  starting.value = true
  try {
    await cam.start()
  } finally {
    starting.value = false
  }
}

/** 拍照 → 预览裁剪（确认后上传 AI 提取） */
async function shoot(): Promise<void> {
  capturing.value = true
  let blob: Blob | null = null
  try {
    blob = await cam.capture()
  } finally {
    capturing.value = false
  }
  if (!blob) {
    ElMessage.warning('拍照失败，请重试')
    return
  }
  // 拍完立即释放摄像头（即拍即释放），进入预览裁剪：框选题目区域可减少无关内容与 AI token
  cam.stop()
  previewBlob = blob
  previewUrl.value = URL.createObjectURL(blob)
}

// ---------- 拍照后预览裁剪 ----------
const previewUrl = ref('')
let previewBlob: Blob | null = null

function closePreview(): void {
  if (previewUrl.value) URL.revokeObjectURL(previewUrl.value)
  previewUrl.value = ''
  previewBlob = null
}

/** 确认裁剪：blob 为 null 表示全图识别 */
async function onCropConfirm(blob: Blob | null): Promise<void> {
  const target = blob ?? previewBlob
  closePreview()
  if (!target) return
  await submitExtract(target, 'photo')
}

/** 重拍：关闭预览重新打开摄像头 */
async function onCropCancel(): Promise<void> {
  closePreview()
  await startCamera()
}

// ---------- 上传 ----------
const fileInput = ref<HTMLInputElement | null>(null)

function pickFile(): void {
  fileInput.value?.click()
}

async function onFileChange(e: Event): Promise<void> {
  const files = (e.target as HTMLInputElement).files
  if (!files?.length) return
  const file = files[0]
  if (file.size > 10 * 1024 * 1024) {
    ElMessage.error('图片超过 10MB 上限')
    return
  }
  ;(e.target as HTMLInputElement).value = ''
  await submitExtract(file, 'photo')
}

// ---------- AI 提取流程 ----------
const extracting = ref(false)
const extractProgress = ref(0)
const extractError = ref('')
const draftReady = ref(false)
const draftConfidence = ref(0)
const taskId = ref('')

// 拍照/上传提取的学科（决定 AI 提取提示词与年级判断），手动录入可在表单里改
const captureSubject = ref<'math' | 'english'>(
  localStorage.getItem('capture.subject') === 'english' ? 'english' : 'math',
)
const SUBJECT_OPTIONS: { value: 'math' | 'english'; label: string }[] = [
  { value: 'math', label: '数学' },
  { value: 'english', label: '英语' },
]
function onCaptureSubjectChange(): void {
  localStorage.setItem('capture.subject', captureSubject.value)
}

const emptyInput = (): QuestionInput => ({
  subject: 'math',
  grade: 7,
  question_type: 'short',
  stem: '',
  options: {},
  student_answer: '',
  correct_answer: '',
  solution: '',
  difficulty: '',
  candidate_topics: [],
  source: 'manual',
  keep_image: false,
  upload_name: '',
})

const form = reactive<QuestionInput>(emptyInput())

async function submitExtract(file: Blob, source: string): Promise<void> {
  extracting.value = true
  extractProgress.value = 5
  extractError.value = ''
  draftReady.value = false
  try {
    taskId.value = await uploadQuestion(file, captureSubject.value)
    extractProgress.value = 15
    const task = await pollTask(taskId.value, (t) => {
      extractProgress.value = Math.max(15, t.progress - 5)
    })
    if (task.status === 'failed') {
      extractError.value = task.error || 'AI 提取失败'
      ElMessage.error(extractError.value)
      return
    }
    const draft = task.result?.draft
    if (!draft || !draft.stem) {
      extractError.value = 'AI 未能识别题目内容，请改用「手动录入」'
      ElMessage.warning(extractError.value)
      return
    }
    if (draft.multi_question) {
      ElMessage.warning('检测到图片包含多道题目，当前仅按第一题录入，其余请分别拍照')
    }
    Object.assign(form, emptyInput(), {
      subject: draft.subject || captureSubject.value,
      grade: draft.grade || 7,
      question_type: draft.question_type || 'short',
      stem: draft.stem,
      options: draft.question_type === 'choice' ? draft.options || { A: '', B: '', C: '', D: '' } : {},
      student_answer: draft.student_answer,
      correct_answer: draft.correct_answer,
      solution: draft.solution,
      difficulty: draft.difficulty,
      candidate_topics: draft.candidate_topics || [],
      source,
      upload_name: task.result?.upload_name || '',
    })
    draftConfidence.value = draft.confidence || 0
    draftReady.value = true
  } catch (e) {
    extractError.value = (e as Error).message || '提取失败'
    ElMessage.error(extractError.value)
  } finally {
    extracting.value = false
  }
}

// ---------- 入库 ----------
const saving = ref(false)

async function save(): Promise<void> {
  if (!form.stem.trim()) {
    ElMessage.warning('题干不能为空')
    return
  }
  saving.value = true
  try {
    const detail = await createQuestion({ ...form })
    ElMessage.success('已入库')
    resetForm()
    router.push(`/questions/${detail.id}`)
  } catch (e) {
    ElMessage.error('入库失败: ' + (e as Error).message)
  } finally {
    saving.value = false
  }
}

function resetForm(): void {
  Object.assign(form, emptyInput())
  draftReady.value = false
  extractError.value = ''
}

async function discardDraft(): Promise<void> {
  await ElMessageBox.confirm('放弃本次提取结果？临时图片将被清理。', '提示', { type: 'warning' })
  resetForm()
}
</script>

<template>
  <div class="home">
    <el-tabs v-model="activeTab" class="tabs">
      <!-- 拍照/上传录入 -->
      <el-tab-pane label="拍照 / 上传录入" name="capture">
        <div v-if="!extracting && !draftReady && !previewUrl" class="capture-area">
          <div class="subject-bar">
            <span>错题学科：</span>
            <el-radio-group v-model="captureSubject" @change="onCaptureSubjectChange">
              <el-radio-button v-for="s in SUBJECT_OPTIONS" :key="s.value" :value="s.value">{{ s.label }}</el-radio-button>
            </el-radio-group>
            <span class="muted">影响 AI 识别与知识点归因</span>
          </div>
          <el-card class="cam-card">
            <template #header>摄像头拍照（支持外接 USB 摄像头）</template>
            <div class="cam-body">
              <video
                :ref="cam.setVideoEl"
                autoplay
                playsinline
                muted
                class="cam-video"
                :class="{ off: !cam.streaming.value, mirrored: cam.mirrored.value }"
              ></video>
              <div v-if="!cam.streaming.value" class="cam-placeholder">
                <el-button type="primary" :loading="starting" @click="startCamera">打开摄像头</el-button>
              </div>
              <el-alert
                v-if="cam.error.value"
                :title="cam.error.value.message"
                type="warning"
                :closable="false"
                class="cam-error"
              />
            </div>
            <div class="cam-controls">
              <el-select
                v-if="cam.devices.value.length > 1"
                :model-value="cam.currentDeviceId.value"
                placeholder="选择摄像头"
                style="width: 260px"
                @change="(id: string) => cam.start(id)"
              >
                <el-option
                  v-for="d in cam.devices.value"
                  :key="d.deviceId"
                  :label="d.label || '摄像头'"
                  :value="d.deviceId"
                />
              </el-select>
              <el-tooltip content="画面左右翻转时点击修正（预览与照片同步生效，设置会被记住）" placement="top">
                <el-button :type="cam.mirrored.value ? 'primary' : 'default'" @click="cam.toggleMirror()">
                  {{ cam.mirrored.value ? '镜像：开' : '镜像：关' }}
                </el-button>
              </el-tooltip>
              <el-button type="primary" size="large" :disabled="!cam.streaming.value || capturing" :loading="capturing" @click="shoot">
                拍照
              </el-button>
              <el-button v-if="cam.streaming.value" @click="cam.stop()">关闭摄像头</el-button>
            </div>
          </el-card>

          <el-divider>或</el-divider>

          <div class="upload-row">
            <input ref="fileInput" type="file" accept="image/jpeg,image/png,image/webp,image/gif" hidden @change="onFileChange" />
            <el-button size="large" @click="pickFile">上传图片（jpg/png/webp，≤10MB）</el-button>
          </div>
        </div>

        <!-- 拍照后预览裁剪 -->
        <div v-if="previewUrl" class="crop-area">
          <ImageCropper :src="previewUrl" @confirm="onCropConfirm" @cancel="onCropCancel" />
        </div>

        <!-- 提取中 -->
        <div v-else-if="extracting" class="extracting">
          <el-progress type="circle" :percentage="extractProgress" />
          <p>AI 正在识别题目内容…（首次调用约需 10–30 秒）</p>
        </div>

        <!-- 提取失败 -->
        <el-result v-else-if="extractError && !draftReady" icon="warning" title="提取失败" :sub-title="extractError">
          <template #extra>
            <el-button type="primary" @click="activeTab = 'manual'">改用手动录入</el-button>
            <el-button @click="extractError = ''">返回重拍</el-button>
          </template>
        </el-result>

        <!-- 提取完成，确认入库 -->
        <div v-else-if="draftReady">
          <el-alert type="success" :closable="false" class="ok-banner" show-icon>
            AI 提取完成，请核对并修正以下内容后入库。
          </el-alert>
          <QuestionForm v-model="form" from-extract :confidence="draftConfidence" />
          <div class="actions">
            <el-button type="primary" size="large" :loading="saving" @click="save">确认入库</el-button>
            <el-button size="large" @click="discardDraft">放弃</el-button>
          </div>
        </div>
      </el-tab-pane>

      <!-- 手动录入 -->
      <el-tab-pane label="手动录入" name="manual">
        <QuestionForm v-model="form" />
        <div class="actions">
          <el-button type="primary" size="large" :loading="saving" @click="save">保存错题</el-button>
        </div>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<style scoped>
.home { max-width: 960px; margin: 0 auto; padding: 0 16px 40px; }
.subject-bar { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; }
.subject-bar .muted { color: var(--el-text-color-secondary); font-size: 13px; }
.cam-body { position: relative; background: #000; border-radius: 6px; overflow: hidden; min-height: 280px; display: flex; align-items: center; justify-content: center; }
.cam-video { width: 100%; max-height: 420px; object-fit: contain; }
.cam-video.off { display: none; }
.cam-video.mirrored { transform: scaleX(-1); }
.cam-placeholder { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; }
.cam-error { position: absolute; left: 12px; right: 12px; bottom: 12px; }
.cam-controls { display: flex; gap: 12px; margin-top: 14px; align-items: center; }
.upload-row { display: flex; justify-content: center; padding: 8px 0 24px; }
.crop-area { padding: 8px 0 24px; }
.extracting { display: flex; flex-direction: column; align-items: center; gap: 18px; padding: 48px 0; color: var(--el-text-color-secondary); }
.ok-banner { margin-bottom: 18px; }
.actions { display: flex; gap: 14px; margin: 18px 0 32px; }
</style>
