<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { useRoute } from 'vue-router'
import {
  getPaper,
  submitPaperResults,
  type PaperDetail,
  type PaperItem,
} from '../api/paper'
import { QUESTION_TYPES, formatTime } from '../api/questions'
import LatexText from '../components/LatexText.vue'

const route = useRoute()
const loading = ref(false)
const paper = ref<PaperDetail | null>(null)
const showAnswers = ref(true)
const printing = ref(false)
const submitting = ref(false)
const summary = ref<{ total: number; correct_count: number; mastered: string[] } | null>(null)

// 作答结果：题目 id → true(对)/false(错)/undefined(未填)
const answers = reactive<Record<string, boolean | undefined>>({})

const optionKeys = (opts?: Record<string, string>): string[] =>
  opts ? Object.keys(opts).sort() : []

const filledCount = computed(() =>
  paper.value ? paper.value.items.filter((it) => answers[it.id] !== undefined).length : 0,
)

async function load(): Promise<void> {
  loading.value = true
  try {
    paper.value = await getPaper(route.params.id as string)
    for (const it of paper.value.items) {
      if (answers[it.id] === undefined) answers[it.id] = undefined
    }
  } catch (e) {
    ElMessage.error('加载试卷失败: ' + (e as Error).message)
  } finally {
    loading.value = false
  }
}

function optionLetter(k: string): string {
  return k.length > 1 ? k : k
}

function doPrint(): void {
  printing.value = true
  // 等样式切换后调用打印
  setTimeout(() => {
    window.print()
    printing.value = false
  }, 60)
}

async function submit(): Promise<void> {
  if (!paper.value || submitting.value) return
  const arr = paper.value.items
    .filter((it) => answers[it.id] !== undefined)
    .map((it) => ({ question_id: it.id, correct: answers[it.id] as boolean }))
  if (arr.length === 0) {
    ElMessage.warning('请先标记每道题的对错')
    return
  }
  submitting.value = true
  try {
    summary.value = await submitPaperResults(paper.value.id, arr)
    ElMessage.success(`已回填 ${summary.value.total} 题，答对 ${summary.value.correct_count} 题`)
  } catch (e) {
    ElMessage.error('回填失败: ' + (e as Error).message)
  } finally {
    submitting.value = false
  }
}

function itype(q: string): string {
  return QUESTION_TYPES[q] || q
}

onMounted(load)
</script>

<template>
  <div class="pd" v-loading="loading">
    <div class="toolbar no-print">
      <el-button @click="$router.push('/papers')">← 返回试卷列表</el-button>
      <el-button type="primary" @click="doPrint">🖨️ 打印 / 导出 PDF</el-button>
      <el-switch v-model="showAnswers" active-text="显示答案与解析" inactive-text="仅题目" />
      <span class="muted">打印时自动隐藏按钮与导航栏</span>
    </div>

    <template v-if="paper">
      <div class="sheet">
        <header class="sheet-head">
          <h1>{{ paper.title }}</h1>
          <div class="meta">
            {{ paper.subject === 'english' ? '英语' : '数学' }}
            <template v-if="paper.grade"> · {{ paper.grade }} 年级</template>
            · 共 {{ paper.items.length }} 题
            <span class="no-print"> · 创建 {{ formatTime(paper.created_at) }}</span>
          </div>
          <div class="name-line">姓名：____________　日期：____________　得分：________</div>
        </header>

        <ol class="questions">
          <li v-for="(it, i) in paper.items" :key="it.id" class="q">
            <div class="q-head">
              <span class="q-no">{{ i + 1 }}.</span>
              <span class="q-type">{{ it ? itype(it.question_type) : '' }}</span>
            </div>
            <div class="q-stem">
              <LatexText :text="it.stem" />
            </div>
            <el-image
              v-if="it.original_image_path"
              :src="'/images/' + it.original_image_path"
              fit="contain"
              class="q-img"
              :preview-src-list="['/images/' + it.original_image_path]"
            />

            <div v-if="it.options && Object.keys(it.options).length" class="q-options">
              <div v-for="k in optionKeys(it.options)" :key="k" class="opt">
                <span class="opt-letter">{{ optionLetter(k) }}.</span>
                <LatexText :text="it.options![k]" />
              </div>
            </div>

            <div v-if="showAnswers" class="q-answer">
              <div><span class="ans-label">答案：</span><LatexText :text="it.correct_answer || '—'" /></div>
              <div v-if="it.solution" class="sol">
                <span class="ans-label">解析：</span><LatexText :text="it.solution" />
              </div>
            </div>

            <!-- 作答回填（屏幕交互，不打印） -->
            <div v-if="!printing" class="q-fill no-print">
              <span class="fill-label">作答结果：</span>
              <el-radio-group v-model="answers[it.id]" size="small">
                <el-radio-button :value="true">✅ 对</el-radio-button>
                <el-radio-button :value="false">❌ 错</el-radio-button>
              </el-radio-group>
            </div>
          </li>
        </ol>
      </div>

      <div class="footer-bar no-print">
        <span class="muted">已标记 {{ filledCount }} / {{ paper.items.length }} 题</span>
        <el-button type="primary" :loading="submitting" @click="submit">回填作答结果</el-button>
      </div>

      <el-alert
        v-if="summary"
        class="no-print"
        type="success"
        :closable="false"
        show-icon
        :title="`已回填 ${summary.total} 题，答对 ${summary.correct_count} 题`"
      >
        <template v-if="summary.mastered.length" #default>
          本次变为「已掌握」的错题：{{ summary.mastered.length }} 道
        </template>
      </el-alert>
    </template>
  </div>
</template>

<style scoped>
.pd { max-width: 900px; margin: 0 auto; padding: 8px 16px 60px; }
.toolbar { display: flex; align-items: center; gap: 14px; margin: 10px 0 18px; flex-wrap: wrap; }
.muted { color: var(--el-text-color-secondary); font-size: 13px; }
.sheet { background: #fff; border: 1px solid #e8edf5; border-radius: 10px; padding: 28px 32px 36px; }
.sheet-head { text-align: center; margin-bottom: 8px; }
.sheet-head h1 { margin: 0 0 8px; font-size: 22px; }
.meta { color: #7c8aa0; font-size: 13px; }
.name-line { margin-top: 12px; color: #5b6b80; font-size: 14px; letter-spacing: 0.5px; }
.questions { list-style: none; padding: 0; margin: 18px 0 0; }
.q { padding: 16px 0; border-bottom: 1px dashed #dde5f0; }
.q:last-child { border-bottom: 0; }
.q-head { display: flex; align-items: center; gap: 8px; margin-bottom: 6px; }
.q-no { font-weight: 700; }
.q-type { font-size: 12px; color: #8291a6; border: 1px solid #dbe3ee; border-radius: 4px; padding: 0 5px; }
.q-stem { line-height: 1.9; font-size: 15.5px; }
.q-img { max-width: 320px; margin: 8px 0; border-radius: 6px; border: 1px solid #e8edf5; }
.q-options { margin-top: 8px; display: grid; gap: 4px; }
.opt { display: flex; gap: 6px; line-height: 1.7; }
.opt-letter { color: #6b7c92; }
.q-answer { margin-top: 10px; background: #f7fafd; border-left: 3px solid #4d9df8; padding: 8px 12px; border-radius: 4px; line-height: 1.8; }
.ans-label { color: #4a5a70; font-weight: 600; }
.sol { margin-top: 2px; }
.q-fill { margin-top: 8px; display: flex; align-items: center; gap: 8px; }
.fill-label { color: var(--el-text-color-secondary); font-size: 13px; }
.footer-bar { display: flex; align-items: center; justify-content: flex-end; gap: 12px; margin: 18px 0 12px; }

@media print {
  :global(.topbar) { display: none !important; }
  .no-print { display: none !important; }
  .pd { max-width: none; padding: 0; }
  .sheet { border: 0; border-radius: 0; padding: 0; }
  .q { break-inside: avoid; }
  .q-answer { border-left-color: #888; background: #f5f5f5; }
}
</style>
