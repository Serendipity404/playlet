<script setup lang="ts">
import { LoaderCircle, RefreshCw, CircleAlert, Clapperboard } from 'lucide-vue-next'
defineProps<{ loading?: boolean; error?: string; empty?: string }>()
defineEmits<{ retry: [] }>()
</script>
<template>
  <div v-if="loading" class="pl-state" role="status"><LoaderCircle class="pl-spin" /> 正在加载…</div>
  <div v-else-if="error" class="pl-state" role="alert"><CircleAlert />{{ error }}<button class="pl-secondary" @click="$emit('retry')"><RefreshCw />重试</button></div>
  <div v-else-if="empty" class="pl-state"><Clapperboard />{{ empty }}</div>
  <slot v-else />
</template>
