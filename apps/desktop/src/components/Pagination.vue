<script setup lang="ts">
import { ChevronLeft, ChevronRight } from 'lucide-vue-next'
defineProps<{ page: number; more?: boolean }>()
defineEmits<{ change: [page: number] }>()
</script>
<template>
  <nav v-if="page > 1 || more" aria-label="翻页" class="pages">
    <button class="pl-secondary" :disabled="page === 1" @click="$emit('change', page - 1)"><ChevronLeft />上一页</button>
    第 {{ page }} 页
    <button class="pl-secondary" :disabled="!more" @click="$emit('change', page + 1)">下一页<ChevronRight /></button>
  </nav>
</template>
<style scoped>
.pages { display:flex; justify-content:center; align-items:center; gap:18px; margin:32px 0 }
</style>
