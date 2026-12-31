import { computed, ref } from 'vue'
import { getVersion } from '@tauri-apps/api/app'
import { invoke } from '@tauri-apps/api/core'
import { call } from './core'
import { message } from './request'

export const projectUrl = 'https://github.com/Serendipity404/playlet'

interface AppUpdate {
  available: boolean
  version?: string
  releaseUrl?: string
  assetUrl?: string
}

const version = ref('')
const latest = ref<AppUpdate>()
const busy = ref(false)
const error = ref('')
const dismissed = ref(false)
const showNotice = computed(() => latest.value?.available && !dismissed.value)
let started = false

async function check(manual = false) {
  if (busy.value || (!manual && started)) return
  started = true
  busy.value = true
  error.value = ''
  try {
    version.value ||= await getVersion()
    const result = await call<AppUpdate>('checkUpdate', { version: version.value, manual })
    if (latest.value?.version !== result.version) dismissed.value = false
    latest.value = result
  } catch (cause) { error.value = message(cause) }
  finally { busy.value = false }
}

export function openProjectPage(url: string) {
  return invoke<void>('open_project_page', { url })
}

export const appRelease = { version, latest, busy, error, showNotice, check, dismiss: () => { dismissed.value = true } }
