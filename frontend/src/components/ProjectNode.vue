<script setup lang="ts">
import { computed } from 'vue'
import type { TreeNode } from '../types'

const props = defineProps<{
  node: TreeNode
  selectedKey: string
  collapsed: Record<string, boolean>
}>()

const emit = defineEmits<{
  (e: 'select', key: string): void
  (e: 'toggle', key: string): void
}>()

const p = computed(() => props.node.project)
const hasChildren = computed(() => props.node.children.length > 0)
const isCollapsed = computed(() => !!props.collapsed[p.value.key])
const name = computed(() => baseName(p.value.path))
const codexCount = computed(() => props.node.sessions.filter((s) => s.tool === 'codex').length)
const claudeCount = computed(() => props.node.sessions.filter((s) => s.tool === 'claude').length)

function baseName(path: string): string {
  const trimmed = path.replace(/[\\/]+$/, '')
  const parts = trimmed.split(/[\\/]/)
  return parts[parts.length - 1] || path
}
</script>

<template>
  <div class="tree-item">
    <div
      class="project-row"
      :class="{ selected: p.key === selectedKey }"
      :style="{ paddingLeft: 8 + node.depth * 14 + 'px' }"
      :title="p.path"
      @click="emit('select', p.key)"
    >
      <button
        v-if="hasChildren"
        class="caret"
        :class="{ collapsed: isCollapsed }"
        aria-label="折叠或展开子路径"
        @click.stop="emit('toggle', p.key)"
      >
        <svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
          <path d="M4 6l4 4 4-4" />
        </svg>
      </button>
      <span v-else class="caret-spacer"></span>

      <svg class="folder-icon" viewBox="0 0 20 20" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round">
        <path d="M2.5 5.5A1.5 1.5 0 0 1 4 4h3.6l1.6 1.8H16a1.5 1.5 0 0 1 1.5 1.5v7.2A1.5 1.5 0 0 1 16 16H4a1.5 1.5 0 0 1-1.5-1.5z" />
      </svg>

      <div class="project-info">
        <div class="project-name-line">
          <span class="project-name">{{ name }}</span>
          <span v-if="p.kind === 'wsl'" class="mini-chip wsl">WSL:{{ p.distro || '?' }}</span>
          <span v-if="p.pathMissing" class="mini-chip missing" title="原目录已不存在">路径不存在</span>
        </div>
        <div class="project-counts">
          <span v-if="codexCount" class="count-chip codex"><i></i>{{ codexCount }} Codex</span>
          <span v-if="claudeCount" class="count-chip claude"><i></i>{{ claudeCount }} Claude</span>
        </div>
      </div>

      <span v-if="hasChildren && isCollapsed" class="child-badge">{{ node.children.length }}</span>
    </div>

    <template v-if="hasChildren && !isCollapsed">
      <ProjectNode
        v-for="child in node.children"
        :key="child.project.key"
        :node="child"
        :selected-key="selectedKey"
        :collapsed="collapsed"
        @select="emit('select', $event)"
        @toggle="emit('toggle', $event)"
      />
    </template>
  </div>
</template>
