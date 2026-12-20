// @vitest-environment jsdom
// Which columns a table keeps in its row, and which it moves under it, at the widths of its thresholds. Each table is drawn by
// the view (or the component) that draws it, on sample rows, with the design system's real DataTable; the table's box width
// is given through a stubbed resize observer, the way the design system reads it. For each threshold T of a table: at a box of
// T the columns named here are under the row, at a box of T+1 they are in the row. The numbers are written out here and not
// imported: a constant changed without its test fails. (popin.test.tsx holds the constants' own numbers.)
//
// A column's importance is what the view gives it: a `high` column is always in the row, a `medium` one is under it at and
// below the table's `medium` threshold, a `low` one at and below its `low` threshold. The columns are named by their header.
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterAll, beforeAll, describe, expect, test, vi } from 'vitest'
import { stubFetch, stubToken } from '../../harness/stub'
import { until } from '../../harness/until'
import { ClientTable } from '../components/Bits'
import { ReleasePicker } from '../components/ReleasePicker'
import { SubtitlePicker } from '../components/SubtitlePicker'
import { makeApi, type Api, type ClientStatus, type SubtitleItem, type TrackedGrab, type TrackedTarget, type TrackedTitle } from '../lib/api'
import { READ } from '../lib/states'
import { Clients } from './Clients'
import { Downloads } from './Downloads'
import { Indexers } from './Indexers'
import { Library } from './Library'
import { Missing } from './Missing'
import { Requests } from './Requests'
import { Search } from './Search'
import { Subtitles } from './Subtitles'
import { Tracked } from './Tracked'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

// ── the box ──────────────────────────────────────────────────────────────────

/** The width every observed element is told it has, and the observers that hear it. */
let width = 1000
const observers = new Set<{ el: Element; cb: ResizeObserverCallback; self: ResizeObserver }>()

beforeAll(() => {
  class RO {
    constructor(private cb: ResizeObserverCallback) {}
    observe(el: Element) {
      observers.add({ el, cb: this.cb, self: this as unknown as ResizeObserver })
      this.cb([{ target: el, contentRect: { width } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver)
    }
    unobserve() {}
    disconnect() {
      for (const o of [...observers]) if (o.self === (this as unknown)) observers.delete(o)
    }
  }
  ;(globalThis as unknown as Record<string, unknown>).ResizeObserver = RO
  const w = window as unknown as Record<string, unknown>
  w.matchMedia =
    w.matchMedia ?? ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
  w.requestAnimationFrame = (cb: FrameRequestCallback) => window.setTimeout(() => cb(0), 0)
  w.cancelAnimationFrame = (id: number) => window.clearTimeout(id)
  vi.spyOn(console, 'error').mockImplementation(() => undefined)
})

/** Gives the tables a box of `w` px: what they draw under it is read after. */
async function box(w: number) {
  width = w
  await act(async () => {
    for (const o of [...observers]) o.cb([{ target: o.el, contentRect: { width: w } } as unknown as ResizeObserverEntry], o.self)
  })
}

// ── drawing ──────────────────────────────────────────────────────────────────

let host: HTMLDivElement | undefined
let root: Root | undefined

async function mount(node: ReactNode, ready: () => unknown = () => host!.querySelector('tbody tr[data-kind="row"]')) {
  width = 1000
  host = document.createElement('div')
  host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
  document.body.append(host)
  root = createRoot(host.querySelector('.acq__main')!)
  await act(async () => root!.render(node))
  await until(ready, 'the rows')
}
function unmount() {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
  observers.clear()
}

function api(): Api {
  stubFetch('/stub/', {})
  return makeApi('/stub/', stubToken(true), () => undefined)
}

const text = (el: Element) => (el.textContent ?? '').trim()
/** A table's root: the first one on the page, or the one whose own table has this label. */
const tableBox = (label?: string) =>
  label ? host!.querySelector(`table[aria-label="${label}"]`)!.closest<HTMLElement>('.nc-dt')! : host!.querySelector<HTMLElement>('.nc-dt')!
/** The columns in the row: the headers of the table's own header row, but the two the design system adds for the row's details and its actions. */
const inRow = (b: HTMLElement) =>
  [...b.querySelectorAll('thead th')]
    .filter((th) => th.closest('.nc-dt') === b)
    .map(text)
    .filter((t) => t && t !== 'details' && t !== 'actions')
    .sort()
/** The columns under the row: the names the table's rows give to what they moved. */
const under = (b: HTMLElement) =>
  [...new Set([...b.querySelectorAll('.nc-dt__popin-label')].filter((l) => l.closest('.nc-dt') === b).map(text))].sort()

type Columns = { high: string[]; medium: string[]; low: string[] }
type Popin = { low: number; medium?: number }

/**
 * The layout of a table at each side of each of its thresholds. `popin` is written out here. Without a `medium`, the
 * table has only the low threshold (the medium columns of such a table stay in the row down to the design system's own width).
 */
function layout(name: string, popin: Popin, cols: Columns, table: () => HTMLElement) {
  const sorted = (...lists: string[][]) => lists.flat().sort()
  const all = sorted(cols.high, cols.medium, cols.low)
  const at = async (w: number, shown: string[], moved: string[]) => {
    await box(w)
    expect(inRow(table()), `in the row at ${w}`).toEqual(shown)
    expect(under(table()), `under the row at ${w}`).toEqual(moved)
  }
  describe(`${name}: low ${popin.low}${popin.medium !== undefined ? `, medium ${popin.medium}` : ''}`, () => {
    test(`at ${popin.low} the low columns (${cols.low.join(', ')}) are under the row, at ${popin.low + 1} everything is in the row`, async () => {
      await at(popin.low, sorted(cols.high, cols.medium), sorted(cols.low))
      await at(popin.low + 1, all, [])
    })
    if (popin.medium !== undefined) {
      test(`at ${popin.medium} the medium columns (${cols.medium.join(', ')}) are under the row too, at ${popin.medium + 1} only the low ones are`, async () => {
        await at(popin.medium! + 1, sorted(cols.high, cols.medium), sorted(cols.low))
        await at(popin.medium!, sorted(cols.high), sorted(cols.medium, cols.low))
      })
    }
  })
}

// ── the tables ───────────────────────────────────────────────────────────────

describe('library', () => {
  beforeAll(async () => mount(<Library api={api()} tick={0} />))
  afterAll(unmount)
  layout(
    'the library',
    { low: 870 },
    { high: ['title', 'missing', 'on the way', 'upcoming', 'status'], medium: [], low: ['year', 'kind', 'episodes', 'held', 'seasons missing', 'next air date'] },
    () => tableBox(),
  )
})

describe('missing', () => {
  beforeAll(async () => mount(<Missing api={api()} admin tick={0} />))
  afterAll(unmount)
  layout('the missing view', { low: 804, medium: 610 }, { high: ['episode'], medium: ['status', 'grab', 'search'], low: ['aired', 'next search'] }, () => tableBox())
})

describe('subtitles', () => {
  beforeAll(async () => mount(<Subtitles api={api()} admin tick={0} start={{ tab: 'way' }} />))
  afterAll(unmount)
  layout('the subtitles view', { low: 794, medium: 498 }, { high: ['episode'], medium: ['language', 'status'], low: ['version', 'next try', 'aired'] }, () => tableBox())
})

describe('requests', () => {
  beforeAll(async () => {
    const a = api()
    await mount(<Requests api={a} rows={await a.wanted()} load={READ} downloads={[]} admin autoGrab refresh={() => undefined} />)
  })
  afterAll(unmount)
  layout(
    'the requests view',
    { low: 881, medium: 738 },
    { high: ['title', 'status'], medium: ['requested by', 'grab', 'from', 'progress'], low: ['year', 'requested'] },
    () => tableBox(),
  )
})

describe('downloads', () => {
  beforeAll(async () => {
    const a = api()
    await mount(<Downloads api={a} rows={await a.downloads()} load={READ} clients={[]} admin refresh={() => undefined} />)
  })
  afterAll(unmount)
  layout(
    'the downloads',
    { low: 771, medium: 470 },
    { high: ['title', 'status'], medium: ['client', 'progress'], low: ['speed', 'time left', 'finished'] },
    () => tableBox(),
  )
})

describe('the client table on downloads', () => {
  const client = (id: string): ClientStatus => ({ id, name: id, reachable: true, down_bps: 1000, up_bps: 0, paused: false, free_disk_bytes: 1e9, detail: { active_news_servers: '2' } })
  beforeAll(async () => mount(<ClientTable clients={[client('client-1'), client('client-2')]} />))
  afterAll(unmount)
  layout(
    'the client table',
    { low: 546, medium: 357 },
    { high: ['client', 'status'], medium: ['down', 'free disk'], low: ['active news servers'] },
    () => tableBox(),
  )
})

describe('search sources', () => {
  beforeAll(async () => mount(<Indexers api={api()} admin preferProtocol="usenet" onChanged={() => undefined} />))
  afterAll(unmount)
  layout(
    'the search sources',
    { low: 683, medium: 590 },
    { high: ['source', 'health'], medium: ['protocol', 'type', 'priority'], low: ['credentials'] },
    () => tableBox(),
  )
})

describe('clients', () => {
  beforeAll(async () => mount(<Clients api={api()} admin />))
  afterAll(unmount)
  layout('the clients', { low: 572, medium: 479 }, { high: ['client', 'status'], medium: ['type', 'handles'], low: ['credentials'] }, () => tableBox())
})

describe('the search view’s list of releases', () => {
  beforeAll(async () => {
    const a = api()
    await mount(<Search api={a} sources={[]} wanted={[]} admin refresh={() => undefined} />, () => host!.querySelector('input'))
    const input = host!.querySelector<HTMLInputElement>('input')!
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, 'quiet')
      input.dispatchEvent(new Event('input', { bubbles: true }))
    })
    await act(async () => void [...host!.querySelectorAll('button')].find((b) => text(b) === 'search')!.click())
    await until(() => host!.querySelector('tbody tr[data-kind="row"]'), 'the releases')
  })
  afterAll(unmount)
  layout(
    'the releases of a search',
    { low: 653, medium: 388 },
    { high: ['release'], medium: ['protocol', 'size', 'score'], low: ['source', 'seeders'] },
    () => tableBox(),
  )
})

describe('the release dialog’s list of releases', () => {
  const dialogBox = () => document.querySelector<HTMLElement>('[role="dialog"] .nc-dt')!
  beforeAll(async () => {
    const a = api()
    await mount(
      <ReleasePicker title="quiet" load={() => a.search('quiet', [])} pick={() => Promise.resolve()} onClose={() => undefined} onGrabbed={() => undefined} />,
      () => document.querySelector('[role="dialog"] tbody tr[data-kind="row"]'),
    )
  })
  afterAll(unmount)
  layout(
    'the releases in the dialog',
    { low: 565, medium: 312 },
    { high: ['release'], medium: ['protocol', 'size'], low: ['source', 'seeders'] },
    dialogBox,
  )
})

describe('the subtitle picker’s list of versions', () => {
  const dialogBox = () => document.querySelector<HTMLElement>('[role="dialog"] .nc-dt')!
  beforeAll(async () => {
    const a = api()
    const item = { itemId: 'item-1', language: 'de', languageName: 'German' } as unknown as SubtitleItem
    await mount(
      <SubtitlePicker api={a} row={item} name="quiet" source="source-a" onClose={() => undefined} onPicked={() => undefined} />,
      () => document.querySelector('[role="dialog"] tbody tr[data-kind="row"]'),
    )
  })
  afterAll(unmount)
  layout(
    'the versions in the dialog',
    { low: 804, medium: 471 },
    { high: ['version'], medium: ['fit', 'downloads', 'rating'], low: ['language', 'source'] },
    dialogBox,
  )
})

describe('a title’s seasons, episodes and grabs', () => {
  const grab: TrackedGrab = { id: 'grab-1', state: 'failed', detail: '', releaseTitle: 'Invented.Show.S01E02.1080p.WEB', via: 'client-1', replaces: false, createdAt: '2026-12-01T10:00:00Z' }
  const target = (id: string, status: TrackedTarget['status'], n: number, grabs: TrackedGrab[] = []): TrackedTarget => ({
    id, season: 1, episode: n, title: `Episode ${n}`, airDate: '2020-01-01', status, monitored: true, progress: status === 'onTheWay' ? 40 : null, lastSearchAt: null,
    result: '', releases: null, bestRelease: '', detail: '', heldPlayable: status === 'held', grabs,
  })
  const targets = [target('held-1', 'held', 1), target('failed-2', 'failed', 2, [grab]), target('miss-3', 'missing', 3)]
  const title: TrackedTitle = {
    title: {
      titleId: 'series:7', kind: 'series', tmdbId: 7, tvdbId: 0, title: 'The Hollow Compass', year: 2020, runs: 'running', monitored: true, followed: true,
      episodes: 3, held: 1, missing: 2, onTheWay: 0, upcoming: 0, failed: 1, holdingsKnown: true, holdingsAt: '2026-12-01T10:00:00Z',
      nextAirAt: null, seasonsMissing: [1], status: 'missing',
    },
    seasons: [{ season: 1, name: 'Season 1', read: true, airDate: '2020-01-01', episodes: 3, held: 1, missing: 2, onTheWay: 0, upcoming: 0, failed: 1, status: 'missing' }],
    targets,
    request: null,
    page: null,
    pageState: 'none',
  }
  beforeAll(async () => {
    await mount(<Tracked api={{} as Api} title={title} admin onChanged={() => undefined} />, () => host!.querySelector('table[aria-label="seasons"]'))
    // the season is open to its episodes; the failed episode's details hold its grabs
    await until(() => host!.querySelector('table[aria-label="episodes of season 1"] tbody tr[data-kind="row"]'), 'the episodes')
    await act(async () => void host!.querySelector<HTMLElement>('[aria-label="details: S01E02"]')!.click())
    await until(() => host!.querySelector('table[aria-label="newest grabs"]'), 'the grabs')
  })
  afterAll(unmount)

  layout(
    'the seasons',
    { low: 730, medium: 480 },
    { high: ['season', 'status'], medium: ['name', 'missing', 'on the way'], low: ['aired', 'episodes', 'held', 'upcoming'] },
    () => tableBox('seasons'),
  )
  layout(
    'the episodes',
    { low: 800, medium: 570 },
    { high: ['no.', 'status'], medium: ['title', 'progress', 'result'], low: ['aired', 'last search', 'releases'] },
    () => tableBox('episodes of season 1'),
  )

  // The newest grabs keep all four columns at any box a page can have: {low: 1, medium: 1} moves the low and the medium
  // column together, and only in a box of 1 px or less, which no page gives. So at 1 px the status and via columns are
  // under the row, at 2 px all four columns are in it, and so they are at the narrowest box measured.
  test('at 1 the status and via columns are under the row, at 2 all four columns are in it', async () => {
    await box(1)
    expect(inRow(tableBox('newest grabs'))).toEqual(['grabbed', 'release'])
    expect(under(tableBox('newest grabs'))).toEqual(['status', 'via'])
    await box(2)
    expect(inRow(tableBox('newest grabs'))).toEqual(['grabbed', 'release', 'status', 'via'])
    expect(under(tableBox('newest grabs'))).toEqual([])
  })
  test('the grabs keep all four columns at the narrowest box measured (272 px) and at 326 px', async () => {
    for (const w of [272, 326]) {
      await box(w)
      expect(inRow(tableBox('newest grabs')), `in the row at ${w}`).toEqual(['grabbed', 'release', 'status', 'via'])
      expect(under(tableBox('newest grabs')), `under the row at ${w}`).toEqual([])
    }
  })
})
