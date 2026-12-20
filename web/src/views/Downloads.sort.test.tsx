// @vitest-environment jsdom
// The downloads list sorts by its title, its date and its state: each by what its cell shows, with the design system's own
// table; with no order chosen the rows stand as they were given; the order is kept with the place.
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { until } from '../../harness/until'
import type { Api, Download } from '../lib/api'
import { keepView } from '../lib/viewstate'
import { LOADING, READ } from '../lib/states'
import { Downloads, downloadColumns } from './Downloads'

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

const job = (id: string, title: string, state: string, more: Partial<Download> = {}): Download => ({
  adapter: 'client-a', clientJobId: id, wantedId: 'w1', title, state, nativeState: '', progressPct: 40, bytesDone: 400, bytesTotal: 1000,
  speedBps: 1000, etaSec: 60, seeders: 3, leechers: 1, health: null, error: '', startedAt: '', updatedAt: '', finishedAt: null, ...more,
})

// In the order they are given. j3 downloads at no speed: its cell reads "stalled". zeta-job has no title: its cell shows its job id.
const ROWS: Download[] = [
  job('j1', 'Charlie', 'downloading'),
  job('zeta-job', '', 'completed', { finishedAt: '2026-12-05T10:00:00Z' }),
  job('j3', 'Bravo', 'downloading', { speedBps: 0 }),
  job('j4', 'alpha', 'imported', { finishedAt: '2026-12-09T10:00:00Z' }),
  job('j5', 'Delta', 'queued'),
]

async function draw(rows: Download[] = ROWS) {
  host = document.createElement('div')
  host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
  document.body.append(host)
  root = createRoot(host.querySelector('.acq__main')!)
  await act(async () => root!.render(<Downloads api={{} as Api} rows={rows} load={READ} clients={[]} admin refresh={() => undefined} />))
}
const names = () => [...host!.querySelectorAll('tbody tr[data-kind="row"] .acq__mono')].map((e) => e.textContent!.trim())
const rowsShown = () => host!.querySelectorAll('tbody tr[data-kind="row"]').length
const header = (name: string) => [...host!.querySelectorAll<HTMLElement>('thead th')].find((th) => th.textContent!.trim() === name)!
const press = (name: string) => act(async () => void header(name).querySelector('button')!.click())
const ordered = () => [...host!.querySelectorAll('thead th[aria-sort]')].map((th) => `${th.textContent!.trim()}:${th.getAttribute('aria-sort')}`)
async function leaveAndReturn() {
  window.history.replaceState({}, '')
  act(() => keepView('t1'))
  const kept = window.history.state
  act(() => root!.unmount())
  host!.remove()
  window.history.replaceState(kept, '')
  await draw()
}

describe('the downloads columns that sort', () => {
  test('are the title, the date and the state, and no other', () => {
    const columns = downloadColumns({ admin: true, busy: '', onControl() {} })
    expect(columns.filter((c) => c.sortable !== false && (c.sortValue || c.compare)).map((c) => c.id)).toEqual(['title', 'state', 'finished'])
  })
  test('show a button in the header for exactly those', async () => {
    await draw()
    const buttons = [...host!.querySelectorAll('thead th button')].map((b) => b.textContent!.trim())
    expect(buttons).toEqual(['title', 'status', 'finished'])
  })
})

describe('the rows of the downloads list', () => {
  test('stand as they were given while no order is chosen', async () => {
    await draw()
    expect(names()).toEqual(['Charlie', 'zeta-job', 'Bravo', 'alpha', 'Delta'])
    expect(ordered()).toEqual([])
  })

  test('are ordered by the name the cell shows (a download with no title shows its job id), the second press turns it', async () => {
    await draw()
    await press('title')
    expect(names()).toEqual(['alpha', 'Bravo', 'Charlie', 'Delta', 'zeta-job'])
    expect(ordered()).toEqual(['title:ascending'])
    await press('title')
    expect(names()).toEqual(['zeta-job', 'Delta', 'Charlie', 'Bravo', 'alpha'])
  })

  test('are ordered by the moment finished, the newest first at the first press, an unfinished download last either way', async () => {
    await draw()
    await press('finished')
    expect(names()).toEqual(['alpha', 'zeta-job', 'Charlie', 'Bravo', 'Delta'])
    expect(ordered()).toEqual(['finished:descending'])
    await press('finished')
    expect(names()).toEqual(['zeta-job', 'alpha', 'Charlie', 'Bravo', 'Delta'])
  })

  test('are ordered by the term the cell draws, the most urgent first: a download that reads "stalled" in place of "downloading" stands where "stalled" stands', async () => {
    await draw()
    // stalled is a warning; downloading is information; queued is neutral; completed and imported are success, by their terms
    await press('status')
    expect(names()).toEqual(['Bravo', 'Charlie', 'Delta', 'zeta-job', 'alpha'])
    await press('status')
    expect(names()).toEqual(['alpha', 'zeta-job', 'Delta', 'Charlie', 'Bravo'])
  })
})

describe('the order of the downloads list is kept with the place', () => {
  test('an order is written with the place and read back, with the rows as it orders them', async () => {
    await draw()
    await press('finished')
    window.history.replaceState({}, '')
    act(() => keepView('t1'))
    expect(window.history.state.acquireView.state).toMatchObject({ sort: { columnId: 'finished', direction: 'descending' } })
    await leaveAndReturn()
    expect(ordered()).toEqual(['finished:descending'])
    expect(names()).toEqual(['alpha', 'zeta-job', 'Charlie', 'Bravo', 'Delta'])
  })

  test('no order chosen is kept as none', async () => {
    await draw()
    window.history.replaceState({}, '')
    act(() => keepView('t1'))
    expect(window.history.state.acquireView.state.sort).toBeNull()
  })

  test('a new order starts the list at its first page', async () => {
    const many = Array.from({ length: 150 }, (_, i) => job(`m${i}`, `Title ${String(i).padStart(3, '0')}`, 'queued'))
    await draw(many)
    expect(rowsShown()).toBe(100)
    await act(async () => void [...host!.querySelectorAll('button')].find((b) => /more/i.test(b.textContent!))!.click())
    expect(rowsShown()).toBe(150)
    await press('title')
    expect(rowsShown()).toBe(100)
  })
})

// The table that stands in while the list is held has the header of the real one: the same columns, the same order.
describe('the table that stands in while the list is held', () => {
  test('has the buttons and the order of the real table', async () => {
    const rows = Array.from({ length: 100 }, (_, i) => job(`r${i}`, `Title ${i}`, 'queued'))
    window.history.replaceState({ acquireView: { view: 'downloads', state: { tab: 'active', q: '', state: '', sort: { columnId: 'finished', direction: 'descending' } }, shown: 100, top: 0, opened: '#/library/x1', offset: 100, which: 0 } }, '')
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    const view = (r: Download[], load = READ) => <Downloads api={{} as Api} rows={r} load={load} clients={[]} admin refresh={() => undefined} />
    const show = (node: ReactNode) => act(async () => root!.render(node))
    // the toggle column of the rows' details has no header text; the stand-in has no rows, so it has no such column
    const headOf = (table: Element | null) =>
      [...table!.querySelectorAll('thead th')]
        .filter((th) => th.textContent!.trim() !== 'details')
        .map((th) => `${th.textContent!.trim()}${th.querySelector('button') ? ' [button]' : ''} ${th.getAttribute('aria-sort') ?? ''}`.trim())
    const view0 = () => host!.querySelector<HTMLElement>('.acq__view')!
    await show(view([], LOADING))
    await show(view(rows))
    await until(() => rowsShown() > 0, 'the rows')
    expect(view0().style.visibility).toBe('hidden')
    const standIn = headOf(view0().querySelector('.acq__holding .nc-dt--loading'))
    await until(() => view0().style.visibility === '', 'the view shown')
    const real = headOf(view0().querySelector('table'))
    expect(standIn).toEqual(real)
    expect(real).toContain('finished [button] descending')
  }, 30000)
})
