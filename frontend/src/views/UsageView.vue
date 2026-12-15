<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { getUsageReport, type UsageReport } from '../api/usage'

const TASK_NAMES: Record<string, string> = {
  extract: '拍照提取',
  diagnose: '错因诊断',
  generate: '同类题生成',
  teacher_chat: '问老师答疑',
}

const days = ref(30)
const loading = ref(false)
const report = ref<UsageReport | null>(null)

const summary = computed(() => report.value?.summary)
const byTask = computed(() => report.value?.by_task || [])
const daily = computed(() => report.value?.daily || [])
const recent = computed(() => report.value?.recent || [])

// 图表数据：日峰值（按输入+输出总 token 计）
const dailyMax = computed(() =>
  Math.max(1, ...daily.value.map((d) => d.prompt_tokens + d.completion_tokens)),
)

function taskName(t: string): string {
  return TASK_NAMES[t] || t
}

function fmtNum(n: number | undefined): string {
  if (n === undefined || n === null) return '0'
  return n.toLocaleString('zh-CN')
}

function fmtTime(ms: number): string {
  return new Date(ms).toLocaleString('zh-CN', { hour12: false })
}

function fmtDuration(ms: number): string {
  if (ms >= 60000) return `${Math.floor(ms / 60000)}分${Math.round((ms % 60000) / 1000)}秒`
  if (ms >= 1000) return `${(ms / 1000).toFixed(1)}秒`
  return `${ms}毫秒`
}

async function refresh(): Promise<void> {
  loading.value = true
  try {
    report.value = await getUsageReport(days.value)
  } catch (e) {
    ElMessage.error('加载用量数据失败: ' + (e as Error).message)
  } finally {
    loading.value = false
  }
}

onMounted(refresh)
</script>

<template>
  <div class="usage" v-loading="loading">
    <div class="head">
      <h2>AI 用量</h2>
      <div class="head-right">
        <el-radio-group v-model="days" size="small" @change="refresh">
          <el-radio-button :value="7">近 7 天</el-radio-button>
          <el-radio-button :value="30">近 30 天</el-radio-button>
          <el-radio-button :value="90">近 90 天</el-radio-button>
        </el-radio-group>
        <el-button size="small" @click="refresh">刷新</el-button>
      </div>
    </div>

    <!-- 汇总卡片 -->
    <div class="cards" v-if="summary">
      <div class="card">
        <div class="card-label">调用次数</div>
        <div class="card-value">{{ fmtNum(summary.calls) }}</div>
        <div class="card-sub">成功 {{ summary.success }} · 失败 {{ summary.failed }}</div>
      </div>
      <div class="card">
        <div class="card-label">输入 tokens</div>
        <div class="card-value">{{ fmtNum(summary.prompt_tokens) }}</div>
        <div class="card-sub">发送给模型的上下文</div>
      </div>
      <div class="card">
        <div class="card-label">输出 tokens</div>
        <div class="card-value">{{ fmtNum(summary.completion_tokens) }}</div>
        <div class="card-sub">模型生成的内容</div>
      </div>
      <div class="card">
        <div class="card-label">总 tokens</div>
        <div class="card-value">{{ fmtNum(summary.prompt_tokens + summary.completion_tokens) }}</div>
        <div class="card-sub">计费依据（输入 + 输出）</div>
      </div>
    </div>
    <el-alert v-if="summary && summary.calls > 0 && summary.prompt_tokens === 0" type="info" :closable="false" show-icon
      title="旧版本调用未记录 token 明细，以下统计仅包含本版本升级后的调用" class="notice" />

    <!-- 按任务类型 -->
    <div class="section" v-if="byTask.length">
      <h3>按功能分类</h3>
      <el-table :data="byTask" size="small">
        <el-table-column label="功能" min-width="110">
          <template #default="{ row }">{{ taskName(row.task_type) }}</template>
        </el-table-column>
        <el-table-column prop="calls" label="调用" width="70" />
        <el-table-column label="成功率" width="90">
          <template #default="{ row }">
            {{ row.calls ? Math.round((row.success / row.calls) * 100) : 0 }}%
          </template>
        </el-table-column>
        <el-table-column label="输入 tokens" width="110">
          <template #default="{ row }">{{ fmtNum(row.prompt_tokens) }}</template>
        </el-table-column>
        <el-table-column label="输出 tokens" width="110">
          <template #default="{ row }">{{ fmtNum(row.completion_tokens) }}</template>
        </el-table-column>
        <el-table-column label="平均耗时" width="100">
          <template #default="{ row }">{{ fmtDuration(row.avg_duration_ms) }}</template>
        </el-table-column>
        <el-table-column label="token 占比" min-width="160">
          <template #default="{ row }">
            <div class="bar-track">
              <div
                class="bar"
                :style="{
                  width:
                    (100 * (row.prompt_tokens + row.completion_tokens)) /
                      Math.max(1, ...byTask.map((t) => t.prompt_tokens + t.completion_tokens)) +
                    '%',
                }"
              />
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>
    <el-empty v-else-if="!loading" description="暂无 AI 调用记录" :image-size="80" />

    <!-- 每日趋势（纯 CSS 柱状图，不引入图表库） -->
    <div class="section" v-if="daily.length">
      <h3>每日用量（tokens）</h3>
      <div class="chart">
        <div v-for="d in daily" :key="d.date" class="chart-col">
          <div class="chart-stack">
            <div class="seg out" :style="{ height: (100 * d.completion_tokens) / dailyMax + '%' }" />
            <div class="seg in" :style="{ height: (100 * d.prompt_tokens) / dailyMax + '%' }" />
          </div>
          <div class="chart-date">{{ d.date.slice(5) }}</div>
          <div class="chart-tip">{{ d.date }}：输入 {{ fmtNum(d.prompt_tokens) }} · 输出 {{ fmtNum(d.completion_tokens) }}</div>
        </div>
      </div>
      <div class="legend">
        <span class="dot in"></span>输入
        <span class="dot out"></span>输出
      </div>
    </div>

    <!-- 最近调用 -->
    <div class="section" v-if="recent.length">
      <h3>最近调用（最多 50 条）</h3>
      <el-table :data="recent" size="small">
        <el-table-column label="时间" width="150">
          <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="功能" width="100">
          <template #default="{ row }">{{ taskName(row.task_type) }}</template>
        </el-table-column>
        <el-table-column prop="model" label="模型" min-width="100" show-overflow-tooltip />
        <el-table-column label="状态" width="80">
          <template #default="{ row }">
            <el-tag :type="row.status === 'success' ? 'success' : 'danger'" size="small">
              {{ row.status === 'success' ? '成功' : '失败' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="耗时" width="90">
          <template #default="{ row }">{{ fmtDuration(row.duration_ms) }}</template>
        </el-table-column>
        <el-table-column label="输入" width="90">
          <template #default="{ row }">{{ row.prompt_tokens ? fmtNum(row.prompt_tokens) : '-' }}</template>
        </el-table-column>
        <el-table-column label="输出" width="90">
          <template #default="{ row }">{{ row.completion_tokens ? fmtNum(row.completion_tokens) : '-' }}</template>
        </el-table-column>
        <el-table-column prop="error" label="错误信息" min-width="160" show-overflow-tooltip />
      </el-table>
    </div>
  </div>
</template>

<style scoped>
.usage {
  max-width: 1080px;
  margin: 0 auto;
  padding: 0 16px 24px;
}
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
}
.head h2 { margin: 0; font-size: 18px; }
.head-right { display: flex; gap: 10px; align-items: center; }

.cards {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 12px;
  margin-bottom: 16px;
}
.card {
  background: #fff;
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  padding: 14px 16px;
}
.card-label { font-size: 13px; color: #909399; }
.card-value { font-size: 24px; font-weight: 700; margin: 4px 0 2px; }
.card-sub { font-size: 12px; color: #909399; }
.notice { margin-bottom: 16px; }

.section {
  background: #fff;
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  padding: 14px 16px;
  margin-bottom: 16px;
}
.section h3 { margin: 0 0 12px; font-size: 15px; }

.bar-track {
  background: #f0f2f5;
  border-radius: 4px;
  height: 10px;
  overflow: hidden;
}
.bar {
  height: 100%;
  background: #409eff;
  border-radius: 4px;
}

.chart {
  display: flex;
  align-items: flex-end;
  gap: 6px;
  height: 180px;
  padding-top: 8px;
}
.chart-col {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  height: 100%;
  min-width: 0;
  position: relative;
}
.chart-stack {
  flex: 1;
  width: 60%;
  max-width: 36px;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  border-radius: 4px 4px 0 0;
  overflow: hidden;
}
.seg { width: 100%; }
.seg.in { background: #79bbff; }
.seg.out { background: #409eff; }
.chart-date {
  font-size: 11px;
  color: #909399;
  margin-top: 6px;
  white-space: nowrap;
}
.chart-tip {
  display: none;
  position: absolute;
  bottom: 100%;
  background: #303133;
  color: #fff;
  font-size: 12px;
  padding: 4px 8px;
  border-radius: 4px;
  white-space: nowrap;
  z-index: 5;
}
.chart-col:hover .chart-tip { display: block; }

.legend { display: flex; align-items: center; gap: 6px; font-size: 12px; color: #909399; margin-top: 10px; }
.dot { width: 10px; height: 10px; border-radius: 2px; display: inline-block; margin-left: 10px; }
.dot.in { background: #79bbff; }
.dot.out { background: #409eff; }
</style>
