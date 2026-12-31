<script setup lang="ts">
import { LoaderCircle, RefreshCw, CircleAlert, Clapperboard, ShieldCheck } from 'lucide-vue-next'
withDefaults(defineProps<{ loading?: boolean; loadingText?: string; error?: string; empty?: string; verifySource?: string }>(), {
  loadingText: '正在加载…',
})
defineEmits<{ retry: []; verify: [] }>()
</script>
<template>
  <div v-if="loading" class="pl-state" role="status">
    <LoaderCircle class="pl-spin" aria-hidden="true" />
    <p>{{ loadingText }}</p>
  </div>
  <div v-else-if="error" class="pl-state pl-state-error">
    <CircleAlert aria-hidden="true" />
    <p role="alert">{{ error }}</p>
    <div class="pl-state-actions">
      <button type="button" class="pl-secondary" @click="$emit('retry')"><RefreshCw aria-hidden="true" />重试</button>
      <button v-if="verifySource" type="button" class="pl-secondary" @click="$emit('verify')"><ShieldCheck aria-hidden="true" />验证 SupJav 官网</button>
    </div>
  </div>
  <div v-else-if="empty" class="pl-state">
    <Clapperboard aria-hidden="true" />
    <p role="status">{{ empty }}</p>
    <slot name="empty-action" />
  </div>
  <slot v-else />
</template>
