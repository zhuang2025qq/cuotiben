<script setup lang="ts">
import { computed, ref } from 'vue'

/**
 * 拍照后的图片预览裁剪组件：
 * 在照片上拖拽矩形框选要识别的区域，确认后导出裁剪 JPEG；
 * 也可一键全图识别或重拍。仅前端 canvas 裁剪，不产生网络请求。
 */
const props = defineProps<{ src: string }>()
const emit = defineEmits<{
  (e: 'confirm', blob: Blob | null): void // null 表示全图
  (e: 'cancel'): void
}>()

const MIN_SELECT_PX = 32 // 小于该显示尺寸的选区视为误触，自动清除

const imgRef = ref<HTMLImageElement | null>(null)
const stageRef = ref<HTMLDivElement | null>(null)
const imgReady = ref(false)

interface Rect {
  x: number
  y: number
  w: number
  h: number
}
const rect = ref<Rect | null>(null)
let dragStart: { x: number; y: number } | null = null

const maskPath = computed(() => {
  const r = rect.value
  if (!r || !stageRef.value) return ''
  const W = stageRef.value.clientWidth
  const H = stageRef.value.clientHeight
  // evenodd：外层全图矩形挖去选区，形成半透明遮罩
  return `M0,0 H${W} V${H} H0 Z M${r.x},${r.y} h${r.w} v${r.h} h${-r.w} Z`
})

const selStyle = computed(() => {
  const r = rect.value
  if (!r) return {}
  return { left: `${r.x}px`, top: `${r.y}px`, width: `${r.w}px`, height: `${r.h}px` }
})

/** 选区对应的原图像素尺寸提示 */
const sizeLabel = computed(() => {
  const r = rect.value
  const img = imgRef.value
  if (!r || !img || !img.clientWidth) return ''
  const s = img.naturalWidth / img.clientWidth
  return `${Math.round(r.w * s)} × ${Math.round(r.h * s)} px`
})

function stagePoint(e: PointerEvent): { x: number; y: number } | null {
  const stage = stageRef.value
  if (!stage) return null
  const b = stage.getBoundingClientRect()
  return {
    x: Math.min(Math.max(e.clientX - b.left, 0), b.width),
    y: Math.min(Math.max(e.clientY - b.top, 0), b.height),
  }
}

function onDown(e: PointerEvent): void {
  if (!imgReady.value) return
  const p = stagePoint(e)
  if (!p) return
  dragStart = p
  rect.value = { x: p.x, y: p.y, w: 0, h: 0 }
  stageRef.value?.setPointerCapture(e.pointerId)
}

function onMove(e: PointerEvent): void {
  if (!dragStart) return
  const p = stagePoint(e)
  if (!p) return
  rect.value = {
    x: Math.min(dragStart.x, p.x),
    y: Math.min(dragStart.y, p.y),
    w: Math.abs(p.x - dragStart.x),
    h: Math.abs(p.y - dragStart.y),
  }
}

function onUp(): void {
  dragStart = null
  const r = rect.value
  if (r && (r.w < MIN_SELECT_PX || r.h < MIN_SELECT_PX)) rect.value = null
}

/** 裁剪选区导出 JPEG Blob */
function cropToBlob(): Promise<Blob | null> {
  const img = imgRef.value
  const r = rect.value
  if (!img || !r || !img.clientWidth) return Promise.resolve(null)
  const s = img.naturalWidth / img.clientWidth
  const sx = Math.round(r.x * s)
  const sy = Math.round(r.y * s)
  const sw = Math.max(1, Math.round(r.w * s))
  const sh = Math.max(1, Math.round(r.h * s))
  const canvas = document.createElement('canvas')
  canvas.width = sw
  canvas.height = sh
  const ctx = canvas.getContext('2d')
  if (!ctx) return Promise.resolve(null)
  ctx.drawImage(img, sx, sy, sw, sh, 0, 0, sw, sh)
  return new Promise((resolve) => canvas.toBlob((b) => resolve(b), 'image/jpeg', 0.92))
}

async function confirmCrop(): Promise<void> {
  if (!rect.value) return
  const blob = await cropToBlob()
  if (!blob) {
    rect.value = null
    return
  }
  emit('confirm', blob)
}

function confirmFull(): void {
  emit('confirm', null)
}

function onImgLoad(): void {
  imgReady.value = true
  rect.value = null
}
</script>

<template>
  <div class="cropper">
    <p class="tip">在照片上拖拽框选要识别的题目区域，也可直接全图识别</p>
    <div class="stage-wrap">
      <div ref="stageRef" class="stage" @pointerdown="onDown" @pointermove="onMove" @pointerup="onUp" @pointercancel="onUp">
        <img
          ref="imgRef"
          :src="props.src"
          class="photo"
          draggable="false"
          alt="拍照预览"
          @load="onImgLoad"
        />
        <svg v-if="rect" class="overlay"><path :d="maskPath" fill-rule="evenodd" /></svg>
        <div v-if="rect" class="sel" :style="selStyle"></div>
        <span v-if="rect" class="size-tag" :style="{ left: `${rect.x}px`, top: `${Math.max(rect.y - 26, 0)}px` }">
          {{ sizeLabel }}
        </span>
      </div>
    </div>
    <div class="btns">
      <el-button @click="emit('cancel')">重拍</el-button>
      <el-button @click="confirmFull">全图识别</el-button>
      <el-button type="primary" :disabled="!rect" @click="confirmCrop">识别所选区域</el-button>
    </div>
  </div>
</template>

<style scoped>
.cropper { display: flex; flex-direction: column; gap: 14px; }
.tip { color: var(--el-text-color-secondary); font-size: 13px; text-align: center; margin: 0; }
.stage-wrap { display: flex; justify-content: center; }
.stage { position: relative; display: inline-block; touch-action: none; cursor: crosshair; user-select: none; }
.photo { display: block; max-width: 100%; max-height: 60vh; border-radius: 6px; }
.overlay { position: absolute; inset: 0; width: 100%; height: 100%; pointer-events: none; }
.overlay path { fill: rgba(0, 0, 0, 0.45); }
.sel { position: absolute; border: 2px solid var(--el-color-primary); border-radius: 2px; pointer-events: none; box-shadow: 0 0 0 9999px rgba(0, 0, 0, 0); }
.size-tag { position: absolute; background: rgba(0, 0, 0, 0.65); color: #fff; font-size: 12px; line-height: 20px; padding: 2px 8px; border-radius: 3px; pointer-events: none; white-space: nowrap; }
.btns { display: flex; justify-content: center; gap: 14px; }
</style>
