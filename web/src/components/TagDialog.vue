<script setup>
import { ref } from 'vue'

const props = defineProps({
  open: { type: Boolean, default: false },
  tags: { type: Array, default: () => [] },
  repo: { type: Object, default: null },
  busy: { type: Boolean, default: false },
})
const emit = defineEmits(['close', 'create', 'delete-tag', 'assign'])

const colors = ['#46e3ff', '#ffb457', '#a78bfa', '#5be49b', '#ff7a90', '#f472b6']
const newName = ref('')
const color = ref(colors[0])

function submit() {
  const name = newName.value.trim()
  if (!name) return
  emit('create', name, color.value)
  newName.value = ''
}

function isSelected(tag) {
  return (props.repo?.tags || []).some((t) => t.id === tag.id)
}

function toggle(tag) {
  const ids = (props.repo.tags || []).map((t) => t.id)
  const i = ids.indexOf(tag.id)
  if (i >= 0) ids.splice(i, 1)
  else ids.push(tag.id)
  emit('assign', ids)
}
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="overlay" @click.self="emit('close')">
      <div class="dialog" role="dialog" aria-modal="true">
        <div class="dialog-head">
          <h3>{{ repo ? `设置标签 · ${repo.full_name}` : '管理标签' }}</h3>
          <button class="icon-btn" aria-label="关闭" @click="emit('close')">
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <line x1="18" y1="6" x2="6" y2="18" /><line x1="6" y1="6" x2="18" y2="18" />
            </svg>
          </button>
        </div>

        <div class="dialog-body">
          <div>
            <div class="label" style="margin-bottom: 8px">new tag</div>
            <div class="form-row">
              <input v-model="newName" class="input" placeholder="输入标签名称..." maxlength="30"
                @keyup.enter="submit" />
              <button class="btn btn-primary btn-sm" :disabled="busy || !newName.trim()" @click="submit">
                创建
              </button>
            </div>
            <div class="color-swatches" style="margin-top: 10px">
              <button v-for="c in colors" :key="c" class="swatch" :class="{ active: color === c }"
                :style="{ background: c }" :aria-label="`颜色 ${c}`" @click="color = c"></button>
            </div>
          </div>

          <div>
            <div class="label" style="margin-bottom: 10px">all tags · {{ tags.length }}</div>
            <div v-if="!tags.length" class="muted" style="font-size: 13px; padding: 14px 0; text-align: center">
              还没有标签，先创建一个吧
            </div>
            <div v-for="tag in tags" :key="tag.id" class="tag-row" style="margin-bottom: 8px">
              <span class="dot" :style="{ background: tag.color || 'var(--cyan)' }"></span>
              <span class="name">{{ tag.name }}</span>
              <span class="count">{{ tag.count }} repos</span>
              <button v-if="repo" class="btn btn-sm" :class="{ 'btn-primary': isSelected(tag) }"
                :disabled="busy" @click="toggle(tag)">
                {{ isSelected(tag) ? '已选' : '选择' }}
              </button>
              <button class="icon-btn" title="删除标签" aria-label="删除标签" @click="emit('delete-tag', tag)">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                  <polyline points="3 6 5 6 21 6" />
                  <path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6" />
                </svg>
              </button>
            </div>
          </div>
        </div>

        <div class="dialog-foot">
          <button class="btn" @click="emit('close')">完成</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
