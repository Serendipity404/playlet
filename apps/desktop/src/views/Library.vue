<script setup lang="ts">
import { computed, onScopeDispose, ref, watch } from 'vue'
import { RefreshCw } from 'lucide-vue-next'
import type { Drama, Entry, Mark, Progress } from '../services/media'
import { marked } from '../services/library'
import { call } from '../services/core'
import { message } from '../services/request'
import LoadState from '../components/LoadState.vue'
import TitleGrid from '../components/TitleGrid.vue'

const props = defineProps<{ kind: Mark | 'history'; entries: Entry[]; history: Map<string, Progress> }>()
defineEmits<{ open: [drama: Drama] }>()
const names = { history: '观看历史', favorite: '我的收藏', follow: '追剧' }
const checking = ref(false)
const status = ref('')
const updates = ref(new Map<string, Drama>())
const items = computed(() => {
  if (props.kind === 'history') return Array.from(props.history.values(), progress => ({ drama: progress.drama, progress }))
  return marked(props.entries, props.kind).map(item => {
    const fresh = props.kind === 'follow' && updates.value.get(item.id)
    if (fresh && fresh.episodes > item.episodes) return { drama: fresh, update: `新到第 ${fresh.episodes} 集` }
    return { drama: item }
  })
})
let generation = 0
watch(() => props.kind, () => {
  generation++
  checking.value = false
  status.value = ''
  updates.value.clear()
})
onScopeDispose(() => generation++)
async function check() {
  const batch = ++generation
  checking.value = true
  status.value = ''
  const failures: string[] = []
  let count = 0
  for (const drama of marked(props.entries, 'follow')) {
    try {
      const result = await call<{ drama: Drama }>('followCheck', { drama })
      if (batch !== generation) return
      updates.value.set(drama.id, result.drama)
      if (result.drama.episodes > drama.episodes) count++
    } catch (cause) {
      if (batch !== generation) return
      failures.push(`${drama.title} · ${message(cause)}`)
    }
  }
  checking.value = false
  status.value = failures.length ? failures.join('；') : count ? `${count} 部作品有新集` : '暂时没有新集'
}
</script>
<template>
  <div class="pl-heading">
    <h1>{{ names[kind] }}</h1>
    <button v-if="kind === 'follow' && items.length" class="pl-secondary" :disabled="checking" @click="check">
      <RefreshCw :class="{ 'pl-spin': checking }" />{{ checking ? '检查中…' : '检查更新' }}
    </button>
  </div>
  <p v-if="status" role="status" class="pl-warning">{{ status }}</p>
  <LoadState :empty="!items.length ? `暂无${names[kind]}，去发现看看吧` : ''">
    <TitleGrid :items="items" @open="$emit('open', $event)" />
  </LoadState>
</template>
