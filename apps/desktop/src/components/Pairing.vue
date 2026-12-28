<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Copy, ShieldCheck } from 'lucide-vue-next'
import { call } from '../services/core'
import { message } from '../services/request'

defineProps<{ name: string }>()
const emit = defineEmits<{ done: [] }>()
const labels = {
  idle: '尚未连接', waiting: '等待另一台设备加入', connecting: '正在连接…', confirm: '请核对两端的数字',
  transferring: '正在加密同步…', done: '同步完成，片库与偏好已重新加载', failed: '同步失败，可重新配对',
}
interface PairState { state: keyof typeof labels; code?: string; check?: string; error?: string; expires?: number }
type Action = 'syncStart' | 'syncJoin' | 'syncStatus' | 'syncConfirm' | 'syncCancel'
const status = ref<PairState>({ state: 'idle' })
const active = computed(() => !['idle', 'failed', 'done'].includes(status.value.state))
const code = ref('')
const busy = ref(false)
const confirmed = ref(false)
const feedback = ref('')
const error = ref('')
let timer: number
let generation = 0
let starting = false
async function run(action: Action) {
  if (busy.value && action !== 'syncCancel') return
  if (action === 'syncConfirm' && (!status.value.check || confirmed.value)) return
  const id = ++generation
  clearTimeout(timer)
  busy.value = action !== 'syncStatus'
  starting = action === 'syncStart' || action === 'syncJoin'
  error.value = ''
  if (starting || action === 'syncCancel') {
    confirmed.value = false
    feedback.value = ''
  }
  try {
    const result = await call<PairState>(action, action === 'syncJoin' ? { code: code.value.trim() } : {})
    if (id !== generation) return
    if (action === 'syncConfirm') confirmed.value = true
    if (action === 'syncJoin') code.value = ''
    if (result.state === 'done' && status.value.state !== 'done') emit('done')
    status.value = result
    if (active.value) timer = window.setTimeout(() => run('syncStatus'), 1200)
  } catch (cause) { if (id === generation) error.value = message(cause) }
  finally { if (id === generation) busy.value = starting = false }
}
async function copy() {
  if (!status.value.code) return
  try { await navigator.clipboard.writeText(status.value.code); feedback.value = '已复制' }
  catch { feedback.value = '请选中配对码手动复制' }
}
onMounted(() => { void run('syncStatus') })
onBeforeUnmount(() => {
  generation++
  clearTimeout(timer)
  if (active.value || starting) void call<PairState>('syncCancel').catch(() => {})
})
</script>

<template>
  <section>
    <div class="pl-heading"><h2><ShieldCheck />局域网加密同步</h2><b role="status">{{ labels[status.state] }}</b></div>
    <p>将「{{ name }}」的收藏、追剧、进度和偏好与同一局域网内的设备合并。密码、站源凭据和视频文件保留在本机。</p>
    <form v-if="!active" @submit.prevent="run('syncJoin')">
      <button type="button" class="pl-secondary" :disabled="busy" @click="run('syncStart')">发起配对</button>
      <span>或</span>
      <input v-model="code" aria-label="另一台设备的配对码" placeholder="输入另一台设备的配对码" autocomplete="off" spellcheck="false" required />
      <button class="pl-primary" :disabled="busy || !code.trim()">加入配对</button>
    </form>
    <template v-else>
      <div v-if="status.code && status.state === 'waiting'" class="row">
        <input aria-label="本机配对码" readonly :value="status.code" @focus="($event.target as HTMLInputElement).select()" />
        <button class="pl-secondary" @click="copy"><Copy />复制配对码</button>
        <span role="status">{{ feedback }}</span>
      </div>
      <div v-if="status.state === 'confirm'" class="compare">
        <strong>{{ status.check }}</strong>
        <p>请在两台设备上分别确认核对码一致。若不一致，请取消配对。</p>
        <button class="pl-primary" :disabled="busy || !status.check || confirmed" @click="run('syncConfirm')">{{ confirmed ? '已确认，等待对方' : '核对码一致，确认同步' }}</button>
      </div>
      <div class="row end">
        <span v-if="status.expires">有效至 {{ new Date(status.expires).toLocaleTimeString('zh-CN') }}</span>
        <button class="pl-link" @click="run('syncCancel')">取消配对</button>
      </div>
    </template>
    <div v-if="error || status.error" class="pl-warning" role="alert">
      {{ error || status.error }} <button v-if="error" class="pl-link" :disabled="busy" @click="run('syncStatus')">重新读取状态</button>
    </div>
  </section>
</template>

<style scoped>
form,.row,h2 { display:flex; flex-wrap:wrap; align-items:center; gap:12px }
h2 { font-size:19px }
p,span { color:var(--muted); line-height:1.8 }
b { color:var(--hot) }
input { flex:1 1 200px; min-width:0; padding:11px; border:1px solid var(--line); border-radius:10px; background:var(--bg) }
input[readonly] { font-family:monospace; user-select:all }
.compare { padding:18px; background:var(--soft); border-radius:12px; text-align:center }
strong { font:700 clamp(24px,4vw,36px) monospace; letter-spacing:.16em }
.compare button { margin:auto }
.end { justify-content:space-between; margin-top:16px }
</style>
