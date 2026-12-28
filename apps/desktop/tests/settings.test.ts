import { describe, expect, it, vi } from 'vitest'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'
import Settings from '../src/views/Settings.vue'
import type { Entry, User } from '../src/services/media'

vi.mock('../src/services/core', () => ({
  call: vi.fn(),
  channel: 'personal',
  channelLabel: '个人版',
  isFamily: false,
}))

const user: User = { id: 1, name: '用户', disabled: false, admin: false, download: false, sources: ['*'] }
const entries: Entry[] = [
  { kind: 'preference', key: 'quality', updated: 1, value: { value: 720 } },
  { kind: 'preference', key: 'speed', updated: 1, value: { value: 1.5 } },
]

describe('Settings playback preferences', () => {
  it('is available to non-admin users and shows the saved defaults', async () => {
    const page = await renderToString(createSSRApp(Settings, { user, sources: [], entries }))
    expect(page).toContain('播放偏好')
    expect(page).toContain('默认清晰度')
    expect(page).toContain('默认倍速')
    expect(page).toContain('720P')
    expect(page).toContain('1.5×')
  })
})
