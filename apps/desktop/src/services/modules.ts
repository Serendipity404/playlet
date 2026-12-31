import { call } from './core'
import { message } from './request'

export interface ModuleInfo {
  id: string
  name: string
  version: string
  description?: string
  adult?: boolean
  enabled?: boolean
  continuousFeed?: boolean
  capabilities?: string[]
  origin?: string
  repositoryId?: string
  repositoryName?: string
  updateAvailable?: boolean
  installed?: boolean
  installedVersion?: string
  disabled?: boolean
  sha256?: string
  manifestSha256?: string
  hosts?: string[]
  error?: string
}
export interface ModuleStore {
  items: ModuleInfo[]
  repositories: RepositoryInfo[]
  warnings?: string[]
}
export interface RepositoryInfo {
  id: string
  name: string
  url: string
  enabled: boolean
  official?: boolean
  installedCount?: number
}
export interface ExportModule {
  source: string
  name: string
  version: string
  filename: string
  zip: string
}
export interface ModulePreview extends ModuleInfo {
  token: string
  changelog?: string
  previous?: string
}
export type BatchStatus = 'install' | 'update' | 'enable' | 'skip'

export function batchKey(item: ModuleInfo) {
  return `${item.repositoryId ?? ''}/${item.id}`
}

export function moduleStore(refresh = false) {
  return call<ModuleStore>('moduleStore', refresh ? { refresh: true } : {})
}

export function refreshCatalog(repositoryId?: string) {
  return call<ModuleStore>('refreshCatalog', repositoryId ? { repositoryId } : {})
}

export function setModuleEnabled(item: ModuleInfo, enabled: boolean) {
  return call<{ source: string; enabled: boolean; modules: ModuleInfo[]; sources: unknown[] }>(
    enabled ? 'enableModule' : 'disableModule',
    { source: item.id },
  )
}

export function uninstallModule(source: string) {
  return call<boolean>('uninstallModule', { source })
}

export function restoreBundledModules() {
  return call<{ modules: ModuleInfo[]; sources: unknown[] }>('restoreBundledModules')
}

export function listRepositories() {
  return call<{ items: RepositoryInfo[] }>('moduleRepositories')
}

export function addRepository(name: string, url: string) {
  return call<{ items: RepositoryInfo[]; repository: RepositoryInfo }>('addModuleRepository', { name, url })
}

export function removeRepository(id: string) {
  return call<{ items: RepositoryInfo[] }>('removeModuleRepository', { source: id })
}

export function setRepositoryEnabled(item: RepositoryInfo, enabled: boolean) {
  return call<{ items: RepositoryInfo[] }>('setModuleRepositoryEnabled', { source: item.id, enabled })
}

export function exportModuleZip(item: ModuleInfo) {
  return call<ExportModule>('exportModule', { source: item.id })
}

export function moduleOrigin(item: ModuleInfo) {
  const origin = item.origin
  if (origin === 'bundled') return '内置'
  if (origin === 'official') return '官方'
  if (origin === 'custom') return item.repositoryName || '自定义'
  if (origin === 'zip') return '本地 ZIP'
  return undefined
}

// The backend filters adult modules per channel, but the UI filters again so a
// family build can never render a restricted row from stale state.
export function visibleModules(items: ModuleInfo[] | undefined, family: boolean) {
  if (!items) return []
  return family ? items.filter(isPublicOfficial) : items
}

export function isPublicOfficial(item: ModuleInfo) {
  return !item.adult && item.origin === 'official' && (!item.repositoryId || item.repositoryId === 'official')
}

export function installedModules(items: ModuleInfo[] | undefined, family: boolean) {
  return visibleModules(items, family).filter(item => item.installed || item.installedVersion)
}

export function saveExport(data: ExportModule) {
  const binary = atob(data.zip)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
  const url = URL.createObjectURL(new Blob([bytes], { type: 'application/zip' }))
  const link = document.createElement('a')
  link.href = url
  link.download = data.filename || `${data.source}-${data.version}.zip`
  link.click()
  URL.revokeObjectURL(url)
}

export function moduleRequest(item: ModuleInfo) {
  const params: Record<string, unknown> = { source: item.id }
  if (item.repositoryId) params.repositoryId = item.repositoryId
  return params
}

export function prepareModule(item: ModuleInfo) {
  return call<ModulePreview>('prepareModule', moduleRequest(item))
}

export function prepareModuleZip(zip: string) {
  return call<ModulePreview>('prepareModule', { zip })
}

export function installModule(token: string) {
  return call<{ source: string; modules: ModuleInfo[]; sources: unknown[] }>('installModule', { token })
}

function isNewer(candidate: string, current: string) {
  const triple = /^\d+\.\d+\.\d+$/
  if (!triple.test(candidate) || !triple.test(current)) return false
  const next = candidate.split('.').map(Number), now = current.split('.').map(Number)
  for (let i = 0; i < 3; i++) if (next[i] !== now[i]) return next[i] > now[i]
  return false
}

export function planModules(items: ModuleInfo[]) {
  return items.map(item => {
    const installed = item.installed === true || !!item.installedVersion
    const current = item.installedVersion
    const updateAvailable = item.updateAvailable === true ||
      (installed && !!current && isNewer(item.version, current))
    const enable = installed && item.disabled === true
    const status: BatchStatus = !installed ? 'install' : updateAvailable ? 'update' : enable ? 'enable' : 'skip'
    return { ...item, current, status, enable }
  })
}

export async function installModules(plan: ReturnType<typeof planModules>, progress: (text: string) => void) {
  const pending = plan.filter((item): item is typeof item & { status: Exclude<BatchStatus, 'skip'> } => item.status !== 'skip')
  const result = { installed: 0, updated: 0, enabled: 0, skipped: plan.length - pending.length, completed: [] as string[], failed: [] as { key: string; text: string }[] }
  for (const [i, item] of pending.entries()) {
    progress(`正在处理 ${item.name || item.id}（${i + 1}/${pending.length}）…`)
    try {
      if (item.status === 'install' || item.status === 'update') {
        const preview = await prepareModule(item)
        if (batchKey(preview) !== batchKey(item) || preview.version !== item.version || !!preview.adult !== !!item.adult ||
          (item.sha256 && preview.sha256 !== item.sha256) || (item.manifestSha256 && preview.manifestSha256 !== item.manifestSha256) ||
          !samePermissions(item.hosts, preview.hosts) || !samePermissions(item.capabilities, preview.capabilities)) {
          throw new Error('模块信息已变化，请刷新索引后重新确认')
        }
        if (!preview.token) throw new Error('模块预览缺少安装令牌')
        await installModule(preview.token)
        if (item.status === 'update') result.updated++
        else result.installed++
      }
      if (item.enable) {
        await call('enableModule', {
          ...moduleRequest(item), adult: !!item.adult,
          version: item.status === 'update' ? item.version : item.current,
        })
        result.enabled++
      }
      const actions = { install: '已安装并启用', update: item.enable ? '已更新并启用' : '已更新', enable: '已启用' }
      result.completed.push(`${item.name || item.id} · ${actions[item.status]}`)
    } catch (cause) {
      result.failed.push({ key: batchKey(item), text: `${item.name || item.id}（${message(cause)}）` })
    }
  }
  return result
}

function samePermissions(expected: string[] = [], actual: string[] = []) {
  return JSON.stringify([...expected].sort()) === JSON.stringify([...actual].sort())
}

export interface CustomSource { id: string; name: string; endpoint: string }

export async function customSources() {
  return await call<CustomSource[] | null>('customSources', {}) ?? []
}

export function addSource(name: string, endpoint: string) {
  return call<CustomSource>('addSource', { name, endpoint })
}

export function removeSource(id: string) {
  return call<boolean>('removeSource', { id })
}

export interface SourceAccount {
  loggedIn: boolean
  label?: string
  message?: string
  fields?: { key?: string; name?: string; label: string; type?: string; placeholder?: string; required?: boolean }[]
  image?: string
}

export function loginFields(account: SourceAccount) {
  return (account.fields ?? []).flatMap(field => {
    const key = field.key || field.name
    return key && field.type !== 'hidden' ? [{ ...field, key }] : []
  })
}

export function sourceAccount(source: string) {
  return call<SourceAccount>('sourceAccount', { source })
}

export function sourceLogin(source: string, form: Record<string, string>) {
  return call<SourceAccount>('sourceLogin', { source, form })
}

export function sourceLogout(source: string) {
  return call<SourceAccount>('sourceLogout', { source })
}
