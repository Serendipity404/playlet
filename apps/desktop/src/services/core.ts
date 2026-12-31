import { invoke } from '@tauri-apps/api/core'
import type { Drama } from './media'

type CoreResponse<T> = { ok: true; data: T } | { ok: false; error: string; code?: string }

export class CoreError extends Error {
  constructor(message: string, readonly code?: string) {
    super(message)
    this.name = 'CoreError'
  }
}

export type Channel = 'family' | 'personal'
export interface InitializeResult {
  version: string
  hasUsers: boolean
  channel: Channel
  adult?: { channel: Channel; family: boolean; configured: boolean; unlocked: boolean }
}

// The edition is fixed at build time so a family build can never talk to the
// personal feature set, even when the backend would allow it.
export const channel: Channel = import.meta.env.VITE_PLAYLET_CHANNEL === 'family' ? 'family' : 'personal'
export const isFamily = channel === 'family'
export const channelLabel = isFamily ? '家庭版' : '个人版'

let session = ''
const covers = new Map<string, string>()
const coverReads = new Map<string, Promise<string>>()
let coverSize = 0
const coverBudget = 6 * 1024 * 1024
const coverChanges = new Set([
  'logout', 'updateUser', 'adultSetup', 'adultUnlock', 'adultLock',
  'addSource', 'removeSource', 'installModule', 'uninstallModule', 'enableModule',
  'disableModule', 'restoreBundledModules', 'sourceLogin', 'sourceLogout',
  'sourceSessionSave', 'sourceSessionClear', 'saveProxy', 'deleteProxy',
  'setDefaultProxy', 'setSourceProxy', 'clearCache',
])

function clearCovers() {
  covers.clear()
  coverReads.clear()
  coverSize = 0
}

export function setSession(token: string) {
  if (token !== session) clearCovers()
  session = token
}

export function cover(drama: Drama, refreshHistory: boolean) {
  const key = JSON.stringify([drama.source, drama.id, drama.cover])
  const cached = covers.get(key)
  if (cached) {
    covers.delete(key)
    covers.set(key, cached)
    return Promise.resolve(cached)
  }
  const pendingKey = refreshHistory ? `${key}:history` : key
  const active = coverReads.get(pendingKey)
  if (active) return active
  const pending = call<{ bytes: string; contentType?: string }>('cover', { drama, refreshHistory })
    .then(({ bytes, contentType }) => {
      if (!bytes) return ''
      const fallback = bytes.startsWith('iVBOR') ? 'image/png' : bytes.startsWith('UklGR') ? 'image/webp' : bytes.startsWith('R0lG') ? 'image/gif' : 'image/jpeg'
      const url = `data:${contentType || fallback};base64,${bytes}`
      if (coverReads.get(pendingKey) === pending && url.length <= coverBudget) {
        coverSize += url.length - (covers.get(key)?.length ?? 0)
        covers.delete(key)
        covers.set(key, url)
        for (const [oldest, oldUrl] of covers) {
          if (coverSize <= coverBudget && covers.size <= 64) break
          covers.delete(oldest)
          coverSize -= oldUrl.length
        }
      }
      return url
    })
    .finally(() => {
      if (coverReads.get(pendingKey) === pending) coverReads.delete(pendingKey)
    })
  coverReads.set(pendingKey, pending)
  return pending
}

export function sessionToken() {
  return session
}

export async function call<T = any>(action: string, params: Record<string, unknown> = {}): Promise<T> {
  const invalidateCovers = coverChanges.has(action)
  if (invalidateCovers) clearCovers()
  const response = await invoke<CoreResponse<T>>('core_request', {
    request: { ...params, action, session },
  }).catch((cause: unknown) => {
    throw cause instanceof Error ? cause : new Error(String(cause))
  }).finally(() => {
    if (invalidateCovers) clearCovers()
  })
  if (!response.ok) {
    if (response.code) throw new CoreError(response.error, response.code)
    throw new Error(response.error)
  }
  return response.data
}

export async function init() {
  const result = await call<InitializeResult>('initialize', { family: isFamily })
  if (result.channel !== channel) throw new Error(`应用与本地核心版本不匹配，请安装${channelLabel}核心`)
  return result
}

export function cancelRead(readId: string) {
  return call<{ cancelled: boolean }>('cancelRead', { readId })
}
