// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { ApiError, type Api, type SubtitleItem, type SubtitleOverview } from '../lib/api'
import { keepView } from '../lib/viewstate'
import { words } from '../lib/words'
import { Subtitles, viewFrom, type SubtitlesStart } from './Subtitles'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

beforeAll(() => {
  class RO {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  const g = globalThis as unknown as Record<string, unknown>
  g.ResizeObserver = g.ResizeObserver ?? RO
  const w = window as unknown as Record<string, unknown>
  w.matchMedia = w.matchMedia ?? ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
  vi.spyOn(console, 'error').mockImplementation(() => undefined)
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
  window.history.replaceState(null, '')
})

const item = (more: Partial<SubtitleItem>): SubtitleItem => ({
  itemId: 'i', kind: 'episode', title: 'The Quiet Harbour', titleId: 't-series', year: 2020, season: 1, episode: 1, airedAt: null, language: 'de',
  languageName: 'German', status: 'waiting', failures: 0, nextAt: null, removable: false, preview: false, asked: false, ...more,
})

const OVERVIEW: SubtitleOverview = {
  source: 'a source', enabled: true, configured: true, languages: [{ tag: 'de', name: 'German', has: 1, total: 2 }, { tag: 'en', name: 'English', has: 1, total: 2 }],
  from: { scope: 'platform', setting: 'x' }, budget: { daily: 10, used: 1, left: 9, manual: 0, accountLeft: 5 },
  settings: { auto: true, allowMachineTranslated: false, revision: 1 }, counts: { attention: 2, notfound: 1, waiting: 2, way: 1, has: 3 },
}

const ROWS: SubtitleItem[] = [
  item({ itemId: 'e1', episode: 1 }),
  item({ itemId: 'e2', episode: 2 }),
  item({ itemId: 'm1', kind: 'movie', title: 'Amber Coast', titleId: 'm-1', season: 0, episode: 0 }),
  item({ itemId: 'm2', kind: 'movie', title: 'Open Dune', titleId: '', season: 0, episode: 0 }),
  item({ itemId: 'x1', title: 'No Id Series', titleId: '', episode: 1 }),
]

function stub(rows: SubtitleItem[] = ROWS) {
  const subtitles = vi.fn(async (..._a: unknown[]) => rows)
  const subtitleSearch = vi.fn(() => new Promise<never>(() => undefined))
  const api = { subtitleOverview: async () => OVERVIEW, subtitles, subtitleSearch } as unknown as Api
  return { api, subtitles, subtitleSearch }
}

async function draw(api: Api, start?: SubtitlesStart) {
  host = document.createElement('div')
  host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
  document.body.append(host)
  root = createRoot(host.querySelector('.acq__main')!)
  await act(async () => root!.render(<Subtitles api={api} admin tick={0} start={start} />))
  await act(async () => void (await new Promise((r) => setTimeout(r, 20))))
  return host
}

/** A place a history entry holds, as the console writes it when a title's page is opened from the view. */
const keep = (state: Record<string, unknown>, shown = 0) =>
  window.history.replaceState({ acquireView: { view: 'subtitles', state, shown, top: 0, opened: '' } }, '')

const selected = () => host!.querySelector('[role="tab"][aria-selected="true"]')!.textContent!.replace(/[\d,]+$/, '').trim()
const search = () => host!.querySelector<HTMLInputElement>('input[placeholder]')!
const language = () => host!.querySelector<HTMLSelectElement>('select')!
const rowsShown = () => host!.querySelectorAll('tbody tr[data-kind="row"]').length
const hrefs = () => [...host!.querySelectorAll('tbody a')].map((a) => a.getAttribute('href')!)

describe('the title’s name in the subtitles view', () => {
  test('a series’ group line and a movie’s row open the title’s page, and only they', async () => {
    await draw(stub().api)
    expect(hrefs().map((h) => h.slice(h.indexOf('#')))).toEqual(['#/library/t-series', '#/library/m-1'])
    const links = [...host!.querySelectorAll('tbody a')]
    expect(links[0].closest('tr')!.getAttribute('data-kind')).toBe('group')
    expect(links[0].textContent).toBe('The Quiet Harbour S01')
    expect(links[1].textContent).toBe('Amber Coast')
  })

  test('a title without an id stays plain text: no link on its group line or its row', async () => {
    await draw(stub().api)
    expect(host!.textContent).toContain('Open Dune')
    expect(host!.textContent).toContain('No Id Series S01')
    expect(hrefs().some((h) => /No%20Id|Open/.test(h))).toBe(false)
    expect(hrefs()).toHaveLength(2)
  })
})

describe('the view’s state from a history entry', () => {
  test('is the default where nothing was kept or what was kept is wrong', () => {
    expect(viewFrom(undefined)).toEqual({ tab: 'attention', language: '', q: '', sort: null })
    expect(viewFrom({ tab: 'nonsense', language: 5, q: {} })).toEqual({ tab: 'attention', language: '', q: '', sort: null })
    expect(viewFrom({ tab: 'has', language: 'de', q: 'ha' })).toEqual({ tab: 'has', language: 'de', q: 'ha', sort: null })
  })

  test('keeps a sort of a column the table has and a direction of the two, and drops any other', () => {
    expect(viewFrom({ sort: { columnId: 'aired', direction: 'ascending' } }).sort).toEqual({ columnId: 'aired', direction: 'ascending' })
    expect(viewFrom({ sort: { columnId: 'state', direction: 'descending' } }).sort).toEqual({ columnId: 'state', direction: 'descending' })
    expect(viewFrom({ sort: { columnId: 'nonsense', direction: 'ascending' } }).sort).toBeNull()
    expect(viewFrom({ sort: { columnId: 'aired', direction: 'sideways' } }).sort).toBeNull()
    expect(viewFrom({ sort: { columnId: 5, direction: 'ascending' } }).sort).toBeNull()
    expect(viewFrom({ sort: 'aired' }).sort).toBeNull()
    expect(viewFrom({ sort: null }).sort).toBeNull()
  })
})

describe('the sort on the way back', () => {
  const AIRED: SubtitleItem[] = [
    item({ itemId: 'a1', episode: 1, airedAt: '2020-01-01T00:00:00Z' }),
    item({ itemId: 'a2', episode: 2, airedAt: '2021-01-01T00:00:00Z' }),
    item({ itemId: 'a3', episode: 3, airedAt: '2019-01-01T00:00:00Z' }),
  ]
  const order = () => [...host!.querySelectorAll('tbody tr[data-kind="row"]')].map((r) => /S01E0\d/.exec(r.textContent!)![0])
  const sorted = () => host!.querySelector('thead th[aria-sort="ascending"], thead th[aria-sort="descending"]')

  test('a kept sort is the table’s sort: the header carries it and the rows are in its order', async () => {
    keep({ tab: 'attention', language: '', q: '', sort: { columnId: 'aired', direction: 'ascending' } })
    await draw(stub(AIRED).api)
    expect(sorted()!.getAttribute('aria-sort')).toBe('ascending')
    expect(sorted()!.textContent).toContain('aired')
    expect(order()).toEqual(['S01E03', 'S01E01', 'S01E02'])
  })

  test('a kept sort with an unknown column or direction is dropped', async () => {
    keep({ tab: 'attention', language: '', q: '', sort: { columnId: 'nonsense', direction: 'ascending' } })
    await draw(stub(AIRED).api)
    expect(sorted()).toBeNull()
    expect(order()).toEqual(['S01E01', 'S01E02', 'S01E03'])
    act(() => root!.unmount())
    host!.remove()
    keep({ tab: 'attention', language: '', q: '', sort: { columnId: 'aired', direction: 'sideways' } })
    await draw(stub(AIRED).api)
    expect(sorted()).toBeNull()
    expect(order()).toEqual(['S01E01', 'S01E02', 'S01E03'])
  })

  test('a fresh opening has today’s order, no sort', async () => {
    await draw(stub(AIRED).api)
    expect(sorted()).toBeNull()
    expect(order()).toEqual(['S01E01', 'S01E02', 'S01E03'])
  })
})

describe('coming back from a title’s page', () => {
  test('a fresh opening starts at the start: the first tab, no search, no language', async () => {
    const s = stub()
    await draw(s.api)
    expect(selected()).toBe('failed')
    expect(search().value).toBe('')
    expect(language().value).toBe('')
    expect(s.subtitles).toHaveBeenCalledWith('attention', '', '', 5000)
  })

  test('the view as it was left is kept: tab, search and language, and asked of the server again', async () => {
    const first = stub()
    await draw(first.api)
    const tab = [...host!.querySelectorAll<HTMLElement>('[role="tab"]')].find((t) => /with subtitles/.test(t.textContent!))!
    await act(async () => void tab.click())
    const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!
    await act(async () => {
      set.call(search(), 'harbour')
      search().dispatchEvent(new Event('input', { bubbles: true }))
    })
    const pickLang = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')!.set!
    await act(async () => {
      pickLang.call(language(), 'en')
      language().dispatchEvent(new Event('change', { bubbles: true }))
    })
    window.history.replaceState({}, '')
    act(() => keepView('#/library/t-series'))
    expect(window.history.state.acquireView.view).toBe('subtitles')
    expect(window.history.state.acquireView.state).toEqual({ tab: 'has', language: 'en', q: 'harbour', sort: null })
    act(() => root!.unmount())
    host!.remove()
    const back = stub()
    await draw(back.api)
    expect(selected()).toBe('with subtitles')
    expect(search().value).toBe('harbour')
    expect(language().value).toBe('en')
    expect(back.subtitles.mock.calls[0]).toEqual(['has', 'en', '', 5000])
    expect(back.subtitles.mock.calls.some((c) => c[0] === 'attention')).toBe(false)
  })

  test('the rows that were shown are there without a press, and a fresh opening draws a page', async () => {
    // 150 rows: more than a page (100) and than the rows kept (130), so the count is not what the test is about
    const many = Array.from({ length: 150 }, (_, i) => item({ itemId: `m${i}`, kind: 'movie', title: `Movie ${i}`, titleId: `m-${i}`, season: 0, episode: 0 }))
    await draw(stub(many).api)
    expect(rowsShown()).toBe(100)
    act(() => root!.unmount())
    host!.remove()
    keep({ tab: 'attention', language: '', q: '' }, 130)
    await draw(stub(many).api)
    expect(rowsShown()).toBe(130)
  }, 20000) // draws a page, then 130 rows with the view's whole table twice: about 3 s alone

  test('a start from another view still works where nothing is kept', async () => {
    const s = stub()
    await draw(s.api, { tab: 'waiting', language: 'de', q: 'quiet' })
    expect(selected()).toBe('waiting')
    expect(search().value).toBe('quiet')
    expect(language().value).toBe('de')
    expect(s.subtitles).toHaveBeenCalledWith('waiting', 'de', '', 5000)
  })

  test('a start that asks for the picker opens it where nothing is kept', async () => {
    const s = stub()
    await draw(s.api, { pick: true })
    expect(s.subtitleSearch).toHaveBeenCalled()
  })

  test('a pick refused as the title is matched anew has the rows read again', async () => {
    const s = stub()
    const version = { fileId: 1, release: 'Harbour.1', fileName: 'x.srt', tag: 'de', match: 'file', downloads: 10, votes: 0, rating: 0 }
    Object.assign(s.api, {
      subtitleSearch: async () => ({ source: 'a source', candidates: [version], left: 5 }),
      pickSubtitle: () => Promise.reject(new ApiError(409, 'refused', {}, undefined, [], 'matched-anew')),
    })
    await draw(s.api, { pick: true })
    const reads = s.subtitles.mock.calls.length
    const use = [...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')].find((b) => b.textContent?.trim() === words.subtitlePicker.useThisOne)!
    await act(async () => use.click())
    expect(s.subtitles.mock.calls.length).toBe(reads + 1)
    expect(document.querySelector('[role="dialog"]')).not.toBeNull()
  })

  test('a kept place wins over a start, and the picker is not opened', async () => {
    keep({ tab: 'has', language: 'en', q: 'harbour' })
    const s = stub()
    await draw(s.api, { tab: 'way', language: 'de', q: 'zzz', pick: true })
    expect(selected()).toBe('with subtitles')
    expect(search().value).toBe('harbour')
    expect(language().value).toBe('en')
    expect(s.subtitles.mock.calls.every((c) => c[0] === 'has' && c[1] === 'en')).toBe(true)
    expect(s.subtitleSearch).not.toHaveBeenCalled()
  })

  test('a place of another view, or a wrong one, opens the view at its start', async () => {
    window.history.replaceState({ acquireView: { view: 'missing', state: { tab: 'has', q: 'x' }, shown: 0, top: 0, opened: '' } }, '')
    await draw(stub().api, { tab: 'waiting' })
    expect(selected()).toBe('waiting')
    expect(search().value).toBe('')
  })
})
