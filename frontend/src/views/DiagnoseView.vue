<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useRouter } from 'vue-router'
import {
  getDiagnosePlan,
  createDiagnoseSession,
  answerDiagnose,
  getDiagnoseReport,
  listDiagnoseReports,
  startDiagnoseBankRefresh,
  getDiagnoseBankRefreshStatus,
  type DiagnoseTopicPlan,
  type DiagnoseQuestion,
  type DiagnoseSession,
  type DiagnoseAnswerResult,
  type DiagnoseReport,
  type DiagnoseReportSummary,
  type DiagnoseBankRefreshJob,
} from '../api/diagnose'
import { QUESTION_TYPES, SUBJECTS as QUESTION_SUBJECTS } from '../api/questions'
import LatexText from '../components/LatexText.vue'
import Mascot from '../components/Mascot.vue'

const router = useRouter()

type Step = 'select' | 'quiz' | 'report' | 'history'
const step = ref<Step>('select')

// ---------- 第一步：选择 ----------
const grade = ref(4)
const subject = ref<'math' | 'english'>('math')
const semesterFilter = ref<'all' | string>('all')
const plans = ref<DiagnoseTopicPlan[]>([])
const planLoading = ref(false)
const selected = ref<string[]>([])
const starting = ref(false)

const SUBJECTS: { value: 'math' | 'english'; label: string }[] = [
  { value: 'math', label: '数学' },
  { value: 'english', label: '英语' },
]
const GRADE_RANGE: Record<string, [number, number]> = {
  math: [1, 14],
  english: [3, 9],
}
const GRADES = computed(() => {
  const [lo, hi] = GRADE_RANGE[subject.value] || [1, 14]
  return Array.from({ length: hi - lo + 1 }, (_, i) => i + lo)
})

// 本年级实际存在的学期（'上'/'下'）
const semesters = computed(() => {
  const s = new Set<string>()
  for (const p of plans.value) {
    if (p.semester) s.add(p.semester)
  }
  return Array.from(s).sort()
})

// 学期过滤视图（跨学期综合知识点 semester 为空，各学期均显示）
const filteredPlans = computed(() => {
  if (semesterFilter.value === 'all') return plans.value
  return plans.value.filter((p) => !p.semester || p.semester === semesterFilter.value)
})

function semesterLabel(s: string): string {
  if (s === '上') return '上学期'
  if (s === '下') return '下学期'
  return s
}

// 按学科领域 → 课本单元两级分组（体系化选择，随学期过滤联动）
const DOMAIN_ORDER: Record<string, number> = {
  数与代数: 0,
  图形与几何: 1,
  统计与概率: 2,
  综合与实践: 3,
  语音: 10,
  词汇: 11,
  语法: 12,
  话题与功能: 13,
}
const groups = computed(() => {
  const dm = new Map<string, Map<string, DiagnoseTopicPlan[]>>()
  for (const p of filteredPlans.value) {
    const d = p.domain || '其他'
    if (!dm.has(d)) dm.set(d, new Map())
    const cm = dm.get(d)!
    const key = p.chapter || '（未分单元）'
    if (!cm.has(key)) cm.set(key, [])
    cm.get(key)!.push(p)
  }
  return Array.from(dm.entries())
    .sort((a, b) => (DOMAIN_ORDER[a[0]] ?? 99) - (DOMAIN_ORDER[b[0]] ?? 99))
    .map(([domain, cm]) => ({
      domain,
      chapters: Array.from(cm.entries()).map(([chapter, items]) => ({ chapter, items })),
    }))
})

// 当前视图内选中数量
const allSelected = computed(() =>
  filteredPlans.value.length > 0 &&
  filteredPlans.value.every((p) => selected.value.includes(p.topic_id)),
)

/** 默认勾选当前学期视图的全部知识点（切换学期 = 切换诊断范围） */
function applyDefaultSelection(): void {
  selected.value = filteredPlans.value.map((x) => x.topic_id)
}

async function loadPlan(): Promise<void> {
  planLoading.value = true
  plans.value = []
  try {
    const items = await getDiagnosePlan(grade.value, subject.value)
    plans.value = items
    // 记忆的学期在该年级不存在时回退全部
    if (semesterFilter.value !== 'all' && !items.some((p) => p.semester === semesterFilter.value)) {
      semesterFilter.value = 'all'
    }
    applyDefaultSelection()
    localStorage.setItem('diagnose.grade', String(grade.value))
    localStorage.setItem('diagnose.subject', subject.value)
  } catch (e) {
    ElMessage.error('加载知识点失败: ' + (e as Error).message)
  } finally {
    planLoading.value = false
  }
}

/** 切换学科：年级切到该学科可用范围并重新加载 */
function onSubjectChange(): void {
  const [lo, hi] = GRADE_RANGE[subject.value] || [1, 14]
  if (grade.value < lo || grade.value > hi) grade.value = lo
  void loadPlan()
}

/** 切换学期：重选为该学期全部知识点 */
function onSemesterChange(): void {
  localStorage.setItem('diagnose.semester', semesterFilter.value)
  applyDefaultSelection()
}

/** 全选/清空当前学期视图 */
function toggleAll(): void {
  const ids = filteredPlans.value.map((x) => x.topic_id)
  if (allSelected.value) {
    selected.value = selected.value.filter((id) => !ids.includes(id))
  } else {
    selected.value = Array.from(new Set([...selected.value, ...ids]))
  }
}

/** 单个知识点勾选（受控，无 checkbox-group 污染） */
function toggleOne(id: string, checked: boolean): void {
  if (checked) {
    selected.value = [...selected.value, id]
  } else {
    selected.value = selected.value.filter((x) => x !== id)
  }
}

/** 按单元整组勾选 */
function toggleChapter(items: DiagnoseTopicPlan[], checked: boolean): void {
  const ids = items.map((x) => x.topic_id)
  if (checked) {
    selected.value = Array.from(new Set([...selected.value, ...ids]))
  } else {
    selected.value = selected.value.filter((id) => !ids.includes(id))
  }
}

function chapterPicked(items: DiagnoseTopicPlan[]): number {
  return items.filter((x) => selected.value.includes(x.topic_id)).length
}

/** 单元名去掉册别前缀（学期 tab 已表达上下册）：「四年级上册 第1单元 …」→「第1单元 …」 */
function shortChapter(ch: string): string {
  const parts = ch.split(' ').filter(Boolean)
  return parts.length > 1 ? parts.slice(1).join(' ') : ch
}

// ---------- 第二步：作答 ----------
const session = ref<DiagnoseSession | null>(null)
const currentQ = ref<DiagnoseQuestion | null>(null)
const userAnswer = ref('')
const lastResult = ref<DiagnoseAnswerResult | null>(null)
const startTime = ref(0)
const answering = ref(false)
const submitting = ref(false)
const selfEvaluating = ref(false)

const isChoice = computed(() => currentQ.value?.question_type === 'choice')
const isNumeric = computed(() => currentQ.value?.question_type === 'numeric')
const isSelf = computed(() => !!currentQ.value && !isChoice.value && !isNumeric.value)
const answeredCount = computed(() => (session.value ? session.value.current : 0))
const total = computed(() => (session.value ? session.value.items.length : 0))

async function start(): Promise<void> {
  if (!selected.value.length) {
    ElMessage.warning('请至少选择一个知识点')
    return
  }
  starting.value = true
  try {
    session.value = await createDiagnoseSession(grade.value, selected.value, subject.value)
    showCurrent()
  } catch (e) {
    ElMessage.error((e as Error).message || '创建诊断失败')
  } finally {
    starting.value = false
  }
}

function showCurrent(): void {
  const s = session.value
  if (!s) return
  userAnswer.value = ''
  selfEvaluating.value = false
  lastResult.value = null
  startTime.value = Date.now()
  const item = s.current < s.items.length ? s.items[s.current] : undefined
  if (item && item.question) {
    currentQ.value = item.question
    step.value = 'quiz'
  } else {
    void finish()
  }
}

async function submit(selfCorrect?: boolean): Promise<void> {
  if (!currentQ.value || !session.value || answering.value) return
  if (!userAnswer.value.trim() && !selfCorrect) {
    ElMessage.warning('请先作答')
    return
  }
  // 简答题：先展示参考解答再自评
  if (isSelf.value && selfCorrect === undefined) {
    selfEvaluating.value = true
    return
  }
  answering.value = true
  try {
    const res = await answerDiagnose(session.value.id, {
      user_answer: userAnswer.value,
      self_correct: selfCorrect,
      duration_ms: Date.now() - startTime.value,
    })
    lastResult.value = res
    if (session.value && res.current) {
      session.value.items[session.value.current] = res.current
      session.value.current++
    }
    selfEvaluating.value = false
  } catch (e) {
    ElMessage.error((e as Error).message || '提交失败')
  } finally {
    answering.value = false
  }
}

function next(): void {
  const nr = lastResult.value
  if (nr?.next) {
    currentQ.value = nr.next
    userAnswer.value = ''
    selfEvaluating.value = false
    lastResult.value = null
    startTime.value = Date.now()
  } else {
    void finish()
  }
}

// ---------- 第三步：报告 ----------
const report = ref<DiagnoseReport | null>(null)
const reportLoading = ref(false)

const weakTopics = computed(() =>
  report.value ? report.value.topics.filter((t) => t.status === 'weak') : [],
)
const masteredTopics = computed(() =>
  report.value ? report.value.topics.filter((t) => t.status === 'mastered') : [],
)

async function finish(): Promise<void> {
  reportLoading.value = true
  step.value = 'report'
  try {
    if (session.value) {
      report.value = await getDiagnoseReport(session.value.id)
    }
  } catch (e) {
    ElMessage.error((e as Error).message || '生成报告失败')
  } finally {
    reportLoading.value = false
  }
}

function practiceWeak(topicId: string, name: string): void {
  void router.push(`/training?topic_id=${topicId}&topic_name=${encodeURIComponent(name)}`)
}

function restart(): void {
  session.value = null
  currentQ.value = null
  report.value = null
  step.value = 'select'
  void loadPlan()
}

// ---------- 历史诊断报告（按时间存档，完成即归档） ----------
const historyList = ref<DiagnoseReportSummary[]>([])
const historyLoading = ref(false)

async function openHistory(): Promise<void> {
  step.value = 'history'
  historyLoading.value = true
  try {
    historyList.value = await listDiagnoseReports()
  } catch (e) {
    ElMessage.error((e as Error).message || '加载历史报告失败')
  } finally {
    historyLoading.value = false
  }
}

async function viewHistory(id: string): Promise<void> {
  reportLoading.value = true
  step.value = 'report'
  try {
    report.value = await getDiagnoseReport(id)
  } catch (e) {
    ElMessage.error((e as Error).message || '加载报告失败')
  } finally {
    reportLoading.value = false
  }
}

function fmtTime(ts?: number): string {
  if (!ts) return ''
  return new Date(ts).toLocaleString('zh-CN', { hour12: false })
}

function fmtDuration(ms?: number): string {
  if (!ms || ms <= 0) return ''
  const s = Math.round(ms / 1000)
  return s < 60 ? `${s} 秒` : `${Math.floor(s / 60)} 分 ${s % 60} 秒`
}

// ---------- 诊断题库更新（AI 重新生成并替换旧题；全量慎用） ----------
const bankDlgVisible = ref(false)
const bankScope = ref<'selected' | 'all'>('selected')
const bankCount = ref(5)
const bankJob = ref<DiagnoseBankRefreshJob | null>(null)
const bankStarting = ref(false)
let bankTimer: number | undefined

const bankTopics = computed(() =>
  bankScope.value === 'all' ? filteredPlans.value.map((p) => p.topic_id) : selected.value,
)

function openBankDlg(): void {
  bankDlgVisible.value = true
  void refreshBankJob()
}

async function refreshBankJob(): Promise<void> {
  try {
    bankJob.value = await getDiagnoseBankRefreshStatus()
    if (bankJob.value?.running) startBankPoll()
  } catch {
    /* 忽略 */
  }
}

function startBankPoll(): void {
  stopBankPoll()
  bankTimer = window.setInterval(async () => {
    try {
      bankJob.value = await getDiagnoseBankRefreshStatus()
      if (!bankJob.value?.running) stopBankPoll()
    } catch {
      stopBankPoll()
    }
  }, 2000)
}

function stopBankPoll(): void {
  if (bankTimer) {
    window.clearInterval(bankTimer)
    bankTimer = undefined
  }
}

async function startBankRefresh(): Promise<void> {
  if (!bankTopics.value.length) {
    ElMessage.warning('请先勾选要更新的知识点（或选择全部）')
    return
  }
  const n = bankTopics.value.length
  const est = Math.max(1, Math.round((n * 35) / 60))
  try {
    await ElMessageBox.confirm(
      `将为 ${n} 个知识点各生成 ${bankCount.value} 道全新 AI 诊断题并替换库内旧题` +
        `（预计 ${est} 分钟，消耗较多 AI 额度；生成失败的知识点保留旧题）。确定开始？`,
      '更新诊断题库',
      { type: n > 20 ? 'warning' : 'info', confirmButtonText: '开始更新' },
    )
  } catch {
    return
  }
  bankStarting.value = true
  try {
    bankJob.value = await startDiagnoseBankRefresh({
      subject: subject.value,
      grade: grade.value,
      topic_ids: bankTopics.value,
      count: bankCount.value,
    })
    startBankPoll()
  } catch (e) {
    ElMessage.error((e as Error).message || '启动更新失败')
  } finally {
    bankStarting.value = false
  }
}

onUnmounted(stopBankPoll)

onMounted(() => {
  const savedSubject = localStorage.getItem('diagnose.subject')
  if (savedSubject === 'english' || savedSubject === 'math') subject.value = savedSubject
  const saved = localStorage.getItem('diagnose.grade')
  if (saved) {
    const n = parseInt(saved, 10)
    const [lo, hi] = GRADE_RANGE[subject.value] || [1, 14]
    if (n >= lo && n <= hi) grade.value = n
  }
  const savedSemester = localStorage.getItem('diagnose.semester')
  if (savedSemester) semesterFilter.value = savedSemester
  void loadPlan()
})
</script>

<template>
  <div class="diagnose">
    <div class="header">
      <h2>知识诊断</h2>
      <span class="muted">选择年级知识点 → 逐题诊断 → 生成掌握报告</span>
      <div class="spacer" />
      <el-button
        v-if="step === 'select'"
        :loading="historyLoading"
        @click="openHistory"
      >历史报告</el-button>
    </div>

    <!-- 第一步：选择诊断范围 -->
    <template v-if="step === 'select'">
      <el-card class="block" v-loading="planLoading">
        <div class="sel-bar">
          <span>学科：</span>
          <el-radio-group v-model="subject" @change="onSubjectChange">
            <el-radio-button v-for="s in SUBJECTS" :key="s.value" :value="s.value">{{ s.label }}</el-radio-button>
          </el-radio-group>
          <el-divider direction="vertical" />
          <span>年级：</span>
          <el-select v-model="grade" style="width: 120px" @change="loadPlan">
            <el-option v-for="g in GRADES" :key="g" :label="`${g} 年级`" :value="g" />
          </el-select>
          <el-divider direction="vertical" />
          <span>学期：</span>
          <el-radio-group v-model="semesterFilter" @change="onSemesterChange">
            <el-radio-button value="all">全部</el-radio-button>
            <el-radio-button v-for="s in semesters" :key="s" :value="s">
              {{ semesterLabel(s) }}
            </el-radio-button>
          </el-radio-group>
          <div class="spacer" />
          <el-checkbox :model-value="allSelected" @change="toggleAll">全选本学期</el-checkbox>
        </div>
        <el-divider />
        <div class="muted count-line">
          已选 <b>{{ selected.length }}</b> / {{ filteredPlans.length }} 个知识点，
          每个知识点出 3-5 道诊断题（过半答对为掌握）；
          按学期 → 领域 → 课本单元组织，可点单元名整组勾选
        </div>
        <div class="plan-groups">
          <div v-for="g in groups" :key="g.domain" class="domain-section">
            <div class="domain-head">
              {{ g.domain }}
              <span class="muted">
                （{{ chapterPicked(g.chapters.flatMap((c) => c.items)) }}/{{ g.chapters.reduce((n, c) => n + c.items.length, 0) }}）
              </span>
            </div>
            <div v-for="cg in g.chapters" :key="cg.chapter" class="plan-group">
              <div class="group-title">
                <el-checkbox
                  :model-value="cg.items.every((x) => selected.includes(x.topic_id))"
                  :indeterminate="chapterPicked(cg.items) > 0 && !cg.items.every((x) => selected.includes(x.topic_id))"
                  @change="(v: any) => toggleChapter(cg.items, !!v)"
                >
                  <b>{{ shortChapter(cg.chapter) }}</b>
                </el-checkbox>
                <span class="muted">{{ chapterPicked(cg.items) }}/{{ cg.items.length }}</span>
              </div>
              <el-checkbox
                v-for="p in cg.items"
                :key="p.topic_id"
                :model-value="selected.includes(p.topic_id)"
                class="plan-item"
                @change="(v: any) => toggleOne(p.topic_id, !!v)"
              >
                {{ p.name }}
              </el-checkbox>
            </div>
          </div>
        </div>
      </el-card>
      <div class="actions">
        <el-button type="primary" size="large" :loading="starting" :disabled="!selected.length" @click="start">
          {{ starting ? '正在组题（含 AI 补题时约需 1 分钟）…' : `开始诊断（${selected.length} 个知识点）` }}
        </el-button>
        <el-button size="large" @click="openBankDlg">更新题库</el-button>
      </div>
    </template>

    <!-- 第二步：逐题作答 -->
    <template v-else-if="step === 'quiz' && currentQ">
      <el-progress
        :percentage="Math.round((answeredCount / total) * 100)"
        :stroke-width="8"
        class="total-progress"
      />
      <el-card class="q-card">
        <div class="q-meta">
          <el-tag>{{ QUESTION_TYPES[currentQ.question_type] || currentQ.question_type }}</el-tag>
          <el-tag v-if="currentQ.difficulty" type="warning">{{ currentQ.difficulty }}</el-tag>
          <el-tag v-if="currentQ.from_ai" type="primary" effect="plain">AI 诊断题</el-tag>
          <el-tag v-else type="success" effect="plain">图谱题库</el-tag>
          <span class="muted">
            知识点：{{ session?.items[session.current]?.topic_name }}
            第 {{ session?.items[session.current]?.index }} / {{ session?.items[session.current]?.count }} 题
            · 总进度 {{ answeredCount + 1 }} / {{ total }}
          </span>
        </div>
        <div class="q-stem"><LatexText :text="currentQ.stem" /></div>
        <img
          v-if="currentQ.figure_svg"
          class="q-figure"
          :src="`data:image/svg+xml;charset=utf-8,${encodeURIComponent(currentQ.figure_svg)}`"
          alt="题目图示"
        />

        <!-- 选择题 -->
        <el-radio-group v-if="isChoice" v-model="userAnswer" class="options" :disabled="!!lastResult">
          <el-radio v-for="(text, k) in currentQ.options" :key="k" :value="String(k)" class="option">
            <b>{{ k }}.</b> <LatexText :text="text" />
          </el-radio>
        </el-radio-group>

        <!-- 数值题 -->
        <el-input
          v-else-if="isNumeric"
          v-model="userAnswer"
          placeholder="输入答案（多个值用逗号分隔，分数可写 a/b）"
          size="large"
          :disabled="!!lastResult"
          class="answer-input large-input"
          @keyup.enter="submit()"
        />

        <!-- 简答题 -->
        <el-input
          v-else
          v-model="userAnswer"
          type="textarea"
          :autosize="{ minRows: 4, maxRows: 12 }"
          placeholder="写下你的答案要点"
          :disabled="!!lastResult"
          class="answer-input"
        />

        <!-- 提交 / 自评 -->
        <div v-if="!lastResult" class="submit-row">
          <el-button v-if="!isSelf" type="primary" size="large" :loading="answering" @click="submit()">
            提交答案
          </el-button>
          <el-button v-else type="primary" size="large" @click="submit()">对照参考解答自评 →</el-button>
        </div>

        <!-- 简答题自评 -->
        <div v-if="isSelf && selfEvaluating && !lastResult" class="self-eval">
          <el-divider content-position="left">自评</el-divider>
          <div class="muted">对照你的解答与对知识点的理解自评（参考解答在提交后展示）</div>
          <div class="self-eval-actions">
            <el-button type="success" size="large" :loading="answering" @click="submit(true)">我答对了</el-button>
            <el-button type="danger" size="large" plain :loading="answering" @click="submit(false)">我答错了</el-button>
          </div>
        </div>

        <!-- 判分结果 -->
        <div v-if="lastResult" class="judge">
          <el-alert
            :type="lastResult.is_correct ? 'success' : 'error'"
            :title="lastResult.is_correct ? '掌握！回答正确' : '未掌握：回答错误'"
            :closable="false"
            show-icon
          >
            <div v-if="!isSelf" class="judge-detail">
              正确答案：<b><LatexText :text="lastResult.correct_answer" /></b>
              <span class="muted">（你的答案：{{ userAnswer || '（空）' }}）</span>
            </div>
          </el-alert>
          <div v-if="lastResult.solution" class="reference">
            <div class="ref-title">解析</div>
            <LatexText :text="lastResult.solution" />
          </div>
          <div class="submit-row">
            <el-button type="primary" size="large" @click="next">
              {{ lastResult.next ? '下一题 →' : '查看诊断报告 →' }}
            </el-button>
          </div>
        </div>
      </el-card>
    </template>

    <!-- 历史诊断报告（按时间存档） -->
    <template v-else-if="step === 'history'">
      <el-card class="block" v-loading="historyLoading">
        <template #header>
          <div class="hist-head">
            <span>历史诊断报告（{{ historyList.length }}）</span>
            <el-button size="small" @click="restart">← 返回</el-button>
          </div>
        </template>
        <div v-if="!historyLoading && !historyList.length" class="cartoon-empty">
          <Mascot :size="96" mood="think" />
          <p class="cartoon-empty-text">还没有诊断记录，先做一次诊断吧！</p>
        </div>
        <el-table v-else :data="historyList" style="width: 100%" @row-click="(r: DiagnoseReportSummary) => viewHistory(r.id)">
          <el-table-column label="完成时间" width="180">
            <template #default="{ row }">{{ fmtTime(row.finished_at) }}</template>
          </el-table-column>
          <el-table-column label="学科" width="80">
            <template #default="{ row }">{{ QUESTION_SUBJECTS[row.subject] || row.subject }}</template>
          </el-table-column>
          <el-table-column label="年级" width="80">
            <template #default="{ row }">{{ row.grade }} 年级</template>
          </el-table-column>
          <el-table-column label="掌握" width="120">
            <template #default="{ row }">
              <el-tag :type="row.weak === 0 ? 'success' : row.mastered >= row.total / 2 ? 'warning' : 'danger'" effect="plain">
                {{ row.mastered }} / {{ row.total }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="薄弱" width="70">
            <template #default="{ row }">
              <span :class="row.weak ? 'weak-num' : 'muted'">{{ row.weak }}</span>
            </template>
          </el-table-column>
          <el-table-column label="答对" width="100">
            <template #default="{ row }">{{ row.correct }} / {{ row.answered }} 题</template>
          </el-table-column>
          <el-table-column label="作答耗时" width="110">
            <template #default="{ row }">{{ fmtDuration(row.duration_ms) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="100" fixed="right">
            <template #default="{ row }">
              <el-button type="primary" link @click.stop="viewHistory(row.id)">查看报告</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-card>
    </template>

    <!-- 第三步：诊断报告 -->
    <template v-else-if="step === 'report'">
      <div v-loading="reportLoading">
        <el-result
          v-if="report"
          :icon="report.mastered === report.total ? 'success' : report.mastered >= report.total / 2 ? 'warning' : 'error'"
          :title="`掌握 ${report.mastered} / ${report.total} 个知识点`"
          :sub-title="report.advice"
        >
          <template #extra>
            <div v-if="report.finished_at" class="muted rep-meta">
              完成于 {{ fmtTime(report.finished_at) }}
              <template v-if="report.duration_ms"> · 作答耗时 {{ fmtDuration(report.duration_ms) }}</template>
            </div>
            <div class="rep-actions">
              <el-button v-if="!session" @click="openHistory">← 返回历史</el-button>
              <el-button type="primary" @click="restart">重新诊断</el-button>
            </div>
          </template>
        </el-result>

        <el-card v-if="report && weakTopics.length" class="block">
          <template #header>薄弱知识点（{{ weakTopics.length }}）· 建议优先补强</template>
          <div v-for="t in weakTopics" :key="t.topic_id" class="rep-topic">
            <div class="rep-topic-head">
              <div class="rep-main">
                <div class="rep-name">
                  <b>{{ t.name }}</b>
                  <el-tag size="small" type="danger">未掌握</el-tag>
                  <span class="muted">答对 {{ t.correct }} / {{ t.total }} 题</span>
                </div>
                <div v-if="t.path?.length" class="rep-path muted">
                  先修链：{{ t.path.map((p) => p.name).join(' ← ') }}
                </div>
              </div>
              <el-button type="primary" size="small" @click="practiceWeak(t.topic_id, t.name)">
                去训练
              </el-button>
            </div>
            <el-collapse class="rep-collapse">
              <el-collapse-item :title="`题目明细（${t.questions.length} 题）`">
                <div v-for="q in t.questions" :key="q.index" class="rep-q">
                  <el-tag size="small" :type="q.status === 'correct' ? 'success' : 'danger'">
                    {{ q.status === 'correct' ? '对' : '错' }}
                  </el-tag>
                  <span class="rep-q-stem"><LatexText :text="q.stem" /></span>
                  <img
                    v-if="q.figure_svg"
                    class="q-figure report-figure"
                    :src="`data:image/svg+xml;charset=utf-8,${encodeURIComponent(q.figure_svg)}`"
                    alt="题目图示"
                  />
                  <span class="muted">
                    你的答案：{{ q.user_answer || '（空）' }} · 正确答案：{{ q.correct_answer }}
                  </span>
                </div>
              </el-collapse-item>
            </el-collapse>
          </div>
        </el-card>

        <el-card v-if="report && masteredTopics.length" class="block">
          <template #header>已掌握知识点（{{ masteredTopics.length }}）</template>
          <div class="mastered-tags">
            <el-tag v-for="t in masteredTopics" :key="t.topic_id" type="success" effect="plain">
              {{ t.name }}（{{ t.correct }}/{{ t.total }}）
            </el-tag>
          </div>
        </el-card>
      </div>
    </template>
    <!-- 更新诊断题库（AI 重新生成替换旧题） -->
    <el-dialog v-model="bankDlgVisible" title="更新诊断题库" width="560px" @open="refreshBankJob">
      <template v-if="bankJob?.running || (bankJob && bankJob.done < bankJob.total && bankJob.started_at && !bankJob.finished_at)">
        <el-alert type="info" :closable="false" show-icon
          :title="`正在更新：${bankJob.done} / ${bankJob.total} 个知识点`"
          :description="bankJob.current_topic ? `正在生成：${bankJob.current_topic}` : ''" />
        <el-progress :percentage="Math.round((bankJob.done / bankJob.total) * 100)" :stroke-width="10" class="bank-progress" />
        <div class="muted">后台生成中，可关闭本窗口做其他事，稍后回来查看进度。</div>
      </template>
      <template v-else-if="bankJob?.finished_at">
        <el-result
          :icon="bankJob.failed === 0 ? 'success' : bankJob.failed < bankJob.total ? 'warning' : 'error'"
          :title="`更新完成：成功 ${bankJob.total - bankJob.failed} / ${bankJob.total} 个知识点`"
        >
          <template #sub-title>
            <div v-if="bankJob.errors?.length" class="bank-errors">
              <div v-for="e in bankJob.errors" :key="e">{{ e }}</div>
            </div>
            <div v-else>新题已替换旧题，下次诊断即生效。</div>
          </template>
          <template #extra>
            <el-button type="primary" @click="bankJob = null">再次更新</el-button>
          </template>
        </el-result>
      </template>
      <template v-else>
        <el-form label-width="90px">
          <el-form-item label="更新范围">
            <el-radio-group v-model="bankScope">
              <el-radio-button value="selected">已勾选（{{ selected.length }}）</el-radio-button>
              <el-radio-button value="all">本学期全部（{{ filteredPlans.length }}）</el-radio-button>
            </el-radio-group>
          </el-form-item>
          <el-form-item label="每点题量">
            <el-select v-model="bankCount" style="width: 120px">
              <el-option v-for="n in [3, 5, 8, 10]" :key="n" :label="`${n} 道/知识点`" :value="n" />
            </el-select>
          </el-form-item>
        </el-form>
        <el-alert type="warning" :closable="false" show-icon title="慎用全量更新"
          description="AI 为每个知识点重新生成诊断题并直接替换旧题；知识点越多耗时越长、消耗 AI 额度越多（约每知识点 30 秒）。生成失败的知识点保留旧题。" />
        <div class="bank-actions">
          <el-button type="primary" :loading="bankStarting" :disabled="!bankTopics.length"
            @click="startBankRefresh">
            开始更新（{{ bankTopics.length }} 个知识点）
          </el-button>
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.diagnose { max-width: 960px; margin: 0 auto; padding: 0 16px 48px; }
.cartoon-empty { display: flex; flex-direction: column; align-items: center; padding: 16px 0 8px; }
.cartoon-empty-text { color: #8a97a8; font-size: 14px; margin: 8px 0 0; }
.q-figure { display: block; max-width: min(100%, 420px); max-height: 280px; margin: 20px auto; }
.report-figure { flex-basis: min(100%, 420px); max-height: 180px; margin: 8px 0; }
.header { display: flex; align-items: baseline; gap: 12px; margin: 4px 0 16px; }
.header h2 { margin: 0; }
.muted { color: var(--el-text-color-secondary); font-size: 13px; }
.spacer { flex: 1; }
.block { margin-bottom: 14px; }
.sel-bar { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.count-line { margin-bottom: 8px; }
.plan-groups { display: block; }
.domain-section { margin-bottom: 18px; }
.domain-head {
  font-weight: 700; font-size: 15px; margin-bottom: 8px;
  padding-left: 8px; border-left: 3px solid var(--el-color-primary);
}
.plan-group { margin-bottom: 12px; }
.group-title { font-weight: 600; margin: 6px 0; color: var(--el-text-color-regular); }
.plan-item { margin-right: 16px; margin-bottom: 4px; }
.actions { display: flex; justify-content: center; gap: 14px; margin: 18px 0 32px; }

.total-progress { margin-bottom: 16px; }
.q-card { margin-bottom: 14px; }
.q-meta { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-bottom: 14px; }
.q-stem { font-size: 16px; line-height: 1.9; margin-bottom: 18px; }
.options { display: flex; flex-direction: column; gap: 4px; align-items: stretch; }
.option { height: auto; padding: 10px 12px; margin-right: 0 !important; border: 1px solid var(--el-border-color-lighter); border-radius: 6px; }
.answer-input { margin-bottom: 6px; }
.large-input :deep(input) { height: 52px; font-size: 18px; }
.submit-row { display: flex; justify-content: center; gap: 14px; margin-top: 18px; }
.self-eval-actions { display: flex; justify-content: center; gap: 14px; margin-top: 14px; }
.reference { margin-top: 14px; padding: 12px 14px; background: var(--el-fill-color-light); border-radius: 6px; line-height: 1.9; }
.ref-title { font-weight: 600; margin-bottom: 4px; }
.judge { margin-top: 18px; }
.judge-detail { margin-top: 6px; }

.rep-row { display: flex; align-items: center; gap: 14px; padding: 12px 0; border-bottom: 1px dashed var(--el-border-color-lighter); }
.rep-row:last-child { border-bottom: none; }
.rep-topic { padding: 12px 0; border-bottom: 1px dashed var(--el-border-color-lighter); }
.rep-topic:last-child { border-bottom: none; }
.rep-topic-head { display: flex; align-items: flex-start; gap: 14px; }
.rep-main { flex: 1; }
.rep-name { display: flex; align-items: center; gap: 8px; margin-bottom: 4px; flex-wrap: wrap; }
.rep-ans { margin-bottom: 4px; }
.rep-path { line-height: 1.7; }
.rep-collapse { border: none; margin-top: 8px; }
.rep-collapse :deep(.el-collapse-item__header) { height: 32px; font-size: 13px; color: var(--el-text-color-secondary); }
.rep-collapse :deep(.el-collapse-item__wrap) { border: none; }
.rep-q { display: flex; flex-wrap: wrap; align-items: baseline; gap: 8px; padding: 6px 0; line-height: 1.7; }
.rep-q-stem { flex: 1; }
.mastered-tags { display: flex; gap: 8px; flex-wrap: wrap; }

.hist-head { display: flex; align-items: center; justify-content: space-between; }
.weak-num { color: var(--el-color-danger); font-weight: 600; }
.rep-meta { margin-bottom: 10px; }
.rep-actions { display: flex; justify-content: center; gap: 12px; }
:deep(.el-table__row) { cursor: pointer; }
.bank-progress { margin: 14px 0 8px; }
.bank-actions { display: flex; justify-content: center; margin-top: 16px; }
.bank-errors { color: var(--el-color-danger); font-size: 13px; line-height: 1.8; }
</style>
