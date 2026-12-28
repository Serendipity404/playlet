<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { call } from '../services/core'
import { elapsed, type Chapter, type Drama } from '../services/media'
import { message } from '../services/request'

const props = defineProps<{ episode: { drama: Drama; chapter: Chapter; index: number }; quality: number; position: number; duration: number }>()
const emit = defineEmits<{ start: []; position: [ms: number]; close: [] }>()
interface Device { id: string; name: string }
interface Status { state: string; positionMs: number; durationMs: number }
const labels: Record<string, string> = { playing: '播放中', paused: '已暂停', stopped: '已停止', transitioning: '缓冲中', buffering: '缓冲中' }
const devices = ref<Device[]>([])
const active = ref<Device>()
const status = ref<Status>()
const busy = ref(false)
const error = ref('')
let timer: number
let disposed = false
let revision = 0
async function poll() {
  clearTimeout(timer)
  const id = ++revision
  try {
    const result = await call<Status>('cast', { command: 'status' })
    if (id !== revision || disposed) return
    error.value = ''
    status.value = result
    if (result.state === 'stopped') { active.value = undefined; emit('close'); return }
    if (Number.isFinite(result.positionMs)) emit('position', result.positionMs)
    timer = window.setTimeout(poll, 2000)
  } catch (cause) { if (id === revision) error.value = message(cause) }
}
async function run(command: 'discover' | 'play' | 'pause' | 'resume' | 'seek' | 'stop', device?: Device, startMs?: number) {
  if (busy.value) return
  clearTimeout(timer)
  revision++
  busy.value = true
  error.value = ''
  try {
    if (command === 'discover') {
      devices.value = (await call<{ items: Device[] }>('cast', { command })).items ?? []
      return
    }
    if (command === 'play' && device) {
      await call<unknown>('cast', { command, device: device.id, ...props.episode, quality: props.quality, startMs: props.position })
      if (disposed) { await call<unknown>('cast', { command: 'stop' }); return }
      active.value = device
      emit('start')
    } else {
      await call<unknown>('cast', command === 'seek' ? { command, startMs } : { command })
      if (command === 'stop') { active.value = undefined; emit('close'); return }
    }
    if (!disposed) void poll()
  } catch (cause) { error.value = message(cause) }
  finally { busy.value = false }
}
onMounted(() => { void run('discover') })
onBeforeUnmount(() => {
  disposed = true
  clearTimeout(timer)
  if (active.value) void call<unknown>('cast', { command: 'stop' }).catch(() => {})
})
</script>
<template>
  <section>
    <h3>{{ active?.name || '选择投屏设备' }}</h3>
    <template v-if="!active">
      <p v-if="busy" role="status">正在连接局域网设备…</p>
      <p v-else-if="!devices.length && !error">未发现设备，请确认电视已开启 DLNA 并连接同一网络。</p>
      <button v-for="device in devices" :key="device.id" class="device" :disabled="busy" @click="run('play', device)">{{ device.name }} · 投屏播放</button>
      <button :disabled="busy" @click="run('discover')">重新搜索</button>
      <button @click="emit('close')">关闭</button>
    </template>
    <template v-else>
      <p>{{ status ? labels[status.state] || status.state : '正在读取状态' }} · {{ elapsed(position) }} / {{ elapsed(status?.durationMs || duration) }}</p>
      <input type="range" aria-label="投屏进度" :max="status?.durationMs || duration" :value="position" :disabled="busy" @change="run('seek', undefined, +($event.target as HTMLInputElement).value)" />
      <button :disabled="busy" @click="run('pause')">暂停</button>
      <button :disabled="busy" @click="run('resume')">继续</button>
      <button :disabled="busy" @click="poll">刷新状态</button>
      <button :disabled="busy" @click="run('stop')">停止投屏</button>
    </template>
    <p v-if="error" role="alert">{{ error }}</p>
  </section>
</template>
<style scoped>
section { overflow-wrap:anywhere }
p { color:#c7c7cd }
button { background:#ffffff14; border-radius:9px; padding:9px 12px; margin:10px 6px 0 0 }
button:hover:enabled,[role=alert] { color:#ff977f }
.device,input { width:100% }
</style>
