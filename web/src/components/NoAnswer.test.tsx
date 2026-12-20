// @vitest-environment jsdom
// The sources of a search that did not answer, drawn in the release picker and in the search view by one piece: a fact
// for each source, its name and the term of why, in a group labelled "no answer".
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test } from 'vitest'
import { makeApi, type Api, type SearchResult, type Source } from '../lib/api'
import { stubToken } from '../../harness/stub'
import { Search } from '../views/Search'
import { ReleasePicker } from './ReleasePicker'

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
  w.requestAnimationFrame = (cb: FrameRequestCallback) => window.setTimeout(() => cb(0), 0)
  w.cancelAnimationFrame = (id: number) => window.clearTimeout(id)
})

let host: HTMLDivElement | undefined
let root: Root | undefined
afterEach(() => {
  act(() => root?.unmount())
  host?.remove()
  host = root = undefined
})

const answer = (more: Partial<SearchResult>): SearchResult => ({ candidates: [], incomplete: [], ...more })
const BY = [
  { name: 'Source-One', code: 'timedOut' },
  { name: 'source-two', code: 'backingOff' },
  { name: 'source-three', code: 'somethingNew' },
]

/** The facts of the group the sources without an answer stand in: [name, value] of each. */
const factsOf = (where: ParentNode, label?: string) => {
  const group = label ? where.querySelector(`[aria-label="${label}"]`) : where
  return [...(group?.querySelectorAll('dt') ?? [])].map((dt) => [dt.textContent, dt.nextElementSibling?.textContent])
}

async function picker(result: SearchResult) {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () =>
    root!.render(<ReleasePicker title="x" load={() => Promise.resolve(result)} pick={() => Promise.resolve()} onClose={() => undefined} onGrabbed={() => undefined} />),
  )
  return document.querySelector('[role="dialog"]')!
}

async function searchView(result: SearchResult) {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  const api = { search: async () => result } as unknown as Api
  await act(async () => root!.render(<Search api={api} sources={[] as Source[]} wanted={[]} admin refresh={() => undefined} />))
  const input = host.querySelector('input[type=text], input:not([type])') as HTMLInputElement
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, 'example')
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })
  const go = [...host.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'search')!
  await act(async () => void go.click())
  await act(async () => void (await new Promise((r) => setTimeout(r, 10))))
  return host
}

describe('the release picker', () => {
  test('says each source without an answer with the term of its code, its name as sent', async () => {
    const dialog = await picker(answer({ incomplete: BY.map((n) => n.name), incompleteBy: BY }))
    expect(factsOf(dialog, 'no answer')).toEqual([['Source-One', 'timed out'], ['source-two', 'backing off'], ['source-three', 'failed']])
    expect(dialog.textContent).not.toContain('no answer from')
  })

  test('draws as before for a server that says no reason', async () => {
    const dialog = await picker(answer({ incomplete: ['source-a', 'source-b'] }))
    expect(factsOf(dialog)).toEqual([['no answer from', 'source-a, source-b']])
    expect(dialog.querySelector('[aria-label="no answer"]')).toBeNull()
  })

  test('says nothing where every source answered', async () => {
    const dialog = await picker(answer({ incomplete: [], incompleteBy: [] }))
    expect(factsOf(dialog)).toEqual([])
  })
})

describe('a source’s name', () => {
  // The design system draws a fact's name in lowercase; data keeps its capitals through KeepCase. jsdom has no CSS, so
  // the test reads the element KeepCase draws.
  const keptNames = (where: ParentNode) => [...where.querySelectorAll('dt')].map((dt) => dt.querySelector('.nc-keep-case')?.textContent ?? null)

  test('is kept as sent in the release picker', async () => {
    const dialog = await picker(answer({ incomplete: BY.map((n) => n.name), incompleteBy: BY }))
    expect(keptNames(dialog)).toEqual(['Source-One', 'source-two', 'source-three'])
  })

  test('is kept as sent in the search view', async () => {
    const view = await searchView(answer({ incomplete: BY.map((n) => n.name), incompleteBy: BY }))
    expect(keptNames(view.querySelector('[aria-label="no answer"]')!)).toEqual(['Source-One', 'source-two', 'source-three'])
  })

  test('is not wrapped where the fact’s name is our own word', async () => {
    const dialog = await picker(answer({ incomplete: ['Source-One'] }))
    expect(keptNames(dialog)).toEqual([null])
  })
})

describe('the search view', () => {
  test('says the same facts as the picker: one for each source, in the group "no answer"', async () => {
    const view = await searchView(answer({ incomplete: BY.map((n) => n.name), incompleteBy: BY }))
    expect(factsOf(view, 'no answer')).toEqual([['Source-One', 'timed out'], ['source-two', 'backing off'], ['source-three', 'failed']])
  })

  test('draws as before for a server that says no reason', async () => {
    const view = await searchView(answer({ incomplete: ['source-a'] }))
    expect(factsOf(view).filter(([name]) => name === 'no answer from')).toEqual([['no answer from', 'source-a']])
    expect(view.querySelector('[aria-label="no answer"]')).toBeNull()
  })
})

describe('a target’s typed search', () => {
  const realFetch = globalThis.fetch
  afterEach(() => {
    globalThis.fetch = realFetch
  })
  const served = (body: unknown) => {
    globalThis.fetch = (async () =>
      new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })) as typeof fetch
  }
  const targetApi = () => makeApi('/stub/', stubToken(true), () => undefined)

  test('passes the two members through', async () => {
    served({ candidates: [], incomplete: BY.map((n) => n.name), incompleteBy: BY })
    expect(await targetApi().targetReleases('movie:1:movie')).toEqual({ candidates: [], incomplete: BY.map((n) => n.name), incompleteBy: BY })
  })

  test('an answer without them reads as no source without an answer', async () => {
    served({ candidates: null })
    expect(await targetApi().targetReleases('movie:1:movie')).toEqual({ candidates: [], incomplete: [] })
    served({ candidates: [], incomplete: null, incompleteBy: null })
    expect(await targetApi().targetReleases('movie:1:movie')).toEqual({ candidates: [], incomplete: [] })
  })

  test('the picker draws one fact for each source, also with an empty list', async () => {
    served({ candidates: [], incomplete: BY.map((n) => n.name), incompleteBy: BY })
    host = document.createElement('div')
    document.body.append(host)
    root = createRoot(host)
    const api = targetApi()
    await act(async () =>
      root!.render(<ReleasePicker title="x" load={() => api.targetReleases('movie:1:movie')} pick={() => Promise.resolve()} onClose={() => undefined} onGrabbed={() => undefined} />),
    )
    const dialog = document.querySelector('[role="dialog"]')!
    expect(factsOf(dialog, 'no answer')).toEqual([['Source-One', 'timed out'], ['source-two', 'backing off'], ['source-three', 'failed']])
    expect(dialog.textContent).toContain('no releases')
  })
})
