// @vitest-environment jsdom
// The states of a title's page: a title that could not load says its cause as one term of the list and keeps the
// server's text under details; loading shows nothing for 0.4 s and a read that ends before shows none at all; an account
// that may not request has the fact request: not allowed; a title the library holds has its status. No disabled button.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from 'vitest'
import { ApiError, type Api, type TitlePage } from '../lib/api'
import { LOADING_DELAY_MS } from '../lib/states'
import { holdingStatusWords, words } from '../lib/words'
import { Title } from './Title'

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
  vi.useRealTimers()
})

const pageOf = (more: Partial<TitlePage> = {}) =>
  ({
    mediaType: 'movie', tmdbId: 7, title: 'The Hollow Compass', year: 2024, overview: 'An invented story.', genres: [], runtime: 90, status: 'Released',
    voteCount: 0, voteAverage: 0, cast: [], recommendations: [], similar: [], posterUrl: '', backdropUrl: '', inLibrary: false, libraryState: 'not-in-library',
    canRequest: true, request: null, seasons: [], acquire: { tracked: false },
    ...more,
  }) as unknown as TitlePage

function mount(api: Api, trackedId?: string) {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  act(() => {
    root!.render(
      <Title
        api={api}
        at={trackedId ? undefined : { kind: 'movie', id: 7 }}
        trackedId={trackedId}
        tick={0}
        query=""
        from={null}
        admin
        onBack={() => {}}
        onOpen={() => {}}
        onShown={() => {}}
        onNavigate={() => {}}
        refresh={() => {}}
      />,
    )
  })
}

const apiOf = (read: () => Promise<TitlePage>): Api =>
  ({
    trackedTitle: vi.fn(async () => {
      throw new ApiError(404, 'not tracked')
    }),
    title: vi.fn(read),
  }) as unknown as Api

async function show(api: Api, trackedId?: string) {
  mount(api, trackedId)
  await act(async () => {})
}

const buttons = () => [...host!.querySelectorAll('button')]
const disabled = () => buttons().filter((b) => b.disabled)
const heading = () => host!.querySelector('h2')?.textContent
const details = () => host!.querySelector('.nc-illu__details')?.textContent ?? ''
const retry = () => buttons().find((b) => b.textContent === words.states.tryAgain)

describe('a title that could not load', () => {
  const SERVER = 'upstream said: no route for movie 7'
  const cases: [string, number, string, boolean][] = [
    ['not found', 404, words.states.cause.notFound, false],
    ['switched off', 503, words.states.cause.switchedOff, false],
    ['unreachable', 502, words.states.cause.unreachable, true],
    ['other', 500, words.states.cause.serverError, true],
    ['refused', 400, words.states.cause.failed, true],
  ]
  test.each(cases)('%s (%i): the cause is one term, the server’s text is under details, not the description', async (_n, status, term, again) => {
    await show(apiOf(async () => Promise.reject(new ApiError(status, SERVER))))
    expect(heading()).toBe(term)
    expect(details()).toContain(SERVER)
    // the text stands once, under details, and nowhere else
    expect(host!.textContent!.split(SERVER)).toHaveLength(2)
    expect(host!.querySelector('.nc-illu__toggle')?.textContent).toBe(words.dialog.details)
    expect([...host!.querySelectorAll('p')].some((p) => p.textContent?.includes(SERVER))).toBe(false)
    expect(!!retry()).toBe(again)
  })
  test('a read that never reached the server is unreachable, with try again', async () => {
    await show(apiOf(async () => Promise.reject(new TypeError('Failed to fetch'))))
    expect(heading()).toBe(words.states.cause.unreachable)
    expect(retry()).toBeTruthy()
  })
  test('a tracked title’s page: not found is not found; any other failure is its cause, and no sentence is left', async () => {
    const api = (status: number) => ({ trackedTitle: vi.fn(async () => Promise.reject(new ApiError(status, SERVER))) }) as unknown as Api
    await show(api(404), 'movie:7')
    expect(heading()).toBe(words.states.cause.notFound)
    expect(retry()).toBeUndefined()
    act(() => root?.unmount())
    host?.remove()
    await show(api(503), 'movie:7')
    expect(heading()).toBe(words.states.cause.serverError)
    expect(details()).toContain(SERVER)
    expect(host!.textContent).not.toContain("can't be shown")
  })
  test('try again reads the title again', async () => {
    const read = vi.fn<() => Promise<TitlePage>>().mockRejectedValueOnce(new ApiError(502, SERVER)).mockResolvedValue(pageOf())
    await show(apiOf(read))
    await act(async () => retry()!.click())
    expect(read).toHaveBeenCalledTimes(2)
    expect(host!.querySelector('h2')?.textContent).toContain('The Hollow Compass')
  })
})

describe('loading', () => {
  beforeEach(() => vi.useFakeTimers())
  const spinner = () => host!.querySelector('.acq__loading')

  test('nothing at once, nothing before 0.4 s, the loading state after', async () => {
    mount(apiOf(() => new Promise<TitlePage>(() => undefined)))
    await act(async () => {})
    expect(spinner()).toBeNull()
    await act(async () => void vi.advanceTimersByTime(LOADING_DELAY_MS - 1))
    expect(spinner()).toBeNull()
    await act(async () => void vi.advanceTimersByTime(1))
    expect(spinner()).not.toBeNull()
  })
  test('the delay is 0.4 s', () => expect(LOADING_DELAY_MS).toBe(400))
  test('a read that ends before the delay shows no loading state at all', async () => {
    let done!: (p: TitlePage) => void
    mount(apiOf(() => new Promise<TitlePage>((r) => (done = r))))
    await act(async () => void vi.advanceTimersByTime(LOADING_DELAY_MS - 100))
    expect(spinner()).toBeNull()
    await act(async () => done(pageOf()))
    await act(async () => void vi.advanceTimersByTime(LOADING_DELAY_MS * 2))
    expect(spinner()).toBeNull()
    expect(host!.querySelector('h2')?.textContent).toContain('The Hollow Compass')
  })
})

describe('what the head says of a request', () => {
  test('an account that may not request: the fact request: not allowed, no button, no sentence', async () => {
    await show(apiOf(async () => pageOf({ canRequest: false })))
    const head = host!.querySelector('.acq-title__actions')!
    expect([...head.querySelectorAll('dt')].map((d) => d.textContent)).toEqual([words.titlePage.request])
    expect([...head.querySelectorAll('dd')].map((d) => d.textContent)).toEqual([words.titlePage.notAllowed])
    expect(disabled()).toHaveLength(0)
    expect(buttons().find((b) => b.textContent === words.titlePage.request)).toBeUndefined()
    expect(host!.textContent).not.toMatch(/may not request/)
  })
  test('a title the library holds: its status in the list’s term, and no disabled button', async () => {
    await show(apiOf(async () => pageOf({ inLibrary: true, canRequest: false })))
    const head = host!.querySelector('.acq-title__actions')!
    expect(head.textContent).toContain(holdingStatusWords.inLibrary)
    expect(head.querySelector('button.acq__status, [role=status]') ?? head.querySelector('[class*=status]')).not.toBeNull()
    expect(buttons().find((b) => b.textContent === holdingStatusWords.inLibrary)).toBeUndefined()
    expect(disabled()).toHaveLength(0)
  })
  test('an account that may request still has the button', async () => {
    await show(apiOf(async () => pageOf()))
    expect(buttons().find((b) => b.textContent === words.titlePage.request)?.disabled).toBe(false)
  })
})
