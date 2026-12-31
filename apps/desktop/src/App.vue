<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ArrowRight, Eye, EyeOff, KeyRound, UserRound, LoaderCircle } from 'lucide-vue-next'
import { call, channelLabel, CoreError, init, setSession } from './services/core'
import { message } from './services/request'
import { appRelease } from './services/appRelease'
import type { User } from './services/media'
import LoadState from './components/LoadState.vue'
import Workspace from './views/Workspace.vue'
import './style.css'

const ready = ref(false)
const first = ref(false)
const register = ref(false)
const name = ref('')
const password = ref('')
const visible = ref(false)
const busy = ref(false)
const error = ref('')
const accountNotice = ref('')
const initialized = ref(false)
const user = ref<User>()
interface LoginResult {
  session: string
  user: User
  credentialWarning?: string
}

async function start() {
  ready.value = false
  error.value = ''
  try {
    first.value = register.value = !(await init()).hasUsers
    initialized.value = true
    void appRelease.check()
    if (!first.value) {
      const restored = await call<LoginResult | null>('restoreSession')
      if (restored) enter(restored)
    }
    ready.value = true
  } catch (cause) { error.value = message(cause) }
}
onMounted(start)
function enter(result: LoginResult) {
  setSession(result.session)
  user.value = result.user
  accountNotice.value = result.credentialWarning ?? ''
  first.value = false
  visible.value = false
  password.value = name.value = error.value = ''
  register.value = false
}
async function submit() {
  if (!name.value.trim() || busy.value) return
  busy.value = true
  error.value = ''
  try {
    const result = await call<LoginResult>(register.value ? 'register' : 'login', { name: name.value.trim(), password: password.value })
    enter(result)
  } catch (cause) { error.value = message(cause) }
  finally { busy.value = false }
}
async function logout() {
  if (busy.value) return
  busy.value = true
  try {
    const result = await call<{ credentialWarning?: string }>('logout')
    accountNotice.value = result?.credentialWarning ?? ''
  } catch (cause) {
    if (!(cause instanceof CoreError && cause.code === 'session_invalid')) {
      accountNotice.value = message(cause)
      return
    }
    accountNotice.value = ''
  } finally { busy.value = false }
  setSession('')
  user.value = undefined
}
</script>

<template>
  <Workspace v-if="user" :key="user.id" :user="user" :account-notice="accountNotice" @account="user = $event" @logout="logout" />
  <main v-else class="pl-auth" data-theme="dark">
    <div class="auth-art">
      <div class="pl-brand"><img src="/mark.svg" alt="" />Playlet</div>
      <div><h2>天光之间</h2><p>Playlet 放映室 · 原创无声短片</p></div>
    </div>
    <div class="auth-body">
      <div v-if="!ready" class="auth-start">
        <LoadState :loading="!error" loading-text="正在打开 Playlet…" :error="error" @retry="start" />
        <button v-if="error && initialized" class="pl-link" type="button" @click="ready = true; error = ''">使用密码登录</button>
      </div>
      <form v-else :aria-busy="busy" @submit.prevent="submit">
        <img class="auth-mark" src="/mark.svg" alt="Playlet" width="44" height="44" />
        <h1>{{ register ? '创建本地账号' : '登录' }} <span class="pl-tag">{{ channelLabel }}</span></h1>
        <p>{{ first ? '首个账号将成为这台设备的管理员。' : '收藏、追剧和观看进度保存在这台设备上。' }}</p>
        <label for="username">用户名</label>
        <div class="auth-input"><UserRound /><input id="username" v-model="name" required maxlength="32" autocomplete="username" placeholder="输入用户名" /></div>
        <label for="password">密码</label>
        <div class="auth-input"><KeyRound /><input id="password" v-model="password" required minlength="8" maxlength="128" :type="visible ? 'text' : 'password'" :autocomplete="register ? 'new-password' : 'current-password'" placeholder="8 至 128 个字符" />
          <button type="button" class="pl-icon" :aria-label="visible ? '隐藏密码' : '显示密码'" @click="visible = !visible"><EyeOff v-if="visible" /><Eye v-else /></button>
        </div>
        <div v-if="error" role="alert" class="auth-error">{{ error }}</div>
        <div v-else-if="accountNotice" role="status" class="auth-error">{{ accountNotice }}</div>
        <button class="pl-primary" :disabled="busy || !name.trim()">
          <LoaderCircle v-if="busy" class="pl-spin" aria-hidden="true" />{{ busy ? (register ? '正在注册…' : '正在登录…') : register ? '注册并进入' : '登录' }}<ArrowRight v-if="!busy" aria-hidden="true" />
        </button>
        <button v-if="!first" class="pl-link" type="button" :disabled="busy" @click="register = !register; password = error = ''; visible = false">{{ register ? '已有账号，返回登录' : '创建本地账号' }}</button>
      </form>
    </div>
  </main>
</template>

<style scoped>
.pl-auth { display:grid; grid-template-columns:1.18fr minmax(340px,1fr); height:100%; overflow:auto; background:var(--bg); color:var(--fg) }
.auth-art { display:flex; flex-direction:column; justify-content:space-between; padding:clamp(30px,5vw,74px); background:linear-gradient(180deg,#21172d77,transparent 45%,#181418ed),url('/cloud.jpg') 60% center/cover; color:#fff7ec }
.auth-art h2 { font:700 clamp(2.4rem,5vw,4.85rem)/1.17 var(--serif); letter-spacing:.055em; margin:0 }
.auth-body { display:grid; place-items:center; padding:36px }
form,.auth-start { width:min(100%,350px) }
.auth-mark { display:none }
h1 { margin:0 0 12px; font-size:2rem }
form p { margin:0 0 32px; color:var(--muted); line-height:1.7 }
label { display:block; margin:20px 0 9px; font-weight:600 }
.auth-input { display:flex; align-items:center; gap:12px; padding:0 12px 0 16px; height:48px; color:var(--muted); background:var(--panel); border:1px solid var(--line); border-radius:12px }
.auth-input:focus-within { border-color:var(--accent) }
.auth-input:has(input:focus-visible) { outline:2px solid var(--accent); outline-offset:2px }
input { flex:1; width:0; color:var(--fg); background:none; border:0; outline:none }
.auth-error { margin-top:14px; color:var(--accent); overflow-wrap:anywhere }
.pl-primary { margin-top:28px; width:100%; height:46px }
.pl-link { margin:20px auto 0; display:flex }
@media(max-width:760px) { .pl-auth { display:block } .auth-art { display:none } .auth-body { min-height:100%; padding:clamp(16px,5vw,24px) } .auth-mark { display:block; margin-bottom:20px } }
</style>
