<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as Service from '../bindings/sessiondock/internal/app/service'
import type { Overview, Project, Settings, WSLState } from '../bindings/sessiondock/internal/app/models'
import type { Session } from '../bindings/sessiondock/internal/model/models'
import ProjectNode from './components/ProjectNode.vue'
import type { TreeNode } from './types'

interface ProjectView {
  project: Project
  sessions: Session[]
  lastActive: number
}

const overview = ref<Overview | null>(null)
const wslState = ref<WSLState | null>(null)
const activeSource = ref<'local' | 'wsl'>(localStorage.getItem('sm.source') === 'wsl' ? 'wsl' : 'local')
const syncingWSL = ref(false)
const wslError = ref('')
const settings = ref<Settings>({ codexExePath: '' })
const loading = ref(true)
const busyId = ref('')
const errorMsg = ref('')
const toast = ref('')
const toastIsError = ref(false)
let toastTimer: ReturnType<typeof setTimeout> | undefined

const selectedKey = ref(localStorage.getItem('sm.selected') || '')
const search = ref('')
const showSubagents = ref(false)
const showArchived = ref(false)
const collapsed = ref<Record<string, boolean>>(loadCollapsed())

const settingsOpen = ref(false)
const codexExeInput = ref('')
const deleteTarget = ref<Session | null>(null)
const deleting = ref(false)
const relocateOpen = ref(false)
const relocating = ref(false)
const relocateNewPath = ref('')
const modelTarget = ref<Session | null>(null)
const updatingModel = ref(false)

let lastLoadedAt = 0
let wslAutoSynced = false

const supportWSL = computed(() => overview.value?.tools.supportWsl ?? false)

onMounted(() => {
  void load(true)
  window.addEventListener('focus', onFocus)
})
onBeforeUnmount(() => {
  window.removeEventListener('focus', onFocus)
})

function onFocus() {
  if (Date.now() - lastLoadedAt > 15000 && !busyId.value && !settingsOpen.value) {
    void load(false)
  }
}

function loadCollapsed(): Record<string, boolean> {
  try {
    return JSON.parse(localStorage.getItem('sm.collapsed') || '{}')
  } catch {
    return {}
  }
}

function showToast(message: string, isError = false) {
  toast.value = message
  toastIsError.value = isError
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = setTimeout(() => {
    toast.value = ''
  }, isError ? 5000 : 2800)
}

function errText(e: unknown): string {
  if (e instanceof Error) return e.message
  return String(e)
}

async function load(showSpinner = false) {
  if (showSpinner) loading.value = true
  errorMsg.value = ''
  try {
    const [ov, ws] = await Promise.all([Service.GetOverview(), Service.GetWSLState()])
    overview.value = ov ?? null
    if (ws) wslState.value = ws
    lastLoadedAt = Date.now()
    if (!overview.value?.tools.supportWsl) {
      if (activeSource.value === 'wsl') switchSource('local')
    } else if (!wslAutoSynced) {
      // Background refresh of WSL sessions on every startup (Windows only).
      wslAutoSynced = true
      void syncWSL(true)
    }
  } catch (e) {
    errorMsg.value = '读取会话失败：' + errText(e)
  } finally {
    loading.value = false
  }
}

function countVisible(ov: Overview | null | undefined): number {
  let n = 0
  for (const p of ov?.projects ?? []) {
    for (const s of p.sessions ?? []) {
      if (!s.isSubagent && !s.archived) n++
    }
  }
  return n
}

const wslVisibleCount = computed(() => countVisible(wslState.value?.overview))

const wslSyncedLabel = computed(() => {
  const st = wslState.value
  if (!st || !st.syncedAt) return '尚未同步'
  return `${st.distro || 'WSL'} · ${relTime(st.syncedAt)}同步`
})

async function syncWSL(silent = false) {
  if (!supportWSL.value || syncingWSL.value) return
  syncingWSL.value = true
  wslError.value = ''
  try {
    const st = await Service.SyncWSL()
    if (st) {
      wslState.value = st
      if (!silent) showToast(`已同步 WSL 会话（${countVisible(st.overview)} 条可见）`)
    }
  } catch (e) {
    const msg = '同步 WSL 会话失败：' + errText(e)
    wslError.value = msg
    if (!silent) showToast(msg, true)
  } finally {
    syncingWSL.value = false
  }
}

function switchSource(src: 'local' | 'wsl') {
  if (src === 'wsl' && !supportWSL.value) return
  activeSource.value = src
  localStorage.setItem('sm.source', src)
}

async function refresh() {
  if (loading.value) return
  loading.value = true
  errorMsg.value = ''
  try {
    const ov = await Service.Refresh()
    overview.value = ov ?? null
    lastLoadedAt = Date.now()
    showToast('已刷新')
  } catch (e) {
    errorMsg.value = '刷新失败：' + errText(e)
  } finally {
    loading.value = false
  }
}

// ---------- filtering & grouping ----------

const currentOverview = computed<Overview | null>(() =>
  activeSource.value === 'wsl' ? (wslState.value?.overview ?? null) : overview.value,
)

const currentWarnings = computed<string[]>(() => {
  const list: string[] = []
  if (activeSource.value === 'wsl' && wslError.value) list.push(wslError.value)
  const ov = currentOverview.value
  for (const w of ov?.warnings ?? []) {
    if (!list.includes(w)) list.push(w)
  }
  return list
})

const allSessions = computed<Session[]>(() => {
  const out: Session[] = []
  for (const p of currentOverview.value?.projects ?? []) {
    for (const s of p.sessions ?? []) out.push(s)
  }
  return out
})

const subagentCount = computed(() => allSessions.value.filter((s) => s.isSubagent).length)
const archivedCount = computed(() => allSessions.value.filter((s) => s.archived && !s.isSubagent).length)

function sessionMatches(s: Session, q: string): boolean {
  const hay = [s.title, s.summary, s.id, s.model, s.branch, s.sourceLabel, s.provider].join('\n').toLowerCase()
  return hay.includes(q)
}

const filteredProjects = computed<ProjectView[]>(() => {
  const ov = currentOverview.value
  if (!ov?.projects) return []
  const q = search.value.trim().toLowerCase()
  const out: ProjectView[] = []
  for (const p of ov.projects) {
    const all = p.sessions ?? []
    const base = all.filter(
      (s) => (showSubagents.value || !s.isSubagent) && (showArchived.value || !s.archived),
    )
    const pathMatch = !q || p.path.toLowerCase().includes(q)
    const sessions = q && !pathMatch ? base.filter((s) => sessionMatches(s, q)) : base
    if (sessions.length === 0) continue
    const lastActive = sessions.reduce((m, s) => Math.max(m, s.updatedAt || 0), 0)
    out.push({ project: p, sessions, lastActive })
  }
  out.sort((a, b) => b.lastActive - a.lastActive || a.project.path.localeCompare(b.project.path))
  return out
})

function isAncestor(a: Project, b: Project): boolean {
  if (a.kind !== b.kind) return false
  if (a.kind === 'wsl' && (a.distro || '').toLowerCase() !== (b.distro || '').toLowerCase()) return false
  const posix = a.kind === 'wsl' || a.kind === 'linux'
  const sep = posix ? '/' : '\\'
  const ap = posix ? a.path : a.path.toLowerCase()
  const bp = posix ? b.path : b.path.toLowerCase()
  if (!bp.startsWith(ap) || bp.length === ap.length) return false
  if (ap.endsWith(sep)) return true
  return bp[ap.length] === sep
}

const projectTree = computed<TreeNode[]>(() => {
  const views = filteredProjects.value
  const nodes = new Map<string, TreeNode>()
  for (const v of views) {
    nodes.set(v.project.key, { ...v, depth: 0, children: [] })
  }
  const roots: TreeNode[] = []
  for (const node of nodes.values()) {
    let parent: TreeNode | null = null
    for (const cand of nodes.values()) {
      if (cand === node) continue
      if (isAncestor(cand.project, node.project)) {
        if (!parent || cand.project.path.length > parent.project.path.length) parent = cand
      }
    }
    if (parent) parent.children.push(node)
    else roots.push(node)
  }
  const sortAndDepth = (arr: TreeNode[], depth: number) => {
    arr.sort((a, b) => b.lastActive - a.lastActive || a.project.path.localeCompare(b.project.path))
    for (const n of arr) {
      n.depth = depth
      sortAndDepth(n.children, depth + 1)
    }
  }
  sortAndDepth(roots, 0)
  return roots
})

watch(
  filteredProjects,
  (list) => {
    if (list.length === 0) return
    if (!list.some((v) => v.project.key === selectedKey.value)) {
      selectedKey.value = list[0].project.key
    }
  },
  { immediate: true },
)

const selectedProject = computed<ProjectView | null>(() => {
  const list = filteredProjects.value
  if (list.length === 0) return null
  return list.find((v) => v.project.key === selectedKey.value) ?? list[0]
})

const visibleStats = computed(() => {
  let sessions = 0
  for (const v of filteredProjects.value) sessions += v.sessions.length
  return { projects: filteredProjects.value.length, sessions }
})

function selectProject(key: string) {
  selectedKey.value = key
  localStorage.setItem('sm.selected', key)
}

function toggleCollapse(key: string) {
  const next = { ...collapsed.value }
  if (next[key]) delete next[key]
  else next[key] = true
  collapsed.value = next
  localStorage.setItem('sm.collapsed', JSON.stringify(next))
}

// ---------- formatting ----------

function relTime(ms: number): string {
  if (!ms) return ''
  const diff = Date.now() - ms
  if (diff < 0) return '刚刚'
  if (diff < 60_000) return '刚刚'
  const m = Math.floor(diff / 60_000)
  if (m < 60) return `${m} 分钟前`
  const h = Math.floor(m / 60)
  if (h < 24) return `${h} 小时前`
  const d = Math.floor(h / 24)
  if (d < 30) return `${d} 天前`
  const dt = new Date(ms)
  return `${dt.getFullYear()}-${String(dt.getMonth() + 1).padStart(2, '0')}-${String(dt.getDate()).padStart(2, '0')}`
}

function fullTime(ms: number): string {
  if (!ms) return ''
  return new Date(ms).toLocaleString('zh-CN', { hour12: false })
}

function toolName(tool: string): string {
  return tool === 'codex' ? 'Codex' : tool === 'claude' ? 'Claude Code' : tool
}

function subagentLabel(s: Session): string {
  switch (s.subagentKind) {
    case 'guardian':
      return 'Guardian 子代理'
    case 'thread_spawn':
      return '子代理'
    default:
      return '子代理'
  }
}

// ---------- actions ----------

async function runAction(id: string, action: () => Promise<unknown>, okMsg?: string) {
  if (busyId.value) return
  busyId.value = id
  try {
    await action()
    if (okMsg) showToast(okMsg)
  } catch (e) {
    showToast('操作失败：' + errText(e), true)
  } finally {
    busyId.value = ''
  }
}

function resumeBlockReason(s: Session): string {
  if (s.isSubagent) return '子代理会话不支持恢复'
  if (selectedProject.value?.project.pathMissing) return '原工程路径不存在，无法恢复'
  if (s.dataSource === 'wsl') {
    if (s.tool === 'claude' && wslState.value && !wslState.value.claudeAvailable) {
      return 'WSL 中未找到 claude 命令'
    }
    if (s.tool === 'codex' && wslState.value && !wslState.value.codexAvailable) {
      return 'WSL 中未找到 codex 命令'
    }
  }
  return ''
}

function resumeSession(s: Session) {
  if (resumeBlockReason(s)) return
  void runAction(s.id, () => Service.Resume(s.id))
}

function openDesktop(s: Session) {
  if (s.isSubagent || s.dataSource === 'wsl' || selectedProject.value?.project.pathMissing) return
  void runAction(s.id, () => Service.OpenDesktop(s.id))
}

function newSession(tool: string, project: Project) {
  if (activeSource.value === 'wsl' && wslState.value) {
    if (tool === 'codex' && !wslState.value.codexAvailable) {
      showToast('WSL 中未找到 codex 命令', true)
      return
    }
    if (tool === 'claude' && !wslState.value.claudeAvailable) {
      showToast('WSL 中未找到 claude 命令', true)
      return
    }
  }
  void runAction('new-' + tool, () => Service.NewSession(tool, project.key),
    tool === 'codex' ? '已在终端标签页启动 Codex' : '已在终端标签页启动 Claude Code')
}

function openVSCode(project: Project) {
  void runAction('code', () => Service.OpenVSCode(project.key))
}

async function copyCommand(s: Session) {
  try {
    const cmd = await Service.CopyCommand(s.id)
    await copyText(cmd)
    showToast('已复制恢复命令')
  } catch (e) {
    showToast('复制失败：' + errText(e), true)
  }
}

function currentModelFor(s: Session) {
  if (s.dataSource === 'wsl') {
    return {
      provider: wslState.value?.codexProvider || '',
      model: wslState.value?.codexModel || '',
      baseUrl: wslState.value?.codexBaseUrl || '',
    }
  }
  return {
    provider: overview.value?.tools.codexProvider || '',
    model: overview.value?.tools.codexModel || '',
    baseUrl: overview.value?.tools.codexBaseUrl || '',
  }
}

const modelTargetInfo = computed(() => (modelTarget.value ? currentModelFor(modelTarget.value) : null))

function askUpdateModel(s: Session) {
  modelTarget.value = s
}

async function confirmUpdateModel() {
  const s = modelTarget.value
  if (!s || updatingModel.value) return
  updatingModel.value = true
  try {
    if (s.dataSource === 'wsl') {
      const st = await Service.UpdateWSLSessionModel(s.id)
      if (st) wslState.value = st
    } else {
      const ov = await Service.UpdateSessionModel(s.id)
      overview.value = ov ?? null
    }
    lastLoadedAt = Date.now()
    modelTarget.value = null
    showToast('已替换为当前 provider / 模型')
  } catch (e) {
    showToast('替换失败：' + errText(e), true)
  } finally {
    updatingModel.value = false
  }
}

async function askRelocate() {
  const p = selectedProject.value?.project
  if (!p) return
  try {
    const picked = await Service.PickFolder(p.path)
    if (!picked) return
    relocateNewPath.value = picked
    relocateOpen.value = true
  } catch (e) {
    showToast('选择目录失败：' + errText(e), true)
  }
}

async function repickRelocate() {
  const p = selectedProject.value?.project
  if (!p) return
  try {
    const picked = await Service.PickFolder(relocateNewPath.value || p.path)
    if (picked) relocateNewPath.value = picked
  } catch (e) {
    showToast('选择目录失败：' + errText(e), true)
  }
}

async function confirmRelocate() {
  const p = selectedProject.value?.project
  const np = relocateNewPath.value.trim()
  if (!p || relocating.value) return
  if (!np) {
    showToast('请输入新路径', true)
    return
  }
  relocating.value = true
  try {
    const res = await Service.RelocateProject(p.key, np)
    if (!res) throw new Error('服务未返回结果')
    overview.value = res.overview ?? null
    lastLoadedAt = Date.now()
    relocateOpen.value = false
    if (res.newKey) {
      selectedKey.value = res.newKey
      localStorage.setItem('sm.selected', res.newKey)
    }
    const okMsg = `已重新定位 ${res.updated} 条会话路径`
    if (res.warning) showToast(`${okMsg}（${res.warning}）`, true)
    else showToast(okMsg)
  } catch (e) {
    showToast('重新定位失败：' + errText(e), true)
  } finally {
    relocating.value = false
  }
}

function askDelete(s: Session) {
  deleteTarget.value = s
}

async function confirmDelete() {
  const s = deleteTarget.value
  if (!s || deleting.value) return
  deleting.value = true
  try {
    if (s.dataSource === 'wsl') {
      const st = await Service.DeleteWSLSession(s.id)
      if (st) wslState.value = st
    } else {
      const ov = await Service.DeleteSession(s.id)
      overview.value = ov ?? null
    }
    lastLoadedAt = Date.now()
    deleteTarget.value = null
    showToast('已删除会话')
  } catch (e) {
    showToast('删除失败：' + errText(e), true)
  } finally {
    deleting.value = false
  }
}

async function copyText(text: string) {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text)
      return
    } catch {
      // fall through to legacy method
    }
  }
  const ta = document.createElement('textarea')
  ta.value = text
  ta.style.position = 'fixed'
  ta.style.opacity = '0'
  document.body.appendChild(ta)
  ta.select()
  document.execCommand('copy')
  document.body.removeChild(ta)
}

async function openSettings() {
  try {
    settings.value = await Service.GetSettings()
    codexExeInput.value = settings.value.codexExePath || ''
  } catch {
    codexExeInput.value = ''
  }
  settingsOpen.value = true
}

async function saveSettings() {
  try {
    await Service.UpdateCodexExePath(codexExeInput.value)
    settingsOpen.value = false
    showToast('设置已保存')
    await load(false)
  } catch (e) {
    showToast('保存失败：' + errText(e), true)
  }
}

function clearCodexOverride() {
  codexExeInput.value = ''
}

function sourceLabel(src: string): string {
  switch (src) {
    case 'desktop':
      return 'Codex Desktop 内置'
    case 'path':
      return 'PATH 中的 codex'
    case 'override':
      return '手动指定'
    default:
      return '未找到'
  }
}
</script>

<template>
  <div class="app-shell">
    <header class="topbar">
      <div class="brand">
        <div class="brand-mark">
          <svg viewBox="0 0 160 160" width="28" height="28" aria-hidden="true">
            <defs>
              <linearGradient id="brandBg" gradientUnits="userSpaceOnUse" x1="20" y1="10" x2="140" y2="150">
                <stop offset="0" stop-color="#13233a" />
                <stop offset="1" stop-color="#0b1320" />
              </linearGradient>
              <linearGradient id="brandRing" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0" stop-color="#10b5a3" />
                <stop offset="1" stop-color="#2f7bf2" />
              </linearGradient>
            </defs>
            <rect width="160" height="160" rx="36" fill="url(#brandBg)" />
            <rect x="1.5" y="1.5" width="157" height="157" rx="34.5" fill="none" stroke="#ffffff" stroke-opacity="0.14" stroke-width="2" />
            <path d="M36 43V121" fill="none" stroke="#7089a5" stroke-width="6.5" stroke-linecap="round" />
            <path d="M36 53H56M36 87H56M36 121H56" fill="none" stroke="#7089a5" stroke-width="6.5" stroke-linecap="round" />
            <circle cx="36" cy="34" r="10" fill="url(#brandRing)" />
            <rect x="56" y="40" width="84" height="26" rx="13" fill="#19b394" />
            <rect x="72" y="49.5" width="46" height="7" rx="3.5" fill="#08262a" opacity="0.35" />
            <rect x="56" y="74" width="64" height="26" rx="13" fill="#e08a62" />
            <rect x="72" y="83.5" width="30" height="7" rx="3.5" fill="#4a2315" opacity="0.32" />
            <rect x="56" y="108" width="76" height="26" rx="13" fill="#e6edf3" opacity="0.88" />
            <rect x="72" y="117.5" width="36" height="7" rx="3.5" fill="#0b1320" opacity="0.25" />
          </svg>
        </div>
        <span class="brand-name">SessionDock</span>
      </div>

      <div class="search-wrap">
        <svg class="search-icon" viewBox="0 0 20 20" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round">
          <circle cx="9" cy="9" r="5.5" />
          <path d="M13.2 13.2L17 17" />
        </svg>
        <input
          v-model="search"
          class="search-input"
          type="text"
          placeholder="搜索工程路径、会话标题、内容摘要、模型…"
          spellcheck="false"
        />
        <button v-if="search" class="search-clear" title="清空搜索" @click="search = ''">×</button>
      </div>

      <div class="topbar-actions">
        <button class="icon-btn" :class="{ spinning: loading }" title="刷新" @click="refresh">
          <svg viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
            <path d="M16 10a6 6 0 1 1-1.8-4.3" />
            <path d="M16 4v4h-4" />
          </svg>
        </button>
        <button class="icon-btn" title="设置" @click="openSettings">
          <svg viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round">
            <path d="M3 6h8M15 6h2M3 14h2M9 14h8" />
            <circle cx="13" cy="6" r="2" />
            <circle cx="7" cy="14" r="2" />
          </svg>
        </button>
      </div>
    </header>

    <div v-if="errorMsg" class="error-banner">
      <span>{{ errorMsg }}</span>
      <button class="link-btn" @click="load(true)">重试</button>
    </div>

    <div class="body">
      <aside class="sidebar">
        <div v-if="supportWSL" class="source-tabs">
          <button class="source-tab" :class="{ active: activeSource === 'local' }" @click="switchSource('local')">
            本地会话
          </button>
          <button class="source-tab" :class="{ active: activeSource === 'wsl' }" @click="switchSource('wsl')">
            WSL
            <span v-if="wslVisibleCount" class="tab-count">{{ wslVisibleCount }}</span>
          </button>
        </div>
        <div v-if="supportWSL && activeSource === 'wsl'" class="wsl-bar">
          <span class="wsl-sync-info" :title="wslState?.warnings?.join('\n') || ''">{{ wslSyncedLabel }}</span>
          <button class="btn btn-ghost btn-sm" :disabled="syncingWSL" @click="syncWSL(false)">
            <svg class="spin-when-active" :class="{ spinning: syncingWSL }" viewBox="0 0 20 20" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
              <path d="M16 10a6 6 0 1 1-1.8-4.3" />
              <path d="M16 4v4h-4" />
            </svg>
            {{ syncingWSL ? '同步中…' : '同步 WSL 会话' }}
          </button>
        </div>
        <div class="sidebar-filters">
          <button class="filter-chip" :class="{ active: showSubagents }" @click="showSubagents = !showSubagents">
            子代理 <span class="chip-num">{{ subagentCount }}</span>
          </button>
          <button class="filter-chip" :class="{ active: showArchived }" @click="showArchived = !showArchived">
            已归档 <span class="chip-num">{{ archivedCount }}</span>
          </button>
        </div>

        <div class="project-list">
          <div v-if="loading && !currentOverview" class="sidebar-empty">正在扫描会话…</div>
          <template v-else-if="projectTree.length > 0">
            <ProjectNode
              v-for="node in projectTree"
              :key="node.project.key"
              :node="node"
              :selected-key="selectedProject?.project.key || ''"
              :collapsed="collapsed"
              @select="selectProject"
              @toggle="toggleCollapse"
            />
          </template>
          <div v-else-if="activeSource === 'wsl' && !search && !wslVisibleCount" class="sidebar-empty">
            <p class="empty-tip">{{ syncingWSL ? '正在同步 WSL 会话…' : '还没有同步 WSL 会话' }}</p>
            <button class="btn btn-primary btn-sm" :disabled="syncingWSL" @click="syncWSL(false)">
              {{ syncingWSL ? '同步中…' : '同步 WSL 会话' }}
            </button>
          </div>
          <div v-else class="sidebar-empty">
            {{ search ? '没有匹配的工程或会话' : '还没有找到任何会话' }}
          </div>
        </div>

        <div class="sidebar-footer">
          <span>{{ visibleStats.projects }} 个路径</span>
          <span class="dot-sep">·</span>
          <span>{{ visibleStats.sessions }} 个会话</span>
        </div>
      </aside>

      <main class="main-pane">
        <div v-if="currentWarnings.length" class="warn-list">
          <div v-for="(w, i) in currentWarnings" :key="i" class="warn-item">
            <svg viewBox="0 0 20 20" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round">
              <path d="M10 3l7.5 13h-15z" />
              <path d="M10 8v4M10 14.5v.2" />
            </svg>
            <span>{{ w }}</span>
          </div>
        </div>

        <template v-if="selectedProject">
          <div class="project-header">
            <div class="project-header-info">
              <div class="project-path-line">
                <span class="project-path" :title="selectedProject.project.path">{{ selectedProject.project.path }}</span>
                <template v-if="activeSource === 'wsl'">
                  <span class="chip chip-wsl">
                    WSL:{{ selectedProject.project.distro || wslState?.distro || '?' }} · 数据源 WSL
                  </span>
                </template>
                <template v-else>
                  <span v-if="selectedProject.project.kind === 'wsl'" class="chip chip-wsl">
                    WSL:{{ selectedProject.project.distro || '?' }} 路径 · 会话数据在 Windows
                  </span>
                  <span v-else class="chip">{{ overview?.tools.platform === 'linux' ? 'Linux' : overview?.tools.platform === 'darwin' ? 'macOS' : 'Windows' }}</span>
                </template>
                <span v-if="selectedProject.project.pathMissing" class="chip chip-missing">路径不存在</span>
              </div>
              <div class="project-header-sub">
                {{ selectedProject.sessions.length }} 个会话
                <template v-if="selectedProject.project.pathMissing">
                  · 原目录已不存在，继续 / Desktop / 新建 / VS Code 已禁用；仍可查看、复制命令或删除会话
                </template>
                <template v-else-if="activeSource === 'wsl'">
                  · 继续 / 新建将在 WSL 的 Windows Terminal 标签页中打开
                </template>
                <template v-else-if="selectedProject.project.kind === 'wsl'">
                  · 在 VS Code 中将以 Remote-WSL 打开
                </template>
              </div>
            </div>

            <div class="project-actions">
              <button
                v-if="activeSource !== 'wsl' && selectedProject.project.kind !== 'wsl'"
                class="btn btn-ghost"
                :disabled="!!busyId"
                title="工程目录移动/重命名后，把会话记录关联到新路径"
                @click="askRelocate"
              >
                <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M2 4.5h5l1.3 1.5H14v6.5H2z" /><path d="M8 8v3M6.5 9.5h3" /></svg>
                重新定位…
              </button>
              <button
                class="btn btn-ghost"
                :disabled="!!busyId || selectedProject.project.pathMissing || (activeSource === 'wsl' && wslState !== null && !wslState.codexAvailable)"
                :title="selectedProject.project.pathMissing ? '原工程路径不存在' : (activeSource === 'wsl' && wslState !== null && !wslState.codexAvailable) ? 'WSL 中未找到 codex 命令' : ''"
                @click="newSession('codex', selectedProject.project)"
              >
                <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><path d="M8 3v10M3 8h10" /></svg>
                新建 Codex
              </button>
              <button
                class="btn btn-ghost"
                :disabled="!!busyId || selectedProject.project.pathMissing || (activeSource === 'wsl' && wslState !== null && !wslState.claudeAvailable)"
                :title="selectedProject.project.pathMissing ? '原工程路径不存在' : (activeSource === 'wsl' && wslState !== null && !wslState.claudeAvailable) ? 'WSL 中未找到 claude 命令' : ''"
                @click="newSession('claude', selectedProject.project)"
              >
                <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><path d="M8 3v10M3 8h10" /></svg>
                新建 Claude
              </button>
              <button
                class="btn btn-ghost"
                :disabled="!!busyId || selectedProject.project.pathMissing"
                :title="selectedProject.project.pathMissing ? '原工程路径不存在' : ''"
                @click="openVSCode(selectedProject.project)"
              >
                <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"><path d="M11.5 1.8L5 7.3 2 4.8 1 5.8l2.8 2.7L1 11.2l1 1L5 9.7l6.5 5.5 2.5-1V2.8z" /></svg>
                VS Code
              </button>
            </div>
          </div>

          <div class="session-list">
            <article
              v-for="s in selectedProject.sessions"
              :key="s.id"
              class="session-card"
              :class="{ 'is-subagent': s.isSubagent, 'is-archived': s.archived }"
              :title="'双击继续会话'"
              @dblclick="resumeSession(s)"
            >
              <div class="tool-icon" :class="s.tool">
                <svg v-if="s.tool === 'codex'" viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M5 7l5 5-5 5" />
                  <path d="M12 17h7" />
                </svg>
                <svg v-else viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round">
                  <path d="M12 3v18M4.2 7.5l15.6 9M19.8 7.5l-15.6 9" />
                </svg>
              </div>

              <div class="session-main">
                <div class="session-title-row">
                  <h3 class="session-title">{{ s.title }}</h3>
                  <span v-if="s.archived" class="pill pill-archived">已归档</span>
                  <span v-if="s.isSubagent" class="pill pill-sub">{{ subagentLabel(s) }}</span>
                </div>
                <p v-if="s.summary && s.summary !== s.title" class="session-summary">{{ s.summary }}</p>
                <div class="session-meta">
                  <span class="tool-label" :class="s.tool">{{ toolName(s.tool) }}</span>
                  <span v-if="s.sourceLabel">{{ s.sourceLabel }}</span>
                  <span v-if="s.model" class="mono">{{ s.model }}</span>
                  <span v-if="s.branch" class="meta-branch">⎇ {{ s.branch }}</span>
                  <span :title="fullTime(s.updatedAt)">{{ relTime(s.updatedAt) }}</span>
                </div>
              </div>

              <div class="session-actions">
                <button
                  class="btn btn-primary"
                  :disabled="!!resumeBlockReason(s) || busyId === s.id"
                  :title="resumeBlockReason(s) || '在新终端标签页中恢复会话'"
                  @click.stop="resumeSession(s)"
                >
                  <svg viewBox="0 0 16 16" width="11" height="11" fill="currentColor"><path d="M4 2.5l9 5.5-9 5.5z" /></svg>
                  继续
                </button>
                <button
                  v-if="s.tool === 'codex' && s.dataSource !== 'wsl'"
                  class="btn btn-ghost"
                  :disabled="s.isSubagent || busyId === s.id || selectedProject.project.pathMissing"
                  :title="selectedProject.project.pathMissing ? '原工程路径不存在，无法打开' : '在 Codex Desktop 中打开该会话'"
                  @click.stop="openDesktop(s)"
                >
                  Desktop
                </button>
                <button
                  v-if="s.tool === 'codex'"
                  class="btn btn-ghost"
                  title="把该会话记录的 provider 和模型替换为当前 config.toml 配置"
                  @click.stop="askUpdateModel(s)"
                >
                  换模型
                </button>
                <button class="btn btn-icon" title="复制恢复命令" @click.stop="copyCommand(s)">
                  <svg viewBox="0 0 20 20" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round">
                    <rect x="7" y="7" width="9" height="10" rx="1.6" />
                    <path d="M13 7V4.8A1.3 1.3 0 0 0 11.7 3.5H5.8A1.3 1.3 0 0 0 4.5 4.8v7.4A1.3 1.3 0 0 0 5.8 13.5H7" />
                  </svg>
                </button>
                <button class="btn btn-icon danger" title="删除会话（不可恢复）" @click.stop="askDelete(s)">
                  <svg viewBox="0 0 20 20" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M4 6h12M8 6V4.5h4V6M6 6l.7 9.3a1 1 0 0 0 1 .9h4.6a1 1 0 0 0 1-.9L14 6M8.3 9v4.5M11.7 9v4.5" />
                  </svg>
                </button>
              </div>
            </article>
          </div>
        </template>

        <div v-else-if="!loading" class="main-empty">
          <div class="main-empty-icon">
            <svg viewBox="0 0 48 48" width="42" height="42" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M6 12a3 3 0 0 1 3-3h10l4 4.5h16a3 3 0 0 1 3 3V36a3 3 0 0 1-3 3H9a3 3 0 0 1-3-3z" />
              <path d="M17 25h14M17 31h9" />
            </svg>
          </div>
          <p class="main-empty-title">{{ search ? '没有匹配的会话' : '选择一个工程或调整筛选条件' }}</p>
          <p class="main-empty-sub">子代理和已归档会话默认隐藏，可在左侧打开</p>
        </div>
      </main>
    </div>

    <!-- Settings dialog -->
    <div v-if="settingsOpen" class="modal-backdrop" @click.self="settingsOpen = false">
      <div class="modal">
        <div class="modal-head">
          <h2>设置与工具状态</h2>
          <button class="icon-btn" title="关闭" @click="settingsOpen = false">×</button>
        </div>
        <div class="modal-body">
          <section class="settings-section">
            <h3>Codex CLI</h3>
            <div class="kv">
              <span class="kv-label">当前使用</span>
              <span class="kv-value">
                <span v-if="overview?.tools.codexExe" class="ok-text">{{ sourceLabel(overview.tools.codexExeSource) }}</span>
                <span v-else class="warn-text">未找到</span>
              </span>
            </div>
            <div class="kv" v-if="overview?.tools.codexExe">
              <span class="kv-label">路径</span>
              <span class="kv-value mono small">{{ overview.tools.codexExe }}</span>
            </div>
            <div class="field">
              <label for="codex-exe">手动指定 codex.exe（留空则自动探测：PATH → Codex Desktop 内置）</label>
              <div class="field-row">
                <input id="codex-exe" v-model="codexExeInput" class="text-input" type="text" placeholder="自动探测" spellcheck="false" />
                <button class="btn btn-ghost" @click="clearCodexOverride">清空</button>
              </div>
            </div>
          </section>

          <section class="settings-section">
            <h3>Codex 配置（恢复会话统一使用当前配置）</h3>
            <div class="kv">
              <span class="kv-label">Provider / Model</span>
              <span class="kv-value">{{ overview?.tools.codexProvider || 'openai' }} · {{ overview?.tools.codexModel || '(默认)' }}</span>
            </div>
            <div class="kv">
              <span class="kv-label">API 地址</span>
              <span class="kv-value mono small">{{ overview?.tools.codexBaseUrl || '（provider 默认地址）' }}</span>
            </div>
            <div class="kv">
              <span class="kv-label">已配置 Provider</span>
              <span class="kv-value">{{ (overview?.tools.codexProviders || []).join(', ') }}</span>
            </div>
            <div class="kv">
              <span class="kv-label">状态数据库</span>
              <span class="kv-value mono small">{{ overview?.tools.codexStateDb || '未找到' }}</span>
            </div>
            <div class="kv" v-if="overview?.tools.codexConfigErr">
              <span class="kv-label">配置解析警告</span>
              <span class="kv-value warn-text">{{ overview.tools.codexConfigErr }}</span>
            </div>
          </section>

          <section class="settings-section">
            <h3>Claude Code</h3>
            <div class="kv">
              <span class="kv-label">命令</span>
              <span class="kv-value mono small" :class="overview?.tools.claudeExe ? 'ok-text' : 'warn-text'">{{ overview?.tools.claudeExe || '未找到 claude 命令' }}</span>
            </div>
            <div class="kv">
              <span class="kv-label">数据目录</span>
              <span class="kv-value mono small">{{ overview?.tools.claudeHome }}</span>
            </div>
          </section>
        </div>
        <div class="modal-foot">
          <button class="btn btn-ghost" @click="settingsOpen = false">取消</button>
          <button class="btn btn-primary" @click="saveSettings">保存并刷新</button>
        </div>
      </div>
    </div>

    <!-- Relocate project path dialog -->
    <div v-if="relocateOpen && selectedProject" class="modal-backdrop" @click.self="!relocating && (relocateOpen = false)">
      <div class="modal modal-sm">
        <div class="modal-head">
          <h2>重新定位路径</h2>
          <button class="icon-btn" :disabled="relocating" title="关闭" @click="relocateOpen = false">×</button>
        </div>
        <div class="modal-body">
          <div class="delete-summary">
            <div class="kv">
              <span class="kv-label">原路径</span>
              <span class="kv-value mono small">{{ selectedProject.project.path }}</span>
            </div>
            <div class="kv">
              <span class="kv-label">影响范围</span>
              <span class="kv-value">该路径及子目录下的 Codex / Claude Code 会话（当前路径 {{ selectedProject.sessions.length }} 条）</span>
            </div>
          </div>
          <div class="field">
            <label>新路径</label>
            <div class="field-row">
              <input class="text-input" type="text" :value="relocateNewPath" readonly title="点击右侧按钮重新选择目录" />
              <button class="btn btn-ghost" :disabled="relocating" @click="repickRelocate">重新选择…</button>
            </div>
          </div>
          <p class="info-note">
            将把 Codex 会话记录（状态库 + rollout）和 Claude Code 会话记录（projects 目录 + jsonl 中的 cwd）的工作目录前缀更新为新路径，修改前自动备份到
            <code>%APPDATA%\SessionDock\backups</code>（Linux/WSL 为 <code>~/.config/SessionDock/backups</code>）。正在使用旧路径的终端 / Claude Code 会话请先关闭；Codex Desktop 如已打开可能需要重启才能显示新路径。
          </p>
        </div>
        <div class="modal-foot">
          <button class="btn btn-ghost" :disabled="relocating" @click="relocateOpen = false">取消</button>
          <button class="btn btn-primary" :disabled="relocating || !relocateNewPath" @click="confirmRelocate">
            {{ relocating ? '处理中…' : '确认重新定位' }}
          </button>
        </div>
      </div>
    </div>

    <!-- Replace model / provider dialog -->
    <div v-if="modelTarget && modelTargetInfo" class="modal-backdrop" @click.self="!updatingModel && (modelTarget = null)">
      <div class="modal modal-sm">
        <div class="modal-head">
          <h2>替换为当前模型 / API</h2>
          <button class="icon-btn" :disabled="updatingModel" title="关闭" @click="modelTarget = null">×</button>
        </div>
        <div class="modal-body">
          <div class="delete-summary">
            <div class="kv">
              <span class="kv-label">会话</span>
              <span class="kv-value">{{ modelTarget.title }}</span>
            </div>
            <div class="kv">
              <span class="kv-label">路径</span>
              <span class="kv-value mono small">{{ modelTarget.cwd }}</span>
            </div>
            <div class="kv">
              <span class="kv-label">原记录</span>
              <span class="kv-value">{{ modelTarget.provider || '(未记录 provider)' }} · {{ modelTarget.model || '(默认模型)' }}</span>
            </div>
            <div class="kv">
              <span class="kv-label">替换为</span>
              <span class="kv-value"><strong>{{ modelTargetInfo.provider }}</strong> · {{ modelTargetInfo.model || '(未配置 model)' }}</span>
            </div>
            <div class="kv">
              <span class="kv-label">API 地址</span>
              <span class="kv-value mono small">{{ modelTargetInfo.baseUrl || '（该 provider 的默认地址）' }}</span>
            </div>
          </div>
          <p class="info-note">
            将把该会话在 Codex 状态库及 rollout 文件的 <code>session_meta.model_provider</code> / <code>turn_context.model</code> 中记录的旧配置替换为当前 <code>config.toml</code> 的 provider 和模型（API 地址由 provider 配置决定）。修改前会自动备份状态数据库；正在运行的会话请先关闭，Codex Desktop 可能需要重启。
          </p>
        </div>
        <div class="modal-foot">
          <button class="btn btn-ghost" :disabled="updatingModel" @click="modelTarget = null">取消</button>
          <button class="btn btn-primary" :disabled="updatingModel || !modelTargetInfo.provider || !modelTargetInfo.model" @click="confirmUpdateModel">
            {{ updatingModel ? '处理中…' : '确认替换' }}
          </button>
        </div>
      </div>
    </div>

    <!-- Delete confirmation dialog -->
    <div v-if="deleteTarget" class="modal-backdrop" @click.self="!deleting && (deleteTarget = null)">
      <div class="modal modal-sm">
        <div class="modal-head">
          <h2>永久删除会话</h2>
          <button class="icon-btn" :disabled="deleting" title="关闭" @click="deleteTarget = null">×</button>
        </div>
        <div class="modal-body">
          <div class="delete-summary">
            <div class="kv">
              <span class="kv-label">工具</span>
              <span class="kv-value"><span class="tool-label" :class="deleteTarget.tool">{{ toolName(deleteTarget.tool) }}</span></span>
            </div>
            <div class="kv">
              <span class="kv-label">标题</span>
              <span class="kv-value">{{ deleteTarget.title }}</span>
            </div>
            <div class="kv">
              <span class="kv-label">路径</span>
              <span class="kv-value mono small">{{ deleteTarget.cwd }}</span>
            </div>
            <div class="kv">
              <span class="kv-label">会话 ID</span>
              <span class="kv-value mono small">{{ deleteTarget.id }}</span>
            </div>
          </div>
          <p class="danger-note">
            <template v-if="deleteTarget.tool === 'codex' && deleteTarget.dataSource === 'wsl'">
              将在 WSL（{{ deleteTarget.wslDistro || wslState?.distro || '?' }}）中调用官方 <code>codex delete &lt;id&gt; --force</code> 永久删除该会话，子代理线程、历史消息和索引会一并移除。
            </template>
            <template v-else-if="deleteTarget.tool === 'codex'">
              将调用官方 <code>codex delete &lt;id&gt; --force</code> 永久删除该会话，子代理线程、历史消息和索引会一并移除。
            </template>
            <template v-else-if="deleteTarget.dataSource === 'wsl'">
              将在 WSL 中删除该会话的 jsonl 文件及关联的缓存目录。
            </template>
            <template v-else>
              将删除该会话的 jsonl 文件及关联的缓存目录。
            </template>
            此操作不可恢复。
          </p>
        </div>
        <div class="modal-foot">
          <button class="btn btn-ghost" :disabled="deleting" @click="deleteTarget = null">取消</button>
          <button class="btn btn-danger" :disabled="deleting" @click="confirmDelete">
            {{ deleting ? '删除中…' : '永久删除' }}
          </button>
        </div>
      </div>
    </div>

    <transition name="toast">
      <div v-if="toast" class="toast" :class="{ error: toastIsError }">{{ toast }}</div>
    </transition>
  </div>
</template>
