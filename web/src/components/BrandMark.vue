<script setup>
defineProps({ size: { type: [Number, String], default: 34 } })
</script>

<template>
  <svg :width="size" :height="size" viewBox="0 0 64 64" fill="none" aria-hidden="true">
    <!-- Instrument ring -->
    <circle cx="32" cy="32" r="19.5" stroke="#46e3ff" stroke-width="1.6" opacity=".42" />
    <circle cx="32" cy="32" r="24.5" stroke="#46e3ff" stroke-width="1" opacity=".14"
      stroke-dasharray="3 7" />
    <!-- Orbital ellipse rotates; the star stays put so the mark never looks drunk -->
    <g class="bm-orbit">
      <ellipse cx="32" cy="32" rx="27" ry="10.5" stroke="#a78bfa" stroke-width="1.7"
        opacity=".8" transform="rotate(-28 32 32)" />
      <circle cx="52.5" cy="19.5" r="2.6" fill="#a78bfa" />
    </g>
    <path class="bm-star" d="M32 19.5l3.6 8.6 9.3.8-7.1 6.1 2.2 9.1-8-4.9-8 4.9 2.2-9.1-7.1-6.1 9.3-.8z"
      fill="#ffb457" />
    <circle cx="32" cy="32" r="2" fill="#fff8ec" opacity=".9" />
  </svg>
</template>

<style scoped>
.bm-orbit {
  transform-box: view-box;
  transform-origin: 32px 32px;
  animation: bm-spin 28s linear infinite;
}
.bm-star {
  transform-box: view-box;
  transform-origin: 32px 32px;
  animation: bm-glow 5s ease-in-out infinite;
}
@keyframes bm-spin {
  to {
    transform: rotate(360deg);
  }
}
@keyframes bm-glow {
  0%,
  100% {
    opacity: 0.9;
  }
  50% {
    opacity: 1;
    filter: drop-shadow(0 0 6px rgba(255, 180, 87, 0.8));
  }
}
@media (prefers-reduced-motion: reduce) {
  .bm-orbit,
  .bm-star {
    animation: none;
  }
}
</style>
