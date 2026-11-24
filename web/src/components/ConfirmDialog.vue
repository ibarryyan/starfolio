<script setup>
defineProps({
  open: { type: Boolean, default: false },
  title: { type: String, default: '确认操作' },
  message: { type: String, default: '' },
  confirmText: { type: String, default: '确认' },
  danger: { type: Boolean, default: false },
})
const emit = defineEmits(['confirm', 'cancel'])
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="overlay" @click.self="emit('cancel')">
      <div class="dialog" style="width: min(420px, 100%)" role="alertdialog" aria-modal="true">
        <div class="dialog-head"><h3>{{ title }}</h3></div>
        <div class="dialog-body"><p class="muted" style="margin: 0">{{ message }}</p></div>
        <div class="dialog-foot">
          <button class="btn" @click="emit('cancel')">取消</button>
          <button class="btn" :class="danger ? 'btn-danger' : 'btn-primary'" @click="emit('confirm')">
            {{ confirmText }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
