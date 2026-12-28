<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import { call } from '../services/core'
import { lifetime, visibleComments, type Comment, type DanmakuPage } from '../services/playback'
import { message } from '../services/request'

const props = defineProps<{ session: string; duration: number; position: number; playing: boolean; speed: number; size: number; opacity: number }>()
const items = shallowRef<Comment[]>([])
const visible = computed(() => visibleComments(items.value, props.position))
const error = ref('')
async function update() {
  error.value = ''
  try {
    const result = await call<DanmakuPage>('danmaku', { playbackSession: props.session, durationMs: props.duration })
    items.value = (result.items ?? []).map((item, index) => ({ ...item, id: item.id ?? String(index) }))
  } catch (cause) { error.value = message(cause) }
}
onMounted(update)
</script>
<template>
  <div class="overlay" aria-hidden="true" :style="{ fontSize: `${size}px`, opacity }">
    <div v-for="item in visible" :key="item.id" :style="{ transform: `translateX(${100 - (position - item.timeMs) / lifetime * 200}%)`, transitionDuration: playing ? `${0.25 / speed}s` : '0s' }">{{ item.text }}</div>
  </div>
  <button v-if="error" class="retry" @click="error = ''; update()">弹幕加载失败 · {{ error }} · 重试</button>
</template>
<style scoped>
.overlay { position:absolute; inset:16% 0 23%; pointer-events:none; overflow:hidden; text-shadow:0 1px 4px black,0 0 2px black; color:white; font-weight:600 }
.overlay div { transition:transform linear; white-space:nowrap; overflow:hidden; text-overflow:ellipsis }
.retry { position:absolute; top:20%; padding:8px; border-radius:8px; background:#222d; max-width:85%; overflow-wrap:anywhere }
@media(prefers-reduced-motion:reduce) { .overlay div { transform:none !important; text-align:center } }
</style>
