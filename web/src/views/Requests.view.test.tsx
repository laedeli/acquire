// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import type { Api, Wanted } from '../lib/api'
import { keepView } from '../lib/viewstate'
import { LOADING, READ } from '../lib/states'
import { Requests } from './Requests'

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

const want = (id: string, status: string, more: Partial<Wanted> = {}): Wanted => ({
  id, tmdbId: 1, mediaType: 'tv', title: `Title ${id}`, year: 2020, posterUrl: '', requestedBy: 'x', requestedByName: 'Ada Example', requestedAt: '2026-12-01T10:00:00Z',
  status, detail: '', itemId: '', updatedAt: '', approval: 'approved', ...more,
})

/** A mixed list: one of each status of the tabs, a declined one, a status the console has no word for, and more of the open ones. */
const MIXED: Wanted[] = [
  want('a1', 'awaiting', { title: 'Amber Coast', year: 2011, requestedByName: 'Bo Sample' }),
  want('f1', 'failed', { title: 'Failed Fjord', year: 2012 }),
  want('f2', 'failed', { title: 'Failed Field', year: 2013 }),
  want('o1', 'following', { title: 'Open Orchard', year: 2014, requestedByName: 'Cy Placeholder' }),
  want('o2', 'downloading', { title: 'Open Dune', year: 2015 }),
  want('o3', 'pending', { title: 'Open Pier', year: 2016 }),
  want('o4', 'waiting', { title: 'Open Wharf', year: 2017 }),
  want('o5', 'packaging', { title: 'Open Barn', year: 2018 }),
  want('o6', 'something new', { title: 'Open Unknown', year: 2019 }),
  want('u1', 'fulfilled', { title: 'Done Delta', year: 2021 }),
  want('d1', 'declined', { title: 'Declined Dale', year: 2022 }),
]

async function draw(rows: Wanted[], admin = true, load = READ) {
  host = document.createElement('div')
  host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
  document.body.append(host)
  root = createRoot(host.querySelector('.acq__main')!)
  const api = {} as Api
  await act(async () => root!.render(<Requests api={api} rows={rows} load={load} downloads={[]} admin={admin} autoGrab refresh={() => undefined} />))
  return host
}

const tabs = () => [...host!.querySelectorAll<HTMLElement>('[role="tab"]')]
/** A tab as "label count": the count is the number the tab ends with. */
const tabInfo = () => tabs().map((t) => ({ text: t.textContent!.trim(), selected: t.getAttribute('aria-selected') === 'true' }))
const counts = () => Object.fromEntries(tabs().map((t) => { const m = /^(\D+?)\s*(\d+)$/.exec(t.textContent!.trim()); return [m![1], Number(m![2])] }))
const selected = () => tabs().find((t) => t.getAttribute('aria-selected') === 'true')!.textContent!.replace(/\d+$/, '').trim()
/** The labels of the tabs drawn as chosen: none while the view waits. */
const chosen = () => tabs().filter((t) => t.getAttribute('aria-selected') === 'true').map((t) => t.textContent!.replace(/\d+$/, '').trim())
const titles = () => [...host!.querySelectorAll('tbody tr[data-kind="row"] a, tbody tr[data-kind="row"] .acq__mono')].map((e) => e.textContent!.trim())
const rowsShown = () => host!.querySelectorAll('tbody tr[data-kind="row"]').length
const search = () => host!.querySelector<HTMLInputElement>('input[type="search"], input[role="searchbox"], input[placeholder]')!
const statusSelect = () => host!.querySelector<HTMLSelectElement>('select')!

async function pick(label: string) {
  const t = tabs().find((x) => x.textContent!.replace(/\d+$/, '').trim() === label)!
  await act(async () => void t.click())
}
async function type(el: HTMLInputElement, value: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!
  await act(async () => {
    set.call(el, value)
    el.dispatchEvent(new Event('input', { bubbles: true }))
  })
}
async function choose(value: string) {
  const el = statusSelect()
  const set = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')!.set!
  await act(async () => {
    set.call(el, value)
    el.dispatchEvent(new Event('change', { bubbles: true }))
  })
}

describe('the tabs of the requests view', () => {
  test('are all, awaiting, failed, open, fulfilled, in this order, each with its count', async () => {
    await draw(MIXED)
    expect(tabInfo().map((t) => t.text.replace(/\d+$/, '').trim())).toEqual(['all', 'awaiting', 'failed', 'open', 'fulfilled'])
    // open: following, downloading, pending, waiting, packaging and the status with no word; all: the declined one too
    expect(counts()).toEqual({ awaiting: 1, failed: 2, open: 6, fulfilled: 1, all: 11 })
  })

  test('show 0 where a tab holds nothing', async () => {
    await draw([want('o1', 'following')])
    expect(counts()).toEqual({ awaiting: 0, failed: 0, open: 1, fulfilled: 0, all: 1 })
  })

  test('each tab shows its requests: open has none that is awaiting, failed, fulfilled or declined, all has every one', async () => {
    await draw(MIXED)
    await pick('awaiting')
    expect(titles()).toEqual(['Amber Coast'])
    await pick('failed')
    expect(titles()).toEqual(['Failed Fjord', 'Failed Field'])
    await pick('open')
    expect(titles()).toEqual(['Open Orchard', 'Open Dune', 'Open Pier', 'Open Wharf', 'Open Barn', 'Open Unknown'])
    await pick('fulfilled')
    expect(titles()).toEqual(['Done Delta'])
    await pick('all')
    expect(rowsShown()).toBe(11)
    expect(titles()).toContain('Declined Dale')
  })

  test('an empty tab says so in a short term', async () => {
    await draw([want('o1', 'following')])
    await pick('failed')
    expect(rowsShown()).toBe(0)
    expect(host!.textContent).toContain('no requests')
  })
})

describe('the tab the view opens on', () => {
  test('for an admin it is awaiting where some request awaits', async () => {
    await draw(MIXED)
    expect(selected()).toBe('awaiting')
    expect(titles()).toEqual(['Amber Coast'])
  })

  test('for an admin it is failed where none awaits and some failed', async () => {
    await draw(MIXED.filter((w) => w.status !== 'awaiting'))
    expect(selected()).toBe('failed')
  })

  test('for an admin it is all where none awaits and none failed', async () => {
    await draw(MIXED.filter((w) => w.status !== 'awaiting' && w.status !== 'failed'))
    expect(selected()).toBe('all')
  })

  test('for someone who is not an admin it is all, whatever awaits or failed', async () => {
    await draw(MIXED, false)
    expect(selected()).toBe('all')
  })

  test('waits for the role: a list read before the console knows who is an admin does not settle it', async () => {
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    const again = (admin: boolean, roleKnown: boolean) =>
      act(async () => root!.render(<Requests api={{} as Api} rows={MIXED} load={READ} downloads={[]} admin={admin} roleKnown={roleKnown} autoGrab refresh={() => undefined} />))
    await again(false, false)
    // nothing is chosen and no row is drawn: the table's loading state is
    expect(chosen()).toEqual([])
    expect(rowsShown()).toBe(0)
    expect(host!.querySelector('tbody[aria-busy="true"], [aria-busy="true"]')).not.toBeNull()
    await again(true, true)
    expect(selected()).toBe('awaiting')
  })

  test('is never all first for an admin with waiting requests: the role arrives after the rows', async () => {
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    const seen: string[][] = []
    const watch = new MutationObserver(() => seen.push(chosen()))
    watch.observe(host, { subtree: true, childList: true, attributes: true })
    const again = (admin: boolean, roleKnown: boolean, load = READ) =>
      act(async () => root!.render(<Requests api={{} as Api} rows={MIXED} load={load} downloads={[]} admin={admin} roleKnown={roleKnown} autoGrab refresh={() => undefined} />))
    await again(false, false, LOADING)
    await again(false, false)
    await again(true, true)
    watch.disconnect()
    expect(seen.flat()).not.toContain('all')
    expect(chosen()).toEqual(['awaiting'])
  })

  test('draws the same loading state while the role is unknown as while the rows load', async () => {
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    await act(async () => root!.render(<Requests api={{} as Api} rows={[]} load={LOADING} downloads={[]} admin={false} roleKnown autoGrab refresh={() => undefined} />))
    const loadingRows = host.querySelector('table')?.outerHTML
    await act(async () => root!.render(<Requests api={{} as Api} rows={MIXED} load={READ} downloads={[]} admin={false} roleKnown={false} autoGrab refresh={() => undefined} />))
    expect(host.querySelector('table')?.outerHTML).toBe(loadingRows)
  })

  test('while the view waits for the role no tab is chosen and the first tab is the one the Tab key reaches', async () => {
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    await act(async () => root!.render(<Requests api={{} as Api} rows={MIXED} load={READ} downloads={[]} admin={false} roleKnown={false} autoGrab refresh={() => undefined} />))
    expect(chosen()).toEqual([])
    const reachable = tabs().filter((t) => t.tabIndex === 0)
    expect(reachable).toHaveLength(1)
    expect(reachable[0]).toBe(tabs()[0])
  })

  test('a tab the reader picks while the role is unknown is used at once and stays', async () => {
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    const again = (admin: boolean, roleKnown: boolean) =>
      act(async () => root!.render(<Requests api={{} as Api} rows={MIXED} load={READ} downloads={[]} admin={admin} roleKnown={roleKnown} autoGrab refresh={() => undefined} />))
    await again(false, false)
    await pick('fulfilled')
    expect(chosen()).toEqual(['fulfilled'])
    expect(titles()).toEqual(['Done Delta'])
    await again(true, true)
    expect(chosen()).toEqual(['fulfilled'])
  })

  test('a tab kept from before is used at once, without the wait, and the opening tab does not override it', async () => {
    window.history.replaceState({ acquireView: { view: 'requests', state: { tab: 'open', q: '', status: '' }, shown: 0, top: 0, opened: '' } }, '')
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    await act(async () => root!.render(<Requests api={{} as Api} rows={MIXED} load={READ} downloads={[]} admin={false} roleKnown={false} autoGrab refresh={() => undefined} />))
    expect(chosen()).toEqual(['open'])
    expect(rowsShown()).toBe(6)
    await act(async () => root!.render(<Requests api={{} as Api} rows={MIXED} load={READ} downloads={[]} admin roleKnown autoGrab refresh={() => undefined} />))
    expect(chosen()).toEqual(['open'])
  })

  test('is settled by the first read: a later refresh does not move it', async () => {
    await draw(MIXED)
    await act(async () => root!.render(<Requests api={{} as Api} rows={MIXED.filter((w) => w.status !== 'awaiting')} load={READ} downloads={[]} admin autoGrab refresh={() => undefined} />))
    expect(selected()).toBe('awaiting')
  })
})

describe('the attention mark', () => {
  /** The state class each tab carries, in the tabs' order: warning, error, or none. */
  const marked = () => tabs().map((t) => /nc-filtertabs__tab--(warning|error|information|success)/.exec(t.className)?.[1] ?? '')
  test('is on awaiting and failed for an admin while they hold requests, and on no other tab', async () => {
    await draw(MIXED)
    expect(marked()).toEqual(['', 'warning', 'error', '', ''])
  })
  test('is on no tab for someone who is not an admin', async () => {
    await draw(MIXED, false)
    expect(marked()).toEqual(['', '', '', '', ''])
  })
  test('is off a tab that holds none', async () => {
    await draw([want('f1', 'failed'), want('o1', 'following')])
    expect(marked()).toEqual(['', '', 'error', '', ''])
  })
})

describe('the search and the status filter', () => {
  test('the search keeps the requests whose title fits', async () => {
    await draw(MIXED)
    await pick('all')
    await type(search(), 'orchard')
    expect(titles()).toEqual(['Open Orchard'])
  })
  test('the search keeps the requests of a year', async () => {
    await draw(MIXED)
    await pick('all')
    await type(search(), '2015')
    expect(titles()).toEqual(['Open Dune'])
  })
  test('the search keeps the requests of whoever asked', async () => {
    await draw(MIXED)
    await pick('all')
    await type(search(), 'placeholder')
    expect(titles()).toEqual(['Open Orchard'])
  })
  test('the search says title, year and name to an admin', async () => {
    await draw(MIXED)
    expect(search().placeholder).toBe('title, year, name')
  })
  test('the search says title and year to someone who is not an admin', async () => {
    await draw(MIXED, false)
    expect(search().placeholder).toBe('title, year')
  })
  test('the search does not reach into the column a non-admin does not see', async () => {
    await draw(MIXED, false)
    await type(search(), 'placeholder')
    expect(rowsShown()).toBe(0)
  })
  test('the status filter keeps one status of the tab, and the count line says n of m', async () => {
    await draw(MIXED)
    await pick('open')
    await choose('downloading')
    expect(titles()).toEqual(['Open Dune'])
    expect(host!.textContent).toContain('1 of 6')
  })
  test('the status filter offers every status of the list, and all', async () => {
    await draw(MIXED)
    expect([...statusSelect().options].map((o) => o.textContent)).toEqual([
      'all', 'following', 'waiting', 'pending', 'downloading', 'packaging', 'fulfilled', 'failed', 'awaiting', 'declined', 'unknown',
    ])
  })
  test('clear all puts the search and the filter back', async () => {
    await draw(MIXED)
    await pick('all')
    await type(search(), 'open')
    await choose('pending')
    expect(titles()).toEqual(['Open Pier'])
    const clear = [...host!.querySelectorAll('button')].find((b) => b.textContent!.trim() === 'clear all')!
    await act(async () => void clear.click())
    expect(rowsShown()).toBe(11)
    expect(search().value).toBe('')
    expect(statusSelect().value).toBe('')
  })
  test('a search that fits nothing says so, apart from an empty tab', async () => {
    await draw(MIXED)
    await pick('all')
    await type(search(), 'zzz')
    expect(rowsShown()).toBe(0)
    expect(host!.textContent).toContain('no matches')
  })
})

describe('coming back from a title’s page', () => {
  test('restores the tab, the search and the filter', async () => {
    await draw(MIXED)
    await pick('open')
    await type(search(), 'o')
    await choose('pending')
    expect(titles()).toEqual(['Open Pier'])
    // a title's page is opened: the view keeps its place in the history entry
    window.history.replaceState({}, '')
    act(() => keepView('t1'))
    expect(window.history.state.acquireView.state).toEqual({ tab: 'open', q: 'o', status: 'pending', sort: null })
    act(() => root!.unmount())
    host!.remove()
    await draw(MIXED)
    expect(selected()).toBe('open')
    expect(search().value).toBe('o')
    expect(statusSelect().value).toBe('pending')
    expect(titles()).toEqual(['Open Pier'])
  })

  test('a tab picked by the admin is kept, even where the opening rule says another', async () => {
    await draw(MIXED)
    await pick('fulfilled')
    window.history.replaceState({}, '')
    act(() => keepView('t1'))
    act(() => root!.unmount())
    host!.remove()
    await draw(MIXED)
    expect(selected()).toBe('fulfilled')
  })

  test('a place of another view, or a wrong one, opens the view fresh', async () => {
    window.history.replaceState({ acquireView: { view: 'requests', state: { tab: 'nonsense', q: 5, status: 'nonsense' }, shown: 0, top: 0, opened: '' } }, '')
    await draw(MIXED)
    expect(selected()).toBe('awaiting')
    expect(search().value).toBe('')
  })
})
