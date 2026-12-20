// @vitest-environment jsdom
// The requests list sorts by its title, its date and its status: each by what its cell shows, with the design system's own
// table; with no order chosen the rows stand as they were given; the order is kept with the place.
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { until } from '../../harness/until'
import type { Api, Download, Wanted } from '../lib/api'
import { keepView } from '../lib/viewstate'
import { LOADING, READ } from '../lib/states'
import { Requests, requestColumns } from './Requests'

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

const want = (id: string, title: string, status: string, requestedAt: string): Wanted => ({
  id, tmdbId: 1, mediaType: 'tv', title, year: 2020, posterUrl: '', requestedBy: 'x', requestedByName: 'Ada Example', requestedAt,
  status, detail: '', itemId: '', updatedAt: '', approval: 'approved',
})

// In the order they are given. r2 is downloading, and all its downloads wait: its cell reads "queued". r3 has no date.
const ROWS: Wanted[] = [
  want('r1', 'Charlie', 'following', '2026-12-02T10:00:00Z'),
  want('r2', 'alpha', 'downloading', '2026-12-05T10:00:00Z'),
  want('r3', 'Bravo', 'pending', ''),
  want('r4', 'Delta 10', 'fulfilled', '2026-11-01T10:00:00Z'),
  want('r5', 'Delta 9', 'declined', '2026-12-09T10:00:00Z'),
]
const WAITING = [{ wantedId: 'r2', adapter: 'a', clientJobId: 'j', state: 'queued', speedBps: 0, progressPct: 0 }] as Download[]

async function draw(rows: Wanted[] = ROWS, downloads: Download[] = WAITING) {
  host = document.createElement('div')
  host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
  document.body.append(host)
  root = createRoot(host.querySelector('.acq__main')!)
  await act(async () => root!.render(<Requests api={{} as Api} rows={rows} load={READ} downloads={downloads} admin autoGrab refresh={() => undefined} />))
}
const titles = () => [...host!.querySelectorAll('tbody tr[data-kind="row"] .acq__mono')].map((e) => e.textContent!.trim())
const rowsShown = () => host!.querySelectorAll('tbody tr[data-kind="row"]').length
const header = (name: string) => [...host!.querySelectorAll<HTMLElement>('thead th')].find((th) => th.textContent!.trim() === name)!
const press = (name: string) => act(async () => void header(name).querySelector('button')!.click())
const ordered = () => [...host!.querySelectorAll('thead th[aria-sort]')].map((th) => `${th.textContent!.trim()}:${th.getAttribute('aria-sort')}`)
/** Open a title's page: the view keeps its place in the history entry; then leave and come back. */
async function leaveAndReturn() {
  window.history.replaceState({}, '')
  act(() => keepView('t1'))
  const kept = window.history.state
  act(() => root!.unmount())
  host!.remove()
  window.history.replaceState(kept, '')
  await draw()
}

describe('the requests columns that sort', () => {
  const columns = requestColumns({ admin: true, autoGrab: true, busy: '', downloadsOf: () => [], onApprove() {}, onDecline() {}, onFindGrab() {}, onReleases() {}, onMagnet() {}, onRemove() {} })
  test('are the title, the date and the status, and no other', () => {
    expect(columns.filter((c) => c.sortable !== false).map((c) => c.id)).toEqual(['title', 'requested', 'status'])
  })
  test('show a button in the header for exactly those', async () => {
    await draw()
    await act(async () => void [...host!.querySelectorAll<HTMLElement>('[role="tab"]')].find((t) => t.textContent!.startsWith('all'))!.click())
    const buttons = [...host!.querySelectorAll('thead th button')].map((b) => b.textContent!.trim())
    expect(buttons).toEqual(['title', 'requested', 'status'])
  })
})

describe('the rows of the requests list', () => {
  test('stand as they were given while no order is chosen', async () => {
    await draw()
    expect(titles()).toEqual(['Charlie', 'alpha', 'Bravo', 'Delta 10', 'Delta 9'])
    expect(ordered()).toEqual([])
  })

  test('are ordered by the title as the cell shows it: names compared as the table compares them, the second press turns it', async () => {
    await draw()
    await press('title')
    expect(titles()).toEqual(['alpha', 'Bravo', 'Charlie', 'Delta 9', 'Delta 10'])
    expect(ordered()).toEqual(['title:ascending'])
    await press('title')
    expect(titles()).toEqual(['Delta 10', 'Delta 9', 'Charlie', 'Bravo', 'alpha'])
    expect(ordered()).toEqual(['title:descending'])
  })

  test('are ordered by the moment asked, the newest first at the first press, a request with no date last either way', async () => {
    await draw()
    await press('requested')
    expect(titles()).toEqual(['Delta 9', 'alpha', 'Charlie', 'Delta 10', 'Bravo'])
    expect(ordered()).toEqual(['requested:descending'])
    await press('requested')
    expect(titles()).toEqual(['Delta 10', 'Charlie', 'alpha', 'Delta 9', 'Bravo'])
    expect(ordered()).toEqual(['requested:ascending'])
  })

  test('are ordered by the status the cell draws, the most urgent first: a request that reads "queued" in place of "downloading" stands where "queued" stands', async () => {
    await draw()
    // following is information; declined, pending and queued are neutral and stand together by their terms; fulfilled is success
    await press('status')
    expect(titles()).toEqual(['Charlie', 'Delta 9', 'Bravo', 'alpha', 'Delta 10'])
    await press('status')
    expect(titles()).toEqual(['Delta 10', 'alpha', 'Bravo', 'Delta 9', 'Charlie'])
  })

  test('with its downloads moving, the same request is downloading and stands with the information terms', async () => {
    await draw(ROWS, [{ wantedId: 'r2', adapter: 'a', clientJobId: 'j', state: 'downloading', speedBps: 5e6, progressPct: 10 }] as Download[])
    await press('status')
    // downloading, following (information, by term), then the neutral ones, then success
    expect(titles()).toEqual(['alpha', 'Charlie', 'Delta 9', 'Bravo', 'Delta 10'])
  })
})

describe('the order of the requests list is kept with the place', () => {
  test('an order is written with the place and read back, with the rows as it orders them', async () => {
    await draw()
    await press('requested')
    window.history.replaceState({}, '')
    act(() => keepView('t1'))
    expect(window.history.state.acquireView.state).toMatchObject({ sort: { columnId: 'requested', direction: 'descending' } })
    await leaveAndReturn()
    expect(ordered()).toEqual(['requested:descending'])
    expect(titles()).toEqual(['Delta 9', 'alpha', 'Charlie', 'Delta 10', 'Bravo'])
  })

  test('no order chosen is kept as none', async () => {
    await draw()
    window.history.replaceState({}, '')
    act(() => keepView('t1'))
    expect(window.history.state.acquireView.state.sort).toBeNull()
  })

  test('a new order starts the list at its first page', async () => {
    const many = Array.from({ length: 150 }, (_, i) => want(`m${i}`, `Title ${String(i).padStart(3, '0')}`, 'pending', '2026-12-01T10:00:00Z'))
    await draw(many, [])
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
    const rows = Array.from({ length: 100 }, (_, i) => want(`r${i}`, `Title ${i}`, 'pending', '2026-12-01T10:00:00Z'))
    window.history.replaceState({ acquireView: { view: 'requests', state: { tab: 'open', q: '', status: '', sort: { columnId: 'requested', direction: 'descending' } }, shown: 100, top: 0, opened: '#/library/x1', offset: 100, which: 0 } }, '')
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    const view = (r: Wanted[], load = READ) => <Requests api={{} as Api} rows={r} load={load} downloads={[]} admin autoGrab refresh={() => undefined} />
    const show = (node: ReactNode) => act(async () => root!.render(node))
    // the toggle column of the rows' details has no header text; the stand-in has no rows, so it has no such column
    const headOf = (table: Element | null) => [...table!.querySelectorAll('thead th')].filter((th) => th.textContent!.trim() !== 'details').map((th) => `${th.textContent!.trim()}${th.querySelector('button') ? ' [button]' : ''} ${th.getAttribute('aria-sort') ?? ''}`.trim())
    const view0 = () => host!.querySelector<HTMLElement>('.acq__view')!
    await show(view([], LOADING))
    await show(view(rows))
    await until(() => rowsShown() > 0, 'the rows')
    expect(view0().style.visibility).toBe('hidden')
    const standIn = headOf(view0().querySelector('.acq__holding .nc-dt--loading'))
    await until(() => view0().style.visibility === '', 'the view shown')
    const real = headOf(view0().querySelector('table'))
    expect(standIn).toEqual(real)
    expect(real).toContain('requested [button] descending')
  }, 30000)
})
