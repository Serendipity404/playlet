import { computed, ref, shallowRef } from 'vue'
import type { Drama, Entry, Mark } from './media'
import { historyByDrama } from './media'
import { call } from './core'
import { message } from './request'

export function preference(entries: Entry[], key: string) {
  const record = entries.find(item => item.kind === 'preference' && item.key === key)
  return record?.kind === 'preference' ? record.value.value : undefined
}

export function marked(entries: Entry[], kind: Mark) {
  return entries.flatMap(item => item.kind === kind ? [item.value.drama] : [])
}

export function useLibrary() {
  const entries = shallowRef<Entry[]>([])
  const history = computed(() => historyByDrama(entries.value))
  const error = ref('')
  const busy = ref(false)
  const loading = ref(false)
  let generation = 0
  async function load() {
    const id = ++generation
    loading.value = true
    error.value = ''
    try {
      const result = await call<{ items: Entry[] }>('library')
      if (id === generation) entries.value = result.items ?? []
    } catch (cause) {
      if (id === generation) error.value = message(cause)
    } finally {
      if (id === generation) loading.value = false
    }
  }
  async function write(item: Entry, remove = false) {
    if (busy.value || loading.value) return
    busy.value = true
    error.value = ''
    const { kind, key, value } = item
    try {
      if (remove) await call('forget', { kind, key })
      else await call('save', { kind, key, value })
      const others = entries.value.filter(entry => entry.kind !== kind || entry.key !== key)
      entries.value = remove ? others : [item, ...others]
    } catch (cause) { error.value = message(cause) }
    finally { busy.value = false }
  }
  const has = (kind: Mark, drama: Drama) => entries.value.some(item => item.kind === kind && item.key === drama.id)
  function mark(kind: Mark, drama: Drama, remove = false) {
    return write({ kind, key: drama.id, value: { drama }, updated: Date.now() }, remove)
  }
  function prefer(key: string, value: unknown) {
    return write({ kind: 'preference', key, value: { value }, updated: Date.now() })
  }
  return { entries, history, load, error, busy, loading, mark, has, prefer }
}
