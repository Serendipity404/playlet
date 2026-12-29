<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef } from 'vue'
import { invoke } from '@tauri-apps/api/core'
import Hls from 'hls.js'
import {
  ArrowLeft, AudioLines, Cast, ExternalLink, ListVideo, LoaderCircle, Maximize, MessageSquare, Minimize,
  Monitor, Pause, Play, RefreshCw, ShieldCheck, SkipBack, SkipForward, Smartphone, VideoOff, Volume2, VolumeX,
} from 'lucide-vue-next'
import { call, CoreError } from '../services/core'
import type { Entry, Plan, Playback, Source } from '../services/media'
import { activeQuality, danmakuLoader, episodeAt, feedStepForKey, feedStepForWheel, loadPlan, playbackUrl, playerPreferences, usesHls } from '../services/playback'
import { message } from '../services/request'
import { needsVerification } from '../services/sourceSession'
import DanmakuOverlay from '../components/DanmakuOverlay.vue'
import CastPanel from '../components/CastPanel.vue'
import SourceVerification from '../components/SourceVerification.vue'

const props = defineProps<Playback & { source?: Source; entries: Entry[] }>()
const emit = defineEmits<{ close: [] }>()
const root = ref<HTMLElement>()
const video = ref<HTMLVideoElement>()
// The cursor addresses the visible list. A single offline job keeps its original source index.
const index = ref(props.local ? 1 : Math.max(1, Math.min(props.index, props.chapters.length)))
const current = computed(() => episodeAt(props, index.value))
const chapter = computed(() => current.value.chapter)
const episode = computed(() => chapter.value?.title || `第 ${current.value.index} 集`)
const rail = ref(!props.local)
const full = ref(false)
const feedCapable = computed(() => !props.local && props.source?.continuousFeed === true)
const feedMode = ref(feedCapable.value)
const visible = ref(true)
const playing = ref(false)
const busy = ref(true)
const error = ref('')
const challenge = ref(false)
const verifySource = ref('')
const notice = ref('')
const position = ref(Math.max(0, props.positionMs))
const duration = ref(0)
const volume = ref(1)
const muted = ref(false)
const official = computed(() => {
  const url = chapter.value?.pageUrl
  return props.drama.source === 'hongguo' && typeof url === 'string' &&
    /^https:\/\/hongguoduanju\.com\/player\/[0-9]+\/[A-Za-z0-9_-]+$/.test(url) ? url : ''
})
let generation = 0
const plan = shallowRef<Plan>()
const preloaded = shallowRef<{ index: number; quality: number; plan: Plan }>()
let preloadRequest = 0
let preloadPending: { index: number; quality: number } | undefined
let wheelLock: number | undefined
const quality = ref(playerPreferences(props.entries).quality)
const prefs = reactive(playerPreferences(props.entries))
const defaultQuality = prefs.quality
const displayQuality = computed(() => activeQuality(quality.value, plan.value?.quality, plan.value?.qualities ?? []))
const speeds = [...new Set([0.5, 0.75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3, prefs.speed])].sort((a, b) => a - b)
const panel = ref<'danmaku' | 'cast'>()
const canDanmaku = computed(() => !props.local && props.source?.danmaku && !!plan.value?.danmakuId)
const loadDanmaku = danmakuLoader()
const casting = ref(false)
let autoplay = true
let hls: Hls | undefined
let listeners: AbortController | undefined
let idle: number, watchdog: number, periodic: number, messageTimer: number, clickTimer: number
let closing = false
let saves = Promise.resolve()

function time(ms: number) {
  const seconds = Math.floor(ms / 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${Math.floor(seconds / 60)}:${pad(seconds % 60)}`
}
function show(text: string) {
  notice.value = text
  clearTimeout(messageTimer)
  messageTimer = window.setTimeout(() => notice.value = '', 2600)
}
function reveal() {
  visible.value = true
  clearTimeout(idle)
  idle = window.setTimeout(() => visible.value = false, 3000)
}
function prefer(key: keyof typeof prefs) {
  const value = { value: prefs[key] }
  if (key === 'speed' && video.value) video.value.playbackRate = prefs.speed
  saves = saves.then(() => call<boolean>('save', { kind: 'preference', key, value }))
    .then(() => {}).catch(() => show('播放偏好保存失败'))
}
function changeQuality(value: number) {
  if (props.local || value === quality.value || !plan.value || busy.value || casting.value) return
  quality.value = value
  dropPreload()
  const at = video.value ? Math.round(video.value.currentTime * 1000) : position.value
  void select(index.value, at, true, playing.value)
}
function remotePosition(ms: number) {
  position.value = ms
  void save()
}
function endCast() {
  if (casting.value && video.value && Number.isFinite(video.value.duration)) video.value.currentTime = position.value / 1000
  casting.value = false
  panel.value = undefined
  reveal()
}
function save() {
  if (!chapter.value || !duration.value || !position.value) return saves
  const key = chapter.value.id
  const value = { drama: props.drama, chapterId: key, index: current.value.index, positionMs: position.value, durationMs: duration.value }
  saves = saves.then(() => call<boolean>('save', { kind: 'progress', key, value }))
    .then(() => {}).catch(() => show('进度保存失败'))
  return saves
}
function release(token?: string) {
  if (token) void call('release', { playbackSession: token }).catch(() => {})
}
function dropPreload() {
  preloadRequest++
  preloadPending = undefined
  const cached = preloaded.value
  preloaded.value = undefined
  if (cached) release(cached.plan.session)
}
function takePreloaded(number: number, value: number) {
  const cached = preloaded.value
  if (!cached || cached.index !== number || cached.quality !== value) return undefined
  preloadRequest++
  preloadPending = undefined
  preloaded.value = undefined
  return cached.plan
}
async function preloadNext() {
  if (!feedMode.value || props.local || !feedCapable.value || closing) return
  const next = index.value + 1
  if (next > props.chapters.length) return
  const value = defaultQuality
  if (preloaded.value?.index === next && preloaded.value.quality === value) return
  if (preloadPending?.index === next && preloadPending.quality === value) return
  dropPreload()
  const request = ++preloadRequest
  preloadPending = { index: next, quality: value }
  try {
    const nextPlan = await loadPlan(props, next, value)
    if (request !== preloadRequest || closing || !feedMode.value || props.local ||
      !feedCapable.value || index.value + 1 !== next) {
      release(nextPlan.session)
      return
    }
    if (preloaded.value) {
      release(nextPlan.session)
      return
    }
    preloaded.value = { index: next, quality: value, plan: nextPlan }
  } catch {
    // Preload failures are surfaced only if this episode is actually selected.
  } finally {
    if (request === preloadRequest) preloadPending = undefined
  }
}
function detach() {
  clearTimeout(watchdog)
  clearTimeout(clickTimer)
  listeners?.abort()
  video.value?.pause()
  hls?.destroy()
  hls = undefined
  video.value?.removeAttribute('src')
  video.value?.load()
  playing.value = false
}
function stop() {
  generation++
  detach()
  release(plan.value?.session)
  plan.value = undefined
}
async function select(number: number, start = 0, force = false, playAfterLoad = true) {
  if (closing || casting.value || number < 1 || number > props.chapters.length) return
  panel.value = undefined
  autoplay = playAfterLoad
  void save()
  if (start === 0 && !force) quality.value = defaultQuality
  const cached = feedMode.value && !force && start === 0 ? takePreloaded(number, quality.value) : undefined
  if (!cached) dropPreload()
  stop()
  index.value = number
  position.value = start
  duration.value = 0
  error.value = ''
  challenge.value = false
  busy.value = true
  reveal()
  void nextTick(scrollCurrent)
  await load(undefined, cached)
}
async function load(previous?: Plan, cached?: Plan) {
  const id = ++generation
  try {
    const next = cached ?? (previous
      ? await call<Plan>('fallback', { playbackSession: previous.session })
      : await loadPlan(props, index.value, quality.value))
    if (id !== generation) return release(next.session)
    plan.value = next
    attach(next, id)
    if (id === generation && plan.value === next && !error.value) void preloadNext()
  } catch (cause) {
    // A successful fallback keeps the same gateway session alive on its next route.
    if (previous && !plan.value) release(previous.session)
    if (id === generation) {
      challenge.value = cause instanceof CoreError && cause.code === 'challenge_required'
      failed(id, message(cause))
    }
  }
}
function failed(id: number, reason?: string) {
  if (id !== generation) return
  dropPreload()
  const previous = plan.value
  plan.value = undefined
  generation++
  detach()
  if (!props.local && previous && previous.routeIndex + 1 < previous.routeCount) {
    busy.value = true
    show('正在切换播放线路')
    void load(previous)
    return
  }
  release(previous?.session)
  busy.value = false
  error.value = reason || (props.local ? '无法读取离线文件，请检查下载是否完整' : '该分集暂无可用线路，请重新加载或切换站源')
}
const networkFailure = '无法连接媒体，请检查网络或站源代理后重试'
const decodeFailure = '此设备无法解码当前线路，请尝试其他清晰度或站源'
function mediaFailure(error: MediaError | null) {
  if (error?.code === MediaError.MEDIA_ERR_NETWORK) return networkFailure
  if (error?.code === MediaError.MEDIA_ERR_DECODE || error?.code === MediaError.MEDIA_ERR_SRC_NOT_SUPPORTED) return decodeFailure
  return '当前线路暂时无法播放，请重试或切换站源'
}
function attach(next: Plan, id: number) {
  const v = video.value!
  const source = playbackUrl(next)
  const url = new URL(source)
  if (url.protocol !== 'http:' || url.hostname !== '127.0.0.1' || url.username || url.password) {
    return failed(id, '播放地址无效，请重新加载')
  }
  listeners = new AbortController()
  const on = (event: string, fn: () => void) => v.addEventListener(event, fn, { signal: listeners!.signal })
  const ready = () => {
    clearTimeout(watchdog)
    busy.value = false
  }
  const wait = () => {
    clearTimeout(watchdog)
    busy.value = true
    watchdog = window.setTimeout(() => failed(id, '媒体连接超时，请检查网络后重试'), 25000)
  }
  on('error', () => { if (v.error) failed(id, mediaFailure(v.error)) })
  on('waiting', wait)
  on('playing', () => { ready(); playing.value = true; reveal() })
  on('canplay', ready)
  on('pause', () => { playing.value = false; void save() })
  on('loadedmetadata', () => {
    if (!Number.isFinite(v.duration)) return
    v.playbackRate = prefs.speed
    duration.value = Math.round(v.duration * 1000)
    if (position.value >= duration.value) position.value = 0
    if (position.value) v.currentTime = position.value / 1000
  })
  on('timeupdate', () => {
    if (duration.value && !casting.value) position.value = Math.round(v.currentTime * 1000)
  })
  on('ended', () => {
    position.value = duration.value
    if (index.value < props.chapters.length) void select(index.value + 1)
    else {
      void save()
      if (feedMode.value) show('已看完全集')
    }
  })
  wait()
  v.defaultPlaybackRate = v.playbackRate = prefs.speed
  if (usesHls(next, url)) {
    if (Hls.isSupported()) {
      hls = new Hls({ enableWorker: false })
      hls.on(Hls.Events.ERROR, (_, data) => {
        if (data.fatal) failed(id, data.type === Hls.ErrorTypes.NETWORK_ERROR ? networkFailure : decodeFailure)
      })
      hls.on(Hls.Events.MANIFEST_PARSED, () => { if (id === generation && autoplay) play(id) })
      hls.attachMedia(v)
      hls.loadSource(source)
      return
    }
    if (!v.canPlayType('application/vnd.apple.mpegurl')) return failed(id, decodeFailure)
  }
  v.src = source
  if (autoplay) play(id)
}
function play(id: number) {
  const v = video.value
  v?.play().catch((cause: DOMException) => {
    if (id !== generation || cause.name === 'AbortError') return
    if (cause.name === 'NotAllowedError') {
      clearTimeout(watchdog)
      busy.value = false
      show('点击播放继续观看')
    } else failed(id, mediaFailure(v.error))
  })
}
function toggle() {
  const v = video.value
  if (!v || !plan.value || error.value || casting.value) return
  if (v.paused) play(generation)
  else v.pause()
  reveal()
}
function seek(ms: number) {
  if (!duration.value || !video.value || !plan.value || error.value || casting.value) return
  position.value = Math.max(0, Math.min(ms, duration.value))
  video.value.currentTime = position.value / 1000
  reveal()
}
function changeVolume(value: number) {
  if (!video.value) return
  video.value.volume = volume.value = Math.max(0, Math.min(1, value))
  video.value.muted = muted.value = volume.value === 0
  reveal()
}
function mute() {
  if (!volume.value) changeVolume(0.5)
  else if (video.value) video.value.muted = muted.value = !muted.value
}
function scrollCurrent() {
  root.value?.querySelector('[aria-current="true"]')?.scrollIntoView({ block: 'nearest' })
}
function toggleRail() {
  if (feedMode.value) return
  rail.value = !rail.value
  if (rail.value) void nextTick(scrollCurrent)
}
function enterFeed() {
  if (!feedCapable.value) return
  panel.value = undefined
  rail.value = false
  feedMode.value = true
  reveal()
  void preloadNext()
}
function exitFeed() {
  if (!feedMode.value) return
  feedMode.value = false
  dropPreload()
  rail.value = !props.local && (root.value?.clientWidth ?? 0) > 820
  reveal()
}
function fullscreenChange() {
  full.value = document.fullscreenElement === root.value
  rail.value = !props.local && !full.value && !feedMode.value
  reveal()
}
async function fullscreen() {
  clearTimeout(clickTimer)
  try {
    if (full.value) await document.exitFullscreen()
    else await root.value?.requestFullscreen()
  } catch { show('当前窗口不支持全屏') }
}
function keydown(e: KeyboardEvent) {
  if (e.altKey || e.metaKey || e.ctrlKey || closing) return
  if (e.key !== 'Escape' && (e.target instanceof HTMLSelectElement || e.target instanceof HTMLInputElement)) return
  if (e.key === 'Escape' && panel.value) {
    if (!casting.value) panel.value = undefined
    e.preventDefault()
    return
  }
  if (e.target instanceof HTMLButtonElement && [' ', 'Enter'].includes(e.key)) return
  const key = e.key.toLowerCase()
  const feedStep = feedStepForKey(key)
  if (feedMode.value && feedStep) {
    void select(index.value + feedStep)
    e.preventDefault()
    e.stopPropagation()
    return
  }
  switch (key) {
    case ' ': case 'k': toggle(); break
    case 'arrowleft': seek(position.value - 5000); break
    case 'arrowright': seek(position.value + 5000); break
    case 'arrowup': changeVolume(volume.value + 0.05); break
    case 'arrowdown': changeVolume(volume.value - 0.05); break
    case 'm': mute(); break
    case 'f': void fullscreen(); break
    case 'n': void select(index.value + 1); break
    case 'p': void select(index.value - 1); break
    case 'escape': if (full.value) void fullscreen(); else void close(); break
    default: return
  }
  e.preventDefault()
  e.stopPropagation()
}
async function openOfficial() {
  if (!official.value) return
  try { await invoke('open_hongguo', { url: official.value }) }
  catch { show('无法打开红果，请检查浏览器设置') }
}
function clickVideo(e: MouseEvent) {
  if (e.detail === 1) clickTimer = window.setTimeout(toggle, 220)
}
function onWheel(e: WheelEvent) {
  const step = feedStepForWheel(e.deltaY)
  if (!feedMode.value || e.ctrlKey || !step) return
  e.preventDefault()
  if (wheelLock !== undefined || busy.value || closing) return
  wheelLock = window.setTimeout(() => { wheelLock = undefined }, 400)
  void select(index.value + step)
}
function onHidden() {
  if (document.hidden) { video.value?.pause(); void save() }
}
async function close() {
  if (closing) return
  closing = true
  dropPreload()
  stop()
  if (full.value) await fullscreen()
  await save()
  emit('close')
}
onMounted(() => {
  root.value?.focus()
  rail.value = !props.local && !feedMode.value && (root.value?.clientWidth ?? 0) > 820
  root.value?.addEventListener('wheel', onWheel, { passive: false })
  document.addEventListener('fullscreenchange', fullscreenChange)
  document.addEventListener('visibilitychange', onHidden)
  window.addEventListener('pagehide', save)
  periodic = window.setInterval(() => { if (playing.value) void save() }, 10000)
  if (chapter.value) void select(index.value, position.value)
  else { busy.value = false; error.value = '暂无可播放的剧集' }
})
onBeforeUnmount(() => {
  if (!closing) { void save(); dropPreload(); stop() }
  root.value?.removeEventListener('wheel', onWheel)
  if (wheelLock !== undefined) window.clearTimeout(wheelLock)
  clearTimeout(idle)
  clearTimeout(messageTimer)
  clearInterval(periodic)
  document.removeEventListener('fullscreenchange', fullscreenChange)
  document.removeEventListener('visibilitychange', onHidden)
  window.removeEventListener('pagehide', save)
})
</script>

<template>
  <section ref="root" class="cinema" :class="{ feed: feedMode }" tabindex="-1" aria-label="视频播放器" @keydown="keydown" @mousemove="reveal">
    <main class="stage" :class="{ idle: playing && !visible && !busy && !panel }">
      <video ref="video" playsinline @click="clickVideo" @dblclick="fullscreen" />
      <DanmakuOverlay v-if="canDanmaku && plan && duration && video" :key="plan.session"
        :session="plan.session" :duration="duration" :video="video" :load="loadDanmaku"
        :enabled="prefs.danmaku && !casting && !feedMode" :opacity="prefs.danmakuOpacity" :size="prefs.danmakuSize" />
      <header v-if="feedMode" class="feed-head">
        <button title="返回 (Esc)" @click="close"><ArrowLeft /></button>
        <strong>{{ drama.title }}</strong>
        <span class="feed-episode">第 {{ index }} / {{ chapters.length }} 集</span>
        <div class="space" />
        <time>{{ time(position) }} / {{ time(duration) }}</time>
      </header>
      <header v-else>
        <button title="返回 (Esc)" @click="close"><ArrowLeft /></button>
        <strong>{{ drama.title }}</strong><span>{{ local ? `离线 · 第 ${current.index} 集` : episode }}</span>
        <div class="space" />
        <button v-if="canDanmaku" title="弹幕设置" :aria-expanded="panel === 'danmaku'" :disabled="casting" @click="panel = panel === 'danmaku' ? undefined : 'danmaku'"><MessageSquare />弹幕{{ prefs.danmaku ? '开' : '关' }}</button>
        <button v-if="!local && source?.available" title="局域网投屏" :aria-expanded="panel === 'cast'" :disabled="!plan || busy || casting" @click="panel = panel === 'cast' ? undefined : 'cast'"><Cast />投屏</button>
      </header>
      <div v-if="panel === 'danmaku' && canDanmaku && !feedMode" class="options">
        <label>显示弹幕<input v-model="prefs.danmaku" type="checkbox" @change="prefer('danmaku')" /></label>
        <label>字号 {{ prefs.danmakuSize }} px<input v-model.number="prefs.danmakuSize" type="range" min="12" max="36" @change="prefer('danmakuSize')" /></label>
        <label>不透明度 {{ Math.round(prefs.danmakuOpacity * 100) }}%<input v-model.number="prefs.danmakuOpacity" type="range" min="0" max="1" step="0.05" @change="prefer('danmakuOpacity')" /></label>
        <button @click="panel = undefined">完成</button>
      </div>
      <CastPanel v-if="panel === 'cast' && !feedMode" class="options" :episode="current" :quality="quality" :position="position" :duration="duration"
        @start="casting = true; video?.pause()" @position="remotePosition" @close="endCast" />
      <div v-if="error" class="failure" role="status">
        <VideoOff :size="38" />
        <strong>{{ error }}</strong>
        <div class="actions">
          <button v-if="chapter" @click="select(index, position, true)"><RefreshCw />重新加载</button>
          <button v-if="challenge && source && needsVerification(source.id)" class="accent" @click="verifySource = source.id"><ShieldCheck />验证 SupJav 官网</button>
          <button v-if="official" class="accent" @click="openOfficial"><ExternalLink />在红果观看</button>
        </div>
      </div>
      <LoaderCircle v-else-if="busy" class="spinner" :size="40" aria-label="正在加载" />
      <button v-else-if="!playing && !casting" class="resume" title="播放" @click="toggle"><Play fill="currentColor" :size="32" /></button>
      <output v-if="notice" role="status">{{ notice }}</output>
      <footer v-if="!casting && !feedMode">
        <div class="play-options">
          <button v-if="!local && plan && plan.routeCount > 1" class="line" :disabled="busy || plan.routeIndex + 1 >= plan.routeCount" title="切换到下一条线路" @click="failed(generation)">线路 {{ plan.routeIndex + 1 }}/{{ plan.routeCount }}</button>
          <select v-if="!local && plan?.qualities?.length" aria-label="清晰度" :disabled="busy" :value="displayQuality" @change="changeQuality(+($event.target as HTMLSelectElement).value)">
            <option :value="0">自动{{ plan.quality ? ` · ${plan.quality}p` : '' }}</option>
            <option v-for="q in plan.qualities.filter(n => n > 0)" :key="q" :value="q">{{ q }}p</option>
          </select>
          <select v-model.number="prefs.speed" aria-label="播放倍速" @change="prefer('speed')"><option v-for="s in speeds" :key="s" :value="s">{{ s }}×</option></select>
        </div>
        <input type="range" aria-label="播放进度" :disabled="!duration || !!error" :max="duration || 1" :value="position" :style="{ '--fill': `${duration ? position / duration * 100 : 0}%` }" @input="seek(+($event.target as HTMLInputElement).value)" />
        <div class="bar">
          <button :disabled="index <= 1" title="上一集 (P)" @click="select(index - 1)"><SkipBack /></button>
          <button :disabled="!!error" :title="playing ? '暂停 (空格)' : '播放 (空格)'" @click="toggle"><component :is="playing ? Pause : Play" fill="currentColor" /></button>
          <button :disabled="index >= chapters.length" title="下一集 (N)" @click="select(index + 1)"><SkipForward /></button>
          <time>{{ time(position) }} <span>/ {{ time(duration) }}</span></time>
          <div class="space" />
          <button title="静音 (M)" @click="mute"><component :is="muted ? VolumeX : Volume2" /></button>
          <input class="volume" type="range" aria-label="音量" max="1" step="0.01" :value="muted ? 0 : volume" :style="{ '--fill': `${muted ? 0 : volume * 100}%` }" @input="changeVolume(+($event.target as HTMLInputElement).value)" />
          <button v-if="!local" title="选集" :aria-expanded="rail" @click="toggleRail"><ListVideo /></button>
          <button v-if="feedCapable" title="进入刷剧模式" @click="enterFeed"><Smartphone /></button>
          <button title="全屏 (F)" @click="fullscreen"><component :is="full ? Minimize : Maximize" /></button>
        </div>
      </footer>
      <footer v-if="!casting && feedMode" class="feed-foot">
        <input class="feed-progress" type="range" aria-label="播放进度" :disabled="!duration || !!error" :max="duration || 1" :value="position" :style="{ '--fill': `${duration ? position / duration * 100 : 0}%` }" @input="seek(+($event.target as HTMLInputElement).value)" />
        <div class="bar">
          <button :disabled="!!error" :title="playing ? '暂停 (空格)' : '播放 (空格)'" @click="toggle"><component :is="playing ? Pause : Play" fill="currentColor" /></button>
          <span class="feed-count">第 {{ index }} / {{ chapters.length }} 集</span>
          <div class="space" />
          <button title="静音 (M)" @click="mute"><component :is="muted ? VolumeX : Volume2" /></button>
          <button title="全屏 (F)" @click="fullscreen"><component :is="full ? Minimize : Maximize" /></button>
          <button title="退出刷剧模式" @click="exitFeed"><Monitor />退出刷剧</button>
        </div>
      </footer>
    </main>
    <aside v-if="rail && !casting && !feedMode">
      <div class="rail-title"><strong>选集</strong><span>共 {{ chapters.length }} 集</span><button title="收起选集" @click="toggleRail"><ListVideo /></button></div>
      <nav aria-label="剧集列表">
        <button v-for="(item, i) in chapters" :key="item.id" :aria-current="index === i + 1" :title="item.title" @click="select(i + 1)">
          <AudioLines v-if="index === i + 1" :size="18" /><small v-else>{{ String(i + 1).padStart(2, '0') }}</small>
          <b>{{ item.title || `第 ${i + 1} 集` }}</b>
        </button>
      </nav>
    </aside>
    <SourceVerification v-if="verifySource" :source="verifySource" @close="verifySource = ''" @verified="verifySource = ''; select(index, position, true)" />
  </section>
</template>

<style scoped>
.cinema { --accent:#edb481; display:flex; height:100%; width:100%; position:relative; background:#171613; color:#f4ece1; outline:none; container-type:inline-size; font:1rem/1.5 system-ui,sans-serif; text-align:left; }
.cinema * { box-sizing:border-box; }
.cinema.feed { justify-content:center; background:#08090b; }
.stage { flex:1; min-width:0; background:#060708; display:grid; place-items:center; position:relative; overflow:hidden; container-type:inline-size; }
.cinema.feed .stage { flex:0 1 480px; width:min(480px,100%); max-width:480px; background:#000; }
.feed-head strong { flex:1; min-width:0; }
.feed-head .feed-episode { max-width:none; color:#b7b8bf; white-space:nowrap; }
.feed-foot { padding-top:18px; }
.feed-foot .bar { gap:6px; }
.feed-progress { margin-bottom:8px; opacity:.9; }
.feed-count { color:#b7b8bf; font-size:13px; white-space:nowrap; }
video { position:absolute; inset:0; width:100%; height:100%; object-fit:contain; }
header,footer { position:absolute; inset-inline:0; padding:20px 26px; transition:opacity .22s; }
header,.bar,.actions,.rail-title { display:flex; align-items:center; gap:10px; }
header { top:0; padding-bottom:50px; background:linear-gradient(#000c,transparent); pointer-events:none; }
header button { pointer-events:auto; flex:none; gap:5px; white-space:nowrap }
header button[aria-expanded=true] { color:var(--accent) }
.options { position:absolute; top:72px; right:16px; z-index:4; width:min(340px,calc(100% - 32px)); max-height:calc(100% - 84px); overflow:auto; border-radius:16px; background:#202127f7; box-shadow:0 10px 40px #0006; padding:18px; color-scheme:dark }
.options label { display:flex; justify-content:space-between; align-items:center; margin-bottom:15px }
.options input { width:auto; appearance:auto; background:none; margin:0; flex-shrink:1; min-width:0 }
.options input[type=checkbox] { width:20px }
.play-options { display:flex; flex-wrap:wrap; gap:6px; justify-content:flex-end; margin-bottom:6px }
select,.line { border:1px solid #ffffff1f; color:#fff7ec; background:#201d1bd9; padding:5px 9px; border-radius:7px; cursor:pointer; color-scheme:dark }
.line:focus-visible,select:focus-visible { outline-color:var(--accent) }
strong { font-size:18px; }
header strong,header span,nav b { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
header span { max-width:45%; }
span,small { color:#b7b8bf; }
footer { bottom:0; padding-top:22px; background:linear-gradient(transparent,#000e); pointer-events:none }
footer :is(button,input,select) { pointer-events:auto }
.idle footer :is(button,input,select) { pointer-events:none }
.idle { cursor:none; }
.idle header,.idle footer { opacity:0; pointer-events:none; }
.idle :focus-visible { outline:2px solid var(--accent); }
.idle:has(:focus-visible) :is(header,footer) { opacity:1; pointer-events:auto; }
button { color:inherit; background:none; border:none; font:inherit; cursor:pointer; display:inline-flex; align-items:center; justify-content:center; gap:9px; padding:8px; border-radius:10px; transition:background .18s,color .18s; }
button:hover:enabled { background:#ffffff19; color:var(--accent); }
button:disabled { opacity:.32; cursor:default; }
.space { flex:1; }
time { font-size:13px; font-variant-numeric:tabular-nums; white-space:nowrap; }
input { display:block; width:100%; height:22px; cursor:pointer; margin:0 0 6px; appearance:none; background:linear-gradient(to right,var(--accent) var(--fill),#ffffff50 var(--fill)) center/100% 4px no-repeat; }
input[type=range]::-webkit-slider-thumb { appearance:none; width:12px; height:12px; border-radius:50%; background:white; }
.volume { width:80px; margin:0 12px 0 0; }
.resume,.spinner,.failure,output { position:relative; }
.resume { border-radius:50%; background:#16171bbf; padding:22px; }
.spinner { animation:spin .9s linear infinite; color:var(--accent); pointer-events:none; }
@keyframes spin { to { transform:rotate(1turn); } }
.failure { display:grid; justify-items:center; gap:16px; text-align:center; color:#ddd; z-index:1; max-width:85%; overflow-wrap:anywhere }
.actions button { background:#26282d; padding:10px 16px; }
.actions svg { width:17px; }
.actions .accent { background:var(--accent); color:#26180e; }
output { position:absolute; bottom:25%; background:#28231fee; padding:9px 16px; border-radius:8px; z-index:2; pointer-events:none; }
aside { background:#1d1a17; width:clamp(246px,23%,340px); padding:16px 12px; display:flex; flex-direction:column; border-left:1px solid #ffffff16; }
.rail-title { padding:0 5px 14px 12px; }
.rail-title button { margin-left:auto; }
nav { overflow:auto; scrollbar-width:thin; scrollbar-color:#45464c transparent; }
nav button { justify-content:start; width:100%; padding:14px; gap:14px; margin-bottom:4px; }
nav b { font-weight:500; }
nav small,nav svg { flex:none; width:20px; font-variant-numeric:tabular-nums; }
nav [aria-current=true] { background:#edb48125; color:var(--accent); }
@container (max-width:820px) { aside { position:absolute; inset:0 0 0 auto; z-index:3; box-shadow:-12px 0 32px #0007; max-width:90%; } }
@container (max-width:600px) { .volume { display:none; } .bar { gap:1px; } header,footer { padding-inline:10px; } button { padding:5px; } }
@container (max-width:480px) { header span { display:none } header { gap:4px } }
@container (max-width:380px) { time span,.bar button:first-child { display:none; } }
</style>
