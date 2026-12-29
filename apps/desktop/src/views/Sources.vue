<script setup lang="ts">
import { computed, nextTick, onMounted, ref, shallowRef } from 'vue'
import { Check, Download, FileArchive, Plus, RefreshCw, ShieldCheck } from 'lucide-vue-next'
import type { Source } from '../services/media'
import { channelLabel, isFamily } from '../services/core'
import { message, useRequest } from '../services/request'
import { needsVerification } from '../services/sourceSession'
import LoadState from '../components/LoadState.vue'
import SourceLogin from '../components/SourceLogin.vue'
import SourceVerification from '../components/SourceVerification.vue'
import {
  addRepository, exportModuleZip, installModule, installModules, moduleOrigin, planModules,
  prepareModule, prepareModuleZip, removeRepository, restoreBundledModules, saveExport, setModuleEnabled, setRepositoryEnabled,
  uninstallModule, visibleModules, isPublicOfficial, addSource, customSources, removeSource, type CustomSource,
  type BatchStatus, type ModuleInfo, type ModulePreview, type ModuleStore, type RepositoryInfo,
} from '../services/modules'

const props = defineProps<{ admin: boolean; items: Source[]; selected: string }>()
const emit = defineEmits<{ refresh: []; select: [id: string] }>()
const store = useRequest<ModuleStore>()
const installed = useRequest<{ items: ModuleInfo[] }>()
const custom = ref<CustomSource[]>([])
const customName = ref('')
const endpoint = ref('')
const repoName = ref('')
const repoUrl = ref('')
const zip = ref<HTMLInputElement>()
const busy = ref(false)
const error = ref('')
const notice = ref('')
const dialog = ref<HTMLDialogElement>()
const batchDialog = ref<HTMLDialogElement>()
const preview = shallowRef<ModulePreview>()
const trusted = ref(false)
const removal = ref<{ name: string; source: string }>()
const verifySource = ref('')
const progress = ref('')
const personal = !isFamily
const storeItems = computed(() => visibleModules(store.data.value?.items, isFamily))
const installedItems = computed(() => visibleModules(installed.data.value?.items, isFamily))
const repositoryItems = computed(() => (store.data.value?.repositories ?? []).filter(repo => personal || repo.id === 'official'))
const warnings = computed(() => store.data.value?.warnings ?? [])
const installedIds = computed(() => new Set([
  ...installedItems.value.map(item => item.id),
  ...storeItems.value.filter(item => item.installed || item.installedVersion).map(item => item.id),
]))
const previewOrigin = computed(() => {
  const value = preview.value
  if (!value) return ''
  if (value.origin === 'zip') return `本地 ZIP · ${value.name}`
  return [moduleOrigin(value) || value.repositoryName || value.origin, value.id].filter(Boolean).join(' · ')
})
const batchPlan = computed(() => planModules(storeItems.value.filter(isPublicOfficial)))
const pending = computed(() => batchPlan.value.filter(item => item.status !== 'skip'))
function statusLabel(status: BatchStatus) {
  return status === 'install' ? '将安装' : status === 'update' ? '将更新' : '已安装，跳过'
}
function loadInstalled() { return installed.run('modules') }
function loadStore(refresh = false) { return store.run(refresh ? 'refreshCatalog' : 'moduleStore') }
onMounted(() => {
  if (props.admin) {
    void loadInstalled()
    void loadStore()
    if (personal) void perform(async () => { custom.value = await customSources() })
  }
})
async function perform(operation: () => Promise<void>) {
  if (!props.admin || busy.value) return
  busy.value = true
  error.value = notice.value = ''
  try { await operation() }
  catch (cause) { error.value = message(cause) }
  finally { busy.value = false; progress.value = '' }
}
function openBatch() {
  if (!storeItems.value.length || !store.data.value) return
  if (!pending.value.length) {
    notice.value = warnings.value[0] || '索引中的站源均已安装，无需更新'
    return
  }
  error.value = notice.value = ''
  batchDialog.value?.showModal()
}
function closeBatch() { batchDialog.value?.close() }
function confirmBatch() {
  closeBatch()
  void perform(async () => {
    const result = await installModules(batchPlan.value, text => { progress.value = text })
    const failures = result.failed.length ? `。${result.failed.join('。')}` : ''
    notice.value = `安装 ${result.installed} 个、更新 ${result.updated} 个、跳过 ${result.skipped} 个、失败 ${result.failed.length} 个${failures}`
    emit('refresh')
    await Promise.all([loadInstalled(), loadStore()])
  })
}
function toggleModule(item: ModuleInfo, enabled: boolean) {
  void perform(async () => {
    await setModuleEnabled(item, enabled)
    notice.value = `${enabled ? '已启用' : '已停用'} ${item.name || item.id}`
    await Promise.all([loadInstalled(), loadStore()])
    emit('refresh')
  })
}
function downloadModule(item: ModuleInfo) {
  void perform(async () => {
    const data = await exportModuleZip(item)
    saveExport(data)
    notice.value = `已导出 ${data.filename}`
  })
}
function refreshSources() {
  void perform(async () => {
    await Promise.all([loadInstalled(), loadStore(true)])
    notice.value = '已刷新模块与仓库列表'
  })
}
function restoreBundled() {
  if (!window.confirm('恢复内置站源？已移除或停用的内置站源会重新安装并启用，已安装的第三方模块不受影响。')) return
  void perform(async () => {
    await restoreBundledModules()
    notice.value = '已恢复内置站源'
    emit('refresh')
    await Promise.all([loadInstalled(), loadStore()])
  })
}
function addCustom() {
  if (!personal) return
  void perform(async () => {
    const source = await addSource(customName.value.trim(), endpoint.value.trim())
    custom.value.push(source)
    customName.value = endpoint.value = ''
    notice.value = `已添加站源 ${source.name}`
    emit('refresh')
  })
}
function deleteCustom(item: CustomSource) {
  if (!personal || !window.confirm(`移除站源「${item.name}」？`)) return
  void perform(async () => {
    await removeSource(item.id)
    custom.value = custom.value.filter(source => source.id !== item.id)
    notice.value = `已移除站源 ${item.name}`
    emit('refresh')
  })
}
function addRepo() {
  if (!personal) return
  void perform(async () => {
    const cleanName = repoName.value.trim(), address = repoUrl.value.trim()
    let parsed: URL
    try { parsed = new URL(address) }
    catch { throw new Error('请填写以 http:// 或 https:// 开头的仓库索引地址') }
    if (!['http:', 'https:'].includes(parsed.protocol) || !parsed.host) {
      throw new Error('请填写以 http:// 或 https:// 开头的仓库索引地址')
    }
    await addRepository(cleanName, address)
    repoName.value = repoUrl.value = ''
    await Promise.all([loadInstalled(), loadStore()])
    notice.value = `已添加仓库 ${cleanName}`
  })
}
function toggleRepository(item: RepositoryInfo, enabled: boolean) {
  if (!personal) return
  void perform(async () => {
    await setRepositoryEnabled(item, enabled)
    await loadStore()
    notice.value = `${enabled ? '已启用' : '已停用'}仓库 ${item.name}`
  })
}
function deleteRepository(item: RepositoryInfo) {
  if (!personal || item.official) return
  if (!window.confirm(`删除仓库「${item.name}」？已安装的模块会保留。`)) return
  void perform(async () => {
    await removeRepository(item.id)
    await Promise.all([loadInstalled(), loadStore()])
    notice.value = `已删除仓库 ${item.name}`
  })
}
function readZip(file: File) {
  if (!file.size || file.size > 4 * 1024 * 1024) throw new Error('请选择不超过 4 MiB 的 ZIP')
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result).split(',')[1])
    reader.onerror = () => reject(new Error('无法读取 ZIP 文件'))
    reader.readAsDataURL(file)
  })
}
async function showPreview(next: ModulePreview) {
  preview.value = next
  await nextTick()
  dialog.value?.showModal()
}
function prepare(item: ModuleInfo) {
  void perform(async () => {
    const next = await prepareModule(item)
    if (next.id !== item.id || next.version !== item.version || !!next.adult !== !!item.adult) {
      throw new Error('模块信息已变化，请刷新索引后重新确认')
    }
    next.previous = item.installedVersion && item.installedVersion !== next.version ? item.installedVersion : undefined
    await showPreview(next)
  })
}
function prepareZipFile(file: File) {
  if (!personal) return
  void perform(async () => {
    const next = await prepareModuleZip(await readZip(file))
    await showPreview(next)
  })
}
function selectZip(input: HTMLInputElement) {
  const file = input.files?.[0]
  input.value = ''
  if (file) prepareZipFile(file)
}
function remove(item: ModuleInfo) {
  removal.value = { name: item.name || item.id, source: item.id }
  error.value = ''
  dialog.value?.showModal()
}
function dismiss() {
  dialog.value?.close()
  preview.value = removal.value = undefined
  trusted.value = false
  error.value = ''
}
function confirm() {
  void perform(async () => {
    if (preview.value && trusted.value && preview.value.token) {
      await installModule(preview.value.token)
      notice.value = `已安装 ${preview.value.name}`
    } else if (removal.value) {
      await uninstallModule(removal.value.source)
      notice.value = `已移除 ${removal.value.name}`
    } else return
    dismiss()
    emit('refresh')
    await Promise.all([loadInstalled(), loadStore()])
  })
}
</script>
<template>
  <div class="pl-heading">
    <h1>站源管理 <span class="pl-tag">{{ channelLabel }}</span></h1>
    <button v-if="admin" class="pl-primary" :disabled="busy || store.loading.value || !store.data.value || !batchPlan.length" @click="openBatch"><Download />安装或更新官方公开站源</button>
  </div>
  <p v-if="isFamily" class="pl-warning" role="status">家庭版仅提供官方公开站源。</p>
  <p v-if="admin && warnings.length" class="pl-warning" role="status">{{ warnings.join('；') }}</p>
  <div v-if="!items.length" class="pl-warning">当前账号暂无站源。</div>
  <section v-for="item in items" :key="item.id">
    <div><strong>{{ item.name }} <span v-if="item.adult && !isFamily" class="pl-tag adult">限制级</span></strong><p>{{ item.description }}</p>
      <small>{{ [item.search && '搜索', item.danmaku && '弹幕', item.offline && '离线', personal && admin && item.account && '站源账号'].filter(Boolean).join(' · ') }}</small>
    </div>
    <SourceLogin v-if="personal && admin && item.available && item.account" :source="item" />
    <button class="pl-secondary" :disabled="!item.available || busy" @click="emit('select', item.id)">
      <Check v-if="item.id === selected" />{{ !item.available ? '不可用' : item.id === selected ? '当前站源' : '切换' }}
    </button>
  </section>
  <template v-if="admin">
    <template v-if="personal">
      <h2>自定义 MacCMS 站源</h2>
      <form @submit.prevent="addCustom">
        <input v-model="customName" maxlength="48" aria-label="站源名称" placeholder="站源名称" required />
        <input v-model="endpoint" type="url" maxlength="2048" aria-label="MacCMS 接口地址" placeholder="https://example.org/api.php/provide/vod/" required />
        <button class="pl-primary" :disabled="busy || !customName.trim() || !endpoint.trim()"><Plus />添加站源</button>
      </form>
      <section v-for="item in custom" :key="item.id">
        <div><strong>{{ item.name }}</strong><p>{{ item.endpoint }}</p></div>
        <button class="pl-link" :disabled="busy" @click="deleteCustom(item)">移除</button>
      </section>
      <h2>我的站源仓库</h2>
      <form @submit.prevent="addRepo">
        <input v-model="repoName" type="text" maxlength="48" aria-label="仓库名称" placeholder="仓库名称" required />
        <input v-model="repoUrl" type="url" maxlength="2048" aria-label="仓库索引地址" placeholder="https://example.org/modules/index.json" required />
        <button class="pl-primary" :disabled="busy || !repoName.trim() || !repoUrl.trim()"><Plus />添加仓库</button>
      </form>
    </template>
    <template v-else>
      <h2>站源仓库</h2>
    </template>
    <div class="pl-heading">
      <h2>仓库列表</h2>
      <button class="pl-secondary" :disabled="store.loading.value || busy" @click="loadStore()"><RefreshCw />刷新仓库</button>
    </div>
    <LoadState :loading="store.loading.value" :error="store.error.value" :empty="store.data.value && !repositoryItems.length ? '还没有配置站源仓库' : ''" @retry="loadStore()">
      <section v-for="repo in repositoryItems" :key="repo.id">
        <div><strong>{{ repo.name }} <span v-if="repo.official" class="pl-tag">官方</span><span v-if="!repo.enabled" class="pl-tag">已停用</span></strong><p>{{ repo.url }}</p></div>
        <label v-if="personal" class="pl-switch">
          <input type="checkbox" role="switch" :checked="repo.enabled" :disabled="busy" :aria-label="`${repo.enabled ? '停用' : '启用'} ${repo.name}`" @change="toggleRepository(repo, ($event.target as HTMLInputElement).checked)" />
          {{ repo.enabled ? '停用' : '启用' }}
        </label>
        <button v-if="personal && !repo.official" class="pl-link" :disabled="busy" @click="deleteRepository(repo)">删除</button>
      </section>
    </LoadState>
    <div class="pl-heading">
      <h2>已安装模块</h2>
      <button class="pl-secondary" :disabled="busy" @click="refreshSources"><RefreshCw />刷新列表</button>
      <button class="pl-secondary" :disabled="busy" @click="restoreBundled"><RefreshCw />恢复内置站源</button>
      <template v-if="personal">
        <input ref="zip" hidden type="file" accept=".zip,application/zip" @change="selectZip($event.target as HTMLInputElement)" />
        <button class="pl-secondary" :disabled="busy" @click="zip?.click()"><FileArchive />本地 ZIP</button>
      </template>
    </div>
    <LoadState :loading="installed.loading.value" :error="installed.error.value" :empty="!installedItems.length ? '还没有安装第三方模块' : ''" @retry="loadInstalled">
      <section v-for="item in installedItems" :key="item.id">
        <div><strong>{{ item.name || item.id }} · {{ item.version }} <span v-if="item.adult && !isFamily" class="pl-tag adult">限制级</span><span v-if="moduleOrigin(item)" class="pl-tag">{{ moduleOrigin(item) }}</span><span v-if="item.enabled === false" class="pl-tag">已停用</span></strong><p>{{ item.error || item.description }}</p></div>
        <label class="pl-switch">
          <input type="checkbox" role="switch" :checked="item.enabled !== false" :disabled="busy" :aria-label="`${item.enabled === false ? '启用' : '停用'} ${item.name || item.id}`" @change="toggleModule(item, ($event.target as HTMLInputElement).checked)" />
          {{ item.enabled === false ? '启用' : '停用' }}
        </label>
        <button v-if="personal && needsVerification(item.id)" class="pl-secondary" :disabled="busy" @click="verifySource = item.id"><ShieldCheck />官网验证</button>
        <button v-if="personal" class="pl-link" :disabled="busy" @click="downloadModule(item)">导出 ZIP</button>
        <button class="pl-link" :disabled="busy" @click="remove(item)">卸载</button>
      </section>
    </LoadState>
    <div class="pl-heading"><h2>在线模块索引</h2>
      <button class="pl-secondary" :disabled="store.loading.value || busy" @click="loadStore(true)"><RefreshCw />{{ store.data.value ? '刷新索引' : '获取索引' }}</button>
    </div>
    <LoadState :loading="store.loading.value" :error="store.error.value" :empty="store.data.value && !storeItems.length ? '索引中暂无模块' : ''" @retry="loadStore()">
      <section v-for="item in storeItems" :key="`${item.repositoryId}:${item.id}`">
        <div><strong>{{ item.name }}</strong><span class="pl-tag">{{ item.updateAvailable ? '可更新' : item.installedVersion ? '已安装' : '未安装' }}</span><span v-if="item.adult && !isFamily" class="pl-tag adult">限制级</span><p>{{ item.description }}</p>
          <small>{{ item.installedVersion && item.updateAvailable ? `${item.installedVersion} → ${item.version}` : item.version }}</small>
        </div>
        <button class="pl-secondary" :disabled="busy" @click="prepare(item)">{{ installedIds.has(item.id) ? '预览更新' : '预览安装' }}</button>
      </section>
    </LoadState>
    <p v-if="!preview && !removal && (busy || error || notice)" class="pl-warning feedback" role="status">{{ busy ? (progress || '正在验证，请稍候…') : error || notice }}</p>
    <dialog ref="dialog" aria-labelledby="confirm-title" @cancel.prevent="!busy && dismiss()">
      <template v-if="preview">
        <h2 id="confirm-title">{{ preview.previous ? '更新' : '安装' }} {{ preview.name }}</h2>
        <p>{{ previewOrigin }}</p>
        <dl>
          <dt>模块 ID</dt><dd>{{ preview.id }}</dd>
          <dt>版本</dt><dd>{{ preview.previous ? `${preview.previous} → ` : '' }}{{ preview.version }}</dd>
          <dt>能力</dt><dd>{{ preview.capabilities?.join('、') || '未声明' }}</dd>
          <dt>摘要</dt><dd>{{ preview.sha256 || '未提供' }}</dd>
          <template v-if="preview.changelog"><dt>变更日志</dt><dd>{{ preview.changelog }}</dd></template>
          <template v-if="personal && preview.adult"><dt>内容分级</dt><dd>限制级（成人内容）</dd></template>
        </dl>
        <p class="pl-warning">第三方模块可执行脚本并发起网络请求。请核对发布者、脚本和权限范围。<template v-if="personal">本地 ZIP 未经索引校验。</template></p>
        <label><input v-model="trusted" type="checkbox" />我已核对来源和权限，愿意承担安装风险</label>
      </template>
      <h2 v-else-if="removal" id="confirm-title">确认移除「{{ removal.name }}」？</h2>
      <p v-if="error" class="pl-warning" role="alert">{{ error }}</p>
      <footer><button class="pl-secondary" :disabled="busy" @click="dismiss">取消</button>
        <button class="pl-primary" :disabled="busy || (!!preview && (!trusted || !preview.token))" @click="confirm">{{ preview ? '确认安装' : '确认移除' }}</button>
      </footer>
    </dialog>
    <dialog ref="batchDialog" aria-labelledby="batch-title">
      <h2 id="batch-title">安装或更新官方公开站源</h2>
      <p>共 {{ batchPlan.length }} 项。将安装 {{ pending.filter(item => item.status === 'install').length }} 个、更新 {{ pending.filter(item => item.status === 'update').length }} 个、跳过 {{ batchPlan.length - pending.length }} 个。</p>
      <ul class="batch-list">
        <li v-for="item in batchPlan" :key="item.id">
          <span>{{ item.name }} <small>{{ item.version }}</small></span>
          <span class="batch-state">
            <span v-if="item.adult && !isFamily" class="pl-tag adult">限制级</span>
            <span v-if="moduleOrigin(item)" class="pl-tag">{{ moduleOrigin(item) }}</span>
            <small>{{ statusLabel(item.status) }}</small>
          </span>
        </li>
      </ul>
      <p class="pl-warning">第三方脚本会访问网络。如需逐项审核权限，请取消后从索引安装。</p>
      <footer><button class="pl-secondary" autofocus @click="closeBatch">取消</button>
        <button class="pl-primary" :disabled="!pending.length" @click="confirmBatch">确认安装全部</button>
      </footer>
    </dialog>
    <SourceVerification v-if="verifySource" :source="verifySource" @close="verifySource = ''" @verified="verifySource = ''; notice = '已保存官网验证会话'" />
  </template>
</template>
<style scoped>
section,form,footer,label { display:flex; align-items:center; gap:14px; flex-wrap:wrap }
section,form { background:var(--panel); border:1px solid var(--line); border-radius:9px; padding:14px 16px; margin-bottom:8px }
section > div { flex:1; min-width:min(150px,100%); overflow-wrap:anywhere }
p,small { color:var(--muted); line-height:1.6; margin:4px 0 }
form { margin-top:16px }
form > input { min-width:120px; flex:1; background:var(--bg); border:1px solid var(--line); border-radius:9px; color:var(--fg); padding:11px }
form input[type=url] { flex:3 }
label { gap:8px; cursor:pointer }
.pl-heading,section + h2 { margin-top:32px }
dialog { width:min(530px,90vw); color:inherit; background:var(--bg); border-radius:12px; border:1px solid var(--line); padding:clamp(16px,4vw,28px); overflow-wrap:anywhere }
dialog:modal { overscroll-behavior:contain }
dialog::backdrop { background:#151316aa; overflow:hidden; overscroll-behavior:contain }
dialog label { margin:14px 0 }
dl { display:grid; grid-template-columns:82px 1fr; gap:10px }
dt { color:var(--muted) }
dd { margin:0; white-space:pre-wrap; overflow-wrap:anywhere }
footer { justify-content:flex-end; margin-top:26px }
.pl-heading:first-child { margin-top:0 }
.batch-list { margin:14px 0; padding:0; list-style:none; max-height:280px; overflow:auto }
.batch-list li { display:flex; align-items:center; justify-content:space-between; gap:12px; padding:8px 0; border-bottom:1px solid var(--line) }
.batch-state { display:flex; align-items:center; gap:4px; flex:none }
.feedback { position:sticky; bottom:12px; max-height:30vh; overflow:auto; box-shadow:0 4px 16px #0001 }
</style>
