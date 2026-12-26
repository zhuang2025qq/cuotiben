import { createRouter, createWebHistory } from 'vue-router'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'home', component: () => import('../views/HomeView.vue') },
    { path: '/questions', name: 'questions', component: () => import('../views/QuestionsView.vue') },
    { path: '/questions/:id', name: 'question-detail', component: () => import('../views/QuestionDetailView.vue') },
    { path: '/diagnose', name: 'diagnose', component: () => import('../views/DiagnoseView.vue') },
    { path: '/review', name: 'review', component: () => import('../views/ReviewView.vue') },
    { path: '/papers', name: 'papers', component: () => import('../views/PaperView.vue') },
    { path: '/papers/:id', name: 'paper-detail', component: () => import('../views/PaperDetailView.vue') },
    { path: '/teacher', name: 'teacher', component: () => import('../views/TeacherView.vue') },
    { path: '/kg', name: 'kg-map', component: () => import('../views/KGMapView.vue') },
    // 薄弱看板暂时下线：旧链接/跳转统一重定向到错题本
    { path: '/weakness', redirect: '/questions' },
    { path: '/training', name: 'training', component: () => import('../views/TrainingView.vue') },
    { path: '/training/history', name: 'training-history', component: () => import('../views/TrainingHistoryView.vue') },
    { path: '/usage', name: 'usage', component: () => import('../views/UsageView.vue') },
    { path: '/ima', name: 'ima', component: () => import('../views/ImaView.vue') },
    { path: '/settings', name: 'settings', component: () => import('../views/SettingsView.vue') },
  ],
})

export default router
