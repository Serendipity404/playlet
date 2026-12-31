<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Check, Clapperboard, HardDrive, RefreshCw, Trash2, Users } from 'lucide-vue-next'
import { call, isFamily } from '../services/core'
import { preference } from '../services/library'
import { defaultVolume, defaultVolumeKey, restrictedVolumeKey } from '../services/playback'
import { formatBytes, type Entry, type Source, type User } from '../services/media'
import { message, useRequest } from '../services/request'
import AboutPlaylet from '../components/AboutPlaylet.vue'
import LoadState from '../components/LoadState.vue'
import Pairing from '../components/Pairing.vue'
import AdultPanel from '../components/AdultPanel.vue'
import ProxyPanel from '../components/ProxyPanel.vue'

const props = defineProps<{ user: User; sources: Source[]; entries?: Entry[] }>()
const emit = defineEmits<{ refresh: []; account: [user: User] }>()
const users = useRequest<{ items: User[] }>()
const storage = useRequest<{ cacheBytes: number; freeBytes: number }>()
const draft = ref<User>()
const saving = ref(false)
const clearing = ref(false)
const confirmClear = ref(false)
const notice = ref('')
const error = ref('')
const storageError = ref('')
const cleared = ref(false)
const lastAdmin = computed(() => draft.value && !users.data.value?.items.some(item =>
  item.id !== draft.value?.id && item.admin && !item.disabled))
const qualityOptions = [
  { value: 0, label: '自动（最高可用）' }, { value: 360, label: '360P' }, { value: 480, label: '480P' },
  { value: 540, label: '540P' }, { value: 720, label: '720P' }, { value: 1080, label: '1080P' },
  { value: 1440, label: '1440P' }, { value: 2160, label: '2160P' },
]
const speedOptions = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3]
const playbackSaving = ref(false)
const playbackError = ref('')
const playbackQuality = computed(() => {
  const value = preference(props.entries ?? [], 'quality')
  return typeof value === 'number' && qualityOptions.some(option => option.value === value) ? value : 0
})
const playbackSpeed = computed(() => {
  const value = preference(props.entries ?? [], 'speed')
  return typeof value === 'number' && speedOptions.includes(value) ? value : 1
})
const volumeLabel = isFamily ? '默认音量' : '常规站源默认音量'
const savedVolume = computed(() => defaultVolume(props.entries ?? []))
const savedRestrictedVolume = computed(() => defaultVolume(props.entries ?? [], true))
const playbackVolume = ref(savedVolume.value)
const restrictedVolume = ref(savedRestrictedVolume.value)
watch(savedVolume, value => { playbackVolume.value = value })
watch(savedRestrictedVolume, value => { restrictedVolume.value = value })

async function savePlayback(key: 'quality' | 'speed' | typeof defaultVolumeKey | typeof restrictedVolumeKey, value: number) {
  if (playbackSaving.value) return
  playbackSaving.value = true
  playbackError.value = ''
  try {
    await call<boolean>('save', { kind: 'preference', key, value: { value } })
    emit('refresh')
  } catch (cause) {
    if (key === defaultVolumeKey) playbackVolume.value = savedVolume.value
    if (key === restrictedVolumeKey) restrictedVolume.value = savedRestrictedVolume.value
    playbackError.value = message(cause)
  }
  finally { playbackSaving.value = false }
}
function loadUsers() {
  if (props.user.admin) return users.run('users')
}
function loadStorage() {
  if (props.user.admin) return storage.run('storage')
}
onMounted(() => { void loadUsers(); void loadStorage() })
function edit(item: User) {
  draft.value = { ...item, sources: [...item.sources] }
  notice.value = error.value = ''
}
async function save() {
  if (!props.user.admin || !draft.value || saving.value) return
  const { id, disabled, admin, download, sources } = draft.value
  if (lastAdmin.value && (disabled || !admin)) return
  saving.value = true
  error.value = ''
  try {
    await call<boolean>('updateUser', { id, disabled, admin, download, sources })
    if (id === props.user.id) emit('account', await call<User>('me'))
    notice.value = `已保存「${draft.value.name}」的权限`
    draft.value = undefined
    if (id !== props.user.id || admin) await loadUsers()
  } catch (cause) { error.value = message(cause) }
  finally { saving.value = false }
}
async function clearCache() {
  if (!props.user.admin || clearing.value || !confirmClear.value) return
  clearing.value = true
  storageError.value = ''
  cleared.value = false
  try {
    await call<unknown>('clearCache')
    confirmClear.value = false
    cleared.value = true
    await loadStorage()
  } catch (cause) { storageError.value = message(cause) }
  finally { clearing.value = false }
}
</script>

<template>
  <div class="pl-heading pl-page-heading">
    <h1>设置</h1>
    <button class="pl-secondary" @click="emit('refresh')"><RefreshCw aria-hidden="true" />重新加载片库与偏好</button>
  </div>
  <div class="settings">
    <section>
      <div class="pl-heading"><h2><Clapperboard aria-hidden="true" />播放偏好</h2></div>
      <div class="preference-fields">
        <label>默认清晰度
          <select aria-label="默认清晰度" :value="playbackQuality" :disabled="playbackSaving" @change="savePlayback('quality', Number(($event.target as HTMLSelectElement).value))">
            <option v-for="option in qualityOptions" :key="option.value" :value="option.value">{{ option.label }}</option>
          </select>
        </label>
        <label>默认倍速
          <select aria-label="默认倍速" :value="playbackSpeed" :disabled="playbackSaving" @change="savePlayback('speed', Number(($event.target as HTMLSelectElement).value))">
            <option v-for="speed in speedOptions" :key="speed" :value="speed">{{ speed }}×</option>
          </select>
        </label>
        <label class="default-volume">
          <span>{{ volumeLabel }} <output>{{ playbackVolume }}%</output></span>
          <input v-model.number="playbackVolume" type="range" :aria-label="volumeLabel" min="0" max="100" step="1"
            :disabled="playbackSaving" @change="savePlayback(defaultVolumeKey, playbackVolume)" />
        </label>
        <label v-if="!isFamily" class="default-volume">
          <span>限制级站源默认音量 <output>{{ restrictedVolume }}%</output></span>
          <input v-model.number="restrictedVolume" type="range" aria-label="限制级站源默认音量" min="0" max="100" step="1"
            :disabled="playbackSaving" @change="savePlayback(restrictedVolumeKey, restrictedVolume)" />
        </label>
      </div>
      <p v-if="playbackSaving" role="status">正在保存播放偏好…</p>
      <p v-if="playbackError" class="pl-warning" role="alert">{{ playbackError }}</p>
    </section>
    <Pairing :name="user.name" @done="emit('refresh')" />
    <AdultPanel v-if="!isFamily" :admin="user.admin" @changed="emit('refresh')" />
    <ProxyPanel v-if="user.admin" :sources="sources" />
    <template v-if="user.admin">
      <section>
        <div class="pl-heading"><h2><HardDrive aria-hidden="true" />本机存储</h2><button class="pl-icon" title="刷新存储" aria-label="刷新存储" :disabled="storage.loading.value || clearing" @click="loadStorage"><RefreshCw aria-hidden="true" /></button></div>
        <LoadState :loading="storage.loading.value" loading-text="正在读取存储信息…" :error="storage.error.value" @retry="loadStorage">
          <div v-if="storage.data.value" class="row">
            <div>缓存 <strong>{{ formatBytes(storage.data.value.cacheBytes) }}</strong> · 剩余空间 <strong>{{ formatBytes(storage.data.value.freeBytes) }}</strong></div>
            <button v-if="!confirmClear" class="pl-secondary" @click="confirmClear = true; cleared = false"><Trash2 />清理缓存</button>
            <template v-else>
              <span>保留离线文件和片库，确认清理？</span>
              <button class="pl-secondary" :disabled="clearing" @click="confirmClear = false; storageError = ''">取消</button>
              <button class="pl-primary" :disabled="clearing" @click="clearCache">确认清理</button>
            </template>
          </div>
        </LoadState>
        <p v-if="cleared" role="status">缓存已清理</p>
        <p v-if="storageError" class="pl-warning" role="alert">{{ storageError }}</p>
      </section>
      <section>
        <div class="pl-heading"><h2><Users aria-hidden="true" />本地账号权限</h2><button class="pl-icon" title="刷新账号" aria-label="刷新账号" :disabled="users.loading.value || !!draft" @click="loadUsers"><RefreshCw aria-hidden="true" /></button></div>
        <p v-if="notice" role="status">{{ notice }}</p>
        <LoadState :loading="users.loading.value" loading-text="正在读取本地账号…" :error="users.error.value"
          :empty="users.data.value && !users.data.value.items.length ? '暂无本地账号。' : ''" @retry="loadUsers">
          <article v-for="item in users.data.value?.items" :key="item.id">
            <div class="row">
              <strong>{{ item.name }}{{ user.id === item.id ? '（我）' : '' }}</strong>
              <span>{{ item.disabled ? '已停用' : item.admin ? '管理员' : '普通账号' }} · {{ item.download ? '可下载' : '不可下载' }} · {{ item.sources.includes('*') ? '全部站源' : `${item.sources.length} 个站源` }}</span>
              <button v-if="draft?.id !== item.id" class="pl-link" :disabled="!!draft" @click="edit(item)">编辑权限</button>
            </div>
            <form v-if="draft && draft.id === item.id" @submit.prevent="save">
              <fieldset :disabled="saving">
                <div class="row">
                  <label><input v-model="draft.admin" type="checkbox" :disabled="lastAdmin" />管理员</label>
                  <label><input v-model="draft.download" type="checkbox" />允许下载</label>
                  <label><input v-model="draft.disabled" type="checkbox" :disabled="lastAdmin || draft.id === user.id" />停用账号</label>
                </div>
                <p v-if="lastAdmin">需保留至少一位可用管理员。</p>
                <h3>可用站源</h3>
                <div class="row">
                  <label><input type="checkbox" :checked="draft.sources.includes('*')" @change="draft.sources = draft.sources.includes('*') ? [] : ['*']" />全部站源</label>
                  <template v-if="!draft.sources.includes('*')">
                    <label v-for="source in sources" :key="source.id"><input v-model="draft.sources" type="checkbox" :value="source.id" />{{ source.name }}</label>
                  </template>
                </div>
                <p v-if="!draft.sources.length">未勾选站源，此账号将无法访问任何站源。</p>
                <p v-if="error" class="pl-warning" role="alert">{{ error }}</p>
                <div class="row actions"><button type="button" class="pl-secondary" @click="draft = undefined">取消</button><button class="pl-primary"><Check />保存权限</button></div>
              </fieldset>
            </form>
          </article>
        </LoadState>
      </section>
    </template>
    <AboutPlaylet />
  </div>
</template>

<style scoped>
.settings { max-width:920px; display:grid; gap:14px; grid-template-columns:minmax(0,1fr) }
.settings > section { border:1px solid var(--line); border-radius:12px; background:var(--panel); padding:clamp(14px,2.5vw,24px); overflow-wrap:anywhere }
h2,.row,label { display:flex; align-items:center; flex-wrap:wrap; gap:10px }
.preference-fields { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(180px,100%),250px)); gap:12px 18px }
.preference-fields label { display:grid; gap:6px; color:var(--muted) }
.default-volume span { display:flex; align-items:center; justify-content:space-between }
.default-volume input { width:100%; min-height:40px; margin:0; accent-color:var(--accent) }
select { min-width:0; max-width:100%; min-height:40px; padding:6px 10px; border:1px solid var(--line); border-radius:8px; background:var(--bg); color:var(--fg) }
h2 { font-size:1.28rem }
h3 { font-size:1rem; margin:18px 0 10px }
.row > button:last-child:not(.pl-primary) { margin-left:auto }
article { border-top:1px solid var(--line); padding:16px 0 }
article:last-child { padding-bottom:0 }
span,p { color:var(--muted) }
fieldset { min-width:0; border:0; margin:16px 0 0; padding:16px; background:var(--bg); border-radius:12px }
label { gap:6px; cursor:pointer }
.actions { margin-top:16px; justify-content:flex-end }
@media(max-width:560px) {
  .row > button:last-child:not(.pl-primary) { margin-left:0 }
  .preference-fields { grid-template-columns:repeat(auto-fit,minmax(min(150px,100%),1fr)) }
}
</style>
