<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { useRouter } from 'vue-router'
import { getWeakness, backtraceTopics, type WeaknessItem, type RootCause } from '../api/kg'
import { formatTime } from '../api/questions'

const router = useRouter()
const items = ref<WeaknessItem[]>([])
const loading = ref(true)

// 回溯抽屉
const drawerVisible = ref(false)
const drawerTopic = ref<WeaknessItem | null>(null)
const roots = ref<RootCause[]>([])
const rootsLoading = ref(false)

async function load(): Promise<void> {
  loading.value = true
  try {
    const res = await getWeakness()
    items.value = res.items
  } catch (e) {
    ElMessage.error('加载薄弱看板失败: ' + (e as Error).message)
  } finally {
    loading.value = false
  }
}

function viewQuestions(t: WeaknessItem): void {
  router.push({ path: '/questions', query: { topic_id: t.topic_id } })
}

function startTraining(t: WeaknessItem): void {
  if (t.is_custom) {
    ElMessage.info('自定义知识点暂无图谱训练题，请先在编辑错题时从图谱重新选择')
    return
  }
  router.push({ path: '/training', query: { topic_id: t.topic_id, topic_name: t.name } })
}

async function showBacktrace(t: WeaknessItem): Promise<void> {
  if (t.is_custom) {
    ElMessage.info('自定义知识点暂无图谱信息，建议在编辑错题时从图谱重新选择')
    return
  }
  drawerTopic.value = t
  drawerVisible.value = true
  rootsLoading.value = true
  try {
    const res = await backtraceTopics([t.topic_id])
    roots.value = res.roots.slice(0, 10)
  } catch {
    roots.value = []
  } finally {
    rootsLoading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="weakness">
    <div class="header">
      <h2>薄弱知识点</h2>
      <span class="muted">按错题数量排序，点击查看该知识点错题或先修回溯</span>
    </div>

    <el-empty v-if="!loading && !items.length" description="暂无数据：录入错题并关联知识点后，这里会展示薄弱统计" />

    <el-table v-else :data="items" v-loading="loading" stripe>
      <el-table-column label="知识点" min-width="200">
        <template #default="{ row }">
          <span class="tname">{{ row.name }}</span>
          <el-tag v-if="row.is_custom" size="small" type="info" class="custom-tag">自定义</el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="grade" label="年级" width="80" sortable>
        <template #default="{ row }">{{ row.grade ? row.grade + ' 年级' : '-' }}</template>
      </el-table-column>
      <el-table-column prop="domain" label="领域" width="120" />
      <el-table-column label="错题数" width="100" sortable sort-by="wrong_count">
        <template #default="{ row }">
          <el-badge :value="row.wrong_count" :type="row.wrong_count >= 5 ? 'danger' : row.wrong_count >= 2 ? 'warning' : 'info'" class="count-badge" />
        </template>
      </el-table-column>
      <el-table-column label="AI 标记缺口" width="110" sortable sort-by="gap_count">
        <template #default="{ row }">
          <el-tag v-if="row.gap_count" type="danger" size="small">{{ row.gap_count }} 次</el-tag>
          <span v-else class="muted">-</span>
        </template>
      </el-table-column>
      <el-table-column label="最近错误" width="150" sortable sort-by="last_wrong_at">
        <template #default="{ row }">{{ formatTime(row.last_wrong_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="240">
        <template #default="{ row }">
          <el-button size="small" @click="viewQuestions(row)">查看错题</el-button>
          <el-button size="small" type="primary" plain @click="showBacktrace(row)">先修回溯</el-button>
          <el-button size="small" type="success" plain @click="startTraining(row)">训练</el-button>
        </template>
      </el-table-column>
    </el-table>

    <!-- 回溯抽屉 -->
    <el-drawer v-model="drawerVisible" :title="`「${drawerTopic?.name}」的先修回溯`" size="420px">
      <div v-loading="rootsLoading" class="drawer-body">
        <el-empty v-if="!rootsLoading && !roots.length" description="该知识点没有更基础的先修知识" />
        <div v-for="(r, i) in roots" :key="r.topic_id" class="root-cause">
          <div class="rank">#{{ i + 1 }}</div>
          <div class="rc-main">
            <div class="rc-head">
              <b>{{ r.name }}</b>
              <el-tag size="small" :type="r.wrong_count > 0 ? 'danger' : 'info'">
                {{ r.wrong_count > 0 ? `错过 ${r.wrong_count} 次` : '尚未错过' }}
              </el-tag>
            </div>
            <div class="rc-path">
              <template v-for="(p, j) in r.path" :key="p.topic_id">
                <span :class="{ 'path-end': j === r.path.length - 1 }">{{ p.name }}</span>
                <span v-if="j < r.path.length - 1" class="path-arrow">←</span>
              </template>
            </div>
          </div>
        </div>
        <div class="drawer-tip">
          路径含义：右侧知识点掌握不牢可能是左侧知识出错的根源。建议优先补强标红的薄弱先修点。
        </div>
      </div>
    </el-drawer>
  </div>
</template>

<style scoped>
.weakness { max-width: 1100px; margin: 0 auto; padding: 0 16px 48px; }
.header { display: flex; align-items: baseline; gap: 14px; margin: 4px 0 18px; }
.header h2 { margin: 0; }
.muted { color: var(--el-text-color-secondary); font-size: 13px; }
.tname { font-weight: 500; }
.custom-tag { margin-left: 6px; }
.count-badge :deep(.el-badge__content) { position: static; transform: none; }

.drawer-body { padding: 0 4px; }
.root-cause { display: flex; gap: 12px; padding: 12px 0; border-bottom: 1px dashed var(--el-border-color-lighter); }
.rank { color: var(--el-text-color-secondary); font-weight: 600; width: 32px; flex-shrink: 0; padding-top: 2px; }
.rc-main { flex: 1; }
.rc-head { display: flex; align-items: center; gap: 8px; margin-bottom: 6px; }
.rc-path { font-size: 13px; color: var(--el-text-color-secondary); display: flex; flex-wrap: wrap; gap: 4px; align-items: center; }
.path-arrow { color: var(--el-color-primary); }
.path-end { color: var(--el-color-danger); font-weight: 600; }
.drawer-tip { margin-top: 16px; font-size: 12px; color: var(--el-text-color-secondary); line-height: 1.7; }
</style>
