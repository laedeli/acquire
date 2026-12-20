// @vitest-environment jsdom
// The states of every list view, on the harness's made-up data (answered at the fetch level, harness/stub.ts): loading
// (the table's own line, or the design system's spinner), a load that failed (the cause as one term, `try again`, the
// server's text under details), nothing yet (a short term, the step that adds the first item), the data, a refresh that
// failed over data on screen (the data stays, a banner says why), and an action that failed (a banner, never muted text).
import { act, type ReactElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { makeApi } from '../lib/api'
import { failureOf, READ, LOADING, LOADING_DELAY_MS, afterRead } from '../lib/states'
import { lastSearch } from '../lib/discover'
import { words } from '../lib/words'
import { stubFetch, stubToken, type StubOptions } from '../../harness/stub'
import { ApiError } from '../lib/api'
import { until } from '../../harness/until'
import { Console } from '../Console'
import { Clients } from './Clients'
import { Discover } from './Discover'
import { Downloads } from './Downloads'
import { Indexers } from './Indexers'
import { Library } from './Library'
import { Requests } from './Requests'
import { Search } from './Search'
import { Settings } from './Settings'
import { Subtitles } from './Subtitles'
import { Missing } from './Missing'
import { Title } from './Title'
import { ReleasePicker } from '../components/ReleasePicker'
import { SubtitlePicker } from '../components/SubtitlePicker'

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
    w.matchMedia ?? ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
  w.fetch = w.fetch ?? (() => Promise.reject(new Error('no network')))
  w.requestAnimationFrame = (cb: FrameRequestCallback) => window.setTimeout(() => cb(0), 0)
  w.cancelAnimationFrame = (id: number) => window.clearTimeout(id)
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
  delete (window as unknown as { __calls?: unknown }).__calls
  // discover keeps the last search it ran
  lastSearch.q = ''
  lastSearch.hits = null
})

const wait = (ms = 30) => act(async () => void (await new Promise((r) => setTimeout(r, ms))))
async function mount(el: ReactElement) {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () => root!.render(el))
  await wait(150)
}
const click = (el: Element | null) => {
  if (!el) throw new Error('nothing to press')
  return act(async () => void el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })))
}
const text = (el: Element | null) => {
  if (!el) return ''
  const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT)
  const parts: string[] = []
  for (let n = walk.nextNode(); n; n = walk.nextNode()) parts.push(n.textContent ?? '')
  return parts.join(' ').replace(/\s+/g, ' ').trim()
}
const shown = () => text(host ?? null)
/** The title of the state on show: the design system's empty state. */
const heading = () => text(host!.querySelector('.nc-illu__title'))
const button = (name: string) => [...host!.querySelectorAll('button')].find((b) => text(b) === name) ?? null
const banner = () => host!.querySelector('.nc-strip')
const api = (o: StubOptions = {}) => {
  stubFetch('/stub/', o)
  return makeApi('/stub/', stubToken(true), () => undefined)
}
/** Counts the reads of each path after this call: `asked('wanted')` is how many GETs of it went out since. */
function counting() {
  const seen: string[] = []
  const inner = window.fetch.bind(window)
  window.fetch = (input, init) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, 'http://x/')
    if ((init?.method ?? 'GET') === 'GET') seen.push(url.pathname.replace(/^\/stub\/api\//, ''))
    return inner(input, init)
  }
  return (path: string) => seen.filter((p) => p === path).length
}
const busyTable = () => host!.querySelector('.nc-dt--loading, [aria-busy="true"]')
const rowCount = () => host!.querySelectorAll('tr[data-kind="row"]').length
/** The requests view opens on the tab of what waits for an admin, the downloads view on the failed ones: press "all" to see every row. */
const showAll = () => click([...host!.querySelectorAll('[role="tab"]')].find((t) => /^all\b/.test(text(t))) ?? null)

const S = words.states
const SERVER = S.cause.serverError
const NOTHING = () => undefined

/** What every failed load shows: the cause as one term, try again, and the server's text under details. */
function expectLoadFailed() {
  expect(heading()).toBe(SERVER)
  expect(button(S.tryAgain)).not.toBeNull()
  expect(shown()).toContain('upstream connect error')
  // the server's text is behind the empty state's own disclosure
  expect(text(host!.querySelector('.nc-illu__toggle'))).toBe(words.dialog.details)
  expect(text(host!.querySelector('.nc-illu__details'))).toContain('upstream connect error')
}
/** What a failed action shows: an error banner with the cause's term and details, not muted text. */
function expectBannerFailure() {
  const b = banner()
  expect(b).not.toBeNull()
  expect(text(b)).toContain(SERVER)
  expect(text(b?.querySelector('.nc-strip__toggle') ?? null)).toBe(words.dialog.details)
  expect(text(b)).toContain('the invented server refused it')
}

describe('requests', () => {
  const rows = async (a: ReturnType<typeof api>) => a.wanted()
  const view = async (a: ReturnType<typeof api>, load = READ, list?: Awaited<ReturnType<typeof rows>>) => {
    await mount(<Requests api={a} rows={list ?? (await rows(a))} load={load} downloads={[]} admin autoGrab refresh={NOTHING} />)
    await showAll()
  }
  test('loading: the table’s own line, no text', async () => {
    const a = api()
    await view(a, LOADING, [])
    expect(busyTable()).not.toBeNull()
    expect(shown()).not.toContain('loading')
    expect(rowCount()).toBe(0)
  })
  test('failed load: the cause, try again, details', async () => {
    const a = api()
    await view(a, afterRead(LOADING, failureOf(new ApiError(502, 'upstream connect error'))), [])
    expectLoadFailed()
    expect(host!.querySelector('table, [role="grid"]')).toBeNull()
  })
  test('empty: the short term of the list, and no sentence under it', async () => {
    const a = api()
    await view(a, READ, [])
    expect(heading()).toBe(words.requests.empty)
    expect(words.requests.empty).toBe('no requests')
    expect(host!.querySelector('.nc-empty p, .nc-empty__description')).toBeNull()
  })
  test('data: the rows', async () => {
    const a = api()
    await view(a)
    expect(rowCount()).toBeGreaterThan(3)
    expect(banner()).toBeNull()
  })
  test('a refresh that failed after a good load keeps the rows and says so in a banner with try again', async () => {
    const a = api()
    await view(a, afterRead(READ, failureOf(new ApiError(502, 'upstream connect error'))))
    expect(rowCount()).toBeGreaterThan(3)
    expect(text(banner())).toContain(SERVER)
    expect(button(S.tryAgain)).not.toBeNull()
  })
  test('a failed action: an error banner with the cause and the server’s text', async () => {
    const a = api({ writes: 'fail' })
    await view(a)
    const trigger = host!.querySelector<HTMLElement>('button[aria-label="actions The Copper Lantern"]')
    await click(trigger)
    await click([...document.querySelectorAll('[role="menuitem"]')].find((i) => text(i) === words.requests.actions.approve) ?? null)
    await wait(200)
    expectBannerFailure()
    expect(rowCount()).toBeGreaterThan(3)
  })
})

describe('downloads', () => {
  const view = async (a: ReturnType<typeof api>, load = READ, list?: Awaited<ReturnType<typeof a.downloads>>) =>
    mount(<Downloads api={a} rows={list ?? (await a.downloads())} load={load} clients={[]} admin refresh={NOTHING} />)
  test('loading: the table’s own line, no text', async () => {
    await view(api(), LOADING, [])
    expect(busyTable()).not.toBeNull()
    expect(shown()).not.toContain('loading')
  })
  test('failed load: the cause, try again, details', async () => {
    await view(api(), afterRead(LOADING, failureOf(new ApiError(502, 'upstream connect error'))), [])
    expectLoadFailed()
  })
  test('empty: no downloads', async () => {
    await view(api(), READ, [])
    expect(heading()).toBe(words.downloads.empty)
    expect(words.downloads.empty).toBe('no downloads')
  })
  test('data: the rows, each with a bar named by its download', async () => {
    await view(api())
    await showAll()
    expect(rowCount()).toBeGreaterThan(3)
    expect(host!.querySelectorAll('.nc-progress progress[aria-label]').length).toBeGreaterThan(3)
  })
  test('a refresh that failed after a good load keeps the rows and says so', async () => {
    await view(api(), afterRead(READ, failureOf(new ApiError(502, 'upstream connect error'))))
    await showAll()
    expect(rowCount()).toBeGreaterThan(3)
    expect(text(banner())).toContain(SERVER)
  })
  test('a failed action: an error banner', async () => {
    const a = api({ writes: 'fail' })
    await view(a)
    await showAll()
    const trigger = host!.querySelector<HTMLElement>('button[aria-label^="actions "]:not([disabled])')
    await click(trigger)
    await click([...document.querySelectorAll('[role="menuitem"]:not([aria-disabled="true"])')].find((i) => text(i) === words.downloads.actions.pause) ?? null)
    await wait(200)
    expectBannerFailure()
  })
})

describe('clients', () => {
  test('loading: the design system’s spinner, no text', async () => {
    await mount(<Clients api={api({ hold: ['download-clients'] })} admin />)
    expect(host!.querySelector('.acq__loading')).not.toBeNull()
    expect(shown()).not.toContain('loading…')
  })
  test('failed load: the cause, try again, details', async () => {
    await mount(<Clients api={api({ fail: ['download-clients'] })} admin />)
    expectLoadFailed()
  })
  test('try again reads the clients once more, one request', async () => {
    stubFetch('/stub/', { fail: ['download-clients'] })
    const asked = counting()
    const a = makeApi('/stub/', stubToken(true), () => undefined)
    await mount(<Clients api={a} admin />)
    const before = asked('download-clients')
    expect(before).toBeGreaterThan(0)
    await click(button(S.tryAgain))
    await wait(100)
    expect(asked('download-clients')).toBe(before + 1)
  })
  test('empty: no clients, and the page head’s one button adds the first one', async () => {
    await mount(<Clients api={api({ empty: ['download-clients'] })} admin />)
    expect(host!.querySelector('.nc-empty, [class*="empty"]')).not.toBeNull()
    expect(shown()).toContain(words.clients.empty)
    const adds = [...host!.querySelectorAll('button')].filter((b) => text(b) === words.clients.add)
    expect(adds.length).toBe(1)
    await click(adds[0])
    expect(document.querySelector('[role="dialog"]')).not.toBeNull()
  })
  test('data: the rows', async () => {
    await mount(<Clients api={api()} admin />)
    expect(rowCount()).toBeGreaterThan(0)
    expect(banner()).toBeNull()
  })
  test('a failed action: an error banner', async () => {
    await mount(<Clients api={api({ writes: 'fail' })} admin />)
    // the first client is managed and has no toggle
    await click(host!.querySelector<HTMLElement>('button[aria-label="actions client-2"]'))
    await click([...document.querySelectorAll('[role="menuitem"]')].find((i) => text(i) === words.clients.actions.disable || text(i) === words.clients.actions.enable) ?? null)
    await wait(200)
    expectBannerFailure()
  })
})

describe('search sources', () => {
  const mountIt = (o: StubOptions) => mount(<Indexers api={api(o)} admin preferProtocol="usenet" onChanged={NOTHING} />)
  test('loading: the spinner', async () => {
    await mountIt({ hold: ['indexers'] })
    expect(host!.querySelector('.acq__loading')).not.toBeNull()
  })
  test('failed load: the cause, try again, details', async () => {
    await mountIt({ fail: ['indexers'] })
    expectLoadFailed()
  })
  test('empty: no search sources, and the page head’s one add button', async () => {
    await mountIt({ empty: ['indexers'] })
    expect(shown()).toContain(words.sources.empty)
    expect([...host!.querySelectorAll('button')].filter((b) => text(b) === words.sources.add).length).toBe(1)
  })
  test('data: the rows', async () => {
    await mountIt({})
    expect(rowCount()).toBeGreaterThan(0)
  })
  test('a failed action: an error banner', async () => {
    await mountIt({ writes: 'fail' })
    const trigger = host!.querySelector<HTMLElement>('button[aria-label^="actions "]')
    await click(trigger)
    await click([...document.querySelectorAll('[role="menuitem"]')].find((i) => text(i) === words.sources.actions.disable || text(i) === words.sources.actions.enable) ?? null)
    await wait(200)
    expectBannerFailure()
  })
})

describe('settings', () => {
  test('loading: the spinner in each section', async () => {
    await mount(<Settings api={api({ hold: ['settings/search', 'settings/requests', 'settings/subtitles', 'profiles'] })} admin />)
    expect(host!.querySelectorAll('.acq__loading').length).toBe(4)
  })
  test('failed load: the cause, try again, details, in the section that failed', async () => {
    await mount(<Settings api={api({ fail: ['settings/search'] })} admin />)
    expect(heading()).toBe(SERVER)
    expect(button(S.tryAgain)).not.toBeNull()
    expect(shown()).toContain('upstream connect error')
  })
  test('a section that failed keeps its heading, with the failed state under it', async () => {
    await mount(<Settings api={api({ fail: ['settings/search'] })} admin />)
    const failed = [...host!.querySelectorAll('.acq__settings')].find((s) => s.querySelector('.nc-illu'))!
    expect(text(failed.querySelector('.acq__settings-head'))).toContain(words.settings.searchAndGrab.title)
    expect(failed.querySelector('.acq__settings-head + .nc-illu, .acq__settings-head ~ .nc-illu')).not.toBeNull()
    expect(text(failed.querySelector('.nc-illu__title'))).toBe(SERVER)
  })
  test('data: the sections', async () => {
    await mount(<Settings api={api()} admin />)
    // the made-up settings answer after a short pause
    await wait(800)
    expect(shown()).toContain(words.settings.searchAndGrab.title)
    expect(banner()).toBeNull()
  })
  test('a failed save: an error banner', async () => {
    await mount(<Settings api={api({ writes: 'fail' })} admin />)
    await wait(800)
    // a form without changes sends nothing: change a value first
    await click(host!.querySelector('input[type="checkbox"]'))
    await click([...host!.querySelectorAll('button')].find((b) => text(b) === words.settings.saveChanges) ?? null)
    await wait(200)
    expectBannerFailure()
  })
})

describe('search', () => {
  const sources = async (a: ReturnType<typeof api>) => (await a.sources()).sources
  const run = async (o: StubOptions) => {
    const a = api(o)
    await mount(<Search api={a} sources={await sources(a)} wanted={[]} admin refresh={NOTHING} />)
    const input = host!.querySelector<HTMLInputElement>('input')!
    await act(async () => {
      const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!
      set.call(input, 'quiet')
      input.dispatchEvent(new Event('input', { bubbles: true }))
    })
    await click(button(words.search.search))
    await wait(250)
  }
  test('failed load: the cause, try again, details', async () => {
    await run({ fail: ['search'] })
    expectLoadFailed()
  })
  test('empty: no releases', async () => {
    await run({ empty: ['search'] })
    expect(shown()).toContain(words.search.empty)
    expect(words.search.empty).toBe('no releases')
  })
  test('data: the releases', async () => {
    await run({})
    expect(host!.querySelectorAll('tbody tr').length).toBeGreaterThan(1)
  })
  test('a failed grab: an error banner', async () => {
    await run({ writes: 'fail' })
    await click([...host!.querySelectorAll('button')].find((b) => text(b) === words.search.grab.button) ?? null)
    await wait(200)
    expectBannerFailure()
  })
})

describe('discover', () => {
  const run = async (o: StubOptions) => {
    await mount(<Discover api={api(o)} initialQuery="quiet" refresh={NOTHING} onOpen={NOTHING} onSearched={NOTHING} />)
    await wait(250)
  }
  test('failed load: the cause, try again, details', async () => {
    await run({ fail: ['discover'] })
    expectLoadFailed()
  })
  test('empty: no titles', async () => {
    await run({ empty: ['discover'] })
    expect(shown()).toContain(words.discover.empty)
  })
  test('data: the cards', async () => {
    await run({})
    expect(host!.querySelectorAll('.acq__card').length).toBeGreaterThan(0)
  })
  test('a failed request: an error banner', async () => {
    await run({ writes: 'fail' })
    await click([...host!.querySelectorAll('button')].find((b) => text(b) === 'request') ?? null)
    await wait(200)
    expectBannerFailure()
  })
})

describe('library', () => {
  const mountIt = (o: StubOptions) => mount(<Library api={api(o)} tick={0} />)
  test('loading: the table’s own line, no text', async () => {
    await mountIt({ hold: ['titles'] })
    expect(busyTable()).not.toBeNull()
    expect(shown()).not.toContain('loading')
  })
  test('failed load: the cause, try again, details', async () => {
    await mountIt({ library: 'error' })
    expectLoadFailed()
  })
  test('empty: no titles, no sentence under it', async () => {
    await mountIt({ library: 'empty' })
    expect(shown()).toContain(words.library.empty)
    expect(words.library.empty).toBe('no titles')
  })
  test('data: the rows', async () => {
    await mountIt({ library: 'statuses' })
    expect(rowCount()).toBeGreaterThan(5)
  })
})

describe('the console reads the requests and the downloads for their views', () => {
  /** Opens the console on a view and waits until `ready` holds (the state the test then looks at), not for a time. */
  const at = async (view: string, o: StubOptions, ready: () => unknown) => {
    stubFetch('/stub/', o)
    window.location.hash = '#/' + view
    await mount(<Console apiBase="/stub/" token={stubToken(true)} onUnauthorized={NOTHING} />)
    await until(ready, `the ${view} view in its state`)
    await wait(100)
  }
  const tabAll = () => [...host!.querySelectorAll('[role="tab"]')].some((t) => /^all\b/.test(text(t)))
  afterEach(() => {
    window.location.hash = ''
  })
  test('requests: loading, failed load, empty, data', async () => {
    await at('requests', { hold: ['wanted'] }, busyTable)
    expect(busyTable()).not.toBeNull()
    await act(async () => root!.unmount())
    host!.remove()
    await at('requests', { fail: ['wanted'] }, () => heading() === SERVER)
    expectLoadFailed()
    await act(async () => root!.unmount())
    host!.remove()
    await at('requests', { empty: ['wanted'] }, () => heading() === words.requests.empty)
    expect(heading()).toBe(words.requests.empty)
    await act(async () => root!.unmount())
    host!.remove()
    await at('requests', {}, tabAll)
    await showAll()
    expect(rowCount()).toBeGreaterThan(3)
  })
  test('a refresh that fails after a good read keeps the list on screen and shows the banner; try again is one read', async () => {
    stubFetch('/stub/', { fail: ['wanted'], failFrom: 3 })
    const asked = counting()
    window.location.hash = '#/requests'
    await mount(<Console apiBase="/stub/" token={stubToken(true)} onUnauthorized={NOTHING} />)
    await wait(300)
    await showAll()
    const shownRows = rowCount()
    expect(shownRows).toBeGreaterThan(3)
    // the mount reads the requests twice (the console's lists and the setup checklist's count): the third read is the first to fail
    expect(asked('wanted')).toBe(2)
    const failure = () => [...host!.querySelectorAll('.nc-strip')].find((b) => text(b).includes(SERVER))
    expect(failure()).toBeUndefined()
    // an action that went through reads the lists again: that read fails
    await click(host!.querySelector<HTMLElement>('button[aria-label="actions The Copper Lantern"]'))
    await click([...document.querySelectorAll('[role="menuitem"]')].find((i) => text(i) === words.requests.actions.approve) ?? null)
    await wait(300)
    expect(rowCount()).toBe(shownRows)
    expect(failure()).toBeDefined()
    const before = asked('wanted')
    await click(button(S.tryAgain))
    await wait(150)
    expect(asked('wanted')).toBe(before + 1)
    expect(rowCount()).toBe(shownRows)
    expect(failure()).toBeDefined()
  })
  describe('the settings read fails, so the role stays unknown', () => {
    const chosen = () => [...host!.querySelectorAll('[role="tab"][aria-selected="true"]')].map((t) => text(t).replace(/\d+$/, '').trim())
    /** The lists are read and the settings read fails: the view does not wait for the role any longer; the settings then arrive with the admin's role. */
    // The console takes its retry from the environment's setTimeout, so the 5 s are passed on a fake clock, not waited for.
    const pass = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)))
    const run = async (view: string) => {
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
      try {
        stubFetch('/stub/', { config: 'fail' })
        window.location.hash = '#/' + view
        host = document.createElement('div')
        document.body.append(host)
        root = createRoot(host)
        await act(async () => root!.render(<Console apiBase="/stub/" token={stubToken(true)} onUnauthorized={NOTHING} />))
        await pass(450)
        expect(busyTable()).toBeNull()
        expect(chosen()).toEqual(['all'])
        expect(rowCount()).toBeGreaterThan(3)
        const shownRows = rowCount()
        // the settings arrive on the next try (every 5 s): the tab stays
        stubFetch('/stub/', {})
        await pass(5300)
        expect(chosen()).toEqual(['all'])
        expect(rowCount()).toBe(shownRows)
      } finally {
        vi.useRealTimers()
      }
    }
    test('requests: the tab all is chosen with its rows, and stays when the settings arrive', () => run('requests'))
    test('downloads: the tab all is chosen with its rows, and stays when the settings arrive', () => run('downloads'))
  })
  test('downloads: loading, failed load, empty, data', async () => {
    await at('downloads', { hold: ['downloads'] }, busyTable)
    expect(busyTable()).not.toBeNull()
    await act(async () => root!.unmount())
    host!.remove()
    await at('downloads', { fail: ['downloads'] }, () => heading() === SERVER)
    expectLoadFailed()
    await act(async () => root!.unmount())
    host!.remove()
    await at('downloads', { empty: ['downloads'] }, () => heading() === words.downloads.empty)
    expect(heading()).toBe(words.downloads.empty)
    await act(async () => root!.unmount())
    host!.remove()
    await at('downloads', {}, tabAll)
    await showAll()
    expect(rowCount()).toBeGreaterThan(3)
  })
})

describe('loading: the design system’s own state, in no text of the view’s own', () => {
  const NEVER = () => new Promise<never>(() => undefined)
  const noLoadingText = () => expect(shown()).not.toMatch(/loading|reading|searching/i)

  test('missing: the table’s own line while the backlog is read', async () => {
    await mount(<Missing api={api({ hold: ['missing'] })} admin tick={0} />)
    expect(busyTable()).not.toBeNull()
    expect(rowCount()).toBe(0)
    noLoadingText()
  })
  test('subtitles: the table’s own line while the list is read', async () => {
    await mount(<Subtitles api={api({ hold: ['subtitles/overview'] })} admin tick={0} />)
    expect(busyTable()).not.toBeNull()
    noLoadingText()
  })
  test('subtitles: the spinner in the preview while the text is read', async () => {
    const a = api()
    // every row can be previewed, and the text never arrives
    const rows = async (...x: Parameters<typeof a.subtitles>) => (await a.subtitles(...x)).map((r) => ({ ...r, preview: true }))
    await mount(<Subtitles api={{ ...a, subtitles: rows, subtitlePreview: NEVER }} admin tick={0} start={{ tab: 'has' }} />)
    await click(host!.querySelector<HTMLElement>('button[aria-label^="actions for "]'))
    await click([...document.querySelectorAll('[role="menuitem"]:not([aria-disabled="true"])')].find((i) => text(i) === words.subtitles.dialog.preview) ?? null)
    await wait(100)
    const dialog = document.querySelector('[role="dialog"]')
    expect(dialog).not.toBeNull()
    expect(dialog!.querySelector('.acq__loading')).not.toBeNull()
    expect(text(dialog)).not.toMatch(/loading/i)
  })
  test('a title’s page: the spinner while a tracked title is read, and while a discovery title is', async () => {
    const a = api()
    const props = { tick: 0, query: '', from: null, admin: true, onBack: NOTHING, onOpen: NOTHING, onShown: NOTHING, onNavigate: NOTHING, refresh: NOTHING }
    // the state shows after 0.4 s, not at once
    await mount(<Title api={{ ...a, trackedTitle: NEVER }} trackedId="series:7" {...props} />)
    expect(host!.querySelector('.acq__loading')).toBeNull()
    await wait(LOADING_DELAY_MS + 100)
    expect(host!.querySelector('.acq__loading')).not.toBeNull()
    noLoadingText()
    expect(shown()).not.toContain('TMDB')
    await act(async () => root!.unmount())
    host!.remove()
    await mount(<Title api={{ ...a, trackedTitle: () => Promise.reject(new ApiError(404, 'no such title')), title: NEVER }} at={{ kind: 'tv', id: 7 }} {...props} />)
    await wait(LOADING_DELAY_MS + 100)
    expect(host!.querySelector('.acq__loading')).not.toBeNull()
    noLoadingText()
    expect(shown()).not.toContain('TMDB')
  })
  test('the release picker: the spinner while the sources are searched', async () => {
    await mount(<ReleasePicker title="x" load={NEVER} pick={NEVER} onClose={NOTHING} onGrabbed={NOTHING} />)
    expect(document.querySelector('.acq__loading')).not.toBeNull()
    expect(text(document.querySelector('[role="dialog"]'))).not.toMatch(/searching/i)
  })
  test('the subtitle picker: the spinner while the source is searched, and the source is not named', async () => {
    const a = api()
    const row = (await a.subtitles('attention', ''))[0]
    await mount(<SubtitlePicker api={{ ...a, subtitleSearch: NEVER }} row={row} name="x" source="a source" onClose={NOTHING} onPicked={NOTHING} />)
    expect(document.querySelector('.acq__loading')).not.toBeNull()
    expect(text(document.querySelector('[role="dialog"]'))).not.toMatch(/searching|a source/i)
  })
})

describe('the subtitles view when it is not in use', () => {
  test('turned off: the empty state says the subtitles are disabled', async () => {
    // the made-up answer has the subtitles switched on, so it is changed to switched off
    const on = api({ subtitles: 'off' })
    const disabled = { ...on, subtitleOverview: async (l?: string) => ({ ...(await on.subtitleOverview(l)), enabled: false }) }
    await mount(<Subtitles api={disabled} admin tick={0} />)
    expect(heading()).toBe('subtitles are disabled')
  })
})

// Every test here draws a whole view or the whole console in jsdom: 1 to 3 s alone for the first of a group, more on a busy machine. As in Dialogs.test.tsx.
vi.setConfig({ testTimeout: 15000 })
