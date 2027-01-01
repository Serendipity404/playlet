<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Bookmark, Download, Heart, Play, X } from 'lucide-vue-next'
import Cover from '../components/Cover.vue'
import LoadState from '../components/LoadState.vue'
import SourceVerification from '../components/SourceVerification.vue'
import VisualPrivacyToggle from '../components/VisualPrivacyToggle.vue'
import { downloadEntries, elapsed, historyByDrama, playbackAt, type Detail, type Drama, type Entry, type Mark } from '../services/media'
import { call } from '../services/core'
import { message, useRequest } from '../services/request'
import { needsVerification } from '../services/sourceSession'

const props = defineProps<{ drama: Drama; entries: Entry[]; favorite: boolean; follow: boolean; busy: boolean; error: string; offline: boolean }>()
const emit = defineEmits<{ close: []; downloads: []; play: [detail: Detail, chapterId?: string]; mark: [kind: Mark, drama: Drama, remove: boolean] }>()
const dialog = ref<HTMLDialogElement>()
const { data, loading, error: detailError, errorCode: detailErrorCode, run } = useRequest<Detail>()
const verifySource = ref('')
const item = computed(() => data.value?.drama ?? props.drama)
const history = computed(() => historyByDrama(props.entries).get(item.value.id))
const resume = computed(() => data.value && playbackAt(data.value, props.entries))
const current = computed(() => resume.value && history.value?.chapterId === resume.value.chapters[resume.value.index - 1].id)
const episodeCount = computed(() => data.value?.chapters?.length ?? item.value.episodes)
const resumeLabel = computed(() => current.value && resume.value ? `上次看到 ${elapsed(resume.value.positionMs)}` : '')
const choosing = ref(false)
const selected = ref<string[]>([])
const queueing = ref(false)
const queueError = ref('')
const queued = ref(0)
function choose(id: string) {
  if (!data.value) return
  if (!choosing.value) return emit('play', data.value, id)
  selected.value = selected.value.includes(id) ? selected.value.filter(value => value !== id) : [...selected.value, id]
}
async function enqueue() {
  if (!props.offline || !data.value || queueing.value || !selected.value.length) return
  const entries = downloadEntries(data.value.chapters, selected.value)
  queueing.value = true
  queueError.value = ''
  queued.value = 0
  try {
    await call<unknown>('enqueueDownloads', { drama: item.value, entries, quality: 0 })
    queued.value = entries.length
    choosing.value = false
    selected.value = []
  } catch (cause) { queueError.value = message(cause) }
  finally { queueing.value = false }
}
function load() { return run('detail', { drama: props.drama }) }
function dismiss() {
  dialog.value?.close()
  emit('close')
}
onMounted(() => {
  dialog.value?.showModal()
  void load()
})
</script>
<template>
  <dialog ref="dialog" aria-labelledby="detail-title" @cancel.prevent="dismiss" @click.self="dismiss">
    <article>
      <div class="detail-tools">
        <VisualPrivacyToggle />
        <button class="pl-icon" aria-label="关闭详情" autofocus @click="dismiss"><X aria-hidden="true" /></button>
      </div>
      <div class="pl-panel summary">
        <Cover class="detail-cover" :drama="item" />
        <div class="details">
          <h2 id="detail-title">{{ item.title }}</h2>
          <p v-if="episodeCount" class="episode-count">共 {{ episodeCount }} 集</p>
          <p class="metadata">{{ [item.categoryName || item.category, item.badge, ...(item.tags ?? [])].filter(Boolean).join(' · ') }}</p>
        </div>
        <div class="detail-actions">
          <div class="play-action">
            <button class="pl-primary" :disabled="!resume || busy || queueing" :aria-describedby="resumeLabel ? 'detail-resume' : undefined" @click="data && emit('play', data)">
              <Play fill="currentColor" aria-hidden="true" />{{ current ? `继续播放第 ${resume?.index} 集` : '开始播放' }}
            </button>
            <p v-if="resumeLabel" id="detail-resume">{{ resumeLabel }}</p>
          </div>
          <div class="collect-actions">
            <button class="pl-secondary" :disabled="busy" :aria-pressed="favorite" @click="emit('mark', 'favorite', item, favorite)"><Heart aria-hidden="true" />{{ favorite ? '已收藏' : '收藏' }}</button>
            <button class="pl-secondary" :disabled="busy" :aria-pressed="follow" @click="emit('mark', 'follow', item, follow)"><Bookmark aria-hidden="true" />{{ follow ? '已追剧' : '追剧' }}</button>
          </div>
        </div>
      </div>
      <p v-if="error" class="pl-warning" role="alert">{{ error }}</p>
      <LoadState :loading="loading" loading-text="正在读取分集…" :error="detailError"
        :verify-source="detailErrorCode === 'challenge_required' && needsVerification(item.source) ? item.source : ''"
        @retry="load" @verify="verifySource = item.source">
        <p v-if="data?.warning" class="pl-warning" role="status">{{ data.warning }}</p>
        <div class="pl-heading">
          <h3>{{ choosing ? '选择离线分集' : '选集' }}</h3>
          <button v-if="offline && resume" class="pl-secondary" :disabled="queueing" :aria-pressed="choosing" @click="choosing = !choosing; queueError = ''"><Download aria-hidden="true" />{{ choosing ? '取消选择' : '离线下载' }}</button>
        </div>
        <div v-if="offline && choosing && data" class="pl-heading">
          <button class="pl-link" :disabled="queueing" @click="selected = selected.length === data.chapters.length ? [] : data.chapters.map(c => c.id)">{{ selected.length === data.chapters.length ? '清空' : '全选' }}</button>
          <button class="pl-primary" :disabled="!selected.length || queueing" @click="enqueue">{{ queueing ? '正在加入…' : `加入下载 · ${selected.length} 集` }}</button>
        </div>
        <p v-if="queueError" role="alert" class="pl-warning">{{ queueError }}</p>
        <p v-if="queued" role="status" class="pl-warning">已加入 {{ queued }} 集 <button class="pl-link" @click="emit('downloads')">查看下载</button></p>
        <LoadState :empty="!data?.chapters?.length ? '暂无可播放的分集' : ''">
          <div class="episodes">
            <button v-for="(chapter, index) in data?.chapters" :key="chapter.id" :disabled="busy || queueing" :aria-pressed="choosing ? selected.includes(chapter.id) : undefined" :aria-current="!choosing && history?.chapterId === chapter.id ? 'true' : undefined" @click="choose(chapter.id)">
              {{ chapter.title || `第 ${index + 1} 集` }}
            </button>
          </div>
        </LoadState>
      </LoadState>
      <p v-if="item.description || item.desc" class="intro">{{ item.description || item.desc }}</p>
      <SourceVerification v-if="verifySource" :source="verifySource" @close="verifySource = ''" @verified="verifySource = ''; load()" />
    </article>
  </dialog>
</template>
<style scoped>
dialog { width:min(810px,94vw); max-height:88vh; color:inherit; background:var(--bg); border:1px solid var(--line); padding:0; border-radius:14px; box-shadow:0 18px 70px #0007 }
dialog::backdrop { background:#12100db5 }
article { padding:clamp(14px,3vw,30px); overflow-wrap:anywhere }
.detail-tools { position:absolute; top:10px; right:10px; z-index:1; display:flex; gap:6px }
.detail-tools :deep(.pl-icon) { background:var(--panel); border:1px solid var(--line) }
.summary { display:grid; grid-template-columns:minmax(90px,130px) minmax(0,1fr); grid-template-rows:auto 1fr; grid-template-areas:'cover details' 'cover actions'; gap:14px clamp(12px,3vw,24px); align-items:start; padding-right:clamp(28px,4vw,42px); margin-bottom:18px }
.detail-cover { grid-area:cover }
.details { grid-area:details }
h2 { font:700 clamp(1.45rem,3vw,2.25rem)/1.24 var(--serif) }
p { color:var(--muted); line-height:1.7 }
.episode-count { color:var(--hot); font-weight:700; margin:8px 0 0 }
.metadata { margin:4px 0 0 }
.metadata:empty { display:none }
.detail-actions { grid-area:actions; display:flex; align-items:start; flex-wrap:wrap; gap:12px 16px }
.play-action,.collect-actions { max-width:100% }
.play-action p { margin:5px 0 0; font-size:.88rem }
.collect-actions { display:flex; flex-wrap:wrap; gap:8px }
[aria-pressed=true] svg { color:var(--hot); fill:currentColor }
.intro { margin:22px 0 0; padding-top:16px; border-top:1px solid var(--line) }
.pl-heading { margin-top:22px }
.episodes { display:grid; grid-template-columns:repeat(auto-fill,minmax(min(118px,100%),1fr)); gap:8px }
.episodes button { padding:10px; min-height:40px; border-radius:8px; background:var(--panel); border:1px solid var(--line); overflow-wrap:anywhere }
.episodes button:enabled:hover,.episodes button[aria-current],.episodes button[aria-pressed=true] { background:var(--tint); color:var(--hot); border-color:var(--hot) }
@media(max-width:530px) {
  .summary { grid-template-columns:minmax(60px,90px) minmax(0,1fr); grid-template-rows:auto auto; grid-template-areas:'cover details' 'actions actions'; padding-right:14px }
  h2 { padding-inline-end:16px }
}
@media(max-width:380px) {
  .play-action,.play-action button { width:100% }
}
</style>
