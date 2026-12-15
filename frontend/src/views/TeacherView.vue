<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import LatexText from '../components/LatexText.vue'
import Mascot from '../components/Mascot.vue'
import {
  createTeacherSession,
  deleteTeacherSession,
  getTeacherSession,
  listTeacherSessions,
  sendTeacherMessage,
  type TeacherMessage,
  type TeacherSession,
} from '../api/teacher'

const route = useRoute()

// ---------- 会话列表 ----------
const sessions = ref<TeacherSession[]>([])
const current = ref<TeacherSession | null>(null)
const messages = ref<TeacherMessage[]>([])
const loadingSession = ref(false)

async function refreshSessions(): Promise<void> {
  try {
    sessions.value = (await listTeacherSessions()) || []
  } catch (e) {
    ElMessage.error('加载会话列表失败: ' + (e as Error).message)
  }
}

async function openSession(s: TeacherSession): Promise<void> {
  if (sending.value || s.id === current.value?.id) return
  current.value = s
  messages.value = []
  loadingSession.value = true
  try {
    const { messages: msgs } = await getTeacherSession(s.id)
    messages.value = msgs || []
    scrollToEnd()
  } catch (e) {
    ElMessage.error('加载对话失败: ' + (e as Error).message)
  } finally {
    loadingSession.value = false
  }
}

async function removeSession(s: TeacherSession): Promise<void> {
  await ElMessageBox.confirm(`删除对话「${s.title}」？`, '提示', { type: 'warning' })
  try {
    await deleteTeacherSession(s.id)
    if (current.value?.id === s.id) {
      current.value = null
      messages.value = []
    }
    await refreshSessions()
    ElMessage.success('已删除')
  } catch (e) {
    ElMessage.error('删除失败: ' + (e as Error).message)
  }
}

// ---------- 新建对话 ----------
const dialogVisible = ref(false)
const newGrade = ref(Number(localStorage.getItem('teacher.grade')) || 3)
const pendingLink = ref<{ question_id?: string; topic_id?: string; grade?: number }>({})
const creating = ref(false)

const GRADE_OPTIONS = Array.from({ length: 12 }, (_, i) => i + 1)

function openCreateDialog(link?: { question_id?: string; topic_id?: string; grade?: number }): void {
  pendingLink.value = link || {}
  if (link?.grade && link.grade >= 1 && link.grade <= 12) newGrade.value = link.grade
  dialogVisible.value = true
}

async function createSession(): Promise<void> {
  creating.value = true
  try {
    const s = await createTeacherSession({
      grade: newGrade.value,
      question_id: pendingLink.value.question_id,
      topic_id: pendingLink.value.topic_id,
    })
    localStorage.setItem('teacher.grade', String(newGrade.value))
    dialogVisible.value = false
    await refreshSessions()
    await openSession(s)
  } catch (e) {
    ElMessage.error('创建对话失败: ' + (e as Error).message)
  } finally {
    creating.value = false
  }
}

// ---------- 对话 ----------
const input = ref('')
const sending = ref(false)
const listEl = ref<HTMLElement | null>(null)

const canSend = computed(() => !!current.value && !sending.value && input.value.trim().length > 0)

async function send(): Promise<void> {
  const s = current.value
  const content = input.value.trim()
  if (!s || !content || sending.value) return
  sending.value = true
  input.value = ''
  messages.value.push({
    id: 'local_' + Date.now(),
    session_id: s.id,
    role: 'user',
    content,
    created_at: Date.now(),
  })
  scrollToEnd()
  try {
    const reply = await sendTeacherMessage(s.id, content)
    messages.value.push(reply)
    s.title = s.title === '新对话' ? content.slice(0, 20) : s.title
    s.updated_at = Date.now()
    // 列表按最近更新排序：把当前会话挪到最前
    sessions.value = [s, ...sessions.value.filter((x) => x.id !== s.id)]
  } catch (e: unknown) {
    const err = e as {
      code?: string
      response?: { status?: number; data?: { message?: string } }
      message?: string
    }
    if (err.response?.status === 503) {
      ElMessage.error('AI 尚未配置，请先到「设置」页完成 AI 配置')
    } else if (err.code === 'ECONNABORTED' || (err.message || '').includes('timeout')) {
      // 请求超时：后端已脱离请求取消，AI 仍会完成并落库，轮询捞回回复
      ElMessage.warning('老师思考的时间有点长，正在等待结果…')
      await waitLateReply(s)
    } else {
      ElMessage.error('发送失败: ' + (err.response?.data?.message || err.message))
    }
  } finally {
    sending.value = false
    scrollToEnd()
  }
}

// waitLateReply 请求超时后轮询会话详情，等待后端完成落库的回复（最长 3 分钟）。
async function waitLateReply(s: TeacherSession): Promise<void> {
  const deadline = Date.now() + 180000
  while (Date.now() < deadline) {
    await new Promise((r) => setTimeout(r, 3000))
    try {
      const { messages: msgs } = await getTeacherSession(s.id)
      const list = msgs || []
      // 服务端末条为老师回复且比本地（旧消息+刚发的问题）多 → 回复已到
      if (list.length > messages.value.length && list[list.length - 1]?.role === 'assistant') {
        messages.value = list
        s.title = s.title === '新对话' ? (list[0]?.content.slice(0, 20) || s.title) : s.title
        s.updated_at = Date.now()
        sessions.value = [s, ...sessions.value.filter((x) => x.id !== s.id)]
        ElMessage.success('老师的回复到了')
        return
      }
    } catch {
      // 轮询失败忽略，继续等
    }
  }
  ElMessage.error('等待超时。老师的回复可能仍在处理，稍后重新打开该对话查看')
}

function onInputKeydown(e: KeyboardEvent): void {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    void send()
  }
}

function scrollToEnd(): void {
  void nextTick(() => {
    const el = listEl.value
    if (el) el.scrollTop = el.scrollHeight
  })
}

watch(() => messages.value.length, scrollToEnd)

// ---------- 入口 ----------
const contextTip = computed(() => {
  const s = current.value
  if (!s) return ''
  if (s.question_id) return '本对话关联了你的错题，老师会结合这道题的情况讲解'
  if (s.topic_id) return '本对话关联了知识点，老师会围绕该知识点辅导'
  return ''
})

onMounted(async () => {
  await refreshSessions()
  // 从错题详情 / 知识图谱跳转带入关联：自动弹新建框
  const q = route.query
  if (q.question_id || q.topic_id) {
    openCreateDialog({
      question_id: q.question_id ? String(q.question_id) : undefined,
      topic_id: q.topic_id ? String(q.topic_id) : undefined,
      grade: q.grade ? Number(q.grade) : undefined,
    })
  }
})
</script>

<template>
  <div class="teacher">
    <!-- 左侧：会话列表 -->
    <aside class="side">
      <el-button type="primary" class="new-btn" @click="openCreateDialog()">＋ 新的对话</el-button>
      <div class="session-list">
        <div
          v-for="s in sessions"
          :key="s.id"
          class="session-item"
          :class="{ active: s.id === current?.id }"
          @click="openSession(s)"
        >
          <div class="session-title">{{ s.title }}</div>
          <div class="session-meta">
            <el-tag size="small" type="info">{{ s.grade }} 年级</el-tag>
            <span v-if="s.question_id" class="link-mark">错题</span>
            <span v-else-if="s.topic_id" class="link-mark">知识点</span>
          </div>
          <el-button
            class="session-del"
            link
            type="danger"
            size="small"
            @click.stop="removeSession(s)"
          >
            删除
          </el-button>
        </div>
        <div v-if="!sessions.length" class="empty-hint">还没有对话，点上方按钮开始提问</div>
      </div>
    </aside>

    <!-- 右侧：对话区 -->
    <section class="chat">
      <template v-if="current">
        <div class="chat-head">
          <div class="chat-title">{{ current.title }}</div>
          <div class="chat-sub">
            {{ current.grade }} 年级数学 · 苏格拉底式引导（先提示思路，你多想一步再问）
          </div>
        </div>
        <el-alert v-if="contextTip" :title="contextTip" type="info" :closable="false" class="ctx-tip" show-icon />

        <div ref="listEl" class="msg-list" v-loading="loadingSession">
          <div v-for="m in messages" :key="m.id" class="msg-row" :class="m.role">
            <div v-if="m.role === 'assistant'" class="avatar teacher-avatar">
              <Mascot :size="42" />
            </div>
            <div class="bubble">
              <LatexText :text="m.content" />
            </div>
            <div v-if="m.role === 'user'" class="avatar student-avatar">我</div>
          </div>
          <div v-if="sending" class="msg-row assistant">
            <div class="avatar teacher-avatar">
              <Mascot :size="42" mood="think" />
            </div>
            <div class="bubble typing">
              <span class="tdot"></span><span class="tdot"></span><span class="tdot"></span>
            </div>
          </div>
          <div v-if="!messages.length && !loadingSession" class="empty-chat">
            <Mascot :size="110" mood="happy" />
            <p class="empty-title">嗨！我是你的专属老师 🦉</p>
            <p class="empty-sub">有不会的题？拍照录入错题本后从详情页来提问，<br />或直接在这里问我，我会一步一步引导你想明白！</p>
          </div>
        </div>

        <div class="input-area">
          <el-input
            v-model="input"
            type="textarea"
            :rows="2"
            resize="none"
            maxlength="2000"
            show-word-limit
            placeholder="输入你的问题（Enter 发送，Shift+Enter 换行）"
            :disabled="sending"
            @keydown="onInputKeydown"
          />
          <el-button type="primary" :disabled="!canSend" :loading="sending" @click="send">
            发送
          </el-button>
        </div>
      </template>
      <div v-else class="chat-placeholder">
        <el-empty description="选择左侧对话，或新建一个对话开始答疑" />
      </div>
    </section>

    <!-- 新建对话 -->
    <el-dialog v-model="dialogVisible" title="新的对话" width="380px">
      <el-form label-width="70px">
        <el-form-item label="年级">
          <el-select v-model="newGrade" style="width: 140px">
            <el-option v-for="g in GRADE_OPTIONS" :key="g" :label="`${g} 年级`" :value="g" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="pendingLink.question_id" label="关联">
          <el-tag>将结合该错题讲解</el-tag>
        </el-form-item>
        <el-form-item v-else-if="pendingLink.topic_id" label="关联">
          <el-tag>将围绕该知识点辅导</el-tag>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="creating" @click="createSession">开始提问</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.teacher {
  display: flex;
  gap: 16px;
  max-width: 1080px;
  margin: 0 auto;
  padding: 0 16px 24px;
  height: calc(100vh - 72px);
}

/* 左侧列表 */
.side {
  width: 250px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.new-btn { width: 100%; }
.session-list {
  flex: 1;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.session-item {
  position: relative;
  background: #fff;
  border: 2px solid #f0e7d8;
  border-radius: 14px;
  padding: 10px 34px 10px 12px;
  cursor: pointer;
  transition: border-color 0.15s, transform 0.15s;
}
.session-item:hover { border-color: #ffe08a; transform: translateY(-1px); }
.session-item.active { border-color: #4d9df8; box-shadow: 0 3px 10px rgba(77, 157, 248, 0.2); }
.session-title {
  font-size: 14px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.session-meta { display: flex; align-items: center; gap: 6px; margin-top: 6px; }
.link-mark {
  font-size: 12px;
  color: #e6a23c;
}
.session-del {
  position: absolute;
  right: 6px;
  top: 50%;
  transform: translateY(-50%);
  opacity: 0;
  transition: opacity 0.15s;
}
.session-item:hover .session-del { opacity: 1; }
.empty-hint {
  color: var(--el-text-color-secondary);
  font-size: 13px;
  text-align: center;
  padding: 24px 0;
}

/* 右侧对话 */
.chat {
  flex: 1;
  min-width: 0;
  background: rgba(255, 255, 255, 0.96);
  border: 1px solid #f0e7d8;
  border-radius: 18px;
  box-shadow: 0 6px 18px rgba(96, 132, 190, 0.08);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.chat-head { padding: 14px 18px 8px; }
.chat-title { font-size: 16px; font-weight: 600; }
.chat-sub { font-size: 12px; color: var(--el-text-color-secondary); margin-top: 4px; }
.ctx-tip { margin: 8px 18px 0; }
.msg-list {
  flex: 1;
  overflow-y: auto;
  padding: 16px 18px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.msg-row { display: flex; align-items: flex-end; gap: 10px; }
.msg-row.user { justify-content: flex-end; }
.msg-row.assistant { justify-content: flex-start; }

/* 头像 */
.avatar {
  flex-shrink: 0;
  width: 42px;
  height: 42px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
}
.teacher-avatar { background: #eaf5ff; box-shadow: 0 2px 6px rgba(77, 157, 248, 0.25); }
.teacher-avatar :deep(svg) { width: 42px; height: 42px; animation: none; }
.student-avatar {
  background: linear-gradient(140deg, #ffb84d, #f98f4d);
  color: #fff;
  font-size: 15px;
  font-weight: 800;
  box-shadow: 0 2px 6px rgba(249, 143, 77, 0.35);
}

.bubble {
  max-width: 72%;
  padding: 10px 16px;
  font-size: 15px;
  line-height: 1.7;
  white-space: pre-line;
  word-break: break-word;
}
/* 学生：天蓝气泡，右上小尾巴 */
.msg-row.user .bubble {
  background: linear-gradient(135deg, #4d9df8, #6fb0f9);
  color: #fff;
  border-radius: 18px 18px 4px 18px;
  box-shadow: 0 3px 10px rgba(77, 157, 248, 0.28);
}
/* 老师：白底 + 柠檬黄描边，左下小尾巴 */
.msg-row.assistant .bubble {
  background: #fffdf5;
  border: 2px solid #ffe08a;
  color: #3d4a5c;
  border-radius: 18px 18px 18px 4px;
  box-shadow: 0 3px 10px rgba(247, 181, 44, 0.15);
}

/* 思考动画：三点跳动 */
.typing { display: flex; gap: 6px; padding: 14px 18px; }
.tdot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #f7b52c;
  animation: tjump 1.2s ease-in-out infinite;
}
.tdot:nth-child(2) { animation-delay: 0.15s; }
.tdot:nth-child(3) { animation-delay: 0.3s; }
@keyframes tjump {
  0%, 60%, 100% { transform: translateY(0); opacity: 0.5; }
  30% { transform: translateY(-6px); opacity: 1; }
}

.empty-chat {
  margin: auto;
  text-align: center;
  padding: 24px 0;
}
.empty-title {
  font-size: 17px;
  font-weight: 800;
  color: #3d4a5c;
  margin: 12px 0 6px;
}
.empty-sub {
  font-size: 13.5px;
  color: #8a97a8;
  line-height: 1.8;
  margin: 0;
}
.input-area {
  display: flex;
  gap: 10px;
  align-items: flex-end;
  padding: 12px 14px;
  border-top: 1px solid #ebeef5;
}
.input-area .el-button { height: 54px; }
.chat-placeholder { flex: 1; display: flex; align-items: center; justify-content: center; }
</style>
