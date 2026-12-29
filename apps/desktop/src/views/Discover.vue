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
  <template v-if="home">
    <LoadState v-if="hasShorts" :loading="shorts.loading.value" :error="shorts.error.value" @retry="loadShorts">
      <article v-if="film" class="feature">
        <img src="/cloud.jpg" alt="" class="feature-art" />
        <div class="feature-content">
          <p class="feature-series">Playlet 放映室</p>
          <h1>{{ film.title }}</h1>
          <p class="feature-meta">原创无声短片 · {{ film.episodes }} 集</p>
          <button class="pl-primary" @click="$emit('open', film)"><Play fill="currentColor" />{{ history.has(film.id) ? '继续观看' : '查看短片' }}</button>
        </div>
      </article>
    </LoadState>
    <section v-if="recent.length">
      <div class="pl-heading"><h2>继续观看</h2><button class="pl-link" @click="$emit('history')">全部历史<ChevronRight /></button></div>
      <div class="recent">
        <button v-for="progress in recent" :key="progress.drama.id" @click="$emit('open', progress.drama)">
          <Play fill="currentColor" /><span><strong>{{ progress.drama.title }}</strong>第 {{ progress.index }} 集</span><ArrowRight />
        </button>
      </div>
    </section>
  </template>
  <section ref="top">
    <div class="pl-heading">
      <h2>{{ query ? `“${query}” 的搜索结果` : `${source.name}${source.id === 'playlet' ? '' : ' · 推荐'}` }}</h2>
      <button v-if="query" class="pl-link" @click="$emit('clear')">返回发现</button>
      <button v-else class="pl-icon" title="刷新推荐" aria-label="刷新推荐" :disabled="catalog.loading.value" @click="browse('refresh')"><RefreshCw /></button>
    </div>
    <template v-if="!query">
      <div v-if="categories.error.value" class="pl-warning">{{ categories.error.value }} <button class="pl-link" @click="loadCategories">重试分类</button></div>
      <div v-if="categories.data.value?.items?.length" class="pl-tabs" aria-label="筛选分类">
        <button :aria-pressed="!category" @click="chooseCategory('')">全部</button>
        <button v-for="item in categories.data.value.items.filter(item => item.id)" :key="item.id" :aria-pressed="category === item.id" @click="chooseCategory(item.id)">{{ item.name }}</button>
      </div>
    </template>
    <p v-if="catalog.warning.value" class="pl-warning">{{ catalog.warning.value }}</p>
    <TitleGrid v-if="catalog.rows.value.length" :items="catalog.rows.value.map(drama => ({ drama }))" @open="$emit('open', $event)" />
    <LoadState v-if="catalog.loading.value || catalog.error.value"
      :loading="catalog.loading.value" :error="catalog.error.value"
      :verify-source="catalog.errorCode.value === 'challenge_required' && needsVerification(source.id) ? source.id : ''"
      @retry="catalog.retry" @verify="verifySource = source.id" />
    <div v-else-if="catalog.more.value" ref="bottom" class="page-end" aria-hidden="true" />
    <LoadState v-else-if="!catalog.rows.value.length && !catalog.warning.value" :empty="unsupported ? '本站源不支持搜索，请切换站源。' : '暂无结果，试试其他关键词或站源。'" />
  </section>
  <SourceVerification v-if="verifySource" :source="verifySource" @close="verifySource = ''" @verified="verifySource = ''; catalog.retry()" />
</template>

<style scoped>
.feature { position:relative; display:grid; align-items:end; min-height:clamp(220px,24vw,350px); overflow:hidden; border-radius:14px; border:1px solid var(--line); background:#211b1d; color:#fff7ec; isolation:isolate }
.feature-art { position:absolute; inset:0; width:100%; height:100%; object-fit:cover; object-position:60% 51% }
.feature::after { position:absolute; inset:0; z-index:0; content:''; background:linear-gradient(90deg,#17131aeb 0%,#17131a96 34%,#17131a08 78%),linear-gradient(0deg,#17131ac4,transparent 60%) }
.feature-content { position:relative; z-index:1; justify-self:start; padding:clamp(20px,4vw,48px); }
.feature-series { margin:0 0 8px; font-size:.9rem; font-weight:650; color:#f5d4ae }
.feature h1 { font:700 clamp(2.05rem,4.8vw,4.1rem)/1.16 var(--serif); letter-spacing:.035em; margin:0 }
.feature-meta { margin:10px 0 18px; color:#f7e9da }
.feature button { width:fit-content; }
section { scroll-margin-top:10px }
.page-end { height:1px }
section + section,.feature + section { margin-top:28px }
.recent { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(202px,100%),1fr)); gap:8px }
.recent button { display:flex; align-items:center; background:var(--panel); min-height:58px; padding:10px 12px; border-radius:8px; gap:12px; text-align:left; color:var(--hot); border:1px solid var(--line) }
.recent button:hover { border-color:var(--hot) }
.recent span { min-width:0; color:var(--muted); font-size:12px; flex:1 }
.recent strong { display:block; color:var(--fg); overflow:hidden; text-overflow:ellipsis; white-space:nowrap; font-size:14px; margin-bottom:4px }
</style>
