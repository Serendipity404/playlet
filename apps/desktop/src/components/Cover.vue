<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { Film } from 'lucide-vue-next'
import type { Drama } from '../services/media'
import { cover } from '../services/core'
import { useVisualPrivacy } from '../services/visualPrivacy'

const props = defineProps<{ drama: Drama; refreshHistory?: boolean }>()
const privacy = useVisualPrivacy()
const element = ref<HTMLElement>()
const visible = ref(false)
const image = ref('')
const unavailable = ref(false)
function imageUnavailable() {
  image.value = ''
  unavailable.value = true
}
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
watch([visible, () => props.drama.id, () => props.drama.cover, () => props.refreshHistory], async ([show], _, cleanup) => {
  image.value = ''
  unavailable.value = false
  if (!show || props.drama.source === 'playlet' || (!props.drama.cover && !props.refreshHistory)) return
  let active = true
  cleanup(() => active = false)
  try {
    const url = await cover(props.drama, props.refreshHistory === true)
    if (!active) return
    if (url) image.value = url
    else imageUnavailable()
  } catch { if (active) imageUnavailable() }
})
</script>
<template>
  <span ref="element" class="poster" :class="{ 'private-poster': privacy?.obscures(drama.source) }" aria-hidden="true">
    <img v-if="drama.source === 'playlet'" src="/cloud.jpg" alt="" />
    <img v-else-if="image" :src="image" alt="" decoding="async" @error="imageUnavailable" />
    <span v-else-if="unavailable" class="poster-unavailable">封面不可用</span>
    <Film v-else class="poster-empty" />
    <slot />
  </span>
</template>
<style scoped>
.poster { position:relative; display:grid; place-items:center; overflow:hidden; background:var(--soft); border:1px solid var(--line); border-radius:8px; aspect-ratio:3/4; width:100%; isolation:isolate }
.poster .poster-empty { width:24%; height:auto; max-width:40px; color:var(--muted); opacity:.75; stroke-width:1.15 }
.poster-unavailable { padding:.5rem; color:var(--muted); font-size:.75rem; text-align:center }
.poster > img { position:absolute; width:100%; height:100%; object-fit:cover; transition:transform .28s ease }
button:hover .poster > img { transform:scale(1.04) }
.private-poster > img { filter:blur(32px); opacity:.12; }
</style>
