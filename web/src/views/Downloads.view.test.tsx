// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import type { Api, ClientStatus, Download } from '../lib/api'
import { keepView } from '../lib/viewstate'
import { isUnderWay, underWayCount } from '../lib/downloads'
import { LOADING, READ } from '../lib/states'
import { Downloads } from './Downloads'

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

const job = (id: string, state: string, title: string, more: Partial<Download> = {}): Download => ({
  adapter: 'client-a', clientJobId: id, wantedId: 'w-' + id, title, state, nativeState: '', progressPct: 40, bytesDone: 400, bytesTotal: 1000,
  speedBps: 1000, etaSec: 60, seeders: 3, leechers: 1, health: null, error: '', startedAt: '', updatedAt: '', finishedAt: null, ...more,
})

/** A mixed list: a failed, a queued, a downloading, a paused, a completed, an imported, a state the console has no word for, and one with no title. */
const MIXED: Download[] = [
  job('j1', 'failed', 'Failed.Fjord.S01E01.1080p', { error: 'no space left' }),
  job('j2', 'queued', 'Queued.Quay.S01E01.1080p'),
  job('j3', 'downloading', 'Dune.Drift.S01E01.1080p'),
  job('j4', 'paused', 'Paused.Pier.S01E01.1080p'),
  job('j5', 'completed', 'Done.Delta.S01E01.1080p'),
  job('j6', 'imported', 'Imported.Isle.S01E01.1080p'),
  job('j7', 'something new', 'Unknown.Ulm.S01E01.1080p'),
  job('jobid-77', 'downloading', ''),
]
const NAMES = MIXED.map((d) => d.title || d.clientJobId)

const mount = () => {
  host = document.createElement('div')
  host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
  document.body.append(host)
  root = createRoot(host.querySelector('.acq__main')!)
}
const view = (rows: Download[], admin: boolean, roleKnown = true, load = READ) => (
  <Downloads api={{} as Api} rows={rows} load={load}clients={[]} admin={admin} roleKnown={roleKnown} refresh={() => undefined} />
)
async function draw(rows: Download[], admin = true) {
  mount()
  await act(async () => root!.render(view(rows, admin)))
  return host!
}

const tabs = () => [...host!.querySelectorAll<HTMLElement>('[role="tab"]')]
const tabInfo = () => tabs().map((t) => ({ text: t.textContent!.trim(), selected: t.getAttribute('aria-selected') === 'true' }))
const counts = () => Object.fromEntries(tabs().map((t) => { const m = /^(\D+?)\s*(\d+)$/.exec(t.textContent!.trim()); return [m![1], Number(m![2])] }))
const selected = () => tabs().find((t) => t.getAttribute('aria-selected') === 'true')!.textContent!.replace(/\d+$/, '').trim()
/** The labels of the tabs drawn as chosen: none while the view waits. */
const chosen = () => tabs().filter((t) => t.getAttribute('aria-selected') === 'true').map((t) => t.textContent!.replace(/\d+$/, '').trim())
const names = () => [...host!.querySelectorAll('tbody tr[data-kind="row"] .acq__mono')].map((e) => e.textContent!.trim())
const rowsShown = () => host!.querySelectorAll('tbody tr[data-kind="row"]').length
const search = () => host!.querySelector<HTMLInputElement>('input[type="search"], input[role="searchbox"], input[placeholder]')!
const stateSelect = () => host!.querySelector<HTMLSelectElement>('select')!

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
  const el = stateSelect()
  const set = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')!.set!
  await act(async () => {
    set.call(el, value)
    el.dispatchEvent(new Event('change', { bubbles: true }))
  })
}

describe('the heading of the downloads view', () => {
  test('is downloads, and the table keeps its label', async () => {
    await draw(MIXED)
    expect(host!.querySelector('h2')!.textContent).toBe('downloads')
    expect(host!.querySelector('table')!.getAttribute('aria-label')).toBe('downloads')
  })
})

describe('the clients of the downloads view', () => {
  const CLIENTS = [{ id: 'c1', name: 'client-1', reachable: true, down_bps: 0, up_bps: 0, paused: false }]
  const drawWith = async (clients: ClientStatus[]) => {
    mount()
    await act(async () =>
      root!.render(<Downloads api={{} as Api} rows={MIXED} load={READ} clients={clients} admin roleKnown refresh={() => undefined} />),
    )
  }

  test('stand over the tabs and outside the tab panel', async () => {
    await drawWith(CLIENTS)
    const table = host!.querySelector('table[aria-label="client"]')!
    expect(table).not.toBeNull()
    expect(table.closest('[role="tabpanel"]')).toBeNull()
    expect(host!.querySelector('[role="tabpanel"]')).not.toBeNull()
    const list = host!.querySelector('[role="tablist"]')!
    expect(table.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(host!.querySelector('[role="tabpanel"] table[aria-label="client"]')).toBeNull()
  })

  test('leave the header without a table when there are none', async () => {
    await drawWith([])
    expect(host!.querySelector('table[aria-label="client"]')).toBeNull()
    expect(host!.querySelector('.nc-worklist__info')).toBeNull()
    expect(host!.querySelectorAll('table').length).toBe(1)
  })
})

describe('the tabs of the downloads view', () => {
  test('are all, failed, active, completed, imported, in this order, each with its count', async () => {
    await draw(MIXED)
    expect(tabInfo().map((t) => t.text.replace(/\d+$/, '').trim())).toEqual(['all', 'failed', 'active', 'completed', 'imported'])
    // active: queued, downloading (two), paused and the state with no word
    expect(counts()).toEqual({ all: 8, failed: 1, active: 5, completed: 1, imported: 1 })
  })

  test('show 0 where a tab holds nothing', async () => {
    await draw([job('j2', 'queued', 'Queued.Quay')])
    expect(counts()).toEqual({ all: 1, failed: 0, active: 1, completed: 0, imported: 0 })
  })

  test('each tab shows its downloads', async () => {
    await draw(MIXED)
    await pick('failed')
    expect(names()).toEqual(['Failed.Fjord.S01E01.1080p'])
    await pick('active')
    expect(names()).toEqual(['Queued.Quay.S01E01.1080p', 'Dune.Drift.S01E01.1080p', 'Paused.Pier.S01E01.1080p', 'Unknown.Ulm.S01E01.1080p', 'jobid-77'])
    await pick('completed')
    expect(names()).toEqual(['Done.Delta.S01E01.1080p'])
    await pick('imported')
    expect(names()).toEqual(['Imported.Isle.S01E01.1080p'])
    await pick('all')
    expect(names()).toEqual(NAMES)
  })

  test('an empty tab says so in a short term', async () => {
    await draw([job('j2', 'queued', 'Queued.Quay')])
    await pick('failed')
    expect(rowsShown()).toBe(0)
    expect(host!.textContent).toContain('no downloads')
  })

  test('the navigation’s number is the downloads that download, wait or are paused, not the active tab', () => {
    // queued, downloading (two) and paused; the state with no word is not counted
    expect(underWayCount(MIXED)).toBe(4)
    expect(MIXED.filter(isUnderWay).map((d) => d.state)).toContain('paused')
  })

  test('a paused download is in the tab active, reads paused, and is never unknown', async () => {
    await draw(MIXED)
    await pick('active')
    const row = [...host!.querySelectorAll('tbody tr[data-kind="row"]')].find((r) => r.textContent!.includes('Paused.Pier'))!
    expect(row.querySelector('.nc-cell-status')!.textContent).toContain('paused')
    expect(row.querySelector('.nc-cell-status')!.textContent).not.toContain('unknown')
    expect(row.querySelector('.nc-progress')!.getAttribute('data-state')).toBe('paused')
    await pick('all')
    await choose('paused')
    expect(names()).toEqual(['Paused.Pier.S01E01.1080p'])
  })
})

describe('the tab the view opens on', () => {
  test('for an admin it is failed where some download failed', async () => {
    await draw(MIXED)
    expect(selected()).toBe('failed')
    expect(names()).toEqual(['Failed.Fjord.S01E01.1080p'])
  })

  test('for an admin it is all where none failed', async () => {
    await draw(MIXED.filter((d) => d.state !== 'failed'))
    expect(selected()).toBe('all')
  })

  test('for someone who is not an admin it is all, whatever failed', async () => {
    await draw(MIXED, false)
    expect(selected()).toBe('all')
  })

  test('waits for the role: a list read before the console knows who is an admin does not settle it', async () => {
    mount()
    await act(async () => root!.render(view(MIXED, false, false)))
    // nothing is chosen and no row is drawn: the table's loading state is
    expect(chosen()).toEqual([])
    expect(rowsShown()).toBe(0)
    expect(host!.querySelector('[aria-busy="true"]')).not.toBeNull()
    await act(async () => root!.render(view(MIXED, true, true)))
    expect(selected()).toBe('failed')
  })

  test('is never all first for an admin with a failed download: the role arrives after the rows', async () => {
    mount()
    const seen: string[][] = []
    const watch = new MutationObserver(() => seen.push(chosen()))
    watch.observe(host!, { subtree: true, childList: true, attributes: true })
    await act(async () => root!.render(view(MIXED, false, false, LOADING)))
    await act(async () => root!.render(view(MIXED, false, false)))
    await act(async () => root!.render(view(MIXED, true, true)))
    watch.disconnect()
    expect(seen.flat()).not.toContain('all')
    expect(chosen()).toEqual(['failed'])
  })

  test('draws the same loading state while the role is unknown as while the rows load', async () => {
    mount()
    await act(async () => root!.render(view([], false, true, LOADING)))
    const loadingTable = host!.querySelector('table')?.outerHTML
    await act(async () => root!.render(view(MIXED, false, false)))
    expect(host!.querySelector('table')?.outerHTML).toBe(loadingTable)
  })

  test('a tab the reader picks while the role is unknown is used at once and stays', async () => {
    mount()
    await act(async () => root!.render(view(MIXED, false, false)))
    await pick('completed')
    expect(chosen()).toEqual(['completed'])
    expect(rowsShown()).toBeGreaterThan(0)
    await act(async () => root!.render(view(MIXED, true, true)))
    expect(chosen()).toEqual(['completed'])
  })

  test('a tab kept from before is used at once, without the wait, and the opening tab does not override it', async () => {
    window.history.replaceState({ acquireView: { view: 'downloads', state: { tab: 'active', q: '', state: '' }, shown: 0, top: 0, opened: '' } }, '')
    mount()
    await act(async () => root!.render(view(MIXED, false, false)))
    expect(chosen()).toEqual(['active'])
    expect(rowsShown()).toBeGreaterThan(0)
    await act(async () => root!.render(view(MIXED, true, true)))
    expect(chosen()).toEqual(['active'])
  })

  test('is settled by the first read: a later refresh does not move it', async () => {
    await draw(MIXED)
    await act(async () => root!.render(view(MIXED.filter((d) => d.state !== 'failed'), true)))
    expect(selected()).toBe('failed')
  })
})

describe('the error look', () => {
  const marked = () => tabs().map((t) => /nc-filtertabs__tab--(warning|error|information|success)/.exec(t.className)?.[1] ?? '')
  test('is on failed for an admin while it holds downloads, and on no other tab', async () => {
    await draw(MIXED)
    expect(marked()).toEqual(['', 'error', '', '', ''])
  })
  test('is on no tab for someone who is not an admin', async () => {
    await draw(MIXED, false)
    expect(marked()).toEqual(['', '', '', '', ''])
  })
  test('is off failed where it holds none', async () => {
    await draw(MIXED.filter((d) => d.state !== 'failed'))
    expect(marked()).toEqual(['', '', '', '', ''])
  })
})

describe('the search and the state filter', () => {
  test('the search keeps the downloads whose title fits', async () => {
    await draw(MIXED)
    await pick('all')
    await type(search(), 'dune')
    expect(names()).toEqual(['Dune.Drift.S01E01.1080p'])
  })
  test('the search keeps a download with no title by the name its row shows', async () => {
    await draw(MIXED)
    await pick('all')
    await type(search(), 'jobid-77')
    expect(names()).toEqual(['jobid-77'])
  })
  test('the search says what it reaches', async () => {
    await draw(MIXED)
    expect(search().placeholder).toBe('title')
  })
  test('the state filter keeps one state of the tab, and the count line says n of m', async () => {
    await draw(MIXED)
    await pick('active')
    await choose('downloading')
    expect(names()).toEqual(['Dune.Drift.S01E01.1080p', 'jobid-77'])
    expect(host!.textContent).toContain('2 of 5')
  })
  test('the state filter offers every state of the list, and all', async () => {
    await draw(MIXED)
    expect([...stateSelect().options].map((o) => o.textContent)).toEqual(['all', 'queued', 'downloading', 'paused', 'completed', 'imported', 'failed', 'unknown'])
  })
  test('clear all puts the search and the filter back', async () => {
    await draw(MIXED)
    await pick('all')
    await type(search(), 'q')
    await choose('queued')
    expect(names()).toEqual(['Queued.Quay.S01E01.1080p'])
    const clear = [...host!.querySelectorAll('button')].find((b) => b.textContent!.trim() === 'clear all')!
    await act(async () => void clear.click())
    expect(rowsShown()).toBe(8)
    expect(search().value).toBe('')
    expect(stateSelect().value).toBe('')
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
    await pick('active')
    await type(search(), 'u')
    await choose('downloading')
    expect(names()).toEqual(['Dune.Drift.S01E01.1080p'])
    // a title's page is opened: the view keeps its place in the history entry
    window.history.replaceState({}, '')
    act(() => keepView('t1'))
    expect(window.history.state.acquireView.state).toEqual({ tab: 'active', q: 'u', state: 'downloading', sort: null })
    act(() => root!.unmount())
    host!.remove()
    await draw(MIXED)
    expect(selected()).toBe('active')
    expect(search().value).toBe('u')
    expect(stateSelect().value).toBe('downloading')
    expect(names()).toEqual(['Dune.Drift.S01E01.1080p'])
  })

  test('a tab picked by the admin is kept, even where the opening rule says another', async () => {
    await draw(MIXED)
    await pick('completed')
    window.history.replaceState({}, '')
    act(() => keepView('t1'))
    act(() => root!.unmount())
    host!.remove()
    await draw(MIXED)
    expect(selected()).toBe('completed')
  })

  test('a place of another view, or a wrong one, opens the view fresh', async () => {
    window.history.replaceState({ acquireView: { view: 'downloads', state: { tab: 'nonsense', q: 5, state: 'nonsense' }, shown: 0, top: 0, opened: '' } }, '')
    await draw(MIXED)
    expect(selected()).toBe('failed')
    expect(search().value).toBe('')
  })
})
