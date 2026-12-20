import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, test } from 'vitest'
import { DatedFacts } from '../components/Bits'
import type { MissingRow } from '../lib/api'
import { words } from '../lib/words'
import { DEFAULT_VIEW, detailItems, groupName, grabOf, hasDetails, searchAgainAt, searchOf, viewFrom } from './Missing'

const W = words.missing

function row(more: Partial<MissingRow> = {}): MissingRow {
  return {
    targetId: 't1', titleId: 'x1', title: 'The Quiet Harbour', kind: 'series', season: 4, episode: 7, airDate: '2026-12-01T00:00:00Z',
    state: 'wanted', detail: '', searchOutcome: '', searchDetail: '', lastSearchAt: null, searchFailures: 0, backoffUntil: null,
    grabQueued: false, searchable: true, ...more,
  }
}

const SEARCH_VALUES = ['found', 'nothing found', 'failed', 'seen in list']
const GRAB_VALUES = ['queued', 'grabbed', 'downloaded', 'waiting', 'failed']

describe('the grab column', () => {
  test('is a word of the list for a grab under way, and nothing for a row without one', () => {
    expect(grabOf(row())).toBeNull()
    expect(grabOf(row({ state: 'held' }))).toBeNull()
    for (const state of ['grabbed', 'downloaded', 'waiting', 'failed']) expect(grabOf(row({ state }))).toBe(state)
    expect(Object.values(W.grab)).toEqual(GRAB_VALUES)
  })

  test('says queued for a grab asked for here, before the worker has taken it', () => {
    expect(grabOf(row({ grabQueued: true }))).toBe('queued')
    expect(grabOf(row({ grabQueued: true, state: 'grabbed' }))).toBe('queued')
  })
})

describe('the search column', () => {
  test('shows each outcome as its own term of the list', () => {
    expect(searchOf(row({ searchOutcome: 'found' }))).toBe('found')
    expect(searchOf(row({ searchOutcome: 'none' }))).toBe('nothing found')
    expect(searchOf(row({ searchOutcome: 'error' }))).toBe('failed')
    expect(searchOf(row({ searchOutcome: 'seen' }))).toBe('seen in list')
    expect(Object.values(W.search)).toEqual(SEARCH_VALUES)
  })

  test('names "seen" by what it is: a release noticed in a list, not a search', () => {
    expect(W.search.seen.split(' ').length).toBeLessThanOrEqual(3)
    expect(W.search.seen).not.toBe(W.search.found)
  })

  test('is empty only for a row that was not searched', () => {
    expect(searchOf(row())).toBeNull()
    expect(searchOf(row({ searchOutcome: 'something new' }))).toBeNull()
  })

  test('shows the outcome of a row with a grab too: a grab hides nothing', () => {
    for (const state of ['grabbed', 'downloaded', 'waiting', 'failed']) {
      expect(searchOf(row({ state, searchOutcome: 'found' }))).toBe('found')
    }
    expect(searchOf(row({ grabQueued: true, searchOutcome: 'found' }))).toBe('found')
  })
})

describe('the next search column', () => {
  const at = '2026-12-16T10:00:00Z'
  test('has the date after a search that found nothing or failed', () => {
    expect(searchAgainAt(row({ searchOutcome: 'none', backoffUntil: at }))).toBe(at)
    expect(searchAgainAt(row({ searchOutcome: 'error', backoffUntil: at }))).toBe(at)
  })
  test('has none after any other outcome', () => {
    for (const searchOutcome of ['found', 'seen', '']) expect(searchAgainAt(row({ searchOutcome, backoffUntil: at }))).toBeNull()
  })
  test('does not depend on the grab', () => {
    expect(searchAgainAt(row({ searchOutcome: 'none', backoffUntil: at, state: 'grabbed' }))).toBe(at)
    expect(searchAgainAt(row({ searchOutcome: 'none', backoffUntil: at, grabQueued: true }))).toBe(at)
  })
})

describe('the row details', () => {
  test('a row has them when it has a reason, the source\'s words, or can only be searched as text', () => {
    expect(hasDetails(row())).toBe(false)
    expect(hasDetails(row({ detail: 'the release was removed' }))).toBe(true)
    expect(hasDetails(row({ searchDetail: 'nothing found' }))).toBe(true)
    expect(hasDetails(row({ searchable: false }))).toBe(true)
  })

  test('each is a fact of its own, in this order, named from the words', () => {
    expect(detailItems(row({ detail: 'a', searchDetail: 'b', searchable: false }))).toEqual([
      { name: 'reason', value: 'a' },
      { name: 'search note', value: 'b' },
      { name: 'search by', value: 'text only' },
    ])
    expect(detailItems(row())).toEqual([])
  })

  const FROM = '2026-12-20T06:00:00Z'
  test('`searched from` is a fact where the server sent it, first, with its moment', () => {
    expect(hasDetails(row({ searchedFrom: FROM }))).toBe(true)
    expect(detailItems(row({ searchedFrom: FROM, detail: 'a' }))).toEqual([
      { name: words.requests.facts.searchedFrom, value: FROM, date: FROM },
      { name: 'reason', value: 'a' },
    ])
    expect(words.requests.facts.searchedFrom).toBe('searched from')
  })
  test('`searched from` is absent where the server sent none', () => {
    expect(detailItems(row({ detail: 'a' })).map((f) => f.name)).toEqual(['reason'])
    expect(detailItems(row({ searchedFrom: undefined }))).toEqual([])
  })
  test('the moment is drawn with its time of day', () => {
    const html = renderToStaticMarkup(<DatedFacts items={detailItems(row({ searchedFrom: FROM }))} read={W.noDate} />)
    // the words a reader sees, not the markup's own machine-readable time
    const seen = html.replace(/<[^>]*>/g, ' ')
    expect(seen).toContain('searched from')
    expect(seen).toMatch(/\d{2}:\d{2}/)
  })
})

describe('the group header', () => {
  test('is the name alone: the table writes the count beside it', () => {
    const rows = [row(), row({ episode: 8 }), row({ episode: 9 })]
    expect(groupName(rows, 'x1:4')).toBe('The Quiet Harbour S04')
    expect(groupName(rows, 'x1:4')).not.toMatch(/\d{2}\D+\d|·|\b3\b/)
    expect(groupName([row({ kind: 'movie', season: null, episode: null })], 'movies')).toBe('movies')
  })
})

describe('the view kept for the way back from a title’s page', () => {
  test('is the tab, the search, the facets and the sort, as they were left', () => {
    const left = { tab: 'way', q: 'harbour S04', kind: 'series', aired: 'month', sort: { columnId: 'item', direction: 'ascending' } }
    expect(viewFrom(left)).toEqual(left)
    expect(viewFrom({ ...left, tab: 'unknown', sort: null })).toMatchObject({ tab: 'unknown', sort: null })
  })
  test('is the default where nothing was kept', () => {
    expect(viewFrom(undefined)).toEqual(DEFAULT_VIEW)
    expect(viewFrom({})).toEqual(DEFAULT_VIEW)
    expect(DEFAULT_VIEW).toEqual({ tab: 'missing', q: '', kind: '', aired: '', sort: { columnId: 'aired', direction: 'descending' } })
  })
  test('takes nothing it does not know', () => {
    const odd = { tab: 'gone', q: 5, kind: 'book', aired: 'never', sort: { columnId: 3, direction: 'sideways' } }
    expect(viewFrom(odd)).toEqual(DEFAULT_VIEW)
  })
})
