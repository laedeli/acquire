// @vitest-environment jsdom
// The missing view's grab, at the level of the view: the same yes as a title's page for more than one target, calls of
// 200, a call that fails (the banner with `not sent` and what it said, the list read again), and the selection after a
// grab: what it was, less the targets that were sent.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, test, vi } from 'vitest'
import { toast } from '@nalet/design-system'
import type { Api, GrabAnswer, MissingRow } from '../lib/api'
import { Missing } from './Missing'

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

const click = (el: Element | undefined | null) => act(async () => void (el as HTMLElement).click())
const buttonOf = (text: RegExp) => [...document.querySelectorAll('button')].find((b) => text.test(b.textContent?.trim() ?? ''))
const bannerOf = (where: ParentNode) => [...where.querySelectorAll('.nc-strip')].find((b) => b.textContent?.includes('grab '))
const factsOf = (banner: Element) => [...banner.querySelectorAll('.nc-facts__item')].map((i) => i.textContent)
const tick = (id: string) => click(document.querySelector(`tr[data-key="${id}"] input[type=checkbox]`))

const makeRows = (n: number): MissingRow[] =>
  Array.from({ length: n }, (_, i) => ({
    targetId: `t${i + 1}`, titleId: 's-1', title: 'Amber Coast', kind: 'series', season: 1, episode: i + 1, airDate: '2026-12-01T00:00:00Z', state: 'wanted',
    detail: '', searchOutcome: '', searchDetail: '', lastSearchAt: null, searchFailures: 0, backoffUntil: null, grabQueued: false, searchable: true,
  }))

/** An api whose grab queues every id it is given, unless `grab` says otherwise. */
const api = (n: number, grab?: (ids: string[], call: number) => Promise<GrabAnswer>) => {
  let calls = 0
  const rows = makeRows(n)
  return {
    missing: vi.fn(async () => ({ missing: rows, holdings: { unknown: 0, lastAt: null }, autoGrab: true, autoGrabNew: false, newWithinDays: 14 })),
    counts: async () => ({ titles: 1, series: 1, movies: 0, targets: n, held: 0, missing: n, inFlight: 0, failed: 0, unaired: 0, inBackoff: 0, holdingsUnknown: 0 }),
    grabTargets: vi.fn(async (ids: string[]) => (grab ? grab(ids, calls++) : { queued: ids, skipped: 0 })),
  } as unknown as Api & { grabTargets: ReturnType<typeof vi.fn>; missing: ReturnType<typeof vi.fn> }
}

async function show(a: Api) {
  host = document.createElement('div')
  host.innerHTML = '<div class="box"><div class="acq__main"></div></div>'
  document.body.append(host)
  root = createRoot(host.querySelector('.acq__main')!)
  await act(async () => root!.render(<Missing api={a} admin tick={0} />))
  await act(async () => void (await new Promise((r) => setTimeout(r, 20))))
}

describe('the missing view asks for the same yes as a title’s page', () => {
  test('more than one target waits for the yes, with the count; no sends nothing', async () => {
    const a = api(3)
    await show(a)
    await click(buttonOf(/^grab all 3$/))
    expect(a.grabTargets).not.toHaveBeenCalled()
    expect(document.querySelector('[role="dialog"]')?.textContent).toContain('grab 3 missing')
    await click(buttonOf(/^cancel$/))
    expect(a.grabTargets).not.toHaveBeenCalled()
    await click(buttonOf(/^grab all 3$/))
    await click(buttonOf(/^grab 3$/))
    expect(a.grabTargets).toHaveBeenCalledTimes(1)
    expect(a.grabTargets).toHaveBeenCalledWith(['t1', 't2', 't3'])
  })

  test('one target is sent at once, with no question', async () => {
    const a = api(3)
    await show(a)
    await tick('t2')
    await click(buttonOf(/^grab 1 selected$/))
    expect(document.querySelector('[role="dialog"]')).toBeNull()
    expect(a.grabTargets).toHaveBeenCalledTimes(1)
    expect(a.grabTargets).toHaveBeenCalledWith(['t2'])
  })
})

describe('the missing view sends a grab in calls of 200', () => {
  test('450 targets: the yes, then calls of 200, 200 and 50', async () => {
    const a = api(450)
    await show(a)
    await tick('t1')
    await click(buttonOf(/^select all 450$/))
    await click(buttonOf(/^grab 450 selected$/))
    expect(a.grabTargets).not.toHaveBeenCalled()
    await click(buttonOf(/^grab 450$/))
    expect(a.grabTargets.mock.calls.map((c) => c[0].length)).toEqual([200, 200, 50])
  })
})

describe('a grab whose call fails', () => {
  test('is the banner with `not sent` and what the call said, the list is read again, the unsent stay selected', async () => {
    const a = api(450, async (ids, call) => {
      if (call === 1) throw new Error('the server said no')
      return { queued: ids, skipped: 0 }
    })
    await show(a)
    await tick('t1')
    await click(buttonOf(/^select all 450$/))
    await click(buttonOf(/^grab 450 selected$/))
    const reads = a.missing.mock.calls.length
    await click(buttonOf(/^grab 450$/))
    expect(a.grabTargets).toHaveBeenCalledTimes(2)
    const banner = bannerOf(host!)!
    expect(banner.textContent).toContain('grab partly queued')
    expect(factsOf(banner)).toEqual(['queued200', 'skipped0', 'not sent250'])
    // what the call said is the banner's details
    expect(banner.textContent).toContain('detailsthe server said no')
    expect(a.missing.mock.calls.length).toBeGreaterThan(reads)
    // only the 250 not sent are still selected
    expect(buttonOf(/^grab 250 selected$/)).toBeTruthy()
  })

  test('that sent nothing leaves a row grabbed alone as it was, and does not tick it', async () => {
    const a = api(4, async () => {
      throw new Error('down')
    })
    await show(a)
    await tick('t1')
    await click(buttonOf(/^grab 1 selected$/))
    expect(bannerOf(host!)!.textContent).toContain('grab not queued')
    expect(factsOf(bannerOf(host!)!)).toEqual(['queued0', 'skipped0', 'not sent1'])
    expect(buttonOf(/^grab 1 selected$/)).toBeTruthy()
  })
})

describe('the selection after a grab', () => {
  test('a group grab that sent a ticked row takes it out of the selection', async () => {
    const a = api(3, async (ids) => ({ queued: ids, skipped: 0 }))
    await show(a)
    await tick('t1')
    await click(buttonOf(/^grab all 3$/))
    await click(buttonOf(/^grab 3$/))
    // all three were sent, t1 among them: nothing is selected
    expect(buttonOf(/selected$/)).toBeUndefined()
  })
})
