<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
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
  if (!show) return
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
    <img v-if="image" :src="image" alt="" @error="image = ''" />
    <span v-else><img src="/mark.svg" alt="" />{{ drama.title }}</span>
    <slot />
  </span>
</template>
<style scoped>
.poster { position:relative; display:grid; place-items:center; overflow:hidden; background:linear-gradient(145deg,var(--tint),var(--line)); border-radius:14px; aspect-ratio:3/4; width:100%; isolation:isolate }
.poster > span { position:absolute; display:grid; place-items:center; gap:12px; padding:18px; text-align:center; line-height:1.6; color:var(--muted); font-family:var(--serif) }
.poster span img { width:30px; opacity:.65 }
.poster > img { position:absolute; width:100%; height:100%; object-fit:cover; transition:transform .32s ease }
button:hover .poster > img { transform:scale(1.04) }
</style>
