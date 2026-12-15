<script setup lang="ts">
import { computed } from 'vue'
import katex from 'katex'

const props = defineProps<{ text: string }>()

function escapeHtml(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

/** 将文本按 $$...$$ / $...$ 拆分，公式用 KaTeX 渲染，文本 HTML 转义。
 *  AI 输出常用 LaTeX 标准定界符：先归一化 \[...\] → $$...$$，\(...\) → $...$ */
const html = computed(() => {
  const src = (props.text || '')
    .replace(/\\\[([\s\S]+?)\\\]/g, (_m, f) => `$$${f}$$`)
    .replace(/\\\(([\s\S]+?)\\\)/g, (_m, f) => `$${f}$`)
  let out = ''
  let last = 0
  const re = /\$\$([\s\S]+?)\$\$|\$([^$\n]+?)\$/g
  let m: RegExpExecArray | null
  while ((m = re.exec(src)) !== null) {
    out += escapeHtml(src.slice(last, m.index))
    const formula = m[1] ?? m[2] ?? ''
    const display = m[1] !== undefined
    try {
      out += katex.renderToString(formula, {
        displayMode: display,
        throwOnError: false,
        strict: false,
      })
    } catch {
      out += escapeHtml(m[0])
    }
    last = m.index + m[0].length
  }
  out += escapeHtml(src.slice(last))
  return out
})
</script>

<template>
  <span class="latex-text" v-html="html"></span>
</template>

<style scoped>
.latex-text :deep(.katex-display) {
  margin: 8px 0;
  overflow-x: auto;
}
</style>
