<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { assignCommentRows, lifetime, visibleComments, type Comment, type danmakuLoader } from '../services/playback'
import { message } from '../services/request'

const props = defineProps<{
  session: string; duration: number; video: HTMLVideoElement; enabled: boolean;
  load: ReturnType<typeof danmakuLoader>; size: number; opacity: number;
}>()
const overlay = ref<HTMLElement>()
const error = ref('')
let all: Comment[] = []
let scheduled: ReturnType<typeof assignCommentRows> = []
const shown = new Map<Comment & { row: number }, { span: HTMLSpanElement; width: number }>()
let width = 0
let lastTime = -1
let frame: number | undefined
let sizeObserver: ResizeObserver | undefined
let disposed = false
let requested = false
const active = () => props.enabled && props.opacity > 0

async function update(retry = false) {
  if (!active() || (requested && !retry)) return
  requested = true
  error.value = ''
  try {
    const result = await props.load(props.session, props.duration, retry)
    if (disposed) return
    all = result
    layout()
  } catch (cause) {
    if (!disposed) error.value = message(cause)
  }
}

function clear() {
  for (const node of shown.values()) node.span.remove()
  shown.clear()
  lastTime = -1
}

function layout() {
  const layer = overlay.value
  if (!layer || !active()) return
  const rowHeight = props.size * 1.5
  width = layer.clientWidth
  const rows = Math.max(1, Math.min(6, Math.floor(layer.clientHeight / rowHeight)))
  scheduled = assignCommentRows(all, rows)
  clear()
  schedule()
}

function schedule() {
  if (active() && !document.hidden && frame === undefined) {
    frame = requestAnimationFrame(draw)
  }
}

function draw() {
  frame = undefined
  const layer = overlay.value
  const video = props.video
  if (!active() || !layer || !width || !scheduled.length || document.hidden) return
  const time = video.currentTime * 1000
  if (Number.isFinite(time) && time !== lastTime) {
    const visible = visibleComments(scheduled, time)
    for (const [item, node] of shown) {
      if (!visible.includes(item)) {
        node.span.remove()
        shown.delete(item)
      }
    }
    for (const item of visible) {
      let node = shown.get(item)
      if (!node) {
        const span = document.createElement('span')
        span.textContent = item.text
        span.style.top = `${item.row * props.size * 1.5}px`
        layer.append(span)
        node = { span, width: span.offsetWidth }
        shown.set(item, node)
      }
      const fraction = (time - item.timeMs) / lifetime
      node.span.style.transform = `translate3d(${width - fraction * (width + node.width)}px, 0, 0)`
    }
    lastTime = time
  }
  if (!video.paused && !video.ended && !video.seeking && video.readyState >= HTMLMediaElement.HAVE_FUTURE_DATA) schedule()
}

function stop() {
  if (frame !== undefined) cancelAnimationFrame(frame)
  frame = undefined
}

function visibility() {
  if (document.hidden) stop()
  else schedule()
}

watch([() => props.enabled, () => props.opacity > 0], () => {
  if (active()) {
    void update()
    layout()
  } else {
    stop()
    clear()
  }
}, { flush: 'post' })
watch(() => props.size, layout, { flush: 'post' })
watch(() => props.video, (video, _, cleanup) => {
  const subscription = new AbortController()
  for (const event of ['loadedmetadata', 'timeupdate', 'playing', 'pause', 'waiting', 'seeking', 'seeked', 'ratechange', 'ended']) {
    video.addEventListener(event, schedule, { signal: subscription.signal })
  }
  cleanup(() => subscription.abort())
}, { immediate: true })

onMounted(() => {
  sizeObserver = new ResizeObserver(layout)
  if (overlay.value) sizeObserver.observe(overlay.value)
  document.addEventListener('visibilitychange', visibility)
  void update()
})
onBeforeUnmount(() => {
  disposed = true
  stop()
  sizeObserver?.disconnect()
  document.removeEventListener('visibilitychange', visibility)
})
</script>

<template>
  <div v-show="active()" ref="overlay" class="overlay" aria-hidden="true" :style="{ fontSize: `${size}px`, opacity }" />
  <button v-if="active() && error" class="retry" @click="update(true)">弹幕加载失败 · {{ error }} · 重试</button>
</template>

<style scoped>
.overlay { position:absolute; inset:16% 0 23%; pointer-events:none; overflow:hidden; text-shadow:0 1px 4px black,0 0 2px black; color:white; font-weight:600 }
.overlay :deep(span) { position:absolute; left:0; max-width:90%; white-space:nowrap; overflow:hidden; text-overflow:ellipsis; will-change:transform }
.retry { position:absolute; top:20%; padding:8px; border-radius:8px; background:#222d; max-width:85%; overflow-wrap:anywhere }
@media(prefers-reduced-motion:reduce) { .overlay :deep(span) { left:50%; transform:translateX(-50%) !important } }
</style>
