<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { Film } from 'lucide-vue-next'
import type { Drama } from '../services/media'
import { call } from '../services/core'

const props = defineProps<{ drama: Drama }>()
const element = ref<HTMLElement>()
const visible = ref(false)
const image = ref('')
let observer: IntersectionObserver | undefined
onMounted(() => {
  observer = new IntersectionObserver(([entry]) => {
    if (!entry?.isIntersecting) return
    visible.value = true
    observer?.disconnect()
  }, { rootMargin: '160px' })
  observer.observe(element.value!)
})
onUnmounted(() => observer?.disconnect())
watch([visible, () => props.drama.id], async ([show], _, cleanup) => {
  image.value = ''
  if (!show || props.drama.source === 'playlet' || !props.drama.cover) return
  let active = true
  cleanup(() => active = false)
  try {
    const { bytes } = await call<{ bytes: string }>('cover', { drama: props.drama })
    if (active && bytes) {
      const type = bytes.startsWith('iVBOR') ? 'png' : bytes.startsWith('UklGR') ? 'webp' : bytes.startsWith('R0lG') ? 'gif' : 'jpeg'
      image.value = `data:image/${type};base64,${bytes}`
    }
  } catch { /* A missing cover keeps the title placeholder. */ }
})
</script>
<template>
  <span ref="element" class="poster" aria-hidden="true">
    <img v-if="drama.source === 'playlet'" src="/cloud.jpg" alt="" />
    <img v-else-if="image" :src="image" alt="" @error="image = ''" />
    <Film v-else class="poster-empty" />
    <slot />
  </span>
</template>
<style scoped>
.poster { position:relative; display:grid; place-items:center; overflow:hidden; background:var(--soft); border:1px solid var(--line); border-radius:8px; aspect-ratio:3/4; width:100%; isolation:isolate }
.poster .poster-empty { width:24%; height:auto; max-width:40px; color:var(--muted); opacity:.75; stroke-width:1.15 }
.poster > img { position:absolute; width:100%; height:100%; object-fit:cover; transition:transform .28s ease }
button:hover .poster > img { transform:scale(1.04) }
</style>
