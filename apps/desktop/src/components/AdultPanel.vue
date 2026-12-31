<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Lock, LockOpen, RefreshCw, ShieldCheck } from 'lucide-vue-next'
import { channel } from '../services/core'
import { adultLock, adultSetup, adultStateLabel, adultStatus, adultUnlock, validPin, type AdultStatus } from '../services/adult'
import { message } from '../services/request'

const props = defineProps<{ admin: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const status = ref<AdultStatus>()
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const notice = ref('')
const pin = ref('')
const confirmPin = ref('')
const confirm18 = ref(false)
const personal = channel === 'personal'
const label = computed(() => adultStateLabel(status.value))

function reset() {
  pin.value = confirmPin.value = ''
  confirm18.value = false
  error.value = ''
}
async function load() {
  if (!personal || loading.value) return
  loading.value = true
  error.value = ''
  try { status.value = await adultStatus() }
  catch (cause) { error.value = message(cause) }
  finally { loading.value = false }
}
onMounted(load)
async function perform(operation: () => Promise<AdultStatus>, done: string) {
  if (!props.admin || busy.value) return
  busy.value = true
  error.value = notice.value = ''
  try {
    status.value = await operation()
    notice.value = done
    reset()
    emit('changed')
  } catch (cause) { error.value = message(cause) }
  finally { busy.value = false }
}
function setup() {
  if (!validPin(pin.value)) { error.value = 'PIN 需为 4 至 12 位数字'; return }
  if (pin.value !== confirmPin.value) { error.value = '两次输入的 PIN 不一致'; return }
  if (!confirm18.value) { error.value = '请先确认已满 18 周岁'; return }
  void perform(() => adultSetup(pin.value, confirm18.value), '已设置限制级 PIN')
}
function unlock() {
  if (!confirm18.value) { error.value = '请先确认已满 18 周岁'; return }
  void perform(() => adultUnlock(pin.value, true), '限制级站源已解锁')
}
function lock() {
  void perform(() => adultLock(), '限制级站源已锁定')
}
</script>

<template>
  <section v-if="personal">
    <div class="pl-heading">
      <h2><ShieldCheck />限制级内容</h2>
      <button class="pl-icon" title="刷新限制级状态" :disabled="loading || busy" @click="load"><RefreshCw /></button>
    </div>
    <p v-if="loading">正在读取限制级状态…</p>
    <template v-else>
      <p role="status">{{ label }}<template v-if="status?.configured">（已设置 PIN）</template></p>
      <template v-if="admin">
        <form v-if="status && !status.configured" @submit.prevent="setup">
          <p>设置后，限制级站源仅在解锁状态下显示。解锁状态会保留到手动锁定或退出登录。</p>
          <label>PIN
            <input v-model="pin" type="password" inputmode="numeric" autocomplete="new-password" maxlength="12" placeholder="4 至 12 位数字" required />
          </label>
          <label>确认 PIN
            <input v-model="confirmPin" type="password" inputmode="numeric" autocomplete="new-password" maxlength="12" placeholder="再次输入 PIN" required />
          </label>
          <label><input v-model="confirm18" type="checkbox" required />我确认已满 18 周岁</label>
          <button class="pl-primary" :disabled="busy || !pin || !confirmPin || !confirm18"><Lock />设置 PIN</button>
        </form>
        <form v-else-if="status && !status.unlocked" @submit.prevent="unlock">
          <label>PIN
            <input v-model="pin" type="password" inputmode="numeric" autocomplete="off" maxlength="12" placeholder="输入限制级 PIN" required />
          </label>
          <label><input v-model="confirm18" type="checkbox" />我确认已满 18 周岁</label>
          <button class="pl-primary" :disabled="busy || !pin || !confirm18"><LockOpen />解锁限制级站源</button>
        </form>
        <div v-else-if="status?.unlocked" class="row">
          <button class="pl-secondary" :disabled="busy" @click="lock"><Lock />锁定限制级站源</button>
        </div>
        <p v-if="notice" role="status">{{ notice }}</p>
        <p v-if="error" class="pl-warning" role="alert">{{ error }}</p>
      </template>
      <p v-else>仅管理员可设置或解锁限制级 PIN。解锁后保持到手动锁定或退出登录。</p>
    </template>
  </section>
</template>

<style scoped>
.row,label { display:flex; align-items:center; flex-wrap:wrap; gap:12px }
section { border:1px solid var(--line); border-radius:18px; background:var(--panel); padding:clamp(16px,2.5vw,28px); overflow-wrap:anywhere }
h2 { display:flex; align-items:center; gap:12px; font-size:19px }
form { display:grid; gap:12px; margin:14px 0 }
input[type=password] { flex:1; min-width:160px; background:var(--bg); border:1px solid var(--line); border-radius:9px; color:var(--fg); padding:10px }
label { gap:8px; cursor:pointer }
p { color:var(--muted); }
</style>
