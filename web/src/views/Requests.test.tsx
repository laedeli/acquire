// @vitest-environment jsdom
import { renderToStaticMarkup } from 'react-dom/server'
import { afterAll, beforeAll, describe, expect, test, vi } from 'vitest'
import { DataTable } from '@nalet/design-system'
import type { Download, Wanted } from '../lib/api'
import { requestStatusWords } from '../lib/words'
import { REQUESTS_POPIN, REQUEST_STATES, RequestFacts, requestActions, requestColumns } from './Requests'

let quiet: ReturnType<typeof vi.spyOn>
beforeAll(() => {
  quiet = vi.spyOn(console, 'error').mockImplementation(() => undefined)
})
afterAll(() => quiet.mockRestore())

const noop = () => undefined
const want = (more: Partial<Wanted> = {}): Wanted => ({
  id: 'w1', tmdbId: 1, mediaType: 'tv', title: 'The Quiet Harbour', year: 2020, posterUrl: '', requestedBy: 'x', requestedByName: 'Ada Example', requestedAt: '2026-12-01T10:00:00Z',
  status: 'following', detail: '', itemId: '', updatedAt: '', approval: 'approved', autoGrab: true, autoGrabAired: true,
  progress: { kind: 'series', running: true, inventoryAt: null, holdingsKnown: true, episodes: 20, held: 15, playable: 15, onTheWay: 1, missing: 2, failed: 0, unaired: 2 }, ...more,
})
const a = (admin: boolean, downloadsOf: (w: Wanted) => Download[] = () => []) => ({
  admin, autoGrab: true, busy: '', downloadsOf, onApprove: noop, onDecline: noop, onFindGrab: noop, onReleases: noop, onMagnet: noop, onRemove: noop,
})
const table = (rows: Wanted[], admin = true) =>
  renderToStaticMarkup(<DataTable<Wanted> columns={requestColumns(a(admin))} rows={rows} rowKey={(w) => w.id} aria-label="requests" />)
const dom = (html: string) => {
  const d = document.createElement('div')
  d.innerHTML = html
  return d
}
const headers = (html: string) => [...dom(html).querySelectorAll('thead th')].map((th) => th.textContent?.trim() ?? '')
const cells = (html: string) =>
  [...dom(html).querySelectorAll('tbody tr')].map((tr) => [...tr.querySelectorAll('td, th')].map((c) => c.textContent?.trim() ?? '')).filter((r) => r.length > 0)

describe('the requests table', () => {
  test('has one fact per column, in this order, and a column of actions and of who asked for an admin alone', () => {
    expect(requestColumns(a(true)).map((c) => c.id)).toEqual(['title', 'year', 'requested', 'requestedBy', 'status', 'grabbed', 'from', 'progress', 'actions'])
    expect(requestColumns(a(false)).map((c) => c.id)).toEqual(['title', 'year', 'requested', 'status', 'grabbed', 'from', 'progress'])
    expect(headers(table([want()]))).toEqual(['title', 'year', 'requested', 'requested by', 'status', 'grab', 'from', 'progress', 'actions'])
  })
  test('says who grabs it and from where in the words of the lists, and no sentence in a row', () => {
    const row = cells(table([want()]))[0]
    expect(row.slice(4, 7)).toEqual(['following', 'on its own', 'every episode'])
    expect(row.join(' ')).not.toMatch(/·|grabbed on their own|an admin grabs/)
  })
  test('shows a status for each request status of the list, in its words', () => {
    const rows = Object.keys(requestStatusWords).map((status, i) => want({ id: `w${i}`, status }))
    // The design system's Status may put its kind in front for a reader ("error: failed").
    expect(cells(table(rows)).map((r) => r[4].replace(/^\w+: /, ''))).toEqual(Object.values(requestStatusWords))
    expect(Object.keys(REQUEST_STATES).sort()).toEqual(Object.keys(requestStatusWords).sort())
  })
  test('shows the empty mark, read for what it stands for, where a fact does not apply', () => {
    const html = table([want({ status: 'fulfilled' }), want({ id: 'w2', requestedByName: '' })])
    expect(html).toContain('<span aria-hidden="true">—</span><span class="acq__sr">nothing to grab</span>')
    expect(html).toContain('<span class="acq__sr">no name</span>')
    expect(html).toContain('<span class="acq__sr">not a series</span>')
  })
  test('shows the share held as the progress of a series, and the download’s where there is one', () => {
    expect(cells(table([want()]))[0][7]).toBe('75%')
    const withJob = renderToStaticMarkup(
      <DataTable<Wanted> columns={requestColumns(a(true, () => [{ state: 'downloading', progressPct: 40 } as Download]))} rows={[want()]} rowKey={(w) => w.id} aria-label="requests" />,
    )
    expect(cells(withJob)[0][7]).toBe('40%')
  })
  test('a downloading request with a queued download listed before a running one is downloading, and its bar has no status text', () => {
    const queued = { state: 'queued', speedBps: 0, progressPct: 0, bytesDone: 0, bytesTotal: 1000 } as Download
    const running = { state: 'downloading', speedBps: 9e6, progressPct: 50, bytesDone: 1000, bytesTotal: 1000 } as Download
    const html = renderToStaticMarkup(
      <DataTable<Wanted> columns={requestColumns(a(true, () => [queued, running]))} rows={[want({ status: 'downloading' })]} rowKey={(w) => w.id} aria-label="requests" />,
    )
    const row = cells(html)[0]
    expect(row[4]).toBe('downloading')
    const el = dom(html)
    expect(el.querySelector('.nc-progress')?.getAttribute('data-state')).toBe('running')
    expect(el.querySelector('progress')?.getAttribute('aria-valuetext')).toBe('50%')
  })
  test('a downloading request whose downloads all wait says queued, and one whose downloads move at no speed says stalled', () => {
    const say = (downloads: Partial<Download>[]) =>
      cells(
        renderToStaticMarkup(
          <DataTable<Wanted> columns={requestColumns(a(true, () => downloads as Download[]))} rows={[want({ status: 'downloading' })]} rowKey={(w) => w.id} aria-label="requests" />,
        ),
      )[0][4]
    expect(say([{ state: 'queued', speedBps: 0 }])).toBe('queued')
    expect(say([{ state: 'downloading', speedBps: 0 }, { state: 'queued', speedBps: 0 }])).toContain('stalled')
    // paused: the word of the download's state, never queued or stalled
    expect(say([{ state: 'paused', speedBps: 0 }])).toBe('paused')
    expect(say([{ state: 'paused', speedBps: 0 }, { state: 'queued', speedBps: 0 }])).toBe('queued')
    expect(say([{ state: 'paused', speedBps: 0 }, { state: 'downloading', speedBps: 9e6 }])).toBe('downloading')
  })
  test('pins the widths at which it moves columns under the row', () => {
    expect(REQUESTS_POPIN).toEqual({ low: 881, medium: 738 })
  })
})

describe('a row’s details', () => {
  test('draw "searched from" with its time of day, and the other dates without', () => {
    const movie = want({
      status: 'waiting', searchAhead: true, searchedFrom: '2026-12-20T14:05:00Z',
      progress: { kind: 'movie', running: false, inventoryAt: '2026-12-01T10:00:00Z', holdingsKnown: true, episodes: 0, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0, unaired: 0, movie: { state: 'wanted', airDate: '2026-12-19T00:00:00Z', releaseKind: 'digital' } },
    })
    const d = dom(renderToStaticMarkup(<RequestFacts w={movie} admin />))
    const value = (name: string) => [...d.querySelectorAll('.nc-facts__item')].find((i) => i.querySelector('dt')?.textContent === name)?.querySelector('dd')?.textContent ?? ''
    expect(value('searched from')).toMatch(/\d{1,2}:\d{2}/)
    expect(value('home release')).not.toMatch(/\d{1,2}:\d{2}/)
    expect(value('home release')).toMatch(/2026/)
  })
  test('draw a series’ "searched from" with its time of day and its "next air date" without, when the server sent it', () => {
    const next = { season: 2, episode: 5, airDate: '2026-12-20T00:00:00Z', searchedFrom: '2026-12-21T06:00:00Z' }
    const series = want({
      status: 'following',
      progress: { kind: 'series', running: true, inventoryAt: '2026-12-01T10:00:00Z', holdingsKnown: true, episodes: 5, held: 1, playable: 1, onTheWay: 0, missing: 0, failed: 0, unaired: 4, next },
    })
    const names = (w: Wanted) => [...dom(renderToStaticMarkup(<RequestFacts w={w} admin />)).querySelectorAll('.nc-facts__item')].map((i) => [i.querySelector('dt')?.textContent, i.querySelector('dd')?.textContent])
    const f = names(series)
    const at = f.findIndex((x) => x[0] === 'next air date')
    expect(f[at][1]).not.toMatch(/\d{1,2}:\d{2}/)
    expect(f[at + 1][0]).toBe('searched from')
    expect(f[at + 1][1]).toMatch(/\d{1,2}:\d{2}/)
    const plain = { ...series, progress: { ...series.progress!, next: { ...next, searchedFrom: undefined } } }
    expect(names(plain).map((x) => x[0])).not.toContain('searched from')
  })
})

describe('what an admin may do with a request', () => {
  const items = (w: Wanted) => requestActions(w, a(true))
  const off = (w: Wanted) => items(w).filter((i) => i.disabled).map((i) => i.id)
  test('is a menu of the same items for every row, off where it does not apply', () => {
    expect(items(want()).map((i) => i.id)).toEqual(['approve', 'decline', 'findGrab', 'releases', 'magnet', 'remove'])
    expect(off(want())).toEqual(['approve', 'decline', 'findGrab', 'releases', 'magnet'])
  })
  test('approve and decline are for a request that awaits, approve alone for one declined', () => {
    expect(off(want({ approval: 'awaiting' }))).toEqual(['findGrab', 'releases', 'magnet'])
    expect(off(want({ approval: 'declined' }))).toEqual(['decline', 'findGrab', 'releases', 'magnet'])
  })
  test('find & grab and releases are for a movie pending or failed, where grabbing is on; magnet where it is off too', () => {
    const movie = (status: string) => want({ status, progress: { kind: 'movie', running: false, inventoryAt: null, holdingsKnown: true, episodes: 0, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0, unaired: 0, movie: { state: 'wanted' } } })
    expect(off(movie('pending'))).toEqual(['approve', 'decline'])
    expect(off(movie('failed'))).toEqual(['approve', 'decline'])
    expect(off(movie('waiting'))).toEqual(['approve', 'decline', 'findGrab', 'releases', 'magnet'])
    expect(requestActions(movie('pending'), { ...a(true), autoGrab: false }).filter((i) => i.disabled).map((i) => i.id)).toEqual(['approve', 'decline', 'findGrab', 'releases'])
  })
})
