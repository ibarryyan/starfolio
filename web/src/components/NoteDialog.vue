<script setup>
import { ref, watch } from 'vue'

const props = defineProps({
  open: { type: Boolean, default: false },
  repo: { type: Object, default: null },
  busy: { type: Boolean, default: false },
})
const emit = defineEmits(['save', 'close'])
const note = ref('')

watch(() => props.open, (open) => {
  if (open) note.value = props.repo?.note || ''
})
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="overlay" @click.self="emit('close')">
      <div class="dialog" style="width: min(460px, 100%)" role="dialog" aria-modal="true">
        <div class="dialog-head">
          <h3>编辑备注 · {{ repo?.full_name }}</h3>
          <button class="icon-btn" aria-label="关闭" @click="emit('close')">
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <line x1="18" y1="6" x2="6" y2="18" /><line x1="6" y1="6" x2="18" y2="18" />
            </svg>
          </button>
        </div>
        <div class="dialog-body">
          <div class="label">personal note</div>
          <textarea v-model="note" class="input" rows="4" maxlength="500"
            placeholder="写下你对这个仓库的备注，备注也可以被搜索到..."></textarea>
        </div>
        <div class="dialog-foot">
          <button class="btn" @click="emit('close')">取消</button>
          <button class="btn btn-primary" :disabled="busy" @click="emit('save', note)">保存备注</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
