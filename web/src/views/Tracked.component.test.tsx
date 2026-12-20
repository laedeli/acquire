// @vitest-environment jsdom
// The tracked page's behaviour, in a DOM: who may select and grab, what a grab is confirmed with, how a grab of more than
// one call goes and what the page says when a later call fails, and what is selected after it. Pure parts are tested in
// lib/tracked.test.ts; these hold what only the component does.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import type { Api, Candidate, TargetStatus, TrackedTarget, TrackedTitle } from '../lib/api'
import { Tracked } from './Tracked'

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
  w.matchMedia =
    w.matchMedia ??
    ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
})

const target = (id: string, status: TargetStatus, n: number): TrackedTarget => ({
  id, season: 1, episode: n, title: `Episode ${n}`, airDate: '2020-01-01', status, monitored: true, progress: null, lastSearchAt: null, result: '',
  releases: null, bestRelease: '', detail: '', heldPlayable: false,
})
const titleOf = (targets: TrackedTarget[]): TrackedTitle => ({
  title: {
    titleId: 'series:7', kind: 'series', tmdbId: 7, tvdbId: 0, title: 'The Hollow Compass', year: 2020, runs: 'running', monitored: true, followed: true,
    episodes: targets.length, held: 0, missing: targets.length, onTheWay: 0, upcoming: 0, failed: 0, holdingsKnown: true, holdingsAt: '2026-12-01T10:00:00Z',
    nextAirAt: null, seasonsMissing: [1], status: 'missing',
  },
  seasons: [{ season: 1, name: 'Season 1', read: true, airDate: '2020-01-01', episodes: targets.length, held: 0, missing: targets.length, onTheWay: 0, upcoming: 0, failed: 0, status: 'missing' }],
  targets,
  request: null,
  page: null,
  pageState: 'none',
})
const small = () => titleOf([target('held-1', 'held', 1), target('miss-2', 'missing', 2), target('miss-3', 'missing', 3)])
const many = (n: number) => titleOf(Array.from({ length: n }, (_, i) => target(`t${i + 1}`, 'missing', i + 1)))

const candidate = { title: 'Invented.Release.S01E01', release: 'ref-1', source: 'src', protocol: 'usenet', indexer: 'source-a', size: 1, seeders: 0, reason: '', best: true } as unknown as Candidate

type Fake = {
  grabTargets: ReturnType<typeof vi.fn>
  targetReleases: ReturnType<typeof vi.fn>
  pickTarget: ReturnType<typeof vi.fn>
}
const fakeApi = (grab?: (ids: string[]) => Promise<{ queued: string[]; skipped: number }>): Fake & Api => {
  const f: Fake = {
    grabTargets: vi.fn(grab ?? (async (ids: string[]) => ({ queued: ids, skipped: 0 }))),
    targetReleases: vi.fn(async () => ({ candidates: [candidate], incomplete: [] })),
    pickTarget: vi.fn(async () => ({})),
  }
  return f as Fake & Api
}

async function show(api: Api, title: TrackedTitle, admin: boolean, onChanged: () => void = () => {}) {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () => {
    root!.render(<Tracked api={api} title={title} admin={admin} onChanged={onChanged} />)
  })
}

const rowOf = (key: string) => host!.querySelector(`tr[data-key="${key}"]`)!
const boxOf = (key: string) => rowOf(key).querySelector<HTMLInputElement>('input[type=checkbox]')!
const button = (text: string, within: ParentNode = document) =>
  [...within.querySelectorAll('button')].find((b) => b.textContent?.trim() === text) as HTMLButtonElement | undefined
const menuButton = (name: string) => [...host!.querySelectorAll('button')].find((b) => b.getAttribute('aria-label') === name) as HTMLButtonElement
const click = (el: Element | undefined | null) => act(async () => void (el as HTMLElement).click())
const selectedCount = () => host!.querySelector('.nc-seltoolbar__number')?.textContent ?? ''
const checked = () => [...host!.querySelectorAll('tr[aria-selected="true"]')].length
const dialog = () => document.querySelector('[role=dialog]')

async function menuItems(name: string) {
  await click(menuButton(name))
  const menus = document.querySelectorAll('[role=menu]')
  return [...menus[menus.length - 1].querySelectorAll<HTMLElement>('[role=menuitem]')]
}
const disabled = (el: HTMLElement) => el.getAttribute('aria-disabled') === 'true' || (el as HTMLButtonElement).disabled

describe('who may select and grab', () => {
  test('a user has no checkbox, no toolbar and no menu of actions', async () => {
    await show(fakeApi(), small(), false)
    expect(host!.querySelectorAll('input[type=checkbox]').length).toBe(0)
    expect(host!.querySelector('[role=toolbar]')).toBeNull()
    expect([...host!.querySelectorAll('button')].filter((b) => b.getAttribute('aria-label')?.startsWith('actions')).length).toBe(0)
    expect(button('grab all missing', host!)).toBeUndefined()
    // the rows are there
    expect(rowOf('miss-2')).toBeTruthy()
  })

  test('an admin selects the rows that can be grabbed, not a held one, and has the toolbar and the menus', async () => {
    await show(fakeApi(), small(), true)
    expect(boxOf('held-1').disabled).toBe(true)
    expect(boxOf('miss-2').disabled).toBe(false)
    expect(host!.querySelector('[role=toolbar]')).toBeTruthy()
    expect(menuButton('actions S01E02')).toBeTruthy()
    expect(menuButton('actions for season 1')).toBeTruthy()
  })

  test('a held row can be replaced but not picked or grabbed; a missing row the other way round', async () => {
    await show(fakeApi(), small(), true)
    const held = await menuItems('actions S01E01')
    expect(held.map((i) => [i.textContent, disabled(i)])).toEqual([['pick a release', true], ['grab now', true], ['replace the file', false]])
    await click(document.body) // closes it
    const missing = await menuItems('actions S01E02')
    expect(missing.map((i) => [i.textContent, disabled(i)])).toEqual([['pick a release', false], ['grab now', false], ['replace the file', true]])
  })
})

describe('a grab', () => {
  test('of more than one target waits for a yes that names the count, and then sends them', async () => {
    const api = fakeApi()
    await show(api, small(), true)
    await click(boxOf('miss-2'))
    await click(boxOf('miss-3'))
    expect(selectedCount()).toBe('2 selected')
    await click(button('grab 2 selected', host!))
    expect(api.grabTargets).not.toHaveBeenCalled()
    expect(dialog()?.textContent).toContain('grab 2 missing')
    expect(button('grab 2', dialog()!)).toBeTruthy()
    await click(button('grab 2', dialog()!))
    expect(api.grabTargets).toHaveBeenCalledTimes(1)
    expect(api.grabTargets.mock.calls[0][0]).toEqual(['miss-2', 'miss-3'])
  })

  test('of one target is sent at once', async () => {
    const api = fakeApi()
    await show(api, small(), true)
    await click(boxOf('miss-2'))
    await click(button('grab 1 selected', host!))
    expect(dialog()).toBeNull()
    expect(api.grabTargets.mock.calls).toEqual([[['miss-2']]])
  })

  test('of more than 200 targets goes in calls of 200', async () => {
    const api = fakeApi()
    const onChanged = vi.fn()
    await show(api, many(450), true, onChanged)
    await click(button('grab all missing', host!))
    expect(dialog()?.textContent).toContain('grab 450 missing')
    await click(button('grab 450', dialog()!))
    expect(api.grabTargets.mock.calls.map((c) => c[0].length)).toEqual([200, 200, 50])
    expect(host!.querySelector('.nc-strip')).toBeNull() // all sent: a toast, no banner
    expect(onChanged).toHaveBeenCalledTimes(1)
  }, 30000) // 450 targets are the point (three calls of 200): the page draws and redraws a page of them per step, about 4 s alone

  test('clears the selection when it all went', async () => {
    const api = fakeApi()
    await show(api, small(), true)
    await click(boxOf('miss-2'))
    await click(boxOf('miss-3'))
    expect(checked()).toBe(2)
    await click(button('grab 2 selected', host!))
    await click(button('grab 2', dialog()!))
    expect(checked()).toBe(0)
    expect(selectedCount()).toBe('')
  })

  test('is not sent twice by two clicks in one tick', async () => {
    let release: (v: { queued: string[]; skipped: number }) => void = () => {}
    const api = fakeApi(() => new Promise((r) => (release = r)))
    await show(api, small(), true)
    await click(boxOf('miss-2'))
    const go = button('grab 1 selected', host!)!
    await act(async () => {
      go.click()
      go.click()
    })
    expect(api.grabTargets).toHaveBeenCalledTimes(1)
    await act(async () => release({ queued: ['miss-2'], skipped: 0 }))
  })

  test('that skipped some says so in a banner with the counts, and keeps nothing selected', async () => {
    const api = fakeApi(async (ids) => ({ queued: ids.slice(0, 1), skipped: ids.length - 1 }))
    const onChanged = vi.fn()
    await show(api, small(), true, onChanged)
    await click(boxOf('miss-2'))
    await click(boxOf('miss-3'))
    await click(button('grab 2 selected', host!))
    await click(button('grab 2', dialog()!))
    const banner = host!.querySelector('.nc-strip')!
    expect(banner.textContent).toContain('grab partly queued')
    expect([...banner.querySelectorAll('.nc-facts__item')].map((i) => i.textContent)).toEqual(['queued1', 'skipped1', 'not sent0'])
    expect(onChanged).toHaveBeenCalledTimes(1)
    expect(checked()).toBe(0)
  })
})

describe('a grab of 450 whose second call fails', () => {
  test('says what went and what did not, reloads, keeps only the unsent selected, and a repeat sends only those', async () => {
    let calls = 0
    const api = fakeApi(async (ids) => {
      if (++calls === 2) throw new Error('the server did not answer')
      return { queued: ids, skipped: 0 }
    })
    const onChanged = vi.fn()
    await show(api, many(450), true, onChanged)
    // the grab is of the selection (a grab of all missing takes none out of it and puts none in: see the next test)
    await click(boxOf('t1'))
    await click(button('select all 450', host!))
    await click(button('grab 450 selected', host!))
    await click(button('grab 450', dialog()!))

    const banner = host!.querySelector('.nc-strip')!
    expect(banner.textContent).toContain('grab partly queued')
    expect([...banner.querySelectorAll('.nc-facts__item')].map((i) => i.textContent)).toEqual(['queued200', 'skipped0', 'not sent250'])
    expect(banner.textContent).not.toMatch(/couldn't/)
    expect(onChanged).toHaveBeenCalledTimes(1)
    expect(selectedCount()).toBe('250 selected')

    // a repeat: the unsent only, again in calls of 200 where it must
    api.grabTargets.mockClear()
    await click(button('grab 250 selected', host!))
    await click(button('grab 250', dialog()!))
    expect(api.grabTargets.mock.calls.map((c) => c[0].length)).toEqual([200, 50])
    expect(api.grabTargets.mock.calls.flatMap((c) => c[0])).toEqual(Array.from({ length: 250 }, (_, i) => `t${i + 201}`))
    expect(host!.querySelector('.nc-strip')).toBeNull()
    expect(checked()).toBe(0)
  }, 30000) // 450 targets are the point (a second call fails, the repeat goes in two calls): two grabs of a page redrawn per step, about 5 s alone

  test('a grab of all missing, which is not the selection, ticks no row where it fails and takes no ticked row out', async () => {
    const api = fakeApi(async () => {
      throw new Error('refused')
    })
    await show(api, small(), true, vi.fn())
    await click(boxOf('miss-2'))
    await click(button('grab all missing', host!))
    await click(button('grab 2', dialog()!))
    expect(host!.querySelector('.nc-strip')!.textContent).toContain('grab not queued')
    // miss-2 was ticked and was not sent, so it stays; miss-3 was in the grab, was not sent and is not ticked by it
    expect(checked()).toBe(1)
  })

  test('a first call that fails changes nothing and says none was queued', async () => {
    const api = fakeApi(async () => {
      throw new Error('refused')
    })
    const onChanged = vi.fn()
    await show(api, small(), true, onChanged)
    await click(boxOf('miss-2'))
    await click(button('grab 1 selected', host!))
    const banner = host!.querySelector('.nc-strip')!
    expect(banner.textContent).toContain('grab not queued')
    expect([...banner.querySelectorAll('.nc-facts__item')].map((i) => i.textContent)).toEqual(['queued0', 'skipped0', 'not sent1'])
    expect(onChanged).not.toHaveBeenCalled()
    expect(selectedCount()).toBe('1 selected')
  })
})

describe('picking a release', () => {
  test('on a missing row grabs it; on a held row it replaces the file', async () => {
    const api = fakeApi()
    await show(api, small(), true)

    let items = await menuItems('actions S01E02')
    await click(items.find((i) => i.textContent === 'pick a release'))
    expect(api.targetReleases).toHaveBeenCalledWith('miss-2')
    await click(button('grab', dialog()!))
    expect(api.pickTarget).toHaveBeenLastCalledWith('miss-2', candidate, false)

    items = await menuItems('actions S01E01')
    await click(items.find((i) => i.textContent === 'replace the file'))
    expect(api.targetReleases).toHaveBeenLastCalledWith('held-1')
    await click(button('grab', dialog()!))
    expect(api.pickTarget).toHaveBeenLastCalledWith('held-1', candidate, true)
  })
})
