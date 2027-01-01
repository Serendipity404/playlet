<script setup lang="ts">
import { computed, nextTick, onMounted, provide, ref, shallowRef } from 'vue'
import {
  Bookmark, ChartNoAxesColumn, ChevronDown, Compass, Download, Heart, History, Layers, LogOut, Moon,
  Search, Settings, Sun, X,
} from 'lucide-vue-next'
import { canDownload, initialSource, localPlayback, playbackAt, type Drama, type Playback, type Source, type User } from '../services/media'
import { preference, useLibrary } from '../services/library'
import { channelLabel, isFamily } from '../services/core'
import { appRelease } from '../services/appRelease'
import { useRequest } from '../services/request'
import { obscuresVisual, visualPrivacyContext, visualPrivacyKey } from '../services/visualPrivacy'
import LoadState from '../components/LoadState.vue'
import VisualPrivacyToggle from '../components/VisualPrivacyToggle.vue'
import Discover from './Discover.vue'
import Rankings from './Rankings.vue'
import Library from './Library.vue'
import Sources from './Sources.vue'
import Details from './Details.vue'
import Player from './Player.vue'
import Downloads from './Downloads.vue'
import SettingsView from './Settings.vue'

const props = defineProps<{ user: User; accountNotice?: string }>()
const emit = defineEmits<{ logout: []; account: [user: User] }>()
defineSlots<{ settings?(props: { user: User; refresh: () => void }): unknown }>()
const navigation = [
  { id: 'discover', name: '发现', icon: Compass },
  { id: 'rankings', name: '排行榜', icon: ChartNoAxesColumn },
  { id: 'history', name: '观看历史', icon: History },
  { id: 'favorite', name: '我的收藏', icon: Heart },
  { id: 'follow', name: '追剧', icon: Bookmark },
  { id: 'downloads', name: '离线下载', icon: Download },
] as const
type Page = typeof navigation[number]['id'] | 'sources' | 'settings'
const { entries, history, load, error, busy, loading, has, mark, prefer } = useLibrary()
const sources = useRequest<{ items: Source[] }>()
const menu = computed(() => navigation.filter(item => item.id !== 'downloads' || props.user.download))
const allSources = computed(() => {
  const items = sources.data.value?.items ?? []
  return isFamily ? items.filter(item => !item.adult && !item.id.startsWith('mac-')) : items
})
const available = computed(() => allSources.value.filter(item => item.available &&
  (props.user.sources.includes('*') || props.user.sources.includes(item.id))))
function sourceFor(item: Drama) { return available.value.find(source => source.id === item.source) }
const selected = ref('')
const source = computed(() => available.value.find(item => item.id === selected.value))
const dark = computed(() => preference(entries.value, 'theme') !== 'light')
const privacyOverride = ref<boolean>()
const privacyEnabled = computed(() => !isFamily && (privacyOverride.value ?? (preference(entries.value, visualPrivacyKey) !== false)))
const privacyPending = computed(() => busy.value || loading.value)
provide(visualPrivacyContext, {
  enabled: privacyEnabled,
  pending: privacyPending,
  obscures: id => obscuresVisual(privacyEnabled.value, id, allSources.value),
  async toggle() {
    if (isFamily || privacyPending.value) return
    const next = !privacyEnabled.value
    if (next) privacyOverride.value = true
    await prefer(visualPrivacyKey, next)
    privacyOverride.value = error.value ? true : undefined
  },
})
const page = ref<Page>('discover')
const draft = ref('')
const query = ref('')
const scroll = ref<HTMLElement>()
const drama = shallowRef<Drama>()
const playing = shallowRef<Playback>()
const ready = ref(false)

async function updateSources() {
  const result = await sources.run('sources')
  if (result) selected.value = initialSource(available.value, selected.value || preference(entries.value, 'source'))
}
async function refresh() {
  await load()
  selected.value = ''
  await updateSources()
  ready.value = true
}
function updateAccount(user: User) {
  emit('account', user)
  void updateSources()
}
function openDownloads() {
  drama.value = undefined
  navigate('downloads')
}
onMounted(refresh)
function navigate(next: Page, search = '') {
  page.value = next
  query.value = draft.value = search
  scroll.value?.scrollTo(0, 0)
}
function openPage(next: Page, search = '') {
  navigate(next, search)
  scroll.value?.focus({ preventScroll: true })
}
function switchSource(id: string, search = '') {
  selected.value = id
  void prefer('source', id)
  navigate('discover', search)
}
const { latest, showNotice, dismiss } = appRelease
async function showUpdate() {
  dismiss()
  openPage('settings')
  await nextTick()
  const about = document.getElementById('about-playlet')
  about?.scrollIntoView({ block: 'start' })
  about?.focus({ preventScroll: true })
}
function closePlayer() {
  playing.value = undefined
  void load()
}
</script>

<template>
  <Player v-if="playing" :drama="playing.drama" :chapters="playing.chapters" :index="playing.index"
    :position-ms="playing.positionMs" :local="playing.local" :source="sourceFor(playing.drama)" :entries="entries" @close="closePlayer" />
  <div v-show="!playing" class="workspace" :data-theme="dark ? 'dark' : 'light'">
    <a class="skip" href="#workspace-content" @click.prevent="scroll?.focus()">跳到主要内容</a>
    <aside>
      <button class="pl-brand" aria-label="Playlet 首页" @click="openPage('discover')"><img src="/mark.svg" alt="" /><span>Playlet</span></button>
      <nav aria-label="主菜单">
        <template v-for="item in menu" :key="item.id">
          <p v-if="item.id === 'history'">我的片库</p>
          <button :title="item.name" :aria-label="item.name" :aria-current="page === item.id ? 'page' : undefined" @click="openPage(item.id)">
            <component :is="item.icon" aria-hidden="true" /><span>{{ item.name }}</span>
          </button>
        </template>
      </nav>
      <nav aria-label="管理">
        <button title="站源管理" aria-label="站源管理" :aria-current="page === 'sources' ? 'page' : undefined" @click="openPage('sources')"><Layers aria-hidden="true" /><span>站源管理</span></button>
        <button title="设置" aria-label="设置" :aria-current="page === 'settings' ? 'page' : undefined" @click="openPage('settings')"><Settings aria-hidden="true" /><span>设置</span></button>
      </nav>
      <div class="profile">
        <b>{{ Array.from(user.name)[0] }}</b><div><strong :title="user.name">{{ user.name }}</strong><small>{{ user.admin ? '管理员' : '本地账号' }}</small></div>
        <button class="pl-icon" title="退出登录" aria-label="退出登录" :disabled="busy" @click="$emit('logout')"><LogOut /></button>
      </div>
    </aside>
    <div class="body">
      <header>
        <label v-if="source" class="source-control">
          <span>站源</span>
          <span class="switcher">
            <Layers aria-hidden="true" /><select :value="selected" :disabled="busy || loading" @change="switchSource(($event.target as HTMLSelectElement).value, query)">
              <option v-for="item in available" :key="item.id" :value="item.id">{{ item.name }}</option>
            </select><ChevronDown aria-hidden="true" />
          </span>
        </label>
        <form v-if="source" class="search" role="search" @submit.prevent="openPage('discover', draft.trim())">
          <Search aria-hidden="true" />
          <input v-model="draft" type="search" aria-label="搜索剧名" maxlength="120" enterkeyhint="search" :placeholder="source.search ? `在 ${source.name} 搜索剧名` : '当前站源不支持搜索'" :disabled="!source.search" />
          <button v-if="draft || query" type="button" class="pl-icon" aria-label="清空搜索" @click="openPage('discover')"><X aria-hidden="true" /></button>
          <button type="submit" class="search-submit" :disabled="!source.search || (!draft.trim() && !query)">搜索</button>
        </form>
        <div class="header-tools">
          <span class="pl-tag">{{ channelLabel }}</span>
          <VisualPrivacyToggle />
          <button class="pl-icon" :title="dark ? '浅色模式' : '深色模式'" :aria-label="dark ? '浅色模式' : '深色模式'" :disabled="busy || loading" @click="prefer('theme', dark ? 'light' : 'dark')"><Sun v-if="dark" /><Moon v-else /></button>
        </div>
      </header>
      <main id="workspace-content" ref="scroll" tabindex="-1">
        <div class="content">
          <div v-if="accountNotice" class="pl-warning" role="status">{{ accountNotice }}</div>
          <div v-if="showNotice" class="pl-warning update-notice" role="status">
            <span>Playlet {{ latest?.version }} 已发布</span>
            <button class="pl-link" @click="showUpdate">查看更新</button>
            <button class="pl-link" @click="dismiss">稍后</button>
          </div>
          <div v-if="error" class="pl-warning" role="alert">{{ error }} <button class="pl-link" :disabled="busy" @click="load">重新读取片库</button></div>
          <LoadState v-if="!ready" loading loading-text="正在读取片库和站源…" />
          <template v-else-if="page === 'settings'">
            <slot name="settings" :user="user" :refresh="refresh">
              <SettingsView :user="user" :sources="allSources" :entries="entries" @refresh="refresh" @account="updateAccount" />
            </slot>
          </template>
          <Downloads v-else-if="page === 'downloads' && user.download" :user="user" :sources="allSources" :active="!playing"
            @play="playing = localPlayback($event, entries)" />
          <Library v-else-if="page === 'history' || page === 'favorite' || page === 'follow'" :kind="page" :entries="entries" :history="history"
            :loading="loading" :error="error" @open="drama = $event" @discover="openPage('discover')" />
          <Rankings v-else-if="page === 'rankings'" @open="drama = $event" />
          <Sources v-else-if="page === 'sources'" :admin="user.admin" :items="allSources" :selected="selected" :loading="sources.loading.value" :error="sources.error.value"
            @refresh="updateSources" @select="switchSource($event); scroll?.focus({ preventScroll: true })" />
          <LoadState v-else :loading="sources.loading.value" loading-text="正在读取站源…" :error="sources.error.value"
            :empty="!source ? '当前账号暂无可用站源。' : ''" @retry="updateSources">
            <template #empty-action><button class="pl-secondary" type="button" @click="openPage('sources')">查看站源管理</button></template>
            <Discover v-if="source" :source="source" :query="query" :history="history" :scroll-root="scroll" :has-shorts="available.some(item => item.id === 'playlet')"
              @open="drama = $event" @clear="openPage('discover')" @history="openPage('history')" />
          </LoadState>
        </div>
      </main>
    </div>
    <Details v-if="drama && !playing" :drama="drama" :entries="entries" :favorite="has('favorite', drama)" :follow="has('follow', drama)" :busy="busy || loading" :error="error"
      :offline="canDownload(user, sourceFor(drama))" @downloads="openDownloads"
      @mark="(kind, item, remove) => mark(kind, item, remove)" @close="drama = undefined" @play="(detail, id) => playing = playbackAt(detail, entries, id)" />
  </div>
</template>

<style scoped>
.update-notice { display:flex; align-items:center; flex-wrap:wrap; gap:.5rem }
.workspace { height:100%; display:grid; grid-template-columns:210px minmax(0,1fr); background:var(--bg); color:var(--fg) }
.skip { position:fixed; top:8px; inset-inline-start:8px; z-index:1; padding:8px 14px; border-radius:8px; background:var(--panel); color:var(--fg); transform:translateY(calc(-100% - 12px)) }
.skip:focus { transform:none }
aside { display:flex; flex-direction:column; padding:26px 14px 16px; overflow-y:auto; background:var(--panel); border-right:1px solid var(--line) }
.pl-brand { margin:0 12px 28px }
nav { display:grid; gap:4px; margin-bottom:16px }
nav + nav { margin-top:auto }
nav p { color:var(--muted); margin:20px 13px 5px; font-size:.84rem; }
nav button { display:flex; gap:12px; align-items:center; font-weight:550; font-size:1rem; padding:11px 13px; border-radius:8px; border-inline-start:2px solid transparent; text-align:start; min-height:42px }
nav button:hover { background:var(--soft) }
nav button[aria-current] { background:var(--tint); color:var(--hot); font-weight:700; border-inline-start-color:var(--hot) }
nav svg { width:20px; height:20px }
.profile { display:flex; align-items:center; padding:18px 4px 0 8px; gap:10px; border-top:1px solid var(--line) }
.profile b { display:grid; place-items:center; background:var(--tint); color:var(--hot); border-radius:50%; width:36px; height:36px }
.profile div { min-width:0; flex:1 }
.profile strong,.profile small { display:block; overflow:hidden; text-overflow:ellipsis; white-space:nowrap }
.profile small { color:var(--muted); margin-top:2px }
.body { min-width:0; min-height:0; display:flex; flex-direction:column; --gap:clamp(18px,3vw,52px) }
header { display:grid; grid-template-columns:minmax(0,auto) minmax(0,1fr) auto; align-items:center; gap:12px 16px; padding:12px var(--gap); background:var(--panel); border-bottom:1px solid var(--line) }
.source-control { grid-column:1; display:flex; gap:8px; align-items:center; min-width:0; color:var(--muted); font-size:.9rem; white-space:nowrap }
.switcher { font-weight:650; position:relative; min-width:0; background:var(--bg); color:var(--fg); border:1px solid var(--line); border-radius:8px }
.switcher svg { position:absolute; top:50%; transform:translateY(-50%); pointer-events:none; left:9px; color:var(--muted) }
.switcher svg:last-child { left:auto; right:8px; width:14px }
select { appearance:none; border:none; border-radius:8px; background:transparent; color:inherit; padding:9px 28px 9px 34px; width:100%; max-width:215px; text-overflow:ellipsis; cursor:pointer }
select option { background:var(--panel); color:var(--fg) }
.search { grid-column:2; min-width:0; width:min(100%,38rem); display:flex; align-items:center; gap:8px; color:var(--muted); background:var(--bg); border:1px solid var(--line); border-radius:8px; padding:3px 4px 3px 10px; min-height:40px }
.search:focus-within { border-color:var(--hot) }
.search input { background:none; outline:0; border:0; padding:4px 0; color:var(--fg); min-width:0; width:100%; flex:1 }
.search input::-webkit-search-cancel-button { appearance:none }
.search .pl-icon { width:28px; height:30px }
.search-submit { min-height:30px; border-radius:6px; padding:4px 10px; background:var(--tint); color:var(--hot); font-weight:650; white-space:nowrap }
.search-submit:enabled:hover { background:var(--accent); color:var(--ink) }
.header-tools { grid-column:3; justify-self:end; display:flex; align-items:center; gap:8px; white-space:nowrap }
.header-tools .pl-tag { margin-left:0 }
main { min-height:0; flex:1; overflow:auto; scrollbar-width:thin }
main:focus-visible { outline:2px solid var(--hot); outline-offset:-2px }
.content { padding:clamp(18px,3vw,32px) var(--gap) 46px; max-width:1600px; margin:auto }
@media (max-width:960px) {
  .workspace { grid-template-columns:72px minmax(0,1fr) }
  aside { padding-inline:8px }
  .pl-brand { margin-inline:auto }
  aside span,aside p,.profile div,.profile b { display:none }
  nav button,.profile { justify-content:center }
  .profile { padding:14px 0 0 }
  header { column-gap:10px }
}
@media (max-width:640px) {
  .workspace { grid-template-columns:56px minmax(0,1fr) }
  aside { padding:16px 6px 10px }
  .pl-brand { margin-bottom:18px }
  nav button { padding-inline:7px }
  .body { --gap:12px }
  header { grid-template-columns:minmax(0,1fr) auto; gap:7px 8px; padding-block:8px }
  .header-tools { grid-column:2; grid-row:1; gap:2px }
  .search { grid-column:1 / -1; grid-row:2 }
}
@media (max-width:390px) {
  .switcher svg:first-child { display:none }
  select { padding-inline-start:7px }
  .header-tools .pl-tag { display:none }
}
</style>
