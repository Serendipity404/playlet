<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ArrowRight, Eye, EyeOff, KeyRound, UserRound, LoaderCircle } from 'lucide-vue-next'
import { call, channelLabel, init, isFamily, setSession } from './services/core'
import { adultLock } from './services/adult'
import { message } from './services/request'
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
const user = ref<User>()

async function start() {
  error.value = ''
  try {
    first.value = register.value = !(await init()).hasUsers
    ready.value = true
  } catch (cause) { error.value = message(cause) }
}
onMounted(start)
function resetForm() {
  visible.value = false
  password.value = name.value = error.value = ''
  register.value = false
}
async function submit() {
  if (!name.value.trim() || busy.value) return
  busy.value = true
  error.value = ''
  try {
    const result = await call<{ session: string; user: User }>(register.value ? 'register' : 'login', { name: name.value.trim(), password: password.value })
    setSession(result.session)
    user.value = result.user
    first.value = false
    resetForm()
  } catch (cause) { error.value = message(cause) }
  finally { busy.value = false }
}
async function logout() {
  if (busy.value) return
  busy.value = true
  try {
    // Locking restricted sources before dropping the session keeps the next
    // login on a locked personal build.
    try {
      if (!isFamily && user.value?.admin) await adultLock()
    } finally {
      await call<boolean>('logout')
    }
  } catch (cause) { error.value = message(cause) }
  finally {
    setSession('')
    user.value = undefined
    busy.value = false
  }
}
</script>

<template>
  <Workspace v-if="user" :key="user.id" :user="user" @account="user = $event" @logout="logout" />
  <main v-else class="pl-auth">
    <div class="auth-art">
      <div class="pl-brand"><img src="/mark.svg" alt="" />Playlet</div>
      <div><span class="pl-kicker">PLAYLET ORIGINAL</span><h2>天光之间</h2><p>原创无声短片　·　全 2 集</p></div>
    </div>
    <div class="auth-body">
      <LoadState v-if="!ready" :loading="!error" :error="error" @retry="start" />
      <form v-else @submit.prevent="submit">
        <img src="/mark.svg" alt="Playlet" width="44" />
        <h1>{{ register ? '创建本地账号' : '欢迎回来' }} <span class="pl-tag">{{ channelLabel }}</span></h1>
        <p>{{ first ? '首个账号将成为这台设备的管理员。' : '收藏、追剧和观看进度保存在这台设备上。' }}</p>
        <label for="username">用户名</label>
        <div class="auth-input"><UserRound /><input id="username" v-model="name" required maxlength="32" autocomplete="username" placeholder="输入用户名" /></div>
        <label for="password">密码</label>
        <div class="auth-input"><KeyRound /><input id="password" v-model="password" required minlength="8" maxlength="128" :type="visible ? 'text' : 'password'" :autocomplete="register ? 'new-password' : 'current-password'" placeholder="8 至 128 个字符" />
          <button type="button" class="pl-icon" :aria-label="visible ? '隐藏密码' : '显示密码'" @click="visible = !visible"><EyeOff v-if="visible" /><Eye v-else /></button>
        </div>
        <div v-if="error" role="alert" class="auth-error">{{ error }}</div>
        <button class="pl-primary" :disabled="busy || !name.trim()"><LoaderCircle v-if="busy" class="pl-spin" />{{ register ? '注册并进入' : '登录' }}<ArrowRight /></button>
        <button v-if="!first" class="pl-link" type="button" :disabled="busy" @click="register = !register; password = error = ''; visible = false">{{ register ? '已有账号，返回登录' : '创建本地账号' }}</button>
      </form>
    </div>
  </main>
</template>

<style scoped>
.pl-auth { display:grid; grid-template-columns: 1.2fr minmax(430px, 1fr); height:100%; overflow:auto }
.auth-art { display:flex; flex-direction:column; justify-content:space-between; padding:clamp(36px,5vw,88px); background:linear-gradient(180deg,#21172d52,transparent 45%,#130d1bd4),url('/cloud.jpg') 60% center/cover; color:white }
.auth-art h2 { font:600 clamp(38px,5vw,76px)/1.2 var(--serif); letter-spacing:.12em; margin:16px 0 }
.auth-body { display:grid; place-items:center; padding:36px }
form { width:min(100%,350px) }
h1 { margin:26px 0 10px; font-size:30px }
form p { margin:0 0 32px; color:var(--muted); line-height:1.7 }
label { display:block; margin:20px 0 9px; font-weight:600 }
.auth-input { display:flex; align-items:center; gap:12px; padding:0 12px 0 16px; height:48px; color:var(--muted); background:var(--panel); border:1px solid var(--line); border-radius:12px }
.auth-input:focus-within { border-color:var(--accent) }
input { flex:1; width:0; color:var(--fg); background:none; border:0; outline:none }
.auth-error { margin-top:14px; color:var(--accent); overflow-wrap:anywhere }
.pl-primary { margin-top:28px; width:100%; height:46px }
.pl-link { margin:20px auto 0; display:flex }
@media(max-width:760px) { .pl-auth { display:block } .auth-art { display:none } .auth-body { min-height:100% } }
</style>
