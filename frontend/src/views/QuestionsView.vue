<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useRoute, useRouter } from 'vue-router'
import {
  listQuestions,
  deleteQuestion,
  QUESTION_TYPES,
  DIFFICULTIES,
  STATUSES,
  formatTime,
  type QuestionItem,
} from '../api/questions'
import LatexText from '../components/LatexText.vue'
import Mascot from '../components/Mascot.vue'

const route = useRoute()
const router = useRouter()
const loading = ref(false)
const items = ref<QuestionItem[]>([])
const total = ref(0)

// 从薄弱看板跳转携带的知识点筛选
const topicFilter = ref('')

const filters = reactive({
  keyword: '',
  grade: undefined as number | undefined,
  question_type: '',
  difficulty: '',
  status: '',
  page: 1,
  page_size: 20,
})

async function load(): Promise<void> {
  loading.value = true
  try {
    const res = await listQuestions({
      keyword: filters.keyword || undefined,
      grade: filters.grade,
      question_type: filters.question_type || undefined,
      difficulty: filters.difficulty || undefined,
      status: filters.status || undefined,
      topic_id: topicFilter.value || undefined,
      page: filters.page,
      page_size: filters.page_size,
    })
    items.value = res.items || []
    total.value = res.total
  } catch (e) {
    ElMessage.error('加载失败: ' + (e as Error).message)
  } finally {
    loading.value = false
  }
}

function search(): void {
  filters.page = 1
  load()
}

function clearTopicFilter(): void {
  topicFilter.value = ''
  filters.page = 1
  load()
}

async function remove(row: QuestionItem): Promise<void> {
  await ElMessageBox.confirm('删除后可在回收站找回（30 天）', '确认删除', { type: 'warning' })
  await deleteQuestion(row.id)
  ElMessage.success('已删除')
  load()
}

onMounted(() => {
  const q = route.query.topic_id as string | undefined
  if (q) topicFilter.value = q
  load()
})
</script>

<template>
  <div class="list">
    <div class="toolbar">
      <el-input
        v-model="filters.keyword"
        placeholder="搜索题干 / 解答 / 答案"
        clearable
        style="width: 260px"
        @keyup.enter="search"
        @clear="search"
      >
        <template #append>
          <el-button @click="search">搜索</el-button>
        </template>
      </el-input>
      <el-select v-model="filters.grade" placeholder="年级" clearable style="width: 110px" @change="search">
        <el-option v="n" :key="n" v-for="n in 14" :label="`${n} 年级`" :value="n" />
      </el-select>
      <el-select v-model="filters.question_type" placeholder="题型" clearable style="width: 120px" @change="search">
        <el-option v-for="(name, code) in QUESTION_TYPES" :key="code" :label="name" :value="code" />
      </el-select>
      <el-select v-model="filters.difficulty" placeholder="难度" clearable style="width: 110px" @change="search">
        <el-option v-for="(name, code) in DIFFICULTIES" :key="code" :label="name" :value="code" />
      </el-select>
      <el-select v-model="filters.status" placeholder="状态" clearable style="width: 120px" @change="search">
        <el-option v-for="(name, code) in STATUSES" :key="code" :label="name" :value="code" />
      </el-select>
    </div>

    <div v-if="topicFilter" class="topic-filter-bar">
      <el-tag closable type="primary" effect="plain" @close="clearTopicFilter">
        知识点筛选：{{ items[0]?.topics.find((t) => t.topic_id === topicFilter)?.name || topicFilter }}
      </el-tag>
    </div>

    <el-table :data="items" v-loading="loading" class="table" @row-click="(row: QuestionItem) => router.push(`/questions/${row.id}`)">
      <el-table-column label="题干" min-width="320">
        <template #default="{ row }">
          <div class="stem-cell"><LatexText :text="row.stem" /></div>
        </template>
      </el-table-column>
      <el-table-column label="年级" width="80">
        <template #default="{ row }">{{ row.grade }}</template>
      </el-table-column>
      <el-table-column label="题型" width="90">
        <template #default="{ row }">{{ QUESTION_TYPES[row.question_type] || row.question_type }}</template>
      </el-table-column>
      <el-table-column label="难度" width="80">
        <template #default="{ row }">{{ DIFFICULTIES[row.difficulty] || '—' }}</template>
      </el-table-column>
      <el-table-column label="知识点" min-width="160">
        <template #default="{ row }">
          <el-tag v-for="t in row.topics" :key="t.topic_id" size="small" class="topic">{{ t.topic_id }}</el-tag>
          <span v-if="!row.topics?.length" class="muted">—</span>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag size="small" :type="row.status === 'mastered' ? 'success' : 'info'">
            {{ STATUSES[row.status] || row.status }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="录入时间" width="150">
        <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="90" fixed="right">
        <template #default="{ row }">
          <el-button size="small" type="danger" text @click.stop="remove(row)">删除</el-button>
        </template>
      </el-table-column>
      <template #empty>
        <div class="cartoon-empty">
          <Mascot :size="96" mood="think" />
          <p class="cartoon-empty-text">错题本还是空的，去拍下第一道错题吧！</p>
          <el-button type="primary" @click="router.push('/')">去录入</el-button>
        </div>
      </template>
    </el-table>

    <div class="pager">
      <el-pagination
        v-model:current-page="filters.page"
        :page-size="filters.page_size"
        :total="total"
        layout="total, prev, pager, next"
        @current-change="load"
      />
    </div>
  </div>
</template>

<style scoped>
.list { max-width: 1200px; margin: 0 auto; padding: 0 16px 40px; }
.toolbar { display: flex; gap: 10px; flex-wrap: wrap; margin: 8px 0 14px; }
.topic-filter-bar { margin: 0 0 10px; }
.table { cursor: pointer; }
.stem-cell { max-height: 66px; overflow: hidden; line-height: 1.6; }
.topic { margin: 2px 4px 2px 0; }
.muted { color: var(--el-text-color-placeholder); }
.pager { display: flex; justify-content: flex-end; margin-top: 14px; }
.cartoon-empty { display: flex; flex-direction: column; align-items: center; padding: 20px 0 8px; gap: 4px; }
.cartoon-empty-text { color: #8a97a8; font-size: 14px; margin: 8px 0 10px; }
</style>
