<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Check, Network, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-vue-next'
import type { Source } from '../services/media'
import { message } from '../services/request'
import {
  defaultRouteLabel, deleteProxy, profileRoute, proxyProtocols, proxyState, saveProxy, setDefaultProxy,
  setSourceProxy, sourceRouteValue, testProxy, type ProxyProfile, type ProxyProtocol, type ProxyState,
  type ProxyTestResult,
} from '../services/proxy'

const props = defineProps<{ sources: Source[] }>()
const state = ref<ProxyState>()
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const notice = ref('')
const loadError = ref('')
const testing = ref('')
const results = ref<Record<string, ProxyTestResult>>({})
const open = ref(false)
const editing = ref<string>()
const name = ref('')
const protocol = ref<ProxyProtocol>('http')
const host = ref('')
const port = ref<number | string>(8080)
const username = ref('')
const password = ref('')

const profiles = computed(() => state.value?.profiles ?? [])
const routes = computed(() => props.sources.filter(item => item.available))
const defaultLabel = computed(() => defaultRouteLabel(state.value))

async function load() {
  if (loading.value) return
  loading.value = true
  loadError.value = ''
  try { state.value = await proxyState() }
  catch (cause) { loadError.value = message(cause) }
  finally { loading.value = false }
}
onMounted(load)

function resetFields() {
  name.value = host.value = username.value = password.value = ''
  protocol.value = 'http'
  port.value = 8080
}
function beginAdd() {
  editing.value = undefined
  resetFields()
  open.value = true
  error.value = notice.value = ''
}
function beginEdit(item: ProxyProfile) {
  editing.value = item.id
  name.value = item.name
  protocol.value = item.protocol
  host.value = item.host
  port.value = item.port
  username.value = item.username ?? ''
  password.value = ''
  open.value = true
  error.value = notice.value = ''
}
function cancelForm() {
  open.value = false
  editing.value = undefined
  resetFields()
}
async function save() {
  if (busy.value) return
  if (!name.value.trim() || !host.value.trim()) { error.value = '请填写代理名称和主机'; return }
  if (protocol.value !== 'socks4' && !host.value.trim()) { error.value = '请填写代理主机'; return }
  const number = Number(port.value)
  if (!Number.isInteger(number) || number < 1 || number > 65535) { error.value = '代理端口需为 1 至 65535 的整数'; return }
  if (protocol.value === 'socks4' && password.value) { error.value = 'SOCKS4 不支持密码认证'; return }
  busy.value = true
  error.value = notice.value = ''
  try {
    const result = await saveProxy({
      id: editing.value, name: name.value, protocol: protocol.value, host: host.value,
      port: number, username: username.value, password: password.value,
    }, !!editing.value)
    state.value = result.state
    notice.value = `已保存代理「${result.profile.name}」`
    cancelForm()
  } catch (cause) { error.value = message(cause) }
  finally { busy.value = false }
}
async function perform(operation: () => Promise<ProxyState>, done: string) {
  if (busy.value) return
  busy.value = true
  error.value = notice.value = ''
  try {
    state.value = await operation()
    notice.value = done
  } catch (cause) { error.value = message(cause) }
  finally { busy.value = false }
}
function remove(item: ProxyProfile) {
  if (!window.confirm(`删除代理「${item.name}」？使用它的站源路由会恢复为继承默认。`)) return
  void perform(async () => {
    const next = await deleteProxy(item.id)
    if (editing.value === item.id) cancelForm()
    results.value = Object.fromEntries(Object.entries(results.value).filter(([id]) => id !== item.id))
    return next
  }, `已删除代理「${item.name}」`)
}
function makeDefault(item: ProxyProfile) {
  void perform(() => setDefaultProxy(item.id), `默认代理已切换为「${item.name}」`)
}
function changeDefault(id: string) {
  void perform(() => setDefaultProxy(id), id ? '已切换默认代理' : '默认使用直连')
}
function changeRoute(source: Source, route: string) {
  void perform(() => setSourceProxy(source.id, route), `已设置「${source.name}」的代理路由`)
}
async function test(item: ProxyProfile) {
  if (testing.value) return
  testing.value = item.id
  error.value = ''
  try {
    const result = await testProxy(item.id)
    results.value = { ...results.value, [item.id]: result }
  } catch (cause) {
    results.value = { ...results.value, [item.id]: { ok: false, latencyMs: 0, error: message(cause) } }
  } finally { testing.value = '' }
}
function testSummary(result: ProxyTestResult) {
  if (!result.ok) return `测试失败：${result.error || '未知错误'}（${result.latencyMs} ms）`
  return `测试成功：HTTP ${result.status ?? '—'} · ${result.latencyMs} ms${result.ip ? ` · 出口 IP ${result.ip}` : ''}`
}
</script>

<template>
  <section>
    <div class="pl-heading">
      <h2><Network />代理设置</h2>
      <button class="pl-icon" title="刷新代理设置" :disabled="loading || busy" @click="load"><RefreshCw /></button>
    </div>
    <p class="hint">默认代理：{{ defaultLabel || '直连' }}。代理作用于站源、封面、媒体与下载的全部外发请求。</p>
    <p v-if="loading && !state">正在读取代理设置…</p>
    <p v-if="loadError" class="pl-warning" role="alert">{{ loadError }} <button class="pl-link" @click="load">重试</button></p>
    <template v-if="state">
      <div class="row">
        <label>默认路由
          <select :value="state.default" :disabled="busy || loading" aria-label="默认代理" @change="changeDefault(($event.target as HTMLSelectElement).value)">
            <option value="">直连</option>
            <option v-for="item in profiles" :key="item.id" :value="item.id">{{ item.name }}（{{ item.protocol }}://{{ item.host }}:{{ item.port }}）</option>
          </select>
        </label>
        <button class="pl-secondary" :disabled="busy || loading" @click="beginAdd"><Plus />添加代理</button>
      </div>
      <p v-if="!profiles.length" class="hint">还没有配置代理，当前全部直连。</p>
      <article v-for="item in profiles" :key="item.id">
        <div class="row">
          <strong>{{ item.name }} <span v-if="state.default === item.id" class="pl-tag"><Check />默认</span></strong>
          <span>{{ item.protocol }}://{{ item.host }}:{{ item.port }}</span>
          <span v-if="item.hasAuth">需要认证{{ item.username ? `（${item.username}）` : '' }}</span>
          <span v-else>无需认证</span>
        </div>
        <div class="row actions">
          <button class="pl-secondary" :disabled="!!testing || busy" @click="test(item)">{{ testing === item.id ? '测试中…' : '测试' }}</button>
          <button v-if="state.default !== item.id" class="pl-secondary" :disabled="busy" @click="makeDefault(item)">设为默认</button>
          <button class="pl-link" :disabled="busy" @click="beginEdit(item)"><Pencil />编辑</button>
          <button class="pl-link" :disabled="busy" @click="remove(item)"><Trash2 />删除</button>
        </div>
        <p v-if="results[item.id]" :class="['result', results[item.id].ok ? 'ok' : 'failed']" role="status">{{ testSummary(results[item.id]) }}</p>
      </article>
      <form v-if="open" class="proxy-form" @submit.prevent="save">
        <h3>{{ editing ? '编辑代理' : '添加代理' }}</h3>
        <div class="fields">
          <label>名称<input v-model="name" type="text" maxlength="48" required placeholder="例如：公司代理" /></label>
          <label>协议
            <select v-model="protocol" aria-label="代理协议">
              <option v-for="value in proxyProtocols" :key="value" :value="value">{{ value }}</option>
            </select>
          </label>
          <label>主机<input v-model="host" type="text" maxlength="255" required placeholder="127.0.0.1 或 proxy.example.com" /></label>
          <label>端口<input v-model.number="port" type="number" min="1" max="65535" required /></label>
          <label>用户名<input v-model="username" type="text" maxlength="128" autocomplete="off" placeholder="可选" /></label>
          <label>密码
            <input v-model="password" type="password" maxlength="256" autocomplete="new-password" :disabled="protocol === 'socks4'" :placeholder="editing ? '留空保持不变' : '可选'" />
          </label>
        </div>
        <p v-if="editing" class="hint">编辑时密码留空保持不变；清空用户名并留空密码会清除已保存的认证。</p>
        <div class="row actions">
          <button type="button" class="pl-secondary" :disabled="busy" @click="cancelForm">取消</button>
          <button class="pl-primary" :disabled="busy">保存代理</button>
        </div>
      </form>
      <h3>站源路由</h3>
      <p v-if="!routes.length" class="hint">暂无可用站源。</p>
      <div v-else class="routes">
        <div v-for="source in routes" :key="source.id" class="row route">
          <span>{{ source.name }}</span>
          <select :value="sourceRouteValue(state, source.id)" :disabled="busy || loading" :aria-label="`${source.name} 的代理路由`" @change="changeRoute(source, ($event.target as HTMLSelectElement).value)">
            <option value="inherit">继承默认</option>
            <option value="direct">直连</option>
            <option v-for="item in profiles" :key="item.id" :value="profileRoute(item.id)">代理：{{ item.name }}</option>
          </select>
        </div>
      </div>
      <p v-if="notice" role="status">{{ notice }}</p>
      <p v-if="error" class="pl-warning" role="alert">{{ error }}</p>
    </template>
  </section>
</template>

<style scoped>
section { border:1px solid var(--line); border-radius:18px; background:var(--panel); padding:clamp(16px,2.5vw,28px); overflow-wrap:anywhere }
h2 { display:flex; align-items:center; gap:12px; font-size:19px }
h3 { font-size:15px; margin:20px 0 10px }
.row,label { display:flex; align-items:center; flex-wrap:wrap; gap:12px }
.hint,p,span { color:var(--muted) }
article { border-top:1px solid var(--line); padding:14px 0 }
article:last-of-type { padding-bottom:0 }
.actions { margin-top:8px }
.actions .pl-primary, .actions button:last-child { margin-left:0 }
.pl-tag { display:inline-flex; align-items:center; gap:4px; padding:1px 7px; border-radius:999px; background:var(--soft); color:var(--muted); font-size:12px; font-weight:600 }
.result.ok { color:var(--fg) }
.result.failed { color:var(--hot) }
.proxy-form { margin:14px 0; padding:16px; background:var(--bg); border-radius:12px }
.fields { display:grid; gap:12px; grid-template-columns:repeat(auto-fit,minmax(180px,1fr)) }
.fields label { display:grid; gap:6px; align-items:start }
input,select { background:var(--bg); border:1px solid var(--line); border-radius:9px; color:var(--fg); padding:9px 11px }
.proxy-form input,.proxy-form select { background:var(--panel) }
.routes { display:grid; gap:10px }
.route { justify-content:space-between }
.route span { flex:1; min-width:120px }
</style>
