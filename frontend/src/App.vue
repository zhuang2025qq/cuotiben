<script setup lang="ts">
import { useRoute } from 'vue-router'
import { computed } from 'vue'
import Mascot from './components/Mascot.vue'

const route = useRoute()
const active = computed(() => {
  if (route.path === '/') return '/'
  if (route.path.startsWith('/questions')) return '/questions'
  if (route.path.startsWith('/diagnose')) return '/diagnose'
  if (route.path.startsWith('/review')) return '/review'
  if (route.path.startsWith('/papers')) return '/papers'
  if (route.path.startsWith('/teacher')) return '/teacher'
  if (route.path.startsWith('/kg')) return '/kg'
  if (route.path.startsWith('/training')) return '/training/history'
  if (route.path.startsWith('/usage')) return '/usage'
  if (route.path.startsWith('/ima')) return '/ima'
  if (route.path.startsWith('/settings')) return '/settings'
  return route.path
})
</script>

<template>
  <div class="app">
    <header class="topbar">
      <div class="brand">
        <Mascot :size="34" mood="happy" class="brand-mascot" />
        <span class="brand-name">错题本</span>
      </div>
      <nav class="nav">
        <RouterLink to="/" class="nav-link" :class="{ active: active === '/' }">📝 录入</RouterLink>
        <RouterLink to="/questions" class="nav-link" :class="{ active: active === '/questions' }">📚 错题本</RouterLink>
        <RouterLink to="/diagnose" class="nav-link" :class="{ active: active === '/diagnose' }">🔍 知识诊断</RouterLink>
        <RouterLink to="/review" class="nav-link" :class="{ active: active === '/review' }">🔁 复习</RouterLink>
        <RouterLink to="/papers" class="nav-link" :class="{ active: active === '/papers' }">🖨️ 组卷</RouterLink>
        <RouterLink to="/teacher" class="nav-link" :class="{ active: active === '/teacher' }">🦉 问老师</RouterLink>
        <RouterLink to="/kg" class="nav-link" :class="{ active: active === '/kg' }">🗺️ 知识图谱</RouterLink>
        <RouterLink to="/training/history" class="nav-link" :class="{ active: active === '/training/history' }">✏️ 训练记录</RouterLink>
        <RouterLink to="/usage" class="nav-link" :class="{ active: active === '/usage' }">📊 AI 用量</RouterLink>
        <RouterLink to="/ima" class="nav-link" :class="{ active: active === '/ima' }">☁️ 云资料库</RouterLink>
        <RouterLink to="/settings" class="nav-link" :class="{ active: active === '/settings' }">⚙️ 设置</RouterLink>
      </nav>
    </header>
    <main class="main">
      <RouterView />
    </main>
  </div>
</template>

<style>
* { box-sizing: border-box; }
body {
  margin: 0;
  font-family: -apple-system, 'PingFang SC', 'Helvetica Neue', sans-serif;
  color: #3d4a5c;
}
#app { min-height: 100vh; }

.topbar {
  display: flex;
  align-items: center;
  gap: 28px;
  padding: 0 24px;
  height: 60px;
  background: rgba(255, 255, 255, 0.92);
  backdrop-filter: blur(8px);
  border-bottom: 2px solid #f4e9d4;
  position: sticky;
  top: 0;
  z-index: 10;
}
.brand { display: flex; align-items: center; gap: 8px; }
.brand-mascot { animation: none; }
.brand-name {
  font-size: 19px;
  font-weight: 800;
  letter-spacing: 1px;
  background: linear-gradient(120deg, #4d9df8, #9b7bf3);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}
.nav { display: flex; gap: 6px; height: 100%; align-items: center; }
.nav-link {
  display: flex;
  align-items: center;
  padding: 6px 14px;
  color: #5b6b80;
  text-decoration: none;
  font-size: 14.5px;
  font-weight: 600;
  border-radius: 999px;
  transition: all 0.15s;
}
.nav-link:hover { color: #4d9df8; background: #eef5fe; }
.nav-link.active {
  color: #fff;
  background: linear-gradient(120deg, #4d9df8, #6fb0f9);
  box-shadow: 0 3px 10px rgba(77, 157, 248, 0.35);
}
.main { padding-top: 20px; }
</style>
