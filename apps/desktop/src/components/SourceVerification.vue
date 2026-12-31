<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { message } from '../services/request'
import {
  captureVerification, clearSession, closeVerificationWindow,
  openVerificationWindow, saveSession, sessionStatus,
} from '../services/sourceSession'

const props = defineProps<{ source: string }>()
const emit = defineEmits<{ close: []; verified: [] }>()
const dialog = ref<HTMLDialogElement>()
const busy = ref(false)
const verified = ref(false)
const manual = ref(false)
const cookie = ref('')
const userAgent = ref('Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36')
const notice = ref('')
const error = ref('')

async function run(operation: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  notice.value = error.value = ''
  try { await operation() }
  catch (cause) { error.value = message(cause) }
  finally { busy.value = false }
}
async function loadStatus() {
  try { verified.value = (await sessionStatus(props.source)).verified } catch { /* advisory */ }
}
onMounted(async () => {
  dialog.value?.showModal()
  await loadStatus()
})
onUnmounted(() => { void closeVerificationWindow() })
function close() {
  dialog.value?.close()
  emit('close')
}
function openWebView() {
  void run(async () => {
    await openVerificationWindow()
    notice.value = '已打开官网验证窗口。完成人机验证并看到视频列表后，回到本窗口点“我已完成验证”。'
  })
}
async function complete(cookie: string, userAgent: string) {
  const status = await saveSession(props.source, cookie, userAgent)
  if (!status.verified) throw new Error('验证会话未保存，请重新完成验证')
  dialog.value?.close()
  emit('verified')
}
function capture() {
  void run(async () => {
    const session = await captureVerification()
    await complete(session.cookie, session.userAgent)
  })
}
function saveManual() {
  void run(async () => {
    if (!cookie.value.trim()) throw new Error('请粘贴从官网浏览器复制的 Cookie')
    await complete(cookie.value.trim(), userAgent.value.trim())
  })
}
function clear() {
  void run(async () => {
    await clearSession(props.source)
    verified.value = false
    notice.value = '已清除保存的验证会话'
  })
}
</script>
<template>
  <dialog ref="dialog" aria-labelledby="verify-title" @cancel.prevent="!busy && close()">
    <h2 id="verify-title">SupJav 官网验证</h2>
    <p v-if="verified" class="pl-warning" role="status">已保存验证会话</p>
    <p v-else class="pl-warning" role="status">未验证或验证已过期</p>
    <p>SupJav 官网要求完成 Cloudflare 人机验证。请在应用内打开的官网窗口完成验证，看到视频列表后回到这里点“我已完成验证”。Cookie 只保存在本机，不会上传或同步。</p>
    <p>如果应用内验证窗口无法通过，可在浏览器登录后手动粘贴 Cookie 与 User-Agent。</p>
    <p v-if="notice" role="status">{{ notice }}</p>
    <p v-if="error" class="pl-warning" role="alert">{{ error }}</p>
    <div class="verify-actions">
      <button class="pl-primary" :disabled="busy" @click="openWebView">打开 SupJav 官网</button>
      <button class="pl-secondary" :disabled="busy" @click="capture">我已完成验证</button>
      <button class="pl-link" :disabled="busy" @click="manual = !manual">{{ manual ? '收起手动填写' : '手动填写 Cookie' }}</button>
      <button v-if="verified" class="pl-link" :disabled="busy" @click="clear">清除已保存会话</button>
    </div>
    <form v-if="manual" @submit.prevent="saveManual">
      <label>Cookie<textarea v-model="cookie" rows="3" placeholder="cf_clearance=...; ..." required /></label>
      <label>User-Agent（需与获取 Cookie 的浏览器一致）<textarea v-model="userAgent" rows="2" /></label>
      <button class="pl-primary" :disabled="busy || !cookie.trim()">保存手动填写的会话</button>
    </form>
    <footer>
      <button class="pl-secondary" :disabled="busy" @click="close">关闭</button>
    </footer>
  </dialog>
</template>
<style scoped>
dialog { width:min(560px,92vw); color:inherit; background:var(--bg); border-radius:12px; border:1px solid var(--line); padding:clamp(16px,4vw,28px); overflow-wrap:anywhere }
dialog::backdrop { background:#151316aa }
h2 { margin:0 0 12px; font:700 clamp(1.3rem,3vw,1.7rem)/1.3 var(--serif) }
p { color:var(--muted); line-height:1.65 }
.verify-actions, footer { display:flex; gap:10px; flex-wrap:wrap; align-items:center; margin-top:16px }
footer { justify-content:flex-end }
form { display:grid; gap:10px; margin-top:16px }
label { display:grid; gap:6px; color:var(--muted) }
textarea { width:100%; background:var(--bg); border:1px solid var(--line); border-radius:8px; color:var(--fg); padding:10px; resize:vertical; font:inherit }
</style>
