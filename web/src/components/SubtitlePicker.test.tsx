// @vitest-environment jsdom
// How the search was made is facts, a name and its value each, under details: no dash joins two phrases.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test } from 'vitest'
import type { Api, SubtitleSearch } from '../lib/api'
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

describe('how a subtitle fits the file', () => {
  test('is one of three words: file, release, title only', () => {
    expect(['file', 'release', 'unknown', undefined, ''].map(fitWord)).toEqual(['file', 'release', 'title only', 'title only', 'title only'])
  })
})
