<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { useRouter } from 'vue-router'
import {
  getKnowledgeMap,
  getTopicDetail,
  backtraceTopics,
  type KgMapDomain,
  type KgMapTopic,
  type KgTopicDetail,
  type RootCause,
} from '../api/kg'
import LatexText from '../components/LatexText.vue'

const router = useRouter()

const grade = ref(4)
const subject = ref<'math' | 'english'>('math')
const domains = ref<KgMapDomain[]>([])
const loading = ref(false)
const GRADES = Array.from({ length: 14 }, (_, i) => i + 1)

const SUBJECTS: { value: 'math' | 'english'; label: string }[] = [
  { value: 'math', label: '数学' },
  { value: 'english', label: '英语' },
]

// 课标领域主色（学科主线视觉区分）
const DOMAIN_COLORS: Record<string, string> = {
  数与代数: '#409EFF',
  图形与几何: '#67C23A',
  统计与概率: '#E6A23C',
  综合与实践: '#9B59B6',
  语音: '#409EFF',
  词汇: '#E6A23C',
  语法: '#F56C6C',
  话题与功能: '#67C23A',
}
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

// 各学科可用年级（英语三年级起点）
const GRADE_RANGE: Record<string, [number, number]> = {
  math: [1, 14],
  english: [3, 9],
}
const gradeOptions = computed(() => {
  const [lo, hi] = GRADE_RANGE[subject.value] || [1, 14]
  return Array.from({ length: hi - lo + 1 }, (_, i) => i + lo)
})

function domainColor(name: string): string {
  return DOMAIN_COLORS[name] || '#909399'
}

// 领域按课标顺序排序
const sortedDomains = computed(() =>
  [...domains.value].sort((a, b) => {
    const oa = DOMAIN_ORDER[a.name] ?? 99
    const ob = DOMAIN_ORDER[b.name] ?? 99
    return oa - ob
  }),
)

const totalTopics = computed(() => domains.value.reduce((n, d) => n + d.count, 0))
const totalQuestions = computed(() =>
  domains.value.reduce(
    (n, d) =>
      n +
      d.semesters.reduce(
        (m, s) => m + s.chapters.reduce((k, c) => k + c.topics.reduce((q, t) => q + t.question_count, 0), 0),
        0,
      ),
    0,
  ),
)

async function load(): Promise<void> {
  loading.value = true
  try {
    domains.value = await getKnowledgeMap(grade.value, subject.value)
    localStorage.setItem('kgmap.grade', String(grade.value))
    localStorage.setItem('kgmap.subject', subject.value)
  } catch (e) {
    ElMessage.error('加载知识图谱失败: ' + (e as Error).message)
  } finally {
    loading.value = false
  }
}

/** 切换学科：年级切到该学科可用范围并重新加载 */
function onSubjectChange(): void {
  const [lo, hi] = GRADE_RANGE[subject.value] || [1, 14]
  if (grade.value < lo || grade.value > hi) grade.value = lo
  void load()
}

// ---------- 知识点详情抽屉 ----------
const drawerVisible = ref(false)
const drawerLoading = ref(false)
const detail = ref<KgTopicDetail | null>(null)
const prereqs = ref<RootCause[]>([])

async function openTopic(t: KgMapTopic): Promise<void> {
  drawerVisible.value = true
  drawerLoading.value = true
  detail.value = null
  prereqs.value = []
  try {
    const [d, b] = await Promise.all([
      getTopicDetail(t.topic_id),
      backtraceTopics([t.topic_id], 2).catch(() => ({ roots: [] as RootCause[] })),
    ])
    detail.value = d
    prereqs.value = b.roots || []
  } catch (e) {
    ElMessage.error('加载知识点详情失败')
  } finally {
    drawerLoading.value = false
  }
}

function goTraining(): void {
  if (!detail.value) return
  const id = detail.value.topic_id
  const name = encodeURIComponent(detail.value.name)
  void router.push(`/training?topic_id=${id}&topic_name=${name}`)
}

onMounted(() => {
  const savedSubject = localStorage.getItem('kgmap.subject')
  if (savedSubject === 'english' || savedSubject === 'math') subject.value = savedSubject
  const saved = localStorage.getItem('kgmap.grade')
  if (saved) {
    const n = parseInt(saved, 10)
    const [lo, hi] = GRADE_RANGE[subject.value] || [1, 14]
    if (n >= lo && n <= hi) grade.value = n
  }
  void load()
})
</script>

<template>
  <div class="kgmap">
    <div class="header">
      <h2>知识图谱</h2>
      <span class="muted">学科领域 → 学期 → 课本单元 → 知识点（点击知识点看详情）</span>
    </div>

    <el-card class="block">
      <div class="sel-bar">
        <span>学科：</span>
        <el-radio-group v-model="subject" @change="onSubjectChange">
          <el-radio-button v-for="s in SUBJECTS" :key="s.value" :value="s.value">{{ s.label }}</el-radio-button>
        </el-radio-group>
        <el-divider direction="vertical" />
        <span>年级：</span>
        <el-select v-model="grade" style="width: 120px" @change="load">
          <el-option v-for="g in gradeOptions" :key="g" :label="`${g} 年级`" :value="g" />
        </el-select>
        <div class="spacer" />
        <span class="muted">
          共 <b>{{ totalTopics }}</b> 个知识点 · <b>{{ totalQuestions }}</b> 道题
        </span>
      </div>
    </el-card>

    <!-- 领域分区（学科主线）-->
    <div v-loading="loading">
      <el-card v-for="d in sortedDomains" :key="d.name" class="block domain-card">
        <template #header>
          <div class="domain-header">
            <span class="domain-dot" :style="{ background: domainColor(d.name) }" />
            <b class="domain-name" :style="{ color: domainColor(d.name) }">{{ d.name }}</b>
            <span class="muted">{{ d.count }} 个知识点</span>
          </div>
        </template>

        <div v-for="sem in d.semesters" :key="sem.name" class="semester">
          <div class="semester-title">
            <span class="semester-badge" :style="{ background: domainColor(d.name) + '1a', color: domainColor(d.name) }">
              {{ sem.name }}学期
            </span>
          </div>
          <div class="chapter-grid">
            <div v-for="ch in sem.chapters" :key="ch.name" class="chapter">
              <div class="chapter-title">{{ ch.name }}</div>
              <div class="topic-chips">
                <button
                  v-for="t in ch.topics"
                  :key="t.topic_id"
                  class="topic-chip"
                  :style="{ 'border-color': domainColor(d.name) + '55' }"
                  :title="t.description || t.name"
                  @click="openTopic(t)"
                >
                  {{ t.name }}
                  <span class="chip-count" :style="{ background: domainColor(d.name) + '1a', color: domainColor(d.name) }">
                    {{ t.question_count }}
                  </span>
                </button>
              </div>
            </div>
          </div>
        </div>
      </el-card>
    </div>

    <!-- 知识点详情抽屉 -->
    <el-drawer v-model="drawerVisible" :title="detail?.name || '知识点详情'" size="420px">
      <div v-loading="drawerLoading">
        <template v-if="detail">
          <div class="d-meta">
            <el-tag :color="domainColor(detail.domain)" effect="dark" style="border: none">{{ detail.domain }}</el-tag>
            <el-tag type="info">{{ detail.grade }} 年级 · {{ detail.semester }}学期</el-tag>
            <el-tag v-if="detail.chapter" type="info" effect="plain">{{ detail.chapter }}</el-tag>
          </div>
          <p v-if="detail.description" class="d-desc"><LatexText :text="detail.description" /></p>
          <el-divider content-position="left">掌握标准</el-divider>
          <ul v-if="detail.mastery_criteria?.length" class="d-criteria">
            <li v-for="(m, i) in detail.mastery_criteria" :key="i"><LatexText :text="m" /></li>
          </ul>
          <div v-else class="muted">（暂无）</div>

          <template v-if="prereqs.length">
            <el-divider content-position="left">先修知识链</el-divider>
            <div v-for="r in prereqs" :key="r.topic_id" class="d-path">
              {{ r.path.map((p) => p.name).join(' ← ') }}
            </div>
          </template>

          <div class="d-actions">
            <el-button type="primary" size="large" @click="goTraining">去训练</el-button>
          </div>
        </template>
      </div>
    </el-drawer>
  </div>
</template>

<style scoped>
.kgmap { max-width: 1080px; margin: 0 auto; padding: 0 16px 48px; }
.header { display: flex; align-items: baseline; gap: 12px; margin: 4px 0 16px; }
.header h2 { margin: 0; }
.muted { color: var(--el-text-color-secondary); font-size: 13px; }
.spacer { flex: 1; }
.block { margin-bottom: 14px; }
.sel-bar { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }

.domain-header { display: flex; align-items: center; gap: 10px; }
.domain-dot { width: 10px; height: 10px; border-radius: 50%; display: inline-block; }
.domain-name { font-size: 16px; }

.semester { margin-bottom: 14px; }
.semester:last-child { margin-bottom: 0; }
.semester-title { margin-bottom: 10px; }
.semester-badge { display: inline-block; padding: 2px 10px; border-radius: 10px; font-size: 13px; font-weight: 600; }

.chapter-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(320px, 1fr)); gap: 14px; }
.chapter-title { font-weight: 600; font-size: 13px; color: var(--el-text-color-regular); margin-bottom: 8px; }
.topic-chips { display: flex; flex-wrap: wrap; gap: 8px; }
.topic-chip {
  display: inline-flex; align-items: center; gap: 6px;
  padding: 6px 10px; font-size: 13px; line-height: 1.4;
  background: #fff; border: 1px solid var(--el-border-color); border-radius: 8px;
  cursor: pointer; transition: all 0.15s; font-family: inherit; color: var(--el-text-color-primary);
}
.topic-chip:hover { transform: translateY(-1px); box-shadow: 0 2px 8px rgba(0,0,0,0.08); }
.chip-count { padding: 0 6px; border-radius: 8px; font-size: 11px; }

.d-meta { display: flex; gap: 8px; flex-wrap: wrap; margin-bottom: 12px; }
.d-desc { line-height: 1.8; font-size: 14px; }
.d-criteria { padding-left: 18px; line-height: 1.9; font-size: 14px; margin: 0; }
.d-path { line-height: 2; font-size: 14px; color: var(--el-text-color-regular); }
.d-actions { margin-top: 20px; display: flex; justify-content: center; }
</style>
