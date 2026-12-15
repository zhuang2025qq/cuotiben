<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  listTrainingQuestions,
  getTrainingQuestion,
  type TrainingQuestion,
  type TrainingQuestionDetail,
} from '../api/training'
import { DIFFICULTIES, QUESTION_TYPES } from '../api/questions'
import LatexText from '../components/LatexText.vue'

const router = useRouter()

const items = ref<TrainingQuestion[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 15
const loading = ref(false)

// 详情抽屉
const detail = ref<TrainingQuestionDetail | null>(null)
const detailLoading = ref(false)
const detailOpen = ref(false)
const imageDialog = ref('')
const imageDialogShow = computed(() => !!imageDialog.value)

function closeImageDialog(): void {
  imageDialog.value = ''
}

async function load(): Promise<void> {
  loading.value = true
  try {
    const res = await listTrainingQuestions({ page: page.value, page_size: pageSize })
    items.value = res.items
    total.value = res.total
  } finally {
    loading.value = false
  }
}

async function openDetail(row: TrainingQuestion): Promise<void> {
  detailLoading.value = true
  detail.value = null
  detailOpen.value = true
  try {
    detail.value = await getTrainingQuestion(row.id)
  } finally {
    detailLoading.value = false
  }
}

function sourceOf(row: TrainingQuestion): string {
  if (row.source_question_id) return '错题变式'
  if (row.from_kg) return '图谱题库'
  return 'AI 生成'
}

function fmtTime(ms: number): string {
  return new Date(ms).toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
}

function fmtDuration(ms: number): string {
  if (ms < 60000) return `${Math.round(ms / 1000)} 秒`
  return `${Math.floor(ms / 60000)} 分 ${Math.round((ms % 60000) / 1000)} 秒`
}

onMounted(load)
</script>

<template>
  <div class="history">
    <div class="header">
      <h2>训练记录</h2>
      <span class="muted">共 {{ total }} 道训练题</span>
      <div class="spacer" />
    </div>

    <el-alert
      v-if="!total && !loading"
      title="还没有训练记录"
      description="从错题详情「生成同类题训练」开始第一次练习。"
      type="info"
      :closable="false"
      class="empty-tip"
    />

    <el-table v-else :data="items" v-loading="loading" @row-click="openDetail" class="table">
      <el-table-column label="题目" min-width="300">
        <template #default="{ row }">
          <span class="stem"><LatexText :text="row.stem.slice(0, 60)" />{{ row.stem.length > 60 ? '…' : '' }}</span>
        </template>
      </el-table-column>
      <el-table-column label="来源" width="100">
        <template #default="{ row }">
          <el-tag :type="row.from_kg ? 'success' : 'primary'" effect="plain" size="small">{{ sourceOf(row) }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="题型" width="80">
        <template #default="{ row }">{{ QUESTION_TYPES[row.question_type] || row.question_type }}</template>
      </el-table-column>
      <el-table-column label="难度" width="80">
        <template #default="{ row }">
          <el-tag v-if="row.difficulty" type="warning" size="small" effect="plain">
            {{ DIFFICULTIES[row.difficulty] || row.difficulty }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="作答" width="90">
        <template #default="{ row }">
          <el-tag v-if="row.answer_count === 0" type="info" size="small">未作答</el-tag>
          <el-tag v-else-if="row.last_correct" type="success" size="small">✓ 对</el-tag>
          <el-tag v-else type="danger" size="small">✗ 错</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="次数" width="70">
        <template #default="{ row }">{{ row.answer_count }}</template>
      </el-table-column>
      <el-table-column label="拍照" width="60">
        <template #default="{ row }">
          <span v-if="row.has_image" title="含书面解答照片">📷</span>
        </template>
      </el-table-column>
      <el-table-column label="时间" width="110">
        <template #default="{ row }">
          <span class="muted">{{ fmtTime(row.created_at) }}</span>
        </template>
      </el-table-column>
    </el-table>

    <el-pagination
      v-if="total > pageSize"
      v-model:current-page="page"
      :page-size="pageSize"
      :total="total"
      layout="prev, pager, next"
      class="pager"
      @current-change="load"
    />

    <!-- 详情抽屉 -->
    <el-drawer v-model="detailOpen" title="训练题详情" size="560px">
      <div v-if="detailLoading" v-loading="true" class="drawer-loading"></div>
      <template v-else-if="detail">
        <div class="d-meta">
          <el-tag size="small">{{ QUESTION_TYPES[detail.question_type] || detail.question_type }}</el-tag>
          <el-tag v-if="detail.difficulty" type="warning" size="small" effect="plain">
            {{ DIFFICULTIES[detail.difficulty] || detail.difficulty }}
          </el-tag>
          <el-tag size="small" :type="detail.from_kg ? 'success' : 'primary'" effect="plain">
            {{ sourceOf(detail) }}
          </el-tag>
          <span v-if="detail.source_topic_name" class="muted">知识点：{{ detail.source_topic_name }}</span>
        </div>

        <div v-if="detail.source_question_stem" class="source-box">
          <div class="ref-title">来源错题</div>
          <LatexText :text="detail.source_question_stem" />
        </div>

        <div class="d-stem"><LatexText :text="detail.stem" /></div>

        <div v-if="detail.options" class="d-options">
          <div v-for="(text, k) in detail.options" :key="k" class="d-option"><b>{{ k }}.</b> <LatexText :text="text" /></div>
        </div>

        <template v-if="detail.records.length">
          <el-divider content-position="left">参考答案与解答</el-divider>
          <div class="reference">
            <div>答案：<b><LatexText :text="detail.answer" /></b></div>
            <div v-if="detail.solution" class="ref-solution"><LatexText :text="detail.solution" /></div>
          </div>

          <el-divider content-position="left">我的作答（{{ detail.records.length }} 次）</el-divider>
          <div v-for="r in detail.records" :key="r.id" class="record">
            <div class="record-head">
              <el-tag :type="r.is_correct ? 'success' : 'danger'" size="small">{{ r.is_correct ? '✓ 对' : '✗ 错' }}</el-tag>
              <span class="muted">{{ fmtTime(r.created_at) }} · 用时 {{ fmtDuration(r.duration_ms) }} · {{ r.judge_method }}</span>
            </div>
            <div class="record-answer"><LatexText :text="r.user_answer || '（未填写文字，见图片）'" /></div>
            <img
              v-if="r.answer_image_path"
              :src="r.answer_image_path"
              class="record-img"
              alt="书面解答"
              @click="imageDialog = r.answer_image_path || ''"
            />
          </div>
        </template>
        <el-alert v-else title="尚未作答" type="info" :closable="false" />
      </template>
    </el-drawer>

    <!-- 图片放大 -->
    <el-dialog :model-value="imageDialogShow" title="书面解答" width="720px" @update:model-value="closeImageDialog">
      <img :src="imageDialog" style="width: 100%" alt="书面解答" />
    </el-dialog>
  </div>
</template>

<style scoped>
.history { max-width: 1000px; margin: 0 auto; padding: 0 16px 48px; }
.header { display: flex; align-items: baseline; gap: 12px; margin: 4px 0 16px; }
.header h2 { margin: 0; }
.spacer { flex: 1; }
.muted { color: var(--el-text-color-secondary); font-size: 13px; }
.empty-tip { margin-bottom: 16px; }
.table { cursor: pointer; }
.stem { font-size: 14px; }
.pager { margin-top: 16px; justify-content: center; }
.drawer-loading { min-height: 200px; }
.d-meta { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-bottom: 14px; }
.source-box { padding: 10px 12px; background: var(--el-fill-color-light); border-radius: 6px; margin-bottom: 14px; font-size: 13px; }
.ref-title { font-weight: 600; margin-bottom: 4px; }
.d-stem { font-size: 16px; line-height: 1.9; margin-bottom: 14px; }
.d-options { display: flex; flex-direction: column; gap: 8px; margin-bottom: 8px; }
.d-option { padding: 8px 10px; border: 1px solid var(--el-border-color-lighter); border-radius: 6px; }
.reference { padding: 12px 14px; background: var(--el-fill-color-light); border-radius: 6px; line-height: 1.9; }
.ref-solution { margin-top: 8px; }
.record { padding: 10px 0; border-bottom: 1px dashed var(--el-border-color-lighter); }
.record:last-child { border-bottom: none; }
.record-head { display: flex; gap: 10px; align-items: center; margin-bottom: 6px; flex-wrap: wrap; }
.record-answer { line-height: 1.7; }
.record-img { margin-top: 8px; max-height: 200px; border-radius: 6px; border: 1px solid var(--el-border-color-lighter); cursor: zoom-in; }
</style>
