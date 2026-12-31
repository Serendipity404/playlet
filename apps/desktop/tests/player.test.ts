import { describe, expect, it, vi } from 'vitest'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'
import Player from '../src/views/Player.vue'
import type { Source } from '../src/services/media'

vi.mock('../src/services/core', () => ({ call: vi.fn() }))

const drama = { id: 'hongguo:1', source: 'hongguo', sourceId: '1', title: '闪婚', episodes: 2 }
const chapters = [{ id: 'e1', title: '第 1 集' }, { id: 'e2', title: '第 2 集' }]
const source = (continuousFeed: boolean): Source => ({
  id: 'hongguo', name: '红果', available: true, search: true, continuousFeed,
})

async function html(continuousFeed: boolean, local = false) {
  return renderToString(createSSRApp(Player, {
    drama: continuousFeed ? drama : { ...drama, source: 'playlet' },
    chapters: local ? chapters.slice(0, 1) : chapters,
    index: 1,
    positionMs: 0,
    local,
    source: continuousFeed ? source(true) : { ...source(false), id: 'playlet' },
    entries: [],
  }))
}

function expectCommonControls(page: string) {
  expect(page.match(/aria-label="播放进度"/g)).toHaveLength(1)
  expect(page).toContain('aria-label="后退 10 秒"')
  expect(page).toContain('aria-label="快进 10 秒"')
  expect(page).toContain('title="全屏 (F)"')
  expect(page).toContain('title="锁定播放控件"')
  expect(page).not.toContain('解锁播放控件')
}

describe('Player controls', () => {
  it('enters portrait feed mode with the common controls and feed exit', async () => {
    const page = await html(true)
    expectCommonControls(page)
    expect(page).toContain('cinema feed')
    expect(page).toContain('第 1 / 2 集')
    expect(page).toContain('退出刷剧模式')
    expect(page).not.toContain('进入刷剧模式')
    expect(page).not.toContain('选集')
    expect(page).not.toContain('播放设置')
  })

  it('groups standard playback and episode controls with preferences collapsed', async () => {
    const page = await html(false)
    expectCommonControls(page)
    expect(page).not.toContain('cinema feed')
    expect(page).not.toContain('刷剧模式')
    expect(page).toContain('aria-label="播放操作"')
    expect(page).toContain('aria-label="分集"')
    expect(page).toContain('aria-label="观看控制"')
    expect(page).toContain('选集')
    expect(page).toContain('title="播放设置" aria-expanded="false"')
    expect(page).not.toContain('投屏')
    expect(page).not.toContain('播放倍速')
  })

  it('shares transport and lock controls with offline playback and omits episode browsing', async () => {
    const page = await html(false, true)
    expectCommonControls(page)
    expect(page).toContain('离线')
    expect(page).not.toContain('aria-label="分集"')
    expect(page).not.toContain('选集')
  })
})
