<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { listDueReviews, answerReview, type ReviewItem } from '../api/review'
import { getQuestion, type QuestionDetail } from '../api/questions'
import LatexText from '../components/LatexText.vue'

const loading = ref(false)
const items = ref<ReviewItem[]>([])
const total = ref(0)
const index = ref(0)
const revealed = ref(false)
const answering = ref(false)
const detail = ref<QuestionDetail | null>(null)
const finished = ref(false)
const lastMessage = ref('')

const current = computed(() => items.value[index.value] || null)
const stageText = (s: number): string => (s === 0 ? '第 1 轮' : s === 1 ? '第 2 轮' : '第 3 轮')
const progress = computed(() => (items.value.length ? Math.round(((index.value) / items.value.length) * 100) : 0))

async function load(): Promise<void> {
  loading.value = true
  try {
    const res = await listDueReviews({ limit: 50 })
    items.value = res.items || []
    total.value = res.total
    index.value = 0
    finished.value = items.value.length === 0
    revealed.value = false
    detail.value = null
  } catch (e) {
    ElMessage.error('加载今日复习失败: ' + (e as Error).message)
  } finally {
    loading.value = false
  }
}

async function reveal(): Promise<void> {
  if (!current.value) return
  revealed.value = true
  // 加载答案与解析（仅在点击查看后请求详情）
  try {
    detail.value = await getQuestion(current.value.id)
  } catch {
    detail.value = null
  }
}

async function submit(correct: boolean): Promise<void> {
  if (!current.value || answering.value) return
  answering.value = true
  try {
    const res = await answerReview(current.value.id, correct)
    lastMessage.value = res.message
    ElMessage.success(res.message)
    // 进入下一题
    detail.value = null
    revealed.value = false
    index.value += 1
    if (index.value >= items.value.length) {
      finished.value = true
    }
  } catch (e) {
    ElMessage.error('提交失败: ' + (e as Error).message)
  } finally {
    answering.value = false
  }
}

function restart(): void {
  load()
}

onMounted(load)
</script>

<template>
  <div class="review" v-loading="loading">
    <div class="head">
      <h2>🔁 今日复习</h2>
      <div class="head-right">
        <span class="count">今日待复习 <b>{{ total }}</b> 题</span>
        <el-button size="small" @click="load">刷新</el-button>
      </div>
    </div>

    <!-- 空状态 -->
    <el-empty v-if="!loading && finished && items.length === 0" description="今天没有到期复习的错题，继续加油！" />

    <!-- 全部完成 -->
    <el-result
      v-else-if="finished && items.length > 0"
      icon="success"
      title="今日复习完成 🎉"
      :sub-title="lastMessage || '做得很棒，明天记得回来复习哦！'"
    >
      <template #extra>
        <el-button @click="load">再刷新看看</el-button>
        <el-button type="primary" @click="$router.push('/questions')">去错题本</el-button>
      </template>
    </el-result>

    <!-- 正在复习 -->
    <div v-else-if="current" class="card-wrap">
      <el-progress :percentage="progress" :show-text="false" class="progress" />
      <div class="meta">
        <el-tag size="small" type="info">{{ stageText(current.review_stage) }}</el-tag>
        <el-tag size="small">{{ current.subject === 'english' ? '英语' : '数学' }}</el-tag>
        <el-tag size="small" type="warning">{{ current.grade }} 年级</el-tag>
        <span class="idx">{{ index + 1 }} / {{ items.length }}</span>
      </div>

      <el-card class="question-card" shadow="hover">
        <div class="stem">
          <LatexText :text="current.stem" />
        </div>

        <div v-if="current.topics?.length" class="topics">
          <el-tag v-for="t in current.topics" :key="t.topic_id" size="small" effect="plain" round>
            {{ t.name }}
          </el-tag>
        </div>

        <template v-if="revealed && detail">
          <el-divider />
          <div class="answer-row"><span class="label">正确答案</span><LatexText :text="detail.correct_answer || '（无）'" /></div>
          <div v-if="detail.solution" class="answer-row">
            <span class="label">参考解析</span><LatexText :text="detail.solution" />
          </div>
        </template>
      </el-card>

      <div v-if="!revealed" class="actions">
        <el-button type="primary" size="large" @click="reveal">查看答案，我来判断对错</el-button>
      </div>
      <div v-else class="actions">
        <el-button type="success" size="large" :loading="answering" @click="submit(true)">✅ 答对了</el-button>
        <el-button type="danger" size="large" :loading="answering" @click="submit(false)">❌ 答错了</el-button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.review { max-width: 760px; margin: 0 auto; padding: 16px 16px 48px; }
.head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 12px; }
.head-right { display: flex; align-items: center; gap: 12px; }
.count { color: var(--el-text-color-secondary); font-size: 14px; }
.count b { color: var(--el-color-primary); font-size: 18px; }
.progress { margin-bottom: 12px; }
.meta { display: flex; align-items: center; gap: 8px; margin-bottom: 10px; }
.idx { margin-left: auto; color: var(--el-text-color-secondary); font-size: 13px; }
.question-card { padding: 4px 4px 8px; }
.stem { font-size: 17px; line-height: 1.9; }
.topics { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 12px; }
.answer-row { display: flex; gap: 10px; margin: 8px 0; line-height: 1.8; }
.label { flex: none; color: var(--el-text-color-secondary); font-size: 13px; width: 60px; padding-top: 3px; }
.actions { display: flex; gap: 14px; justify-content: center; margin-top: 20px; }
</style>
