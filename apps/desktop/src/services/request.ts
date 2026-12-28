import { onScopeDispose, ref, shallowRef } from 'vue'
import { call, cancelRead } from './core'

export function message(error: unknown) {
  return error instanceof Error ? error.message : String(error)
}

let sequence = 0

// A late response must never replace a newer page, search or selection.
export function useRequest<T>() {
  const data = shallowRef<T>()
  const loading = ref(false)
  const error = ref('')
  let current = 0
  let readId = ''
  function reset() {
    current++
    if (readId) void cancelRead(readId).catch(() => {})
    readId = ''
    data.value = undefined
    loading.value = false
    error.value = ''
  }
  onScopeDispose(reset)
  async function run(action: string, params: Record<string, unknown> = {}) {
    reset()
    const generation = current
    loading.value = true
    if (action === 'catalog' || action === 'categories') readId = `desktop-${++sequence}`
    try {
      const result = await call<T>(action, readId ? { ...params, readId } : params)
      if (generation === current) return data.value = result
    } catch (cause) {
      if (generation === current) error.value = message(cause)
    } finally {
      if (generation === current) {
        readId = ''
        loading.value = false
      }
    }
  }
  return { data, loading, error, run, reset }
}
