<script setup lang="ts">
import type { Drama, Progress } from '../services/media'
import { elapsed, progressPercent } from '../services/media'
import Cover from './Cover.vue'

defineProps<{ items: { drama: Drama; progress?: Progress; rank?: number; metric?: string; update?: string }[] }>()
defineEmits<{ open: [drama: Drama] }>()
</script>
<template>
  <div class="titles">
    <button v-for="{ drama, progress, rank, metric, update } in items" :key="drama.id" @click="$emit('open', drama)">
      <Cover :drama="drama">
        <strong v-if="rank" class="rank" :class="{ top: rank <= 3 }">{{ rank }}</strong>
        <span v-if="update" class="update">{{ update }}</span>
        <span v-if="progress" class="badge">第 {{ progress.index }} 集 · {{ elapsed(progress.positionMs) }}</span>
        <span v-else-if="drama.badge || drama.episodes" class="badge">{{ drama.badge || `${drama.episodes} 集` }}</span>
        <span v-if="progress" class="track"><i :style="{ width: progressPercent(progress) + '%' }" /></span>
      </Cover>
      <strong class="title" :title="drama.title">{{ drama.title }}</strong>
      <span class="subtitle">{{ metric || drama.categoryName || drama.category || drama.tags?.slice(0, 2).join(' · ') }}</span>
    </button>
  </div>
</template>
<style scoped>
.titles { display:grid; grid-template-columns:repeat(auto-fill,minmax(min(142px, 43%),1fr)); gap:24px 18px }
button { display:block; text-align:left; min-width:0; align-self:start }
button:hover .title { color:var(--hot) }
.title,.subtitle { display:block; white-space:nowrap; overflow:hidden; text-overflow:ellipsis }
.title { margin:11px 0 4px; font-size:15px }
.subtitle { font-size:13px; color:var(--muted) }
.rank,.update,.badge { position:absolute; color:#fff; background:#151315b8; border-radius:6px; padding:3px 7px; font-size:12px }
.badge { bottom:9px; right:8px; max-width:94% }
.rank,.update { top:8px; left:8px }
.rank { font:italic 800 18px/1.3 system-ui }
.update,.top,.track i { background:var(--accent) }
.track { position:absolute; bottom:0; inset-inline:0; background:#ffffff80; height:4px }
.track i { display:block; height:100% }
</style>
