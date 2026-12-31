<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ArrowRight, ChevronRight, Play, RefreshCw } from 'lucide-vue-next'
import { catalogParams, type Drama, type Progress, type Source } from '../services/media'
import { useRequest } from '../services/request'
import { useDiscovery, type Catalog } from '../services/discovery'
import { needsVerification } from '../services/sourceSession'
import TitleGrid from '../components/TitleGrid.vue'
import LoadState from '../components/LoadState.vue'
import SourceVerification from '../components/SourceVerification.vue'

const props = defineProps<{
  source: Source; query: string; hasShorts: boolean; history: Map<string, Progress>; scrollRoot?: HTMLElement
}>()
defineEmits<{ open: [drama: Drama]; clear: []; history: [] }>()
const category = ref('')
const verifySource = ref('')
const top = ref<HTMLElement>()
const bottom = ref<HTMLElement>()
const shorts = useRequest<Catalog>()
const categories = useRequest<{ items: { id: string; name: string }[] }>()
const catalog = useDiscovery()
const recent = computed(() => Array.from(props.history.values()).slice(0, 4))
const film = computed(() => shorts.data.value?.items?.[0])
const home = computed(() => !props.query && !category.value)
const unsupported = computed(() => !!props.query && !props.source.search)
const empty = computed(() => {
  if (unsupported.value) return '当前站源不支持搜索。请切换站源。'
  if (props.query) return '没有找到匹配的剧目。请修改关键词或切换站源。'
  return category.value ? '这个分类暂无剧目。' : '当前站源暂无剧目。'
})
function loadShorts() { return shorts.run('catalog', catalogParams('playlet', 1, '', '')) }
function loadCategories() { return categories.run('categories', { source: props.source.id }) }
function browse(mode: 'replace' | 'append' | 'refresh' = 'replace') {
  if (unsupported.value) catalog.reset()
  else void catalog.load({ source: props.source.id, category: category.value, query: props.query }, mode)
}
function chooseCategory(id: string) {
  category.value = id
  browse()
  top.value?.scrollIntoView({ block: 'start' })
}
watch([() => props.scrollRoot, bottom], ([root, target], _, onCleanup) => {
  if (!root || !target) return
  const observer = new IntersectionObserver(entries => {
    if (bottom.value === target && entries.some(entry => entry.isIntersecting)) browse('append')
  }, { root, rootMargin: '0px 0px 200px 0px' })
  observer.observe(target)
  onCleanup(() => observer.disconnect())
}, { flush: 'post' })
watch(() => props.hasShorts, allowed => {
  if (allowed) void loadShorts()
  else shorts.reset()
}, { immediate: true })
watch(() => props.source.id, () => { void loadCategories() }, { immediate: true })
watch([() => props.source.id, () => props.query], () => {
  category.value = ''
  browse()
}, { immediate: true })
</script>

<template>
  <section ref="top" aria-labelledby="discover-title">
    <div class="pl-heading pl-page-heading">
      <h1 id="discover-title">{{ query ? `“${query}” 的搜索结果` : source.name }}</h1>
      <button v-if="query" class="pl-secondary" @click="$emit('clear')">返回发现</button>
      <button v-else class="pl-secondary" :disabled="catalog.loading.value" @click="browse('refresh')"><RefreshCw aria-hidden="true" />刷新剧目</button>
    </div>
    <template v-if="!query">
      <div v-if="categories.error.value" class="pl-warning" role="alert">{{ categories.error.value }} <button class="pl-link" @click="loadCategories">重试分类</button></div>
      <div v-if="categories.data.value?.items?.length" class="pl-tabs filters" role="group" aria-label="筛选分类">
        <button :aria-pressed="!category" @click="chooseCategory('')">全部</button>
        <button v-for="item in categories.data.value.items.filter(item => item.id)" :key="item.id" :aria-pressed="category === item.id" @click="chooseCategory(item.id)">{{ item.name }}</button>
      </div>
    </template>
    <template v-if="home">
      <article v-if="film" class="feature">
        <img src="/cloud.jpg" alt="" class="feature-art" />
        <div class="feature-content">
          <p class="feature-series">Playlet 放映室</p>
          <h2>{{ film.title }}</h2>
          <p class="feature-meta">原创无声短片 · {{ film.episodes }} 集</p>
          <button class="pl-primary" @click="$emit('open', film)"><Play fill="currentColor" aria-hidden="true" />{{ history.has(film.id) ? '继续观看' : '查看短片' }}</button>
        </div>
      </article>
      <p v-else-if="shorts.error.value" class="pl-warning" role="alert">{{ shorts.error.value }} <button class="pl-link" @click="loadShorts">重新读取放映室</button></p>
      <section v-if="recent.length" class="resume-list" aria-labelledby="resume-list-title">
        <div class="pl-heading"><h2 id="resume-list-title">继续观看</h2><button class="pl-link" @click="$emit('history')">全部历史<ChevronRight aria-hidden="true" /></button></div>
        <div class="recent">
          <button v-for="progress in recent" :key="progress.drama.id" @click="$emit('open', progress.drama)">
            <Play fill="currentColor" aria-hidden="true" /><span><strong>{{ progress.drama.title }}</strong>第 {{ progress.index }} 集</span><ArrowRight aria-hidden="true" />
          </button>
        </div>
      </section>
    </template>
    <p v-if="catalog.warning.value" class="pl-warning" role="status">{{ catalog.warning.value }}</p>
    <TitleGrid v-if="catalog.rows.value.length" :items="catalog.rows.value.map(drama => ({ drama }))" @open="$emit('open', $event)" />
    <LoadState v-if="catalog.loading.value || catalog.error.value"
      :loading="catalog.loading.value" :loading-text="query ? '正在搜索剧目…' : '正在读取剧目…'" :error="catalog.error.value"
      :verify-source="catalog.errorCode.value === 'challenge_required' && needsVerification(source.id) ? source.id : ''"
      @retry="catalog.retry" @verify="verifySource = source.id" />
    <div v-else-if="catalog.more.value" ref="bottom" class="page-end" aria-hidden="true" />
    <LoadState v-else-if="!catalog.rows.value.length && !catalog.warning.value" :empty="empty" />
  </section>
  <SourceVerification v-if="verifySource" :source="verifySource" @close="verifySource = ''" @verified="verifySource = ''; catalog.retry()" />
</template>

<style scoped>
.feature { position:relative; display:grid; align-items:end; min-height:clamp(180px,21vw,282px); margin-bottom:22px; overflow:hidden; border-radius:12px; border:1px solid var(--line); background:#211b1d; color:#fff7ec; isolation:isolate }
.feature-art { position:absolute; inset:0; width:100%; height:100%; object-fit:cover; object-position:60% 51% }
.feature::after { position:absolute; inset:0; z-index:0; content:''; background:linear-gradient(90deg,#17131aeb 0%,#17131a96 34%,#17131a08 78%),linear-gradient(0deg,#17131ac4,transparent 60%) }
.feature-content { position:relative; z-index:1; justify-self:start; padding:clamp(16px,3vw,36px); overflow-wrap:anywhere }
.feature-series { margin:0 0 8px; font-size:.9rem; font-weight:650; color:#f5d4ae }
.feature h2 { font:700 clamp(1.65rem,3.8vw,3.25rem)/1.16 var(--serif); letter-spacing:.035em }
.feature-meta { margin:8px 0 14px; color:#f7e9da }
.feature button { width:fit-content }
.feature button:focus-visible { outline-color:#fff7ec }
section { scroll-margin-top:10px }
.filters { gap:6px; margin-bottom:16px }
.filters button { min-height:36px; overflow-wrap:anywhere }
.resume-list { margin-bottom:22px }
.resume-list .pl-heading { margin-bottom:10px }
.resume-list h2 { font-size:1.2rem }
.page-end { height:1px }
.recent { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(202px,100%),1fr)); gap:8px }
.recent button { display:flex; align-items:center; background:var(--panel); min-height:58px; padding:10px 12px; border-radius:8px; gap:12px; text-align:left; color:var(--hot); border:1px solid var(--line) }
.recent button:hover { border-color:var(--hot) }
.recent span { min-width:0; color:var(--muted); font-size:12px; flex:1 }
.recent strong { display:block; color:var(--fg); overflow:hidden; text-overflow:ellipsis; white-space:nowrap; font-size:14px; margin-bottom:4px }
</style>
