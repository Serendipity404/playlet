import { onScopeDispose, ref, shallowRef } from 'vue'
import { call, cancelRead, CoreError } from './core'

export function message(error: unknown) {
  return error instanceof Error ? error.message : String(error)
}

let sequence = 0

// A late response must never replace a newer page, search or selection.
export function useRequest<T>() {
  const data = shallowRef<T>()
  const loading = ref(false)
  const error = ref('')
  const code = ref('')
  let current = 0
  let readId = ''
  function reset() {
    current++
    if (readId) void cancelRead(readId).catch(() => {})
    readId = ''
    data.value = undefined
    loading.value = false
    error.value = ''
    code.value = ''
  }
  onScopeDispose(reset)
  async function run(action: string, params: Record<string, unknown> = {}) {
    reset()
    const generation = current
    loading.value = true
    if (action === 'catalog' || action === 'categories' || action === 'rankingBoards' || action === 'rankings') {
      readId = `desktop-${++sequence}`
    }
    try {
      const result = await call<T>(action, readId ? { ...params, readId } : params)
      if (generation === current) {
        data.value = result
        return result
      }
    } catch (cause) {
      if (generation === current) {
        error.value = message(cause)
        code.value = cause instanceof CoreError ? cause.code ?? '' : ''
      }
    } finally {
      if (generation === current) {
        readId = ''
        loading.value = false
      }
    }
  }
  return { data, loading, error, errorCode: code, run, reset }
}
