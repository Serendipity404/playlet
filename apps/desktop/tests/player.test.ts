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

async function html(continuousFeed: boolean) {
  return renderToString(createSSRApp(Player, {
    drama: continuousFeed ? drama : { ...drama, source: 'playlet' },
    chapters,
    index: 1,
    positionMs: 0,
    source: continuousFeed ? source(true) : { ...source(false), id: 'playlet' },
    entries: [],
  }))
}

describe('Player feed layout', () => {
  it('enters portrait feed mode for a continuousFeed source with only minimal controls', async () => {
    const page = await html(true)
    expect(page).toContain('cinema feed')
    expect(page).toContain('第 1 / 2 集')
    expect(page).toContain('退出刷剧模式')
    expect(page).not.toContain('进入刷剧模式')
    expect(page).not.toContain('选集')
    expect(page).not.toContain('弹幕')
    expect(page).not.toContain('投屏')
    expect(page).not.toContain('清晰度')
  })

  it('keeps the standard layout and rail for sources without continuousFeed', async () => {
    const page = await html(false)
    expect(page).not.toContain('cinema feed')
    expect(page).not.toContain('退出刷剧模式')
    expect(page).not.toContain('进入刷剧模式')
    expect(page).toContain('选集')
    expect(page).toContain('投屏')
    expect(page).toContain('播放倍速')
  })
})
