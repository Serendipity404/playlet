import { beforeEach, expect, it, vi } from 'vitest'
import { call } from '../src/services/core'
import {
  addRepository, exportModuleZip, installModules, installedModules, listRepositories, moduleOrigin,
  moduleRequest, moduleStore, planModules, prepareModule, prepareModuleZip, refreshCatalog, removeRepository,
  setModuleEnabled, setRepositoryEnabled, uninstallModule, visibleModules,
  addSource, customSources, removeSource, loginFields, sourceAccount, sourceLogin, sourceLogout, type ModuleInfo,
} from '../src/services/modules'

vi.mock('../src/services/core', () => ({ call: vi.fn() }))
const request = vi.mocked(call)
const existing: ModuleInfo = {
  id: 'studio', name: '放映站', version: '1.0.9', origin: 'official',
  installed: true, installedVersion: '1.0.9',
}
const update: ModuleInfo = { ...existing, version: '1.0.10', updateAvailable: true }
const fresh: ModuleInfo = { id: 'new', name: '新站', version: '1.0.0', adult: true, installed: false }

beforeEach(() => { request.mockReset() })

it('loads the module store with optional refresh and repository scoping', async () => {
  request.mockResolvedValueOnce({ items: [], repositories: [], warnings: ['一个仓库失败'] })
  expect(await moduleStore()).toEqual({ items: [], repositories: [], warnings: ['一个仓库失败'] })
  expect(request).toHaveBeenLastCalledWith('moduleStore', {})
  request.mockResolvedValueOnce({ items: [], repositories: [] })
  await moduleStore(true)
  expect(request).toHaveBeenLastCalledWith('moduleStore', { refresh: true })
  request.mockResolvedValueOnce({ items: [], repositories: [] })
  await refreshCatalog()
  expect(request).toHaveBeenLastCalledWith('refreshCatalog', {})
  request.mockResolvedValueOnce({ items: [], repositories: [] })
  await refreshCatalog('repo-1')
  expect(request).toHaveBeenLastCalledWith('refreshCatalog', { repositoryId: 'repo-1' })
})

it('addresses catalog previews by source and repository', async () => {
  expect(moduleRequest(existing)).toEqual({ source: 'studio' })
  expect(moduleRequest({ ...existing, repositoryId: 'repo-1' })).toEqual({ source: 'studio', repositoryId: 'repo-1' })
  request.mockResolvedValueOnce({ ...existing, token: 'ticket' })
  await prepareModule({ ...existing, repositoryId: 'repo-1' })
  expect(request).toHaveBeenLastCalledWith('prepareModule', { source: 'studio', repositoryId: 'repo-1' })
  request.mockResolvedValueOnce({ ...fresh, origin: 'zip', token: 'zip-ticket' })
  await prepareModuleZip('UEs=')
  expect(request).toHaveBeenLastCalledWith('prepareModule', { zip: 'UEs=' })
})

it('toggles, uninstalls and exports modules and manages repositories', async () => {
  request.mockResolvedValueOnce({ source: 'studio', enabled: false, modules: [], sources: [] })
  await setModuleEnabled(existing, false)
  expect(request).toHaveBeenLastCalledWith('disableModule', { source: 'studio' })
  request.mockResolvedValueOnce({ source: 'studio', enabled: true, modules: [], sources: [] })
  await setModuleEnabled(existing, true)
  expect(request).toHaveBeenLastCalledWith('enableModule', { source: 'studio' })
  request.mockResolvedValueOnce(true)
  await uninstallModule('studio')
  expect(request).toHaveBeenLastCalledWith('uninstallModule', { source: 'studio' })

  request.mockResolvedValueOnce({ items: [] })
  await listRepositories()
  expect(request).toHaveBeenLastCalledWith('moduleRepositories')
  request.mockResolvedValueOnce({ items: [], repository: { id: 'repo-1', name: '我的仓库', url: 'https://example.org/index.json', enabled: true } })
  await addRepository('我的仓库', 'https://example.org/index.json')
  expect(request).toHaveBeenLastCalledWith('addModuleRepository', { name: '我的仓库', url: 'https://example.org/index.json' })
  const repo = { id: 'repo-1', name: '我的仓库', url: 'https://example.org/index.json', enabled: true }
  request.mockResolvedValueOnce({ items: [] })
  await setRepositoryEnabled(repo, false)
  expect(request).toHaveBeenLastCalledWith('setModuleRepositoryEnabled', { source: 'repo-1', enabled: false })
  request.mockResolvedValueOnce({ items: [] })
  await removeRepository(repo.id)
  expect(request).toHaveBeenLastCalledWith('removeModuleRepository', { source: 'repo-1' })

  request.mockResolvedValueOnce({ source: 'studio', name: '放映站', version: '1.0.9', filename: 'studio-1.0.9.zip', zip: 'UEs=' })
  const exported = await exportModuleZip(existing)
  expect(request).toHaveBeenLastCalledWith('exportModule', { source: 'studio' })
  expect(exported.filename).toBe('studio-1.0.9.zip')
})

it('labels module origins from the new store fields', () => {
  expect(moduleOrigin({ ...existing, origin: 'custom', repositoryName: '我的仓库' })).toBe('我的仓库')
  expect(moduleOrigin({ ...existing, origin: 'official' })).toBe('官方')
  expect(moduleOrigin({ ...existing, origin: 'bundled' })).toBe('内置')
  expect(moduleOrigin({ ...existing, origin: 'zip' })).toBe('本地 ZIP')
  expect(moduleOrigin({ ...existing, origin: 'mystery' })).toBeUndefined()
  expect(moduleOrigin({ ...existing, origin: undefined })).toBeUndefined()
})

it('hides adult modules in family builds and derives installed modules from store rows', () => {
  expect(visibleModules([existing, fresh], true)).toEqual([existing])
  expect(visibleModules([existing, fresh], false)).toEqual([existing, fresh])
  expect(visibleModules(undefined, false)).toEqual([])
  expect(installedModules([existing, fresh], false)).toEqual([existing])
})

it('plans installs, updates and skips from catalog flags and versions', () => {
  const plan = planModules([
    { id: 'fresh', name: '新站', version: '1.0.0' },
    existing,
    update,
    { ...existing, id: 'downgrade', version: '1.0.8', updateAvailable: false },
    { ...existing, id: 'flagged', version: '1.0.9', updateAvailable: true },
    { ...existing, id: 'missing-version', installed: true, installedVersion: undefined },
  ])
  expect(plan.map(item => item.status)).toEqual(['install', 'skip', 'update', 'skip', 'update', 'skip'])
  expect(plan[1].current).toBe('1.0.9')
})

it('does not reinstall, downgrade or replace an unknown version', async () => {
  for (const version of ['1.0.9', '1.0.8', '1.1.0-beta', '']) {
    const plan = planModules([{ ...existing, version, updateAvailable: false }])
    expect(await installModules(plan, vi.fn())).toMatchObject({ skipped: 1, failed: [] })
  }
  expect(request).not.toHaveBeenCalled()
})

it('reports a download timeout and still updates and installs the following modules', async () => {
  const same: ModuleInfo = { id: 'same', name: '保留站', version: '1.0.0', installed: true, installedVersion: '1.0.0' }
  const broken: ModuleInfo = { id: 'broken', name: '故障站', version: '1.0.0', installed: false }
  const plan = planModules([same, broken, { ...update, repositoryId: 'repo-official' }, fresh])
  request.mockRejectedValueOnce(new Error('下载超时'))
    .mockResolvedValueOnce({ ...update, repositoryId: 'repo-official', token: 'update' }).mockResolvedValueOnce({ source: 'studio', modules: [], sources: [] })
    .mockResolvedValueOnce({ ...fresh, token: 'new' }).mockResolvedValueOnce({ source: 'new', modules: [], sources: [] })
  const progress = vi.fn()
  expect(await installModules(plan, progress)).toEqual({
    installed: 1, updated: 1, enabled: 0, skipped: 1, completed: ['放映站 · 已更新', '新站 · 已安装并启用'],
    failed: [{ key: '/broken', text: '故障站（下载超时）' }],
  })
  expect(progress).toHaveBeenCalledTimes(3)
  expect(request.mock.calls).toEqual([
    ['prepareModule', { source: 'broken' }],
    ['prepareModule', { source: 'studio', repositoryId: 'repo-official' }],
    ['installModule', { token: 'update' }],
    ['prepareModule', { source: 'new' }],
    ['installModule', { token: 'new' }],
  ])
})

it('enables an existing restricted module without downloading it again', async () => {
  const item = { ...existing, disabled: true, adult: true, repositoryId: 'official-adult' }
  request.mockResolvedValueOnce({ enabled: true })
  const result = await installModules(planModules([item]), vi.fn())
  expect(result).toMatchObject({ updated: 0, enabled: 1, failed: [] })
  expect(request.mock.calls).toEqual([
    ['enableModule', { source: item.id, repositoryId: 'official-adult', version: '1.0.9', adult: true }],
  ])
})

it('rejects a preview that no longer matches the confirmation, or lacks a token', async () => {
  const changes: Partial<ModuleInfo & { token: string }>[] = [
    { id: 'other' }, { version: '1.0.1' }, { adult: false }, { token: '' },
    { repositoryId: 'other' }, { capabilities: ['resolve'] }, { hosts: ['example.org'] },
  ]
  for (const change of changes) {
    request.mockResolvedValueOnce({ ...fresh, token: 'ticket', ...change })
    const result = await installModules(planModules([fresh]), vi.fn())
    expect(result.failed).toHaveLength(1)
    expect(result.installed).toBe(0)
  }
  expect(request.mock.calls.map(([action]) => action)).toEqual(changes.map(() => 'prepareModule'))
})

it('limits the family catalog to public official modules', () => {
  expect(visibleModules([
    existing, { ...existing, origin: 'zip' }, { ...existing, origin: 'custom' },
    { ...existing, repositoryId: 'official-adult' }, { ...existing, adult: true },
  ], true)).toEqual([existing])
})

it('manages MacCMS endpoints with the native source identifiers', async () => {
  const row = { id: 'mac-123', name: '测试', endpoint: 'https://example.org/api.php/provide/vod/' }
  request.mockResolvedValueOnce(null).mockResolvedValueOnce(row).mockResolvedValueOnce([row]).mockResolvedValueOnce(true)
  expect(await customSources()).toEqual([])
  expect(await addSource(row.name, row.endpoint)).toEqual(row)
  expect(await customSources()).toEqual([row])
  expect(await removeSource(row.id)).toBe(true)
  expect(request.mock.calls).toEqual([
    ['customSources', {}], ['addSource', { name: row.name, endpoint: row.endpoint }],
    ['customSources', {}], ['removeSource', { id: row.id }],
  ])
})

it('keeps module credentials nested in the source login form', async () => {
  const form = { account: 'test', password: 'example', session: 'field' }
  const source = 'studio'
  request.mockResolvedValueOnce({ loggedIn: false }).mockResolvedValueOnce({ loggedIn: true }).mockResolvedValueOnce({ loggedIn: false })
  expect((await sourceAccount(source)).loggedIn).toBe(false)
  expect((await sourceLogin(source, form)).loggedIn).toBe(true)
  expect((await sourceLogout(source)).loggedIn).toBe(false)
  expect(request.mock.calls).toEqual([
    ['sourceAccount', { source }], ['sourceLogin', { source, form }], ['sourceLogout', { source }],
  ])
})

it('maps account keys and bundled field names while excluding hidden fields', () => {
  const fields = loginFields({ loggedIn: false, fields: [
    { key: 'email', label: 'Email' }, { name: 'password', type: 'password', label: '密码' },
    { name: 'track', label: 'Track', type: 'hidden' },
  ] })
  expect(fields.map(field => field.key)).toEqual(['email', 'password'])
})
