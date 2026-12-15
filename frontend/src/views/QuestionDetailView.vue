<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useRoute, useRouter } from 'vue-router'
import {
  getQuestion,
  updateQuestion,
  deleteQuestion,
  QUESTION_TYPES,
  DIFFICULTIES,
  formatTime,
  type QuestionDetail,
  type QuestionInput,
  type TopicItem,
} from '../api/questions'
import { analyzeQuestion, backtraceQuestion, type RootCause } from '../api/kg'
import { listTrainingQuestions, type TrainingQuestion } from '../api/training'
import { pollTask } from '../api/tasks'
import LatexText from '../components/LatexText.vue'
import QuestionForm from '../components/QuestionForm.vue'

const route = useRoute()
const router = useRouter()
const detail = ref<QuestionDetail | null>(null)
const loading = ref(true)
const editing = ref(false)
const saving = ref(false)
const analyzing = ref(false)
const analyzeProgress = ref(0)
const roots = ref<RootCause[]>([])
const rootsLoading = ref(false)
// 同类训练题（该错题已生成的变式题，可点开重练）
const trainingItems = ref<TrainingQuestion[]>([])
const trainingLoading = ref(false)

const form = ref<QuestionInput>({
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

const id = computed(() => route.params.id as string)

// 按关系拆分知识点
const targetTopics = computed<TopicItem[]>(() => (detail.value?.topics || []).filter((t) => t.relation === 'target'))
const gapTopics = computed<TopicItem[]>(() => (detail.value?.topics || []).filter((t) => t.relation === 'gap'))
const prereqGapTopics = computed<TopicItem[]>(() => (detail.value?.topics || []).filter((t) => t.relation === 'prereq_gap'))

const hasAnalysis = computed(
  () => !!detail.value && (!!detail.value.root_cause || (detail.value.error_categories || []).length > 0),
)

async function load(): Promise<void> {
  loading.value = true
  try {
    detail.value = await getQuestion(id.value)
  } catch {
    ElMessage.error('错题不存在')
    router.push('/questions')
  } finally {
    loading.value = false
  }
}

function startEdit(): void {
  if (!detail.value) return
  form.value = {
    subject: detail.value.subject,
    grade: detail.value.grade,
    question_type: detail.value.question_type,
    stem: detail.value.stem,
    options: detail.value.options ? { ...detail.value.options } : {},
    student_answer: detail.value.student_answer,
    correct_answer: detail.value.correct_answer,
    solution: detail.value.solution,
    difficulty: detail.value.difficulty,
    // 用名称回填（后端提交时会解析为图谱 id）
    candidate_topics: targetTopics.value.map((t) => t.name),
    source: detail.value.source,
    keep_image: false,
    upload_name: '',
  }
  editing.value = true
}

async function save(): Promise<void> {
  saving.value = true
  try {
    detail.value = await updateQuestion(id.value, form.value)
    editing.value = false
    ElMessage.success('已保存')
  } catch (e) {
    ElMessage.error('保存失败: ' + (e as Error).message)
  } finally {
    saving.value = false
  }
}

async function remove(): Promise<void> {
  await ElMessageBox.confirm('删除后可在回收站找回（30 天）', '确认删除', { type: 'warning' })
  await deleteQuestion(id.value)
  ElMessage.success('已删除')
  router.push('/questions')
}

// AI 错因分析
async function analyze(): Promise<void> {
  analyzing.value = true
  analyzeProgress.value = 5
  try {
    const { task_id } = await analyzeQuestion(id.value)
    const task = await pollTask(task_id, (t) => {
      analyzeProgress.value = Math.max(10, t.progress - 5)
    })
    if (task.status === 'failed') {
      ElMessage.error(task.error || 'AI 分析失败')
      return
    }
    ElMessage.success('分析完成')
    await load()
    await loadRoots()
  } catch (e) {
    ElMessage.error('分析失败: ' + (e as Error).message)
  } finally {
    analyzing.value = false
    analyzeProgress.value = 0
  }
}

// 图谱先修回溯
async function loadRoots(): Promise<void> {
  if (!targetTopics.value.length) {
    roots.value = []
    return
  }
  rootsLoading.value = true
  try {
    const res = await backtraceQuestion(id.value)
    roots.value = res.roots.slice(0, 8)
  } catch {
    roots.value = []
  } finally {
    rootsLoading.value = false
  }
}

// 同类训练题列表
async function loadTraining(): Promise<void> {
  trainingLoading.value = true
  try {
    const res = await listTrainingQuestions({ source_question_id: id.value, page_size: 100 })
    trainingItems.value = res.items
  } catch {
    trainingItems.value = []
  } finally {
    trainingLoading.value = false
  }
}

// 点开某一道同类题：进入该题作答（question_id 用于作答完退出回到详情页）
function practiceTraining(item: TrainingQuestion): void {
  void router.push(`/training?question_id=${id.value}&question_ids=${item.id}`)
}

onMounted(async () => {
  await load()
  await loadRoots()
  await loadTraining()
})
</script>

<template>
  <div class="detail" v-loading="loading">
    <template v-if="detail">
      <div class="header">
        <el-button text @click="router.back()">← 返回</el-button>
        <h2>错题详情</h2>
        <div class="spacer" />
        <template v-if="!editing">
          <el-button type="primary" :loading="analyzing" @click="analyze">
            {{ hasAnalysis ? '重新分析' : 'AI 分析错因' }}
          </el-button>
          <el-button type="success" @click="router.push(`/training?question_id=${id}`)">生成同类题训练</el-button>
          <el-button
            type="warning"
            @click="router.push(`/teacher?question_id=${id}&grade=${detail.grade}`)"
          >
            问老师
          </el-button>
          <el-button @click="startEdit">编辑</el-button>
          <el-button type="danger" plain @click="remove">删除</el-button>
        </template>
      </div>

      <el-progress v-if="analyzing" :percentage="analyzeProgress" class="analyze-progress" />

      <!-- 查看模式 -->
      <div v-if="!editing" class="view">
        <div class="meta">
          <el-tag>{{ detail.grade }} 年级</el-tag>
          <el-tag type="info">{{ QUESTION_TYPES[detail.question_type] || detail.question_type }}</el-tag>
          <el-tag v-if="detail.difficulty" type="warning">{{ DIFFICULTIES[detail.difficulty] || detail.difficulty }}</el-tag>
          <el-tag v-for="t in targetTopics" :key="t.topic_id" class="topic-tag">{{ t.name }}</el-tag>
          <span class="muted">录入于 {{ formatTime(detail.created_at) }} · 来源 {{ detail.source }}</span>
        </div>

        <img v-if="detail.original_image_path" :src="'/images/' + detail.original_image_path" class="origin" alt="原图" />

        <el-card class="block">
          <template #header>题干</template>
          <div class="text"><LatexText :text="detail.stem" /></div>
          <div v-if="detail.options && Object.keys(detail.options).length" class="options">
            <div v-for="(v, k) in detail.options" :key="k" class="option"><b>{{ k }}.</b> <LatexText :text="v" /></div>
          </div>
        </el-card>

        <div class="two-col">
          <el-card class="block">
            <template #header>学生答案</template>
            <div class="text"><LatexText :text="detail.student_answer || '（空）'" /></div>
          </el-card>
          <el-card class="block">
            <template #header>正确答案</template>
            <div class="text"><LatexText :text="detail.correct_answer || '（空）'" /></div>
          </el-card>
        </div>

        <el-card v-if="detail.solution" class="block">
          <template #header>参考解答</template>
          <div class="text"><LatexText :text="detail.solution" /></div>
        </el-card>

        <!-- AI 归因卡片 -->
        <el-card v-if="hasAnalysis" class="block diagnosis">
          <template #header>
            <span>AI 错因分析</span>
            <el-tag v-if="detail.ai_confidence" size="small" type="success" class="conf-tag">
              置信度 {{ (detail.ai_confidence * 100).toFixed(0) }}%
            </el-tag>
          </template>
          <div class="cats">
            <el-tag v-for="c in detail.error_categories" :key="c" type="danger" effect="dark">{{ c }}</el-tag>
          </div>
          <div v-if="detail.specific_mistake" class="diag-row">
            <span class="diag-label">具体错误</span>
            <div class="text"><LatexText :text="detail.specific_mistake" /></div>
          </div>
          <div v-if="detail.root_cause" class="diag-row">
            <span class="diag-label">根本原因</span>
            <div class="text"><LatexText :text="detail.root_cause" /></div>
          </div>
          <div v-if="gapTopics.length" class="diag-row">
            <span class="diag-label">知识缺口</span>
            <div>
              <el-tag v-for="t in gapTopics" :key="t.topic_id" type="danger" plain class="topic-tag">{{ t.name }}</el-tag>
            </div>
          </div>
          <div v-if="prereqGapTopics.length" class="diag-row">
            <span class="diag-label">先修薄弱</span>
            <div>
              <el-tag v-for="t in prereqGapTopics" :key="t.topic_id" type="warning" plain class="topic-tag">{{ t.name }}</el-tag>
            </div>
          </div>
          <div v-if="detail.suggestion" class="diag-row">
            <span class="diag-label">改进建议</span>
            <div class="text"><LatexText :text="detail.suggestion" /></div>
          </div>
        </el-card>

        <!-- 知识图谱回溯 -->
        <el-card v-if="roots.length" class="block" v-loading="rootsLoading">
          <template #header>先修知识回溯（按薄弱权重排序）</template>
          <div v-for="r in roots" :key="r.topic_id" class="root-cause">
            <div class="rc-head">
              <b>{{ r.name }}</b>
              <el-tag size="small" :type="r.wrong_count > 0 ? 'danger' : 'info'">
                {{ r.wrong_count > 0 ? `错过 ${r.wrong_count} 次` : '尚未错过' }}
              </el-tag>
              <span class="muted">深度 {{ r.depth }}</span>
            </div>
            <div class="rc-path">
              <template v-for="(p, i) in r.path" :key="p.topic_id">
                <span :class="{ 'path-end': i === r.path.length - 1 }">{{ p.name }}</span>
                <span v-if="i < r.path.length - 1" class="path-arrow">←</span>
              </template>
            </div>
          </div>
        </el-card>

        <!-- 同类训练题（已生成的变式题，点开继续训练） -->
        <el-card v-if="trainingItems.length" class="block" v-loading="trainingLoading">
          <template #header>同类训练题（{{ trainingItems.length }} 道）· 点开一道继续训练</template>
          <div v-for="item in trainingItems" :key="item.id" class="tq-row" @click="practiceTraining(item)">
            <el-tag size="small" :type="item.answer_count ? (item.last_correct ? 'success' : 'danger') : 'info'">
              {{ item.answer_count ? (item.last_correct ? '已答对' : '已答错') : '未作答' }}
            </el-tag>
            <el-tag size="small" type="info">{{ QUESTION_TYPES[item.question_type] || item.question_type }}</el-tag>
            <el-tag size="small" :type="item.from_kg ? 'success' : 'primary'" effect="plain">
              {{ item.from_kg ? '图谱题库' : 'AI 生成' }}
            </el-tag>
            <span class="tq-stem"><LatexText :text="item.stem.slice(0, 100)" /></span>
          </div>
        </el-card>

        <el-alert v-if="!hasAnalysis" type="info" :closable="false" show-icon>
          点击右上角「AI 分析错因」，AI 将诊断错误根因并标记知识缺口（需先在设置页配置 AI）。
        </el-alert>
      </div>

      <!-- 编辑模式 -->
      <div v-else>
        <QuestionForm v-model="form" />
        <div class="actions">
          <el-button type="primary" size="large" :loading="saving" @click="save">保存</el-button>
          <el-button size="large" @click="editing = false">取消</el-button>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.detail { max-width: 960px; margin: 0 auto; padding: 0 16px 48px; }
.header { display: flex; align-items: center; gap: 12px; margin: 4px 0 16px; }
.header h2 { margin: 0; }
.spacer { flex: 1; }
.analyze-progress { margin-bottom: 16px; }
.meta { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-bottom: 16px; }
.muted { color: var(--el-text-color-secondary); font-size: 13px; }
.origin { max-width: 100%; max-height: 360px; border-radius: 8px; border: 1px solid var(--el-border-color); margin-bottom: 16px; }
.block { margin-bottom: 14px; }
.text { line-height: 1.9; }
.options { margin-top: 10px; display: grid; gap: 6px; }
.two-col { display: grid; grid-template-columns: 1fr 1fr; gap: 14px; }
.actions { display: flex; gap: 14px; margin: 18px 0 32px; }
.topic-tag { margin-right: 0; }

.diagnosis :deep(.el-card__header) { display: flex; align-items: center; justify-content: space-between; }
.conf-tag { margin-left: 8px; }
.cats { display: flex; gap: 8px; flex-wrap: wrap; margin-bottom: 12px; }
.diag-row { display: flex; gap: 12px; margin-bottom: 10px; }
.diag-label { flex-shrink: 0; width: 70px; color: var(--el-text-color-secondary); font-size: 13px; padding-top: 2px; }

.root-cause { padding: 8px 0; border-bottom: 1px dashed var(--el-border-color-lighter); }
.root-cause:last-child { border-bottom: none; }
.tq-row { display: flex; align-items: center; gap: 8px; padding: 12px 6px; border-bottom: 1px dashed var(--el-border-color-lighter); cursor: pointer; }
.tq-row:hover { background: var(--el-fill-color-light); }
.tq-row:last-child { border-bottom: none; }
.tq-stem { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rc-head { display: flex; align-items: center; gap: 10px; margin-bottom: 4px; }
.rc-path { font-size: 13px; color: var(--el-text-color-secondary); display: flex; flex-wrap: wrap; gap: 4px; align-items: center; }
.path-arrow { color: var(--el-color-primary); }
.path-end { color: var(--el-color-danger); font-weight: 600; }
@media (max-width: 720px) { .two-col { grid-template-columns: 1fr; } }
</style>
