<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { QUESTION_TYPES, DIFFICULTIES, SUBJECTS, type QuestionInput } from '../api/questions'
import { searchTopics, type KgTopic } from '../api/kg'
import LatexText from './LatexText.vue'

const props = defineProps<{
  modelValue: QuestionInput
  /** 是否来自 AI 提取（显示置信度与保留原图开关） */
  fromExtract?: boolean
  confidence?: number
}>()

const emit = defineEmits<{ (e: 'update:modelValue', v: QuestionInput): void }>()

const input = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v),
})

// ---- 知识点：图谱远程搜索 + 自定义输入兼容 ----
const topicOptions = ref<KgTopic[]>([])
const topicLoading = ref(false)

async function searchKgTopics(query: string): Promise<void> {
  topicLoading.value = true
  try {
    const res = await searchTopics({
      keyword: query || undefined,
      subject: input.value.subject || undefined,
      page_size: 30,
    })
    topicOptions.value = res.items
  } catch {
    topicOptions.value = []
  } finally {
    topicLoading.value = false
  }
}

// 挂载与学科切换时加载初始候选
searchKgTopics('')
watch(
  () => input.value.subject,
  () => searchKgTopics(''),
)

function topicLabel(t: KgTopic): string {
  return `${t.name}（${t.grade}年级${t.domain ? ' · ' + t.domain : ''}）`
}

const optionKeys = ['A', 'B', 'C', 'D']

watch(
  () => input.value.question_type,
  (t) => {
    if (t === 'choice' && !input.value.options) {
      input.value.options = { A: '', B: '', C: '', D: '' }
    }
  },
)
</script>

<template>
  <el-form label-position="top" class="q-form">
    <div class="row">
      <el-form-item label="学科">
        <el-select v-model="input.subject" style="width: 120px">
          <el-option v-for="(name, code) in SUBJECTS" :key="code" :label="name" :value="code" />
        </el-select>
      </el-form-item>
      <el-form-item label="年级">
        <el-input-number v-model="input.grade" :min="1" :max="14" />
      </el-form-item>
      <el-form-item label="题型">
        <el-select v-model="input.question_type" style="width: 130px">
          <el-option v-for="(name, code) in QUESTION_TYPES" :key="code" :label="name" :value="code" />
        </el-select>
      </el-form-item>
      <el-form-item label="难度">
        <el-select v-model="input.difficulty" style="width: 110px" clearable>
          <el-option v-for="(name, code) in DIFFICULTIES" :key="code" :label="name" :value="code" />
        </el-select>
      </el-form-item>
    </div>

    <el-form-item label="题干（支持 LaTeX：行内 $x^2$，行间 $$...$$）">
      <el-input
        v-model="input.stem"
        type="textarea"
        :rows="4"
        placeholder="输入题干，公式用 LaTeX 表示"
      />
      <div v-if="input.stem" class="preview">
        <LatexText :text="input.stem" />
      </div>
    </el-form-item>

    <template v-if="input.question_type === 'choice'">
      <el-form-item v-for="k in optionKeys" :key="k" :label="`选项 ${k}`">
        <el-input v-model="input.options[k]" :placeholder="`选项 ${k} 内容`" />
      </el-form-item>
    </template>

    <div class="row">
      <el-form-item label="学生答案">
        <el-input v-model="input.student_answer" placeholder="学生作答（可留空）" />
      </el-form-item>
      <el-form-item label="正确答案">
        <el-input v-model="input.correct_answer" placeholder="正确答案（可留空）" />
      </el-form-item>
    </div>

    <el-form-item label="参考解答">
      <el-input v-model="input.solution" type="textarea" :rows="3" placeholder="参考解答步骤（可留空）" />
    </el-form-item>

    <el-form-item label="知识点（从图谱搜索选择，或输入回车添加自定义知识点）">
      <el-select
        v-model="input.candidate_topics"
        multiple
        filterable
        remote
        allow-create
        default-first-option
        :remote-method="searchKgTopics"
        :loading="topicLoading"
        placeholder="搜索知识点，如：一元二次方程"
        style="width: 100%"
      >
        <el-option
          v-for="t in topicOptions"
          :key="t.topic_id"
          :label="topicLabel(t)"
          :value="t.name"
        />
      </el-select>
    </el-form-item>

    <div v-if="fromExtract" class="extract-meta">
      <span v-if="confidence !== undefined" class="conf">
        AI 置信度：<el-tag size="small" :type="confidence >= 0.8 ? 'success' : confidence >= 0.5 ? 'warning' : 'danger'">
          {{ (confidence * 100).toFixed(0) }}%
        </el-tag>
      </span>
      <el-switch v-model="input.keep_image" active-text="保留原图" />
    </div>
  </el-form>
</template>

<style scoped>
.q-form { max-width: 860px; }
.row { display: flex; gap: 20px; flex-wrap: wrap; }
.preview {
  margin-top: 8px;
  padding: 10px 12px;
  background: var(--el-fill-color-light);
  border-radius: 6px;
  line-height: 1.8;
  width: 100%;
}
.extract-meta { display: flex; gap: 24px; align-items: center; margin: 8px 0 16px; }
.conf { font-size: 13px; color: var(--el-text-color-secondary); }
</style>
