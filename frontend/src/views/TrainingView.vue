<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { useRoute, useRouter } from 'vue-router'
import {
  generateTraining,
  getTrainingQuestion,
  answerTrainingQuestion,
  uploadAnswerImage,
  listTrainingQuestions,
  type TrainingQuestion,
  type TrainingQuestionDetail,
  type AnswerResult,
} from '../api/training'
import { pollTask } from '../api/tasks'
import { DIFFICULTIES, QUESTION_TYPES } from '../api/questions'
import LatexText from '../components/LatexText.vue'
import Mascot from '../components/Mascot.vue'
import { useCamera } from '../composables/useCamera'

const route = useRoute()
const router = useRouter()

// ---------- 生成阶段 ----------
type Phase = 'generating' | 'picking' | 'answering' | 'done' | 'error'
const phase = ref<Phase>('generating')
const genProgress = ref(5)
const genStage = ref('正在准备训练题…')
const errorMsg = ref('')
const sourceQuestionId = ref((route.query.question_id as string) || '')
const sourceTopicId = ref((route.query.topic_id as string) || '')
const sourceTopicName = ref((route.query.topic_name as string) || '')
// 直入指定题目（点开某一道已有同类题）
const presetIds = ((route.query.question_ids as string) || '')
  .split(',')
  .map((s) => s.trim())
  .filter(Boolean)
// 选题列表（额度满/无新题时展示已生成的同类题）
const pickItems = ref<TrainingQuestion[]>([])
const pickLoading = ref(false)
const fromPicking = ref(false)

// ---------- 作答阶段 ----------
const questions = ref<TrainingQuestionDetail[]>([])
const current = ref(0)
const userAnswer = ref('')
const startTime = ref(0)
const answering = ref(false)
// 每题结果：question id → 判分结果
const results = ref<Record<string, AnswerResult>>({})
// 简答题自评展开态
const selfEvaluating = ref(false)

// ---------- 作答图片（拍照/上传）----------
const answerImage = ref<{ blob: Blob; preview: string } | null>(null)
const imageUploading = ref(false)
const cameraVisible = ref(false)
const imageDialog = ref(false)
const capturing = ref(false)
const cam = useCamera()
const fileInput = ref<HTMLInputElement | null>(null)

const q = computed<TrainingQuestionDetail | null>(() => questions.value[current.value] || null)
const result = computed<AnswerResult | null>(() => (q.value ? results.value[q.value.id] || null : null))
const correctCount = computed(() => questions.value.filter((x) => results.value[x.id]?.is_correct).length)
const answeredCount = computed(() => Object.keys(results.value).length)
const isChoice = computed(() => q.value?.question_type === 'choice')
const isNumeric = computed(() => q.value?.question_type === 'numeric')
const isSelf = computed(() => !!q.value && !isChoice.value && !isNumeric.value)

const sourceLabel = computed(() => {
  if (sourceQuestionId.value) return '错题变式训练'
  if (sourceTopicName.value) return `知识点训练：${sourceTopicName.value}`
  if (sourceTopicId.value) return '知识点训练'
  return '训练'
})

async function start(): Promise<void> {
  // 直入指定题目（从错题详情点开某一道已有同类题）
  if (presetIds.length) {
    await practiceIds(presetIds)
    return
  }
  if (!sourceQuestionId.value && !sourceTopicId.value) {
    phase.value = 'error'
    errorMsg.value = '缺少训练参数：请从错题详情进入'
    return
  }
  phase.value = 'generating'
  genProgress.value = 5
  genStage.value = '正在准备训练题…'
  try {
    const taskId = await generateTraining(
      sourceQuestionId.value ? 'question' : 'topic',
      sourceQuestionId.value || sourceTopicId.value,
      3,
    )
    const task = await pollTask(taskId, (t) => {
      genProgress.value = Math.max(5, t.progress - 5)
      genStage.value = t.progress < 35 ? '优先从内置题库抽取…' : 'AI 正在生成变式题（约需 30-90 秒）…'
    })
    if (task.status === 'failed') {
      await enterPicking(task.error || '生成失败')
      return
    }
    const ids: string[] = task.result?.question_ids || []
    if (!ids.length) {
      // 未生成新题（AI 额度已满/题库已抽尽）：展示已生成的同类题
      await enterPicking()
      return
    }
    fromPicking.value = false
    await practiceIds(ids)
  } catch (e) {
    // 409 同源任务进行中等场景：回退展示已有同类题
    await enterPicking((e as Error).message)
  }
}

// 进入选题列表（展示该错题/知识点已生成的全部训练题）
async function enterPicking(notice?: string): Promise<void> {
  pickLoading.value = true
  try {
    const res = await listTrainingQuestions({
      source_question_id: sourceQuestionId.value || undefined,
      source_topic_id: sourceTopicId.value || undefined,
      page_size: 100,
    })
    pickItems.value = res.items
    if (res.items.length) {
      phase.value = 'picking'
      if (notice) ElMessage.warning(notice)
    } else {
      phase.value = 'error'
      errorMsg.value = notice || '未能生成训练题，请稍后重试'
    }
  } catch {
    phase.value = 'error'
    errorMsg.value = notice || '未能生成训练题，请稍后重试'
  } finally {
    pickLoading.value = false
  }
}

// 加载指定 id 的题目进入作答
async function practiceIds(ids: string[]): Promise<void> {
  const list: TrainingQuestionDetail[] = []
  for (const id of ids) {
    list.push(await getTrainingQuestion(id))
  }
  questions.value = list
  current.value = 0
  results.value = {}
  phase.value = 'answering'
  resetAnswerState()
}

// 从选题列表点开某一道
function practiceOne(item: TrainingQuestion): void {
  fromPicking.value = true
  void practiceIds([item.id])
}

// 从选题列表批量练未作答题
function practiceUnanswered(): void {
  const todo = pickItems.value.filter((x) => x.answer_count === 0)
  if (!todo.length) {
    ElMessage.info('全部题目都已作答，可任意点开一题重练')
    return
  }
  fromPicking.value = true
  void practiceIds(todo.map((x) => x.id))
}

function resetAnswerState(): void {
  userAnswer.value = ''
  selfEvaluating.value = false
  clearImage()
  startTime.value = Date.now()
}

// ---------- 图片处理 ----------
function clearImage(): void {
  if (answerImage.value) {
    URL.revokeObjectURL(answerImage.value.preview)
  }
  answerImage.value = null
}

async function openCamera(): Promise<void> {
  cameraVisible.value = true
  await cam.start()
}

async function shoot(): Promise<void> {
  if (!cam.streaming.value || capturing.value) return
  capturing.value = true
  try {
    const blob = await cam.capture()
    if (!blob) {
      ElMessage.error('拍照失败，请重试')
      return
    }
    setImage(blob)
    cameraVisible.value = false
    cam.stop()
  } finally {
    capturing.value = false
  }
}

function setImage(blob: Blob): void {
  clearImage()
  answerImage.value = { blob, preview: URL.createObjectURL(blob) }
}

function onImageFileChange(e: Event): void {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (file) setImage(file)
  input.value = ''
}

// 提交作答（choice/numeric 直接判分；short 先展开解答再自评）
async function submit(selfCorrect?: boolean): Promise<void> {
  if (!q.value || answering.value) return
  if (!isSelf.value && !userAnswer.value.trim() && !answerImage.value) {
    ElMessage.warning('请先作答（可拍照上传书面解答）')
    return
  }
  // 简答题：先展开参考解答让用户自评
  if (isSelf.value && selfCorrect === undefined) {
    if (!userAnswer.value.trim() && !answerImage.value) {
      ElMessage.warning('请先写下你的答案或拍照上传解答，再对照参考解答自评')
      return
    }
    selfEvaluating.value = true
    return
  }

  answering.value = true
  try {
    // 有图片先上传拿路径
    let imagePath = ''
    if (answerImage.value) {
      imageUploading.value = true
      imagePath = await uploadAnswerImage(answerImage.value.blob)
      imageUploading.value = false
    }
    const res = await answerTrainingQuestion(q.value.id, {
      user_answer: userAnswer.value,
      duration_ms: Date.now() - startTime.value,
      self_correct: selfCorrect,
      answer_image_path: imagePath,
    })
    results.value[q.value.id] = res
    if (res.mastered) {
      ElMessage.success('连续答对，该错题已标记为「已掌握」！')
    }
  } catch (e) {
    ElMessage.error('提交失败: ' + (e as Error).message)
  } finally {
    answering.value = false
    imageUploading.value = false
  }
}

function next(): void {
  if (current.value < questions.value.length - 1) {
    current.value++
    resetAnswerState()
  } else if (fromPicking.value) {
    // 从选题列表进入：作答完回到选题列表（刷新作答状态）
    void enterPicking()
  } else {
    phase.value = 'done'
  }
}

function quit(): void {
  if (sourceQuestionId.value) {
    router.push(`/questions/${sourceQuestionId.value}`)
  } else {
    router.push('/questions')
  }
}

onMounted(start)
onUnmounted(() => cam.stop())
</script>

<template>
  <div class="training">
    <div class="header">
      <el-button text @click="quit">← 退出训练</el-button>
      <h2>{{ sourceLabel }}</h2>
      <div class="spacer" />
      <el-button text type="primary" @click="router.push('/training/history')">历史训练记录 →</el-button>
      <span v-if="phase === 'answering'" class="muted">第 {{ current + 1 }} / {{ questions.length }} 题</span>
    </div>

    <!-- 生成中 -->
    <div v-if="phase === 'generating'" class="center">
      <el-progress type="circle" :percentage="genProgress" />
      <p>{{ genStage }}</p>
    </div>

    <!-- 错误 -->
    <el-result v-else-if="phase === 'error'" icon="warning" title="无法开始训练" :sub-title="errorMsg">
      <template #extra>
        <el-button type="primary" @click="quit">返回</el-button>
      </template>
    </el-result>

    <!-- 选题列表（额度满/无新题：展示已生成的同类题，点开即练） -->
    <el-card v-else-if="phase === 'picking'" class="pick-card" v-loading="pickLoading">
      <template #header>
        <span>已生成的同类训练题（{{ pickItems.length }} 道）· 点开一道开始作答</span>
        <el-button type="primary" size="small" class="pick-header-btn" @click="practiceUnanswered">
          练未作答题
        </el-button>
      </template>
      <div
        v-for="item in pickItems"
        :key="item.id"
        class="pick-row"
        @click="practiceOne(item)"
      >
        <el-tag size="small" :type="item.answer_count ? (item.last_correct ? 'success' : 'danger') : 'info'">
          {{ item.answer_count ? (item.last_correct ? '已答对' : '已答错') : '未作答' }}
        </el-tag>
        <el-tag size="small" type="info">{{ QUESTION_TYPES[item.question_type] || item.question_type }}</el-tag>
        <el-tag size="small" :type="item.from_kg ? 'success' : 'primary'" effect="plain">
          {{ item.from_kg ? '图谱题库' : 'AI 生成' }}
        </el-tag>
        <span class="pick-stem"><LatexText :text="item.stem.slice(0, 120)" /></span>
      </div>
    </el-card>

    <!-- 作答 -->
    <template v-else-if="phase === 'answering' && q">
      <el-progress
        :percentage="Math.round((answeredCount / questions.length) * 100)"
        :stroke-width="8"
        class="total-progress"
      />

      <el-card class="q-card">
        <div class="q-meta">
          <el-tag type="info">{{ QUESTION_TYPES[q.question_type] || q.question_type }}</el-tag>
          <el-tag v-if="q.difficulty" type="warning">{{ DIFFICULTIES[q.difficulty] || q.difficulty }}</el-tag>
          <el-tag v-if="q.from_kg" type="success" effect="plain">图谱题库</el-tag>
          <el-tag v-else type="primary" effect="plain">AI 生成</el-tag>
          <span v-if="q.rationale" class="muted rationale">{{ q.rationale }}</span>
        </div>

        <div class="q-stem"><LatexText :text="q.stem" /></div>

        <!-- 选择题 -->
        <el-radio-group v-if="isChoice" v-model="userAnswer" class="options" :disabled="!!result">
          <el-radio v-for="(text, k) in q.options" :key="k" :value="String(k)" class="option">
            <b>{{ k }}.</b> <LatexText :text="text" />
          </el-radio>
        </el-radio-group>

        <!-- 数值题 -->
        <el-input
          v-else-if="isNumeric"
          v-model="userAnswer"
          placeholder="输入答案（多个值用逗号分隔，分数可写 a/b）"
          size="large"
          :disabled="!!result"
          class="answer-input large-input"
          @keyup.enter="submit()"
        />

        <!-- 简答题 -->
        <el-input
          v-else
          v-model="userAnswer"
          type="textarea"
          :autosize="{ minRows: 8, maxRows: 20 }"
          placeholder="写下你的解答过程或答案要点（也可拍照上传书面解答）"
          :disabled="!!result"
          class="answer-input"
        />

        <!-- 书面解答拍照/上传（作答前可用）-->
        <div v-if="!result" class="image-row">
          <template v-if="!answerImage">
            <el-button @click="openCamera">📷 拍照上传解答</el-button>
            <el-button @click="fileInput?.click()">选择图片</el-button>
            <input ref="fileInput" type="file" accept="image/jpeg,image/png,image/webp" hidden @change="onImageFileChange" />
            <span class="muted">适合解答题：在纸上写过程，拍照一并保存</span>
          </template>
          <template v-else>
            <div class="image-preview">
              <img :src="answerImage.preview" alt="书面解答" @click="imageDialog = true" />
              <el-button size="small" type="danger" plain circle class="rm-btn" @click="clearImage">✕</el-button>
            </div>
          </template>
        </div>

        <!-- 作答前提交 -->
        <div v-if="!result" class="submit-row">
          <el-button v-if="!isSelf" type="primary" size="large" :loading="answering" @click="submit()">
            {{ imageUploading ? '正在上传图片…' : isChoice ? '提交答案' : '提交' }}
          </el-button>
          <el-button v-else type="primary" size="large" @click="submit()">对照参考解答自评 →</el-button>
        </div>

        <!-- 简答题自评 -->
        <div v-if="isSelf && selfEvaluating && !result" class="self-eval">
          <el-divider content-position="left">参考解答</el-divider>
          <div class="reference"><LatexText :text="q.solution || '（无参考解答）'" /></div>
          <div v-if="answerImage" class="reference">
            <div class="ref-title">我的书面解答</div>
            <img :src="answerImage.preview" class="answer-shot" alt="我的解答" />
          </div>
          <div class="self-eval-actions">
            <el-button type="success" size="large" :loading="answering" @click="submit(true)">我答对了</el-button>
            <el-button type="danger" size="large" plain :loading="answering" @click="submit(false)">我答错了</el-button>
          </div>
        </div>

        <!-- 判分结果 -->
        <div v-if="result" class="judge">
          <div class="judge-hero" :class="result.is_correct ? 'good' : 'bad'">
            <Mascot :size="64" :mood="result.is_correct ? 'happy' : 'think'" />
            <div class="judge-words">
              <div class="judge-title">{{ result.is_correct ? '回答正确，太棒啦！' : '答错啦，别灰心～' }}</div>
              <div class="judge-sub">{{ result.is_correct ? '继续保持这股劲头！💪' : '看看下面的解答，弄懂下次一定对！' }}</div>
            </div>
            <div v-if="result.is_correct" class="judge-stars">⭐⭐⭐</div>
          </div>
          <el-alert
            :type="result.is_correct ? 'success' : 'error'"
            :title="result.is_correct ? '✅ 判定：回答正确' : `❌ 判定：回答错误${result.judge_method === 'self' ? '（自评）' : ''}`"
            :closable="false"
            show-icon
          >
            <div v-if="!isSelf" class="judge-detail">
              正确答案：<b><LatexText :text="result.correct_answer" /></b>
              <span class="muted">（你的答案：{{ userAnswer || '（空）' }}）</span>
            </div>
          </el-alert>

          <div v-if="result.solution" class="reference">
            <div class="ref-title">参考解答</div>
            <LatexText :text="result.solution" />
          </div>

          <el-alert
            v-if="result.suggestion"
            type="warning"
            :title="result.suggestion"
            :closable="false"
            class="suggestion"
          />
          <el-alert
            v-if="result.mastered"
            type="success"
            title="该错题连续两次训练全对，已标记为「已掌握」！"
            :closable="false"
            class="suggestion"
          />

          <div class="submit-row">
            <el-button type="primary" size="large" @click="next">
              {{ current < questions.length - 1 ? '下一题 →' : fromPicking ? '完成，回到题目列表 →' : '查看结果 →' }}
            </el-button>
          </div>
        </div>
      </el-card>
    </template>

    <!-- 完成 -->
    <template v-else-if="phase === 'done'">
      <el-result
        :icon="correctCount === questions.length ? 'success' : correctCount >= questions.length / 2 ? 'warning' : 'error'"
        :title="`本次训练：答对 ${correctCount} / ${questions.length} 道`"
        :sub-title="
          correctCount === questions.length
            ? '全部正确，继续保持！'
            : '错题不用气馁，看看参考解答和先修知识点，再来一轮。'
        "
      >
        <template #extra>
          <el-button type="primary" @click="quit">返回</el-button>
          <el-button @click="start()">再练一轮</el-button>
          <el-button @click="router.push('/training/history')">历史训练记录</el-button>
        </template>
      </el-result>

      <el-card class="summary">
        <template #header>题目回顾</template>
        <div v-for="(item, i) in questions" :key="item.id" class="summary-row">
          <el-tag :type="results[item.id]?.is_correct ? 'success' : 'danger'" size="small">
            {{ results[item.id]?.is_correct ? '对' : '错' }}
          </el-tag>
          <span class="summary-stem"><LatexText :text="item.stem.slice(0, 80)" /></span>
        </div>
      </el-card>
    </template>

    <!-- 拍照弹窗 -->
    <el-dialog v-model="cameraVisible" title="拍照上传书面解答" width="640px" @closed="cam.stop()">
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
          <el-button type="primary" :loading="true">正在打开摄像头…</el-button>
        </div>
        <el-alert v-if="cam.error.value" :title="cam.error.value.message" type="warning" :closable="false" />
      </div>
      <template #footer>
        <el-select
          v-if="cam.devices.value.length > 1"
          :model-value="cam.currentDeviceId.value"
          placeholder="选择摄像头"
          style="width: 240px; margin-right: 12px"
          @change="(id: string) => cam.start(id)"
        >
          <el-option v-for="d in cam.devices.value" :key="d.deviceId" :label="d.label || '摄像头'" :value="d.deviceId" />
        </el-select>
        <el-button :type="cam.mirrored.value ? 'primary' : 'default'" @click="cam.toggleMirror()">
          {{ cam.mirrored.value ? '镜像：开' : '镜像：关' }}
        </el-button>
        <el-button type="primary" :disabled="!cam.streaming.value" :loading="capturing" @click="shoot">拍照</el-button>
        <el-button @click="cameraVisible = false">取消</el-button>
      </template>
    </el-dialog>

    <!-- 图片放大 -->
    <el-dialog v-model="imageDialog" title="书面解答" width="720px">
      <img v-if="answerImage" :src="answerImage.preview" style="width: 100%" alt="书面解答" />
    </el-dialog>
  </div>
</template>

<style scoped>
.training { max-width: 860px; margin: 0 auto; padding: 0 16px 48px; }
.header { display: flex; align-items: center; gap: 12px; margin: 4px 0 16px; }
.header h2 { margin: 0; }
.spacer { flex: 1; }
.muted { color: var(--el-text-color-secondary); font-size: 13px; }
.center { display: flex; flex-direction: column; align-items: center; gap: 18px; padding: 60px 0; color: var(--el-text-color-secondary); }
.total-progress { margin-bottom: 16px; }
.q-card { margin-bottom: 14px; }
.pick-card { margin-bottom: 14px; }
.pick-card :deep(.el-card__header) { display: flex; align-items: center; justify-content: space-between; }
.pick-header-btn { margin-left: auto; }
.pick-row { display: flex; align-items: center; gap: 8px; padding: 12px 6px; border-bottom: 1px dashed var(--el-border-color-lighter); cursor: pointer; }
.pick-row:hover { background: var(--el-fill-color-light); }
.pick-row:last-child { border-bottom: none; }
.pick-stem { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.q-meta { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-bottom: 14px; }
.rationale { max-width: 100%; }
.q-stem { font-size: 16px; line-height: 1.9; margin-bottom: 18px; }
.options { display: flex; flex-direction: column; gap: 4px; align-items: stretch; }
.option { height: auto; padding: 10px 12px; margin-right: 0 !important; border: 1px solid var(--el-border-color-lighter); border-radius: 6px; }
.answer-input { margin-bottom: 6px; }
.large-input :deep(input) { height: 52px; font-size: 18px; }
.image-row { margin-top: 12px; display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.image-preview { position: relative; display: inline-block; }
.image-preview img { height: 84px; border-radius: 6px; border: 1px solid var(--el-border-color); cursor: zoom-in; }
.rm-btn { position: absolute; top: -8px; right: -8px; }
.answer-shot { max-width: 100%; max-height: 320px; border-radius: 6px; border: 1px solid var(--el-border-color-lighter); }
.submit-row { display: flex; justify-content: center; gap: 14px; margin-top: 18px; }
.self-eval-actions { display: flex; justify-content: center; gap: 14px; margin-top: 14px; }
.reference { margin-top: 14px; padding: 12px 14px; background: var(--el-fill-color-light); border-radius: 6px; line-height: 1.9; }
.ref-title { font-weight: 600; margin-bottom: 4px; }
.judge { margin-top: 18px; }
.judge-hero {
  display: flex;
  align-items: center;
  gap: 14px;
  border-radius: 16px;
  padding: 14px 18px;
  margin-bottom: 12px;
}
.judge-hero.good {
  background: linear-gradient(120deg, #eafaf2, #f2fbf6);
  border: 2px solid #a8e6c8;
}
.judge-hero.bad {
  background: linear-gradient(120deg, #fef6ee, #fdf4f2);
  border: 2px solid #ffd0b8;
}
.judge-words { flex: 1; }
.judge-title { font-size: 17px; font-weight: 800; color: #3d4a5c; }
.judge-sub { font-size: 13.5px; color: #8a97a8; margin-top: 3px; }
.judge-stars { font-size: 22px; letter-spacing: 2px; animation: star-pop 0.5s ease; }
@keyframes star-pop {
  0% { transform: scale(0); }
  70% { transform: scale(1.25); }
  100% { transform: scale(1); }
}
.judge-detail { margin-top: 6px; }
.suggestion { margin-top: 12px; }
.summary { margin-top: -12px; }
.summary-row { display: flex; gap: 10px; align-items: baseline; padding: 6px 0; border-bottom: 1px dashed var(--el-border-color-lighter); }
.summary-row:last-child { border-bottom: none; }
.summary-stem { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.cam-video { width: 100%; max-height: 420px; object-fit: contain; background: #000; }
.cam-video.off { display: none; }
.cam-video.mirrored { transform: scaleX(-1); }
.cam-placeholder { padding: 40px 0; text-align: center; }
</style>
