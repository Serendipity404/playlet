<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { Pause, Play, RefreshCw, Trash2 } from 'lucide-vue-next'
import { call } from '../services/core'
import { canDownload, formatBytes, type DownloadJob, type Source, type User } from '../services/media'
import { message } from '../services/request'
import LoadState from '../components/LoadState.vue'

const props = defineProps<{ user: User; sources: Source[]; active: boolean }>()
defineEmits<{ play: [job: DownloadJob] }>()
const labels = { queued: '排队中', downloading: '下载中', paused: '已暂停', failed: '下载失败', completed: '已完成', removing: '移除中' }
const jobs = shallowRef<DownloadJob[]>([])
const loading = ref(false)
const busy = ref('')
const removing = ref('')
const error = ref('')
const completed = computed(() => jobs.value.filter(job => job.state === 'completed').length)
function source(job: DownloadJob) { return props.sources.find(item => item.id === job.drama.source) }
let timer: number
let generation = 0
function cancel() {
  generation++
  clearTimeout(timer)
}
async function refresh() {
  cancel()
  if (!props.active || busy.value) return
  const id = generation
  loading.value = true
  error.value = ''
  try {
    const result = await call<{ jobs: DownloadJob[] }>('downloads')
    if (id !== generation) return
    jobs.value = result.jobs ?? []
    if (jobs.value.some(job => ['queued', 'downloading', 'removing'].includes(job.state))) {
      timer = window.setTimeout(refresh, 1800)
    }
  } catch (cause) { if (id === generation) error.value = message(cause) }
  finally { if (id === generation) loading.value = false }
}
async function control(job: DownloadJob, command: 'pause' | 'resume' | 'remove') {
  if (busy.value || (command === 'resume' && !canDownload(props.user, source(job)))) return
  cancel()
  const id = generation
  loading.value = false
  busy.value = job.id
  removing.value = error.value = ''
  try {
    await call<unknown>('controlDownloads', { jobId: job.id, command })
  } catch (cause) { error.value = message(cause) }
  finally { busy.value = '' }
  if (id === generation && !error.value) await refresh()
}
watch(() => props.active, refresh, { immediate: true })
onBeforeUnmount(cancel)
</script>

<template>
  <div class="pl-heading">
    <h1>离线下载</h1>
    <button class="pl-secondary" :disabled="loading || !!busy" @click="refresh"><RefreshCw />刷新</button>
  </div>
  <p v-if="error" class="pl-warning" role="alert">{{ error }} <button class="pl-link" @click="refresh">重新加载</button></p>
  <LoadState :loading="loading && !jobs.length" :empty="!error && !jobs.length ? '还没有下载。在支持离线的剧集详情中选择分集下载。' : ''">
    <p v-if="jobs.length">已完成 {{ completed }} / {{ jobs.length }} 集</p>
    <article v-for="job in jobs" :key="job.id">
      <div class="info">
        <small>{{ source(job)?.name ?? job.drama.source }} · 第 {{ job.index }} 集</small>
        <h3>{{ job.drama.title }} <span>{{ job.chapter.title }}</span></h3>
        <progress :value="job.state === 'completed' ? 1 : job.progress" max="1" :aria-label="`${job.chapter.title} 下载进度`" />
        <div><b>{{ labels[job.state] }}</b> {{ job.state === 'completed' ? 100 : Math.round(job.progress * 100) }}% · {{ formatBytes(job.bytes) }}<template v-if="job.total"> / {{ formatBytes(job.total) }}</template></div>
        <p v-if="job.error" class="problem">{{ job.error }}</p>
        <p v-if="!canDownload(user, source(job))">当前站源不可用或没有离线权限</p>
      </div>
      <div v-if="removing === job.id" class="controls">
        <strong>移除任务及本地文件？</strong>
        <button class="pl-secondary" @click="removing = ''">取消</button>
        <button class="pl-primary" @click="control(job, 'remove')">确认移除</button>
      </div>
      <div v-else-if="job.state !== 'removing'" class="controls">
        <button v-if="job.state === 'completed'" class="pl-primary" :disabled="!!busy || !canDownload(user, source(job))" @click="$emit('play', job)"><Play />离线播放</button>
        <button v-else-if="job.state === 'queued' || job.state === 'downloading'" class="pl-secondary" :disabled="!!busy" @click="control(job, 'pause')"><Pause />暂停</button>
        <button v-else class="pl-secondary" :disabled="!!busy || !canDownload(user, source(job))" @click="control(job, 'resume')"><RefreshCw />{{ job.state === 'failed' ? '重试' : '继续' }}</button>
        <button class="pl-icon" :disabled="!!busy" title="移除下载" aria-label="移除下载" @click="removing = job.id"><Trash2 /></button>
      </div>
    </article>
  </LoadState>
</template>

<style scoped>
article,.controls { display:flex; align-items:center; flex-wrap:wrap; gap:12px }
article { padding:20px; margin-bottom:12px; border:1px solid var(--line); background:var(--panel); border-radius:16px; gap:24px }
.info { flex:1 1 270px; min-width:0; color:var(--muted); overflow-wrap:anywhere }
h3 { color:var(--fg); margin:5px 0 }
span { color:var(--muted); font-size:14px; font-weight:500 }
b,.problem { color:var(--hot) }
progress { width:100%; height:9px; margin:8px 0 }
p { margin:6px 0 14px }
</style>
