<script setup lang="ts">
import { elapsed, progressPercent, type Drama, type Progress } from '../services/media'
import Cover from './Cover.vue'

defineProps<{ items: { drama: Drama; progress?: Progress; rank?: number; metric?: string; update?: string }[] }>()
defineEmits<{ open: [drama: Drama] }>()

function progressLabel(progress: Progress) {
  return `第 ${progress.index} 集 · ${elapsed(progress.positionMs)}`
}
function progressStyle(progress: Progress) {
  return { width: `${progressPercent(progress)}%` }
}
</script>
<template>
  <div class="titles">
    <button v-for="{ drama, progress, rank, metric, update } in items" :key="drama.id" type="button" @click="$emit('open', drama)">
      <strong class="title" :title="drama.title">{{ drama.title }}</strong>
      <span class="art">
        <Cover :drama="drama" :refresh-history="!!progress" />
        <strong v-if="rank" class="rank" :class="{ top: rank <= 3 }">{{ rank }}</strong>
        <span v-if="update" class="update">{{ update }}</span>
        <span v-if="progress" class="badge">{{ progressLabel(progress) }}</span>
        <span v-else-if="drama.badge || drama.episodes" class="badge">{{ drama.badge || `${drama.episodes} 集` }}</span>
        <span v-if="progress" class="track" aria-hidden="true"><i :style="progressStyle(progress)" /></span>
      </span>
      <span class="subtitle">{{ metric || drama.categoryName || drama.category || drama.tags?.slice(0, 2).join(' · ') }}</span>
    </button>
  </div>
</template>
<style scoped>
.titles { display:grid; grid-template-columns:repeat(auto-fill,minmax(min(140px,45%),1fr)); gap:clamp(14px,2vw,22px) clamp(8px,1.5vw,14px) }
button { display:flex; flex-direction:column; text-align:start; min-width:0; align-self:start; border-radius:8px }
button:hover .title,button:focus-visible .title { color:var(--hot) }
.art { order:-1; position:relative; width:100%; border-radius:10px; overflow:hidden }
.title,.subtitle { display:block; max-width:100%; overflow:hidden; text-overflow:ellipsis }
.title { margin:9px 0 3px; font-size:1.04rem; line-height:1.4; overflow-wrap:anywhere; display:-webkit-box; -webkit-box-orient:vertical; -webkit-line-clamp:2 }
.subtitle { font-size:.88rem; color:var(--muted); white-space:nowrap }
.rank,.update,.badge { position:absolute; color:#fff; background:#151315df; border-radius:6px; padding:3px 7px; font-size:12px }
.badge { bottom:9px; right:8px; max-width:calc(100% - 16px); overflow-wrap:anywhere }
.rank,.update { top:8px; left:8px }
.rank { font:italic 800 18px/1.3 system-ui }
.update,.top { background:var(--accent); color:var(--ink) }
.track i { background:var(--accent) }
.track { position:absolute; bottom:0; inset-inline:0; background:#ffffff80; height:4px }
.track i { display:block; height:100% }
</style>
