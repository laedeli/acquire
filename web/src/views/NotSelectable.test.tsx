// @vitest-environment jsdom
// Space on a row that cannot be selected is answered in words, in the three tables that lock rows (missing, subtitles, a
// tracked title's episodes): the design system says "<the row's name>, cannot be selected", the name being the row's
// `rowLabel`, the same name its checkbox has. The console adds no word and no aria-disabled.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, test } from 'vitest'
import { makeApi, type Api, type TargetStatus, type TrackedTarget, type TrackedTitle } from '../lib/api'
import { stubFetch, stubToken } from '../../harness/stub'
import { until } from '../../harness/until'
import { Missing } from './Missing'
import { Subtitles } from './Subtitles'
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

const wait = (ms: number) => act(async () => void (await new Promise((r) => setTimeout(r, ms))))
const lockedRow = () => [...host!.querySelectorAll<HTMLElement>('tr[data-nc-item]')].find((r) => r.querySelector('input[type=checkbox]:disabled'))
/** Mounts the view; waits `settle` ms, or, where the view reads its rows, until a row that is locked is on screen. */
async function mount(el: React.ReactElement, settle: number | 'locked-row' = 'locked-row') {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () => root!.render(el))
  if (settle === 'locked-row') {
    await until(lockedRow, 'a locked row')
    await wait(50)
  } else await wait(settle)
}
function stubApi(): Api {
  stubFetch('/stub/', {})
  return makeApi('/stub/', stubToken(true), () => undefined)
}

/** The first row whose checkbox is disabled, its name as the checkbox says it ("select <name>"), and the live regions' text after space on it. */
async function spaceOnLockedRow() {
  const row = lockedRow()
  if (!row) throw new Error('no locked row')
  const name = (row.querySelector('input[type=checkbox]')!.getAttribute('aria-label') ?? '').replace(/^select /, '')
  await act(async () => void row.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', bubbles: true, cancelable: true })))
  const spoken = [...document.querySelectorAll('[aria-live]')].map((e) => e.textContent ?? '').filter((t) => /cannot be selected/.test(t))
  return { row, name, spoken, selected: host!.querySelectorAll('tr[aria-selected="true"]').length }
}

describe('space on a row that cannot be selected', () => {
  test('missing: the answer names the row', async () => {
    await mount(<Missing api={stubApi()} admin tick={0} />)
    const { row, name, spoken, selected } = await spaceOnLockedRow()
    expect(name).not.toBe('')
    expect(spoken).toEqual([`${name}, cannot be selected`])
    expect(selected).toBe(0)
    expect(row.hasAttribute('aria-disabled')).toBe(false)
  }, 30000)

  test('subtitles: the answer names the row', async () => {
    await mount(<Subtitles api={stubApi()} admin tick={0} start={{ tab: 'way' }} />)
    const { row, name, spoken, selected } = await spaceOnLockedRow()
    expect(name).not.toBe('')
    expect(spoken).toEqual([`${name}, cannot be selected`])
    expect(selected).toBe(0)
    expect(row.hasAttribute('aria-disabled')).toBe(false)
  }, 30000)

  test('a tracked title’s episodes: the answer names the episode', async () => {
    const target = (id: string, status: TargetStatus, n: number): TrackedTarget => ({
      id, season: 1, episode: n, title: `Episode ${n}`, airDate: '2020-01-01', status, monitored: true, progress: null, lastSearchAt: null, result: '',
      releases: null, bestRelease: '', detail: '', heldPlayable: false,
    })
    const targets = [target('held-1', 'held', 1), target('miss-2', 'missing', 2)]
    const title: TrackedTitle = {
      title: {
        titleId: 'series:7', kind: 'series', tmdbId: 7, tvdbId: 0, title: 'The Hollow Compass', year: 2020, runs: 'running', monitored: true, followed: true,
        episodes: 2, held: 1, missing: 1, onTheWay: 0, upcoming: 0, failed: 0, holdingsKnown: true, holdingsAt: '2026-12-01T10:00:00Z',
        nextAirAt: null, seasonsMissing: [1], status: 'missing',
      },
      seasons: [{ season: 1, name: 'Season 1', read: true, airDate: '2020-01-01', episodes: 2, held: 1, missing: 1, onTheWay: 0, upcoming: 0, failed: 0, status: 'missing' }],
      targets,
      request: null,
      page: null,
      pageState: 'none',
    }
    await mount(<Tracked api={{} as Api} title={title} admin onChanged={() => {}} />, 100)
    const { row, name, spoken, selected } = await spaceOnLockedRow()
    expect(name).toBe('S01E01')
    expect(spoken).toEqual(['S01E01, cannot be selected'])
    expect(selected).toBe(0)
    expect(row.hasAttribute('aria-disabled')).toBe(false)
  })
})
