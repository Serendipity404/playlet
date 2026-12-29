<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Bookmark, Download, Heart, Play, X } from 'lucide-vue-next'
import Cover from '../components/Cover.vue'
import LoadState from '../components/LoadState.vue'
import SourceVerification from '../components/SourceVerification.vue'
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
onMounted(() => {
  dialog.value?.showModal()
  void load()
})
</script>
<template>
  <dialog ref="dialog" aria-labelledby="detail-title" @cancel.prevent="emit('close')" @click.self="emit('close')">
    <article>
      <button class="pl-icon close" aria-label="关闭详情" autofocus @click="emit('close')"><X /></button>
      <div class="summary">
        <Cover :drama="item" />
        <div>
          <h2 id="detail-title">{{ item.title }}</h2>
          <p>{{ [item.categoryName || item.category, item.badge || (item.episodes ? `${item.episodes} 集` : ''), ...(item.tags ?? [])].filter(Boolean).join(' · ') }}</p>
          <div class="buttons">
            <button class="pl-primary" :disabled="!resume || busy || queueing" @click="data && emit('play', data)"><Play fill="currentColor" />{{ current ? `续播第 ${resume?.index} 集` : '开始播放' }}</button>
            <button class="pl-secondary" :disabled="busy" :aria-pressed="favorite" @click="emit('mark', 'favorite', item, favorite)"><Heart />{{ favorite ? '已收藏' : '收藏' }}</button>
            <button class="pl-secondary" :disabled="busy" :aria-pressed="follow" @click="emit('mark', 'follow', item, follow)"><Bookmark />{{ follow ? '已追剧' : '追剧' }}</button>
          </div>
        </div>
      </div>
      <p v-if="error" class="pl-warning" role="alert">{{ error }}</p>
      <LoadState :loading="loading" :error="detailError"
        :verify-source="detailErrorCode === 'challenge_required' && needsVerification(item.source) ? item.source : ''"
        @retry="load" @verify="verifySource = item.source">
        <p v-if="data?.warning" class="pl-warning">{{ data.warning }}</p>
        <div class="pl-heading">
          <h3>{{ choosing ? '选择离线分集' : '选集' }}</h3>
          <span v-if="current && resume">上次看到第 {{ resume.index }} 集 · {{ elapsed(resume.positionMs) }}</span>
          <button v-if="offline && resume" class="pl-secondary" :disabled="queueing" :aria-pressed="choosing" @click="choosing = !choosing; queueError = ''"><Download />{{ choosing ? '取消选择' : '离线下载' }}</button>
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
article { padding:clamp(16px,3vw,34px); overflow-wrap:anywhere }
.close { position:absolute; top:9px; right:9px; z-index:1; background:var(--panel) }
.summary { display:grid; grid-template-columns:minmax(100px,156px) minmax(0,1fr); gap:clamp(12px,3.5vw,28px); align-items:center; padding:clamp(14px,3vw,26px); border:1px solid var(--line); background:var(--panel); border-radius:10px }
h2 { padding-right:16px; font:700 clamp(1.45rem,3vw,2rem)/1.24 var(--serif) }
.buttons { display:flex; flex-wrap:wrap; gap:8px; margin-top:16px }
[aria-pressed=true] svg { color:var(--hot); fill:currentColor }
p,.pl-heading span { color:var(--muted); line-height:1.7 }
.intro { margin:22px 0 0; padding-top:16px; border-top:1px solid var(--line) }
.pl-heading { margin-top:22px }
.episodes { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(118px,100%),1fr)); gap:8px }
.episodes button { padding:10px; min-height:40px; border-radius:8px; background:var(--panel); border:1px solid var(--line); overflow-wrap:anywhere }
.episodes button:hover,.episodes button[aria-current],.episodes button[aria-pressed=true] { background:var(--tint); color:var(--hot); border-color:var(--hot) }
@media(max-width:480px) {
  .summary { grid-template-columns:minmax(66px,96px) minmax(0,1fr); align-items:start }
  .buttons { margin-top:12px }
  .buttons button { padding:6px 8px }
}
</style>
