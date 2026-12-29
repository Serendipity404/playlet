<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import {
  Bookmark, ChartNoAxesColumn, ChevronDown, Compass, Download, Heart, History, Layers, LogOut, Moon,
  Search, Settings, Sun, X,
} from 'lucide-vue-next'
import { canDownload, initialSource, localPlayback, playbackAt, type Drama, type Playback, type Source, type User } from '../services/media'
import { preference, useLibrary } from '../services/library'
import { channelLabel, isFamily } from '../services/core'
import { useRequest } from '../services/request'
import LoadState from '../components/LoadState.vue'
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
function switchSource(id: string, search = '') {
  selected.value = id
  void prefer('source', id)
  navigate('discover', search)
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
    <aside>
      <button class="pl-brand" aria-label="Playlet 首页" @click="navigate('discover')"><img src="/mark.svg" alt="" /><span>Playlet</span></button>
      <nav aria-label="主菜单">
        <template v-for="item in menu" :key="item.id">
          <p v-if="item.id === 'history'">我的片库</p>
          <button :title="item.name" :aria-current="page === item.id ? 'page' : undefined" @click="navigate(item.id)">
            <component :is="item.icon" /><span>{{ item.name }}</span>
          </button>
        </template>
      </nav>
      <nav aria-label="管理">
        <button title="站源管理" :aria-current="page === 'sources' ? 'page' : undefined" @click="navigate('sources')"><Layers /><span>站源管理</span></button>
        <button title="设置" :aria-current="page === 'settings' ? 'page' : undefined" @click="navigate('settings')"><Settings /><span>设置</span></button>
      </nav>
      <div class="profile">
        <b>{{ Array.from(user.name)[0] }}</b><div><strong :title="user.name">{{ user.name }}</strong><small>{{ user.admin ? '管理员' : '本地账号' }}</small></div>
        <button class="pl-icon" title="退出登录" aria-label="退出登录" :disabled="busy" @click="$emit('logout')"><LogOut /></button>
      </div>
    </aside>
    <div class="body">
      <header>
        <div class="switcher" v-if="source">
          <Layers /><select aria-label="选择站源" :value="selected" :disabled="busy || loading" @change="switchSource(($event.target as HTMLSelectElement).value, query)">
            <option v-for="item in available" :key="item.id" :value="item.id">{{ item.name }}</option>
          </select><ChevronDown />
        </div>
        <form class="search" role="search" @submit.prevent="navigate('discover', draft.trim())">
          <Search /><input v-model="draft" aria-label="搜索剧名" maxlength="120" enterkeyhint="search" :placeholder="source?.search ? `在${source.name}搜索剧名` : '当前站源不支持搜索'" :disabled="!source?.search" />
          <button v-if="draft || query" type="button" aria-label="清空搜索" @click="navigate('discover')"><X /></button>
          <button v-if="draft" type="submit" class="pl-link">搜索</button>
        </form>
        <span class="pl-tag">{{ channelLabel }}</span>
        <button class="pl-icon" :title="dark ? '浅色模式' : '深色模式'" :aria-label="dark ? '浅色模式' : '深色模式'" :disabled="busy || loading" @click="prefer('theme', dark ? 'light' : 'dark')"><Sun v-if="dark" /><Moon v-else /></button>
      </header>
      <main ref="scroll">
        <div class="content">
          <div v-if="accountNotice" class="pl-warning" role="status">{{ accountNotice }}</div>
          <div v-if="error" class="pl-warning" role="alert">{{ error }} <button class="pl-link" :disabled="busy" @click="load">重新读取片库</button></div>
          <LoadState v-if="!ready" loading />
          <template v-else-if="page === 'settings'">
            <slot name="settings" :user="user" :refresh="refresh">
              <SettingsView :user="user" :sources="allSources" :entries="entries" @refresh="refresh" @account="updateAccount" />
            </slot>
          </template>
          <Downloads v-else-if="page === 'downloads' && user.download" :user="user" :sources="allSources" :active="!playing"
            @play="playing = localPlayback($event, entries)" />
          <Library v-else-if="page === 'history' || page === 'favorite' || page === 'follow'" :kind="page" :entries="entries" :history="history" @open="drama = $event" />
          <Rankings v-else-if="page === 'rankings'" @open="drama = $event" />
          <template v-else>
            <LoadState :loading="sources.loading.value" :error="sources.error.value" @retry="updateSources" />
            <Sources v-if="page === 'sources'" :admin="user.admin" :items="allSources" :selected="selected" @refresh="updateSources" @select="switchSource" />
            <Discover v-else-if="source" :source="source" :query="query" :history="history" :scroll-root="scroll" :has-shorts="available.some(item => item.id === 'playlet')"
              @open="drama = $event" @clear="navigate('discover')" @history="navigate('history')" />
            <LoadState v-else-if="!sources.loading.value && !sources.error.value" empty="暂无可用站源，请联系管理员或检查站源管理。" />
          </template>
        </div>
      </main>
    </div>
    <Details v-if="drama && !playing" :drama="drama" :entries="entries" :favorite="has('favorite', drama)" :follow="has('follow', drama)" :busy="busy || loading" :error="error"
      :offline="canDownload(user, sourceFor(drama))" @downloads="openDownloads"
      @mark="(kind, item, remove) => mark(kind, item, remove)" @close="drama = undefined" @play="(detail, id) => playing = playbackAt(detail, entries, id)" />
  </div>
</template>

<style scoped>
.workspace { height:100%; display:grid; grid-template-columns:210px minmax(0,1fr); background:var(--bg); color:var(--fg) }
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
.body { min-height:0; display:flex; flex-direction:column; --gap:clamp(22px,3.4vw,60px) }
header,.search,.switcher { display:flex; align-items:center; gap:12px }
header { padding:14px var(--gap); gap:16px; border-bottom:1px solid var(--line) }
.switcher { gap:8px; font-weight:650; position:relative; min-width:0; background:var(--panel); border:1px solid var(--line); border-radius:8px }
.switcher svg { position:absolute; pointer-events:none; left:9px; color:var(--muted) }
.switcher svg:last-child { left:auto; right:8px; width:14px }
select { appearance:none; border:none; border-radius:8px; background:transparent; color:inherit; padding:9px 28px 9px 34px; min-width:0; max-width:200px; text-overflow:ellipsis; cursor:pointer }
select option { background:var(--panel); color:var(--fg) }
.search { margin-left:auto; width:min(48%,400px); color:var(--muted); background:var(--panel); box-shadow:inset 0 0 0 1px var(--line); border-radius:8px; padding:0 13px; min-height:40px }
.search:focus-within { box-shadow:inset 0 0 0 1px var(--hot) }
.search input { background:none; outline:0; border:0; padding:0; color:var(--fg); min-width:0; flex:1 }
.search button { display:flex }
main { flex:1; overflow:auto; scrollbar-width:thin }
.content { padding:24px var(--gap) 46px; max-width:1600px; margin:auto }
@media (max-width:960px) {
  .workspace { grid-template-columns:76px minmax(0,1fr) }
  aside { padding-inline:10px }
  .pl-brand { margin-inline:auto }
  aside span,aside p,.profile div,.profile b { display:none }
  nav button,.profile { justify-content:center }
  .profile { padding:14px 0 0 }
  header { gap:10px }
  .search { width:50%; gap:8px }
}
@media (max-width:590px) {
  .body { --gap:14px }
  header { flex-wrap:wrap; padding-block:12px }
  .search { order:3; width:100% }
  header > button { margin-left:auto }
  select { max-width:155px }
}
</style>
