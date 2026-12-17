<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useRouter } from 'vue-router'
import { createPaper, listPapers, deletePaper, type PaperListItem } from '../api/paper'
import { SUBJECTS, DIFFICULTIES, QUESTION_TYPES, formatTime } from '../api/questions'

const router = useRouter()
const loading = ref(false)
const creating = ref(false)
const papers = ref<PaperListItem[]>([])

const form = reactive({
  title: '',
  subject: 'math',
  grade: undefined as number | undefined,
  difficulty: '',
  question_type: '',
  count: 10,
})

async function load(): Promise<void> {
  loading.value = true
  try {
    const res = await listPapers(50)
    papers.value = res.items || []
  } catch (e) {
    ElMessage.error('加载试卷失败: ' + (e as Error).message)
  } finally {
    loading.value = false
  }
}

async function generate(): Promise<void> {
  if (creating.value) return
  creating.value = true
  try {
    const p = await createPaper({
      title: form.title || undefined,
      subject: form.subject,
      grade: form.grade,
      difficulty: form.difficulty || undefined,
      question_type: form.question_type || undefined,
      count: form.count,
    })
    ElMessage.success(`已组卷：共 ${p.items.length} 题`)
    router.push(`/papers/${p.id}`)
  } catch (e) {
    ElMessage.error('组卷失败: ' + (e as Error).message)
  } finally {
    creating.value = false
  }
}

async function remove(p: PaperListItem): Promise<void> {
  await ElMessageBox.confirm(`删除试卷「${p.title}」？`, '确认删除', { type: 'warning' })
  await deletePaper(p.id)
  ElMessage.success('已删除')
  load()
}

onMounted(load)
</script>

<template>
  <div class="paper-page">
    <h2>🖨️ 错题组卷</h2>

    <el-card class="gen-card" shadow="never">
      <template #header>生成错题卷</template>
      <el-form :inline="true" label-width="70px">
        <el-form-item label="试卷名">
          <el-input v-model="form.title" placeholder="如：期中错题复习卷" clearable style="width: 200px" />
        </el-form-item>
        <el-form-item label="学科">
          <el-select v-model="form.subject" style="width: 100px">
            <el-option v-for="(name, code) in SUBJECTS" :key="code" :label="name" :value="code" />
          </el-select>
        </el-form-item>
        <el-form-item label="年级">
          <el-select v-model="form.grade" placeholder="不限" clearable style="width: 110px">
            <el-option v-for="n in 14" :key="n" :label="`${n} 年级`" :value="n" />
          </el-select>
        </el-form-item>
        <el-form-item label="难度">
          <el-select v-model="form.difficulty" placeholder="不限" clearable style="width: 110px">
            <el-option v-for="(name, code) in DIFFICULTIES" :key="code" :label="name" :value="code" />
          </el-select>
        </el-form-item>
        <el-form-item label="题型">
          <el-select v-model="form.question_type" placeholder="不限" clearable style="width: 120px">
            <el-option v-for="(name, code) in QUESTION_TYPES" :key="code" :label="name" :value="code" />
          </el-select>
        </el-form-item>
        <el-form-item label="题数">
          <el-input-number v-model="form.count" :min="1" :max="50" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="creating" @click="generate">生成试卷</el-button>
        </el-form-item>
      </el-form>
      <p class="hint">随机从符合条件的错题中抽题；也可以在「错题本」里勾选题目后组成试卷。</p>
    </el-card>

    <h3 class="section">已有试卷</h3>
    <el-table v-loading="loading" :data="papers" @row-click="(p: PaperListItem) => router.push(`/papers/${p.id}`)">
      <el-table-column prop="title" label="标题" min-width="200" />
      <el-table-column label="学科" width="80">
        <template #default="{ row }">{{ SUBJECTS[row.subject] || row.subject }}</template>
      </el-table-column>
      <el-table-column label="年级" width="70">
        <template #default="{ row }">{{ row.grade || '—' }}</template>
      </el-table-column>
      <el-table-column prop="count" label="题数" width="70" />
      <el-table-column label="创建时间" width="160">
        <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="90">
        <template #default="{ row }">
          <el-button size="small" type="danger" text @click.stop="remove(row)">删除</el-button>
        </template>
      </el-table-column>
      <template #empty>
        <el-empty description="还没有试卷，上方选择条件生成第一张吧" />
      </template>
    </el-table>
  </div>
</template>

<style scoped>
.paper-page { max-width: 1080px; margin: 0 auto; padding: 8px 16px 48px; }
.gen-card { margin: 10px 0 22px; }
.hint { color: var(--el-text-color-secondary); font-size: 13px; margin: 4px 0 0; }
.section { margin: 8px 0 10px; font-size: 16px; }
:deep(.el-table__row) { cursor: pointer; }
</style>
