<script setup lang="ts">
import { ref } from 'vue'
import { loginFields, sourceAccount, sourceLogin, sourceLogout, type SourceAccount } from '../services/modules'
import type { Source } from '../services/media'
import { message } from '../services/request'

const props = defineProps<{ source: Source }>()
const dialog = ref<HTMLDialogElement>()
const account = ref<SourceAccount>()
const form = ref<Record<string, string>>({})
const busy = ref(false)
const error = ref('')

async function request(action: 'status' | 'login' | 'logout') {
  if (busy.value) return
  busy.value = true
  error.value = ''
  const id = props.source.id
  try {
    if (action === 'login') await sourceLogin(id, { ...form.value })
    if (action === 'logout') await sourceLogout(id)
    account.value = await sourceAccount(id)
  } catch (cause) { error.value = message(cause) }
  finally {
    form.value = {}
    busy.value = false
  }
}
function open() {
  account.value = undefined
  dialog.value?.showModal()
  void request('status')
}
</script>

<template>
  <button class="pl-link" :disabled="busy" @click="open">站源账号</button>
  <dialog ref="dialog" :aria-label="`${source.name}站源账号`" @close="form = {}">
    <h2>{{ source.name }} · 站源账号</h2>
    <p v-if="account">{{ account.label || (account.loggedIn ? '已登录' : '未登录') }}</p>
    <p v-if="account?.message">{{ account.message }}</p>
    <p v-if="error" role="alert" class="pl-warning">{{ error }}</p>
    <form v-if="account && !account.loggedIn" @submit.prevent="request('login')">
      <p>登录信息将提交给该站源，请确认你信任它。</p>
      <img v-if="account.image?.startsWith('data:image/')" :src="account.image" alt="验证码" />
      <label v-for="field in loginFields(account)" :key="field.key">{{ field.label }}
        <input v-model="form[field.key]" :type="field.type === 'password' ? 'password' : 'text'" :placeholder="field.placeholder" :required="field.required" autocomplete="off" />
      </label>
      <button class="pl-primary" :disabled="busy">登录站源</button>
    </form>
    <footer>
      <button v-if="account?.loggedIn" class="pl-secondary" :disabled="busy" @click="request('logout')">退出站源</button>
      <button class="pl-link" :disabled="busy" @click="request('status')">刷新</button>
      <button class="pl-secondary" @click="dialog?.close()">关闭</button>
    </footer>
  </dialog>
</template>

<style scoped>
dialog { width:min(420px,90vw); color:inherit; background:var(--bg); border:0; border-radius:18px; padding:24px; overflow-wrap:anywhere }
dialog::backdrop { background:#151316aa }
form,label { display:grid; gap:10px }
input { background:var(--panel); color:inherit; border:1px solid var(--line); border-radius:9px; padding:10px }
footer { display:flex; justify-content:flex-end; gap:12px; margin-top:16px }
img { max-width:100% }
</style>
