<script setup lang="ts">
import { onMounted, ref } from 'vue'
import type { Drama } from '../services/media'
import { useRequest } from '../services/request'
import LoadState from '../components/LoadState.vue'
import TitleGrid from '../components/TitleGrid.vue'
import Pagination from '../components/Pagination.vue'

defineEmits<{ open: [drama: Drama] }>()
interface Board { id: string; name: string; source: string }
const boards = useRequest<{ items: Board[] }>()
const rankings = useRequest<{ items: { rank: number; drama: Drama; metric?: string }[]; hasMore: boolean; warning?: string }>()
const board = ref<Board>()
const page = ref(1)
const title = ref<HTMLElement>()
async function load() {
  const result = await boards.run('rankingBoards')
  if (result?.items?.length) show(result.items[0])
}
function show(selected = board.value, next = page.value) {
  if (!selected) return
  board.value = selected
  page.value = next
  title.value?.scrollIntoView()
  void rankings.run('rankings', { source: selected.source, board: selected.id, page: next })
}
onMounted(load)
</script>
<template>
  <h1 ref="title">排行榜</h1>
  <LoadState :loading="boards.loading.value" :error="boards.error.value" :empty="!boards.data.value?.items?.length ? '暂无可用榜单' : ''" @retry="load">
    <div class="pl-tabs">
      <button v-for="item in boards.data.value?.items" :key="`${item.source}:${item.id}`"
        :aria-pressed="board?.source === item.source && board.id === item.id" @click="show(item, 1)">{{ item.name }}</button>
    </div>
    <LoadState :loading="rankings.loading.value" :error="rankings.error.value" @retry="show()">
      <p v-if="rankings.data.value?.warning" class="pl-warning">{{ rankings.data.value.warning }}</p>
      <LoadState :empty="rankings.data.value?.items?.length ? '' : '暂无上榜作品'">
        <TitleGrid :items="rankings.data.value?.items ?? []" @open="$emit('open', $event)" />
      </LoadState>
      <Pagination :page="page" :more="rankings.data.value?.hasMore" @change="show(board, $event)" />
    </LoadState>
  </LoadState>
</template>
