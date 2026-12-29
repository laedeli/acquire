// @vitest-environment jsdom
// How the search was made is facts, a name and its value each, under details: no dash joins two phrases.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest'
import { ApiError, makeApi, type Api, type SubtitleSearch } from '../lib/api'
import { fitWord } from '../lib/format'
import { words } from '../lib/words'
import { SubtitlePicker } from './SubtitlePicker'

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
  vi.unstubAllGlobals()
})

const search = (more: Partial<SubtitleSearch>): SubtitleSearch => ({
  source: 'Source A', itemId: 'i1', title: 'x', language: 'de', languageName: 'German', hash: false, candidates: [], left: 10, ...more,
})

async function facts(answer: SubtitleSearch): Promise<[string, string][]> {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  const api = { subtitleSearch: () => Promise.resolve(answer) } as unknown as Api
  await act(async () =>
    root!.render(<SubtitlePicker api={api} row={{ itemId: 'i1', language: 'de', languageName: 'German' } as never} name="x" source="Source A" onClose={() => undefined} onPicked={() => undefined} />),
  )
  const dialog = document.querySelector('[role="dialog"]')!
  const names = [...dialog.querySelectorAll('details dt')].map((e) => e.textContent ?? '')
  const values = [...dialog.querySelectorAll('details dd')].map((e) => e.textContent ?? '')
  return names.map((n, i): [string, string] => [n, values[i]])
}

describe('the subtitle picker’s details', () => {
  test('a search by the file’s fingerprint: how it was searched, the release, the account', async () => {
    expect(await facts(search({ hash: true, release: 'Harbour.S01E03.1080p', quota: { known: true, remaining: 7, allowed: 20 } as never }))).toEqual([
      ['searched by', 'file fingerprint, title, language'],
      ['release', 'Harbour.S01E03.1080p'],
      ['account left today', '7 of 20'],
    ])
  })

  test('a search by the title says why there is no fingerprint, as a fact of its own', async () => {
    expect(await facts(search({ original: 'the catalog gave no fingerprint' }))).toEqual([
      ['searched by', 'title, language'],
      ['no fingerprint', 'the catalog gave no fingerprint'],
    ])
  })

  test('a fact that is not known is left out', async () => {
    expect(await facts(search({}))).toEqual([['searched by', 'title, language']])
  })
})

describe('a version nobody rated', () => {
  test('has the console’s empty mark in its rating, and a rated one its number', async () => {
    host = document.createElement('div')
    document.body.append(host)
    root = createRoot(host)
    const one = (fileId: number, votes: number, rating: number) =>
      ({ fileId, release: `Harbour.${fileId}`, fileName: 'x.srt', tag: 'de', match: 'file', downloads: 10, votes, rating, source: 'Source A' }) as never
    const answer = search({ candidates: [one(1, 0, 0), one(2, 3, 7.25)] })
    const api = { subtitleSearch: () => Promise.resolve(answer) } as unknown as Api
    await act(async () =>
      root!.render(<SubtitlePicker api={api} row={{ itemId: 'i1', language: 'de', languageName: 'German' } as never} name="x" source="Source A" onClose={() => undefined} onPicked={() => undefined} />),
    )
    const rows = [...document.querySelectorAll('[role="dialog"] tbody tr[data-kind="row"]')]
    expect(rows).toHaveLength(2)
    expect(rows[0].querySelector('.acq__sr')?.textContent).toBe(words.subtitlePicker.noRating)
    expect(rows[1].querySelector('.acq__sr')).toBeNull()
    expect(rows[1].textContent).toContain('7.3')
  })
})

describe('a pick from the list of the film the title was matched to before', () => {
  const one = (fileId: number, release: string) =>
    ({ fileId, release, fileName: 'x.srt', tag: 'de', match: 'file', downloads: 10, votes: 0, rating: 0, source: 'Source A' }) as never
  const button = (name: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')].find((b) => b.textContent?.trim() === name)!
  const rows = () => document.querySelectorAll('[role="dialog"] tbody tr[data-kind="row"]')

  test('sends the list’s ids, says matched anew, empties the list and searches again', async () => {
    const lists = [
      search({ ids: { tmdb: 101 }, candidates: [one(1, 'Old.Film')] }),
      search({ ids: { tmdb: 202 }, candidates: [one(2, 'New.Film')] }),
    ]
    const sent: unknown[] = []
    let told = 0
    let picked = 0
    const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
    vi.stubGlobal('fetch', async (_url: string, init?: RequestInit) => {
      if (init?.method !== 'POST') return json(lists.shift())
      const body = JSON.parse(String(init.body)) as { fileId: number; ids: unknown }
      sent.push([body.fileId, body.ids])
      return sent.length === 1 ? json({ code: 'matched-anew', message: 'refused' }, 409) : new Response(null, { status: 204 })
    })
    const api = makeApi('/x/', undefined, () => undefined)
    host = document.createElement('div')
    document.body.append(host)
    root = createRoot(host)
    await act(async () =>
      root!.render(<SubtitlePicker api={api} row={{ itemId: 'i1', language: 'de', languageName: 'German' } as never} name="x" source="Source A" onClose={() => undefined} onPicked={() => picked++} onAnew={() => told++} />),
    )
    await act(async () => button(words.subtitlePicker.useThisOne).click())
    const dialog = document.querySelector('[role="dialog"]')!
    expect(dialog.textContent).toContain(words.subtitles.facts.matchedAnew)
    expect(dialog.textContent).not.toContain(words.subtitlePicker.addFailed)
    expect(rows()).toHaveLength(0)
    expect([told, picked]).toEqual([1, 0])

    await act(async () => button(words.subtitlePicker.searchAgain).click())
    expect(dialog.textContent).not.toContain(words.subtitles.facts.matchedAnew)
    expect(dialog.textContent).toContain('New.Film')
    await act(async () => button(words.subtitlePicker.useThisOne).click())
    expect(sent).toEqual([
      [1, { tmdb: 101 }],
      [2, { tmdb: 202 }],
    ])
    expect(picked).toBe(1)
  })

  test('another refusal is a failed request, as before', async () => {
    const api = {
      subtitleSearch: () => Promise.resolve(search({ candidates: [one(1, 'A.Film')] })),
      pickSubtitle: () => Promise.reject(new ApiError(409, 'no downloads left today')),
    } as unknown as Api
    host = document.createElement('div')
    document.body.append(host)
    root = createRoot(host)
    await act(async () =>
      root!.render(<SubtitlePicker api={api} row={{ itemId: 'i1', language: 'de', languageName: 'German' } as never} name="x" source="Source A" onClose={() => undefined} onPicked={() => undefined} />),
    )
    await act(async () => button(words.subtitlePicker.useThisOne).click())
    expect(document.querySelector('[role="dialog"]')!.textContent).toContain(words.subtitlePicker.addFailed)
    expect(rows()).toHaveLength(1)
  })
})

describe('how a subtitle fits the file', () => {
  test('is one of three words: file, release, title only', () => {
    expect(['file', 'release', 'unknown', undefined, ''].map(fitWord)).toEqual(['file', 'release', 'title only', 'title only', 'title only'])
  })
})
