// @vitest-environment jsdom
// A grab that left targets out says why, in the missing view as on a title's page: one banner, the three counts and one
// fact for each reason; and no second toast. Where all was queued each view keeps its toast.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, test, vi } from 'vitest'
import { toast } from '@nalet/design-system'
import type { Api, GrabAnswer, MissingRow, TrackedTarget, TrackedTitle } from '../lib/api'
import { Missing } from './Missing'
import { Tracked } from './Tracked'

vi.mock('@nalet/design-system', async (orig) => ({ ...(await orig<typeof import('@nalet/design-system')>()), toast: vi.fn() }))

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let quiet: ReturnType<typeof vi.spyOn>
beforeAll(() => {
  quiet = vi.spyOn(console, 'error').mockImplementation(() => undefined)
  class RO {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  const g = globalThis as unknown as Record<string, unknown>
  g.ResizeObserver = g.ResizeObserver ?? RO
  const w = window as unknown as Record<string, unknown>
  w.matchMedia =
    w.matchMedia ?? ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
})
afterAll(() => quiet.mockRestore())

let host: HTMLDivElement | undefined
let root: Root | undefined
beforeEach(() => vi.mocked(toast).mockClear())
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
  window.history.replaceState(null, '')
})

const SKIPS: GrabAnswer = { queued: ['t1'], skipped: 4, skippedBy: { inLibrary: 2, onTheWay: 0, awaiting: 1, notFound: 1 } }
const FACTS = ['queued1', 'skipped4', 'not sent0', 'in library2', 'awaiting1', 'not found1']

const click = (el: Element | undefined | null) => act(async () => void (el as HTMLElement).click())
const buttonOf = (text: RegExp) => [...document.querySelectorAll('button')].find((b) => text.test(b.textContent?.trim() ?? ''))
const bannerOf = (where: ParentNode) => [...where.querySelectorAll('.nc-strip')].find((b) => b.textContent?.includes('grab '))
const factsOf = (banner: Element) => [...banner.querySelectorAll('.nc-facts__item')].map((i) => i.textContent)
/** A group's "grab all 3" and the yes a grab of more than one target waits for. */
const grabAll = async () => {
  await click(buttonOf(/^grab all 3$/))
  await click(buttonOf(/^grab 3$/))
}

describe('the missing view', () => {
  const rows: MissingRow[] = [1, 2, 3].map((n) => ({
    targetId: `t${n}`, titleId: 's-1', title: 'Amber Coast', kind: 'series', season: 1, episode: n, airDate: '2026-12-01T00:00:00Z', state: 'wanted',
    detail: '', searchOutcome: '', searchDetail: '', lastSearchAt: null, searchFailures: 0, backoffUntil: null, grabQueued: false, searchable: true,
  }))
  const api = (answer: GrabAnswer) =>
    ({
      missing: async () => ({ missing: rows, holdings: { unknown: 0, lastAt: null }, autoGrab: true, autoGrabNew: false, newWithinDays: 14 }),
      counts: async () => ({ titles: 1, series: 1, movies: 0, targets: 3, held: 0, missing: 3, inFlight: 0, failed: 0, unaired: 0, inBackoff: 0, holdingsUnknown: 0 }),
      grabTargets: vi.fn(async () => answer),
    }) as unknown as Api & { grabTargets: ReturnType<typeof vi.fn> }

  async function show(a: Api) {
    host = document.createElement('div')
    host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
    document.body.append(host)
    root = createRoot(host.querySelector('.acq__main')!)
    await act(async () => root!.render(<Missing api={a} admin tick={0} />))
    await act(async () => void (await new Promise((r) => setTimeout(r, 20))))
  }

  test('a grab that skips some is one banner with its facts and no second toast', async () => {
    const a = api(SKIPS)
    await show(a)
    await grabAll()
    expect(a.grabTargets).toHaveBeenCalledTimes(1)
    const banner = bannerOf(host!)!
    expect(banner.textContent).toContain('grab partly queued')
    expect(factsOf(banner)).toEqual(FACTS)
    expect(toast).not.toHaveBeenCalled()
    expect(host!.textContent).not.toContain('skipped 4')
  })

  test('the banner goes away with its dismiss, and with the next grab', async () => {
    const a = api(SKIPS)
    await show(a)
    await grabAll()
    expect(bannerOf(host!)).toBeTruthy()
    await click(bannerOf(host!)!.querySelector('button[aria-label]'))
    expect(bannerOf(host!)).toBeUndefined()
    await grabAll()
    expect(bannerOf(host!)).toBeTruthy()
    a.grabTargets.mockImplementationOnce(async () => ({ queued: ['t1', 't2', 't3'], skipped: 0 }))
    await grabAll()
    expect(bannerOf(host!)).toBeUndefined()
    expect(toast).toHaveBeenCalledTimes(1)
  })

  test('an answer without reasons has the three counts and no reason fact', async () => {
    await show(api({ queued: ['t1', 't2'], skipped: 1 }))
    await grabAll()
    expect(factsOf(bannerOf(host!)!)).toEqual(['queued2', 'skipped1', 'not sent0'])
    expect(toast).not.toHaveBeenCalled()
  })

  test('a reason the console does not know is "other"', async () => {
    await show(api({ queued: [], skipped: 3, skippedBy: { inLibrary: 0, tooNew: 3 } }))
    await grabAll()
    expect(bannerOf(host!)!.textContent).toContain('grab not queued')
    expect(factsOf(bannerOf(host!)!)).toEqual(['queued0', 'skipped3', 'not sent0', 'other3'])
  })

  test('where all was queued the toast stays, as it was, and there is no banner', async () => {
    await show(api({ queued: ['t1', 't2', 't3'], skipped: 0, skippedBy: { inLibrary: 0, onTheWay: 0, awaiting: 0, notFound: 0 } }))
    await grabAll()
    expect(bannerOf(host!)).toBeUndefined()
    expect(toast).toHaveBeenCalledTimes(1)
    expect(vi.mocked(toast).mock.calls[0][0]).toBe('3 episodes queued')
  })
})

describe('a title’s page', () => {
  const target = (id: string, n: number): TrackedTarget => ({
    id, season: 1, episode: n, title: `Episode ${n}`, airDate: '2020-01-01', status: 'missing', monitored: true, progress: null, lastSearchAt: null, result: '',
    releases: null, bestRelease: '', detail: '', heldPlayable: false,
  })
  const title = (): TrackedTitle => ({
    title: {
      titleId: 'series:7', kind: 'series', tmdbId: 7, tvdbId: 0, title: 'The Hollow Compass', year: 2020, runs: 'running', monitored: true, followed: true,
      episodes: 1, held: 0, missing: 1, onTheWay: 0, upcoming: 0, failed: 0, holdingsKnown: true, holdingsAt: '2026-12-01T10:00:00Z', nextAirAt: null, seasonsMissing: [1], status: 'missing',
    },
    seasons: [{ season: 1, name: 'Season 1', read: true, airDate: '2020-01-01', episodes: 1, held: 0, missing: 1, onTheWay: 0, upcoming: 0, failed: 0, status: 'missing' }],
    targets: [target('miss-1', 1)],
    request: null,
    page: null,
    pageState: 'none',
  })

  test('says the same banner, with the same facts, for the same answer', async () => {
    const grabTargets = vi.fn(async () => SKIPS)
    host = document.createElement('div')
    document.body.append(host)
    root = createRoot(host)
    await act(async () => root!.render(<Tracked api={{ grabTargets } as unknown as Api} title={title()} admin onChanged={() => undefined} />))
    await click(host.querySelector('tr[data-key="miss-1"] input[type=checkbox]'))
    await click(buttonOf(/^grab 1 selected$/))
    const banner = bannerOf(host)!
    expect(banner.textContent).toContain('grab partly queued')
    expect(factsOf(banner)).toEqual(FACTS)
  })
})
