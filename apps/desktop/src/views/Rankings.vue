<script setup lang="ts">
import { onMounted, ref } from 'vue'
import type { Drama } from '../services/media'
import { useRequest } from '../services/request'
import LoadState from '../components/LoadState.vue'
import TitleGrid from '../components/TitleGrid.vue'
import Pagination from '../components/Pagination.vue'

defineEmits<{ open: [drama: Drama] }>()
const boards = useRequest<{ items: { id: string; name: string; source: string }[] }>()
const rankings = useRequest<{ items: { rank: number; drama: Drama; metric?: string }[]; hasMore: boolean; warning?: string }>()
const board = ref('')
const page = ref(1)
const title = ref<HTMLElement>()
async function load() {
  const result = await boards.run('rankingBoards')
  if (result?.items?.length) show(result.items[0].id)
}
function show(id: string, next = 1) {
  board.value = id
  page.value = next
  title.value?.scrollIntoView()
  void rankings.run('rankings', { board: id, page: next })
}
onMounted(load)
</script>
<template>
  <h1 ref="title">排行榜</h1>
  <LoadState :loading="boards.loading.value" :error="boards.error.value" :empty="!boards.data.value?.items?.length ? '暂无可用榜单' : ''" @retry="load">
    <div class="pl-tabs">
      <button v-for="item in boards.data.value?.items" :key="item.id" :aria-pressed="item.id === board" @click="show(item.id)">{{ item.name }}</button>
    </div>
    <LoadState :loading="rankings.loading.value" :error="rankings.error.value" @retry="show(board, page)">
      <p v-if="rankings.data.value?.warning" class="pl-warning">{{ rankings.data.value.warning }}</p>
      <LoadState :empty="rankings.data.value?.items?.length ? '' : '暂无上榜作品'">
        <TitleGrid :items="rankings.data.value?.items ?? []" @open="$emit('open', $event)" />
      </LoadState>
      <Pagination :page="page" :more="rankings.data.value?.hasMore" @change="show(board, $event)" />
    </LoadState>
  </LoadState>
</template>
