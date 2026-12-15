<script setup lang="ts">
// 吉祥物：戴眼镜的猫头鹰老师（纯 SVG，无外部资源）
// mood: normal 微笑 | happy 开心（眯眼笑）| think 思考（歪头 + 思考泡）
withDefaults(defineProps<{
  size?: number
  mood?: 'normal' | 'happy' | 'think'
}>(), {
  size: 96,
  mood: 'normal',
})
</script>

<template>
  <svg
    :width="size"
    :height="size"
    viewBox="0 0 120 120"
    fill="none"
    xmlns="http://www.w3.org/2000/svg"
    class="mascot"
    :class="'mood-' + mood"
  >
    <!-- 思考泡（仅 think） -->
    <g class="thought">
      <circle cx="102" cy="18" r="7" fill="#ffffff" stroke="#f0c34e" stroke-width="2.5" />
      <circle cx="92" cy="32" r="4" fill="#f0c34e" />
      <circle cx="85" cy="41" r="2.5" fill="#f0c34e" opacity="0.8" />
    </g>
    <!-- 身体 -->
    <ellipse cx="60" cy="68" rx="42" ry="45" fill="#5da7e0" />
    <!-- 耳羽 -->
    <path d="M26 36 Q20 18 34 24 Q30 30 36 40 Z" fill="#5da7e0" />
    <path d="M94 36 Q100 18 86 24 Q90 30 84 40 Z" fill="#5da7e0" />
    <!-- 肚皮 -->
    <ellipse cx="60" cy="76" rx="27" ry="31" fill="#eaf5ff" />
    <!-- 肚皮纹路 -->
    <path d="M48 62 Q60 70 72 62" stroke="#cfe4f7" stroke-width="3" stroke-linecap="round" fill="none" />
    <path d="M48 74 Q60 82 72 74" stroke="#cfe4f7" stroke-width="3" stroke-linecap="round" fill="none" />
    <!-- 翅膀 -->
    <ellipse cx="17" cy="72" rx="9" ry="22" fill="#3f8ccc" transform="rotate(-12 17 72)" />
    <ellipse cx="103" cy="72" rx="9" ry="22" fill="#3f8ccc" transform="rotate(12 103 72)" />
    <!-- 眼睛 -->
    <circle cx="43" cy="52" r="15" fill="#ffffff" />
    <circle cx="77" cy="52" r="15" fill="#ffffff" />
    <circle class="pupil" cx="45" cy="53" r="6" fill="#2d3a4a" />
    <circle class="pupil" cx="75" cy="53" r="6" fill="#2d3a4a" />
    <circle cx="47.5" cy="50.5" r="2" fill="#ffffff" />
    <circle cx="77.5" cy="50.5" r="2" fill="#ffffff" />
    <!-- 眼镜 -->
    <circle cx="43" cy="52" r="17" stroke="#f0a53e" stroke-width="3" fill="none" />
    <circle cx="77" cy="52" r="17" stroke="#f0a53e" stroke-width="3" fill="none" />
    <path d="M60 52 Q60 46 60 46" stroke="#f0a53e" stroke-width="3" />
    <path d="M26 50 L17 47" stroke="#f0a53e" stroke-width="3" stroke-linecap="round" />
    <path d="M94 50 L103 47" stroke="#f0a53e" stroke-width="3" stroke-linecap="round" />
    <!-- 嘴/喙 -->
    <path v-if="mood === 'happy'" d="M52 66 Q60 74 68 66 Z" fill="#f0a53e" />
    <path v-else-if="mood === 'think'" d="M54 68 Q60 66 66 68" stroke="#f0a53e" stroke-width="3" stroke-linecap="round" fill="none" />
    <path v-else d="M53 66 Q60 73 67 66 Z" fill="#f0a53e" />
    <!-- 腮红 -->
    <ellipse cx="34" cy="62" rx="5" ry="3" fill="#ffc2b0" opacity="0.85" />
    <ellipse cx="86" cy="62" rx="5" ry="3" fill="#ffc2b0" opacity="0.85" />
    <!-- 爪子 -->
    <path d="M48 112 L44 118 M48 112 L52 118 M48 112 L48 118" stroke="#f0a53e" stroke-width="3" stroke-linecap="round" />
    <path d="M72 112 L68 118 M72 112 L76 118 M72 112 L72 118" stroke="#f0a53e" stroke-width="3" stroke-linecap="round" />
    <!-- 学士帽 -->
    <g>
      <rect x="42" y="14" width="36" height="8" rx="3" fill="#3d4a5c" />
      <path d="M60 6 L88 16 L60 24 L32 16 Z" fill="#4d5f78" />
      <circle cx="86" cy="18" r="2.5" fill="#f7b52c" />
      <path d="M86 18 Q90 30 86 36" stroke="#f7b52c" stroke-width="2" fill="none" />
    </g>
  </svg>
</template>

<style scoped>
.mascot { display: block; }
.thought { opacity: 0; transition: opacity 0.3s; }
.mood-think .thought { opacity: 1; }
.mascot { animation: bob 3s ease-in-out infinite; }
@keyframes bob {
  0%, 100% { transform: translateY(0); }
  50% { transform: translateY(-4px); }
}
</style>
