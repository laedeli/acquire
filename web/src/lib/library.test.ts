import { describe, expect, test } from 'vitest'
import type { TitleRow } from './api'
import {
  DEFAULT_QUERY,
  SORTS,
  STATUS_IDS,
  cleared,
  filterTitles,
  knownTabCounts,
  resultCount,
  sortedByHeader,
  sortedBySelect,
  libraryAddress,
  matches,
  parseLibrary,
  seasonsText,
  sortTitles,
  tabCounts,
  titleHref,
  type LibraryQuery,
} from './library'

/** A tracked title, invented; what a test does not name is a held movie. */
function title(name: string, more: Partial<TitleRow> = {}): TitleRow {
  return {
    titleId: name, kind: 'movie', tmdbId: 0, tvdbId: 0, title: name, year: 2020, runs: '', monitored: true, followed: false,
    episodes: 1, held: 1, missing: 0, onTheWay: 0, upcoming: 0, failed: 0, holdingsKnown: true, holdingsAt: null,
    nextAirAt: null, seasonsMissing: [], status: 'complete', ...more,
  }
}

// the server's order: by sort title
const ROWS: TitleRow[] = [
  title('Copper Station', { kind: 'series', tmdbId: 501, year: 2018, runs: 'running', followed: true, missing: 2, status: 'missing',
    seasonsMissing: [2, 3], nextAirAt: '2027-01-20T20:00:00Z', upcoming: 1 }),
  title('Down East', { tmdbId: 502, year: 2011 }),
  title('Glass Valley', { kind: 'series', tmdbId: 503, year: 0, runs: 'ended', status: 'unknown', holdingsKnown: false }),
  title('Lantern Field', { tmdbId: 504, year: 2021, missing: 1, failed: 1, status: 'failed' }),
  title('The Quiet Harbour', { kind: 'series', tmdbId: 505, year: 2018, runs: 'running', missing: 5, status: 'missing',
    seasonsMissing: [1], nextAirAt: '2027-01-02T00:00:00Z', upcoming: 3 }),
  title('Salt Orchard', { tmdbId: 506, year: 2024, followed: true, upcoming: 1, status: 'upcoming', nextAirAt: '2027-03-01T00:00:00Z' }),
  title('Winter Ledger', { kind: 'series', tmdbId: 0, year: 1999, status: 'notRead', episodes: 0, held: 0 }),
  title('Velvet Hearth', { kind: 'series', tmdbId: 508, year: 2005, runs: 'ended', monitored: false, status: 'notMonitored' }),
]
const names = (rows: TitleRow[]) => rows.map((r) => r.title)
const q = (more: Partial<LibraryQuery>): LibraryQuery => ({ ...DEFAULT_QUERY, ...more })

describe('the address', () => {
  test('keeps the tab, the search, the facets and the sort, and gives them back', () => {
    const states: LibraryQuery[] = [
      DEFAULT_QUERY,
      q({ tab: 'series' }),
      q({ tab: 'movies', q: 'harbour & east', status: 'onTheWay' }),
      q({ runs: 'ended', request: 'none', sort: 'year', dir: 'descending' }),
      q({ request: 'followed', sort: 'missing', dir: 'descending' }),
      q({ sort: 'missing', dir: 'ascending' }),
      q({ sort: 'nextAir', dir: 'ascending', q: '2018' }),
      q({ sort: 'title', dir: 'descending', status: 'notMonitored' }),
      ...STATUS_IDS.map((status) => q({ status })),
    ]
    for (const s of states) {
      const address = libraryAddress(s)
      expect(address.startsWith('#/library')).toBe(true)
      expect(parseLibrary(address)).toEqual(s)
    }
  })

  test('is #/library alone for the defaults, and names only what differs', () => {
    expect(libraryAddress(DEFAULT_QUERY)).toBe('#/library')
    expect(libraryAddress(q({ sort: 'missing', dir: 'descending' }))).toBe('#/library?sort=missing')
    expect(libraryAddress(q({ tab: 'movies', status: 'failed' }))).toBe('#/library?tab=movies&status=failed')
  })

  test('reads a value it does not know as its default', () => {
    expect(parseLibrary('#/library?tab=books&status=lost&runs=maybe&request=x&sort=size&dir=up')).toEqual(DEFAULT_QUERY)
    expect(parseLibrary('#/library?sort=missing&dir=sideways')).toEqual(q({ sort: 'missing', dir: 'descending' }))
  })

  test('#/series, the series view\'s address, is the series tab', () => {
    expect(parseLibrary('#/series')).toEqual(q({ tab: 'series' }))
    expect(parseLibrary('#/series?q=quay')).toEqual(q({ tab: 'series', q: 'quay' }))
    expect(libraryAddress(parseLibrary('#/series'))).toBe('#/library?tab=series')
  })
})

describe('the tabs', () => {
  test('count every title, the series and the movies', () => {
    expect(tabCounts(ROWS)).toEqual({ all: 8, series: 5, movies: 3 })
    expect(tabCounts([])).toEqual({ all: 0, series: 0, movies: 0 })
  })
  test('keep their kind', () => {
    expect(names(filterTitles(ROWS, q({ tab: 'all' })))).toEqual(names(ROWS))
    expect(names(filterTitles(ROWS, q({ tab: 'series' })))).toEqual(['Copper Station', 'Glass Valley', 'The Quiet Harbour', 'Winter Ledger', 'Velvet Hearth'])
    expect(names(filterTitles(ROWS, q({ tab: 'movies' })))).toEqual(['Down East', 'Lantern Field', 'Salt Orchard'])
  })
})

describe('the search', () => {
  test('finds a title by its name, any case, any part', () => {
    expect(names(filterTitles(ROWS, q({ q: 'HARBOUR' })))).toEqual(['The Quiet Harbour'])
    expect(names(filterTitles(ROWS, q({ q: ' east ' })))).toEqual(['Down East'])
  })
  test('finds a title by its year and by its TMDB id, whole', () => {
    expect(names(filterTitles(ROWS, q({ q: '2018' })))).toEqual(['Copper Station', 'The Quiet Harbour'])
    expect(names(filterTitles(ROWS, q({ q: '504' })))).toEqual(['Lantern Field'])
    expect(names(filterTitles(ROWS, q({ q: '201' })))).toEqual([])
    expect(names(filterTitles(ROWS, q({ q: '50' })))).toEqual([])
  })
  test('does not find a missing year or id by 0', () => {
    expect(matches(title('Winter Ledger', { year: 0, tmdbId: 0 }), '0')).toBe(false)
  })
  test('within the tab', () => {
    expect(names(filterTitles(ROWS, q({ tab: 'movies', q: '2018' })))).toEqual([])
  })
})

describe('the facets', () => {
  test('status keeps the titles of that status, for each of the eight', () => {
    for (const status of STATUS_IDS) {
      const got = filterTitles(ROWS, q({ status }))
      expect(got.every((r) => r.status === status)).toBe(true)
      expect(got.length).toBe(ROWS.filter((r) => r.status === status).length)
    }
    expect(names(filterTitles(ROWS, q({ status: 'missing' })))).toEqual(['Copper Station', 'The Quiet Harbour'])
    expect(names(filterTitles(ROWS, q({ status: 'complete' })))).toEqual(['Down East'])
  })
  test('runs keeps the series that run, or that ended', () => {
    expect(names(filterTitles(ROWS, q({ runs: 'running' })))).toEqual(['Copper Station', 'The Quiet Harbour'])
    expect(names(filterTitles(ROWS, q({ runs: 'ended' })))).toEqual(['Glass Valley', 'Velvet Hearth'])
  })
  test('request keeps the titles a request follows, or none does', () => {
    expect(names(filterTitles(ROWS, q({ request: 'followed' })))).toEqual(['Copper Station', 'Salt Orchard'])
    expect(names(filterTitles(ROWS, q({ request: 'none' })))).toEqual(
      names(ROWS).filter((n) => n !== 'Copper Station' && n !== 'Salt Orchard'),
    )
  })
  test('together, with the tab and the search', () => {
    expect(names(filterTitles(ROWS, q({ tab: 'series', status: 'missing', runs: 'running', request: 'none' })))).toEqual(['The Quiet Harbour'])
    expect(names(filterTitles(ROWS, q({ tab: 'series', status: 'missing', q: 'copper', request: 'none' })))).toEqual([])
  })
})

describe('the sort', () => {
  test('by title is the server\'s order, or its reverse', () => {
    expect(names(sortTitles(ROWS, 'title', 'ascending'))).toEqual(names(ROWS))
    expect(names(sortTitles(ROWS, 'title', 'descending'))).toEqual(names(ROWS).reverse())
  })
  test('by year, a title without one last, equals in the title\'s order', () => {
    expect(names(sortTitles(ROWS, 'year', 'ascending'))).toEqual([
      'Winter Ledger', 'Velvet Hearth', 'Down East', 'Copper Station', 'The Quiet Harbour', 'Lantern Field', 'Salt Orchard', 'Glass Valley',
    ])
    expect(names(sortTitles(ROWS, 'year', 'descending'))).toEqual([
      'Salt Orchard', 'Lantern Field', 'Copper Station', 'The Quiet Harbour', 'Down East', 'Velvet Hearth', 'Winter Ledger', 'Glass Valley',
    ])
  })
  test('by missing, the most first', () => {
    expect(names(sortTitles(ROWS, 'missing', 'descending')).slice(0, 3)).toEqual(['The Quiet Harbour', 'Copper Station', 'Lantern Field'])
    expect(names(sortTitles(ROWS, 'missing', 'ascending')).slice(-3)).toEqual(['Lantern Field', 'Copper Station', 'The Quiet Harbour'])
  })
  test('by next air date, the soonest first, none last', () => {
    expect(names(sortTitles(ROWS, 'nextAir', 'ascending')).slice(0, 4)).toEqual(['The Quiet Harbour', 'Copper Station', 'Salt Orchard', 'Down East'])
    expect(names(sortTitles(ROWS, 'nextAir', 'descending')).slice(0, 3)).toEqual(['Salt Orchard', 'Copper Station', 'The Quiet Harbour'])
  })
  test('keeps every title, and leaves the list it was given as it was', () => {
    const before = names(ROWS)
    for (const sort of SORTS) for (const dir of ['ascending', 'descending'] as const) expect(sortTitles(ROWS, sort, dir)).toHaveLength(ROWS.length)
    expect(names(ROWS)).toEqual(before)
  })
})

describe('a row', () => {
  test('leads to the title\'s own page by its title id, with or without a TMDB id', () => {
    expect(titleHref(ROWS[1])).toBe('#/library/' + encodeURIComponent(ROWS[1].titleId))
    expect(titleHref(ROWS[0])).toBe('#/library/' + encodeURIComponent(ROWS[0].titleId))
    expect(ROWS[6].tmdbId).toBe(0)
    expect(titleHref(ROWS[6])).toBe('#/library/' + encodeURIComponent(ROWS[6].titleId))
  })
  test('names the seasons with something missing by their numbers', () => {
    expect(seasonsText(ROWS[0])).toBe('2, 3')
    expect(seasonsText(ROWS[4])).toBe('1')
    expect(seasonsText(ROWS[1])).toBe('')
  })
})

describe('the controls', () => {
  const busy: LibraryQuery = { tab: 'series', q: 'harbour', status: 'missing', runs: 'running', request: 'followed', sort: 'year', dir: 'descending' }

  test('"clear all" takes back the search, the facets and the sort, and keeps the tab', () => {
    expect(cleared(busy)).toEqual({ ...DEFAULT_QUERY, tab: 'series' })
  })

  test('a header sorts by its column in the direction the table asks for', () => {
    expect(sortedByHeader(DEFAULT_QUERY, { columnId: 'missing', direction: 'descending' })).toEqual({ ...DEFAULT_QUERY, sort: 'missing', dir: 'descending' })
    // the second press on the same header turns it
    expect(sortedByHeader({ ...DEFAULT_QUERY, sort: 'missing', dir: 'descending' }, { columnId: 'missing', direction: 'ascending' }))
      .toEqual({ ...DEFAULT_QUERY, sort: 'missing', dir: 'ascending' })
    expect(sortedByHeader(busy, { columnId: 'title', direction: 'descending' })).toEqual({ ...busy, sort: 'title', dir: 'descending' })
  })

  test('a header the view does not sort by changes nothing', () => {
    expect(sortedByHeader(busy, { columnId: 'held', direction: 'ascending' })).toBe(busy)
  })

  test('the sort select starts each sort in its own direction, whatever the last one was', () => {
    expect(sortedBySelect(busy, 'missing')).toEqual({ ...busy, sort: 'missing', dir: 'descending' })
    expect(sortedBySelect({ ...busy, sort: 'missing', dir: 'descending' }, 'nextAir')).toEqual({ ...busy, sort: 'nextAir', dir: 'ascending' })
    expect(sortedBySelect(busy, 'year')).toEqual({ ...busy, sort: 'year', dir: 'ascending' })
    expect(sortedBySelect(busy, 'held')).toBe(busy)
  })

  test('the result count is of the titles on the tab', () => {
    expect(resultCount(ROWS, 2, 'series')).toEqual({ shown: 2, total: 5 })
    expect(resultCount(ROWS, 1, 'movies')).toEqual({ shown: 1, total: 3 })
    expect(resultCount(ROWS, 3, 'all')).toEqual({ shown: 3, total: 8 })
  })

  test('the tabs carry no totals before the first load ends, nor after it failed', () => {
    expect(knownTabCounts([], true, '')).toBeUndefined()
    expect(knownTabCounts([], false, 'http 502')).toBeUndefined()
    // an empty library, read: its zeros are true
    expect(knownTabCounts([], false, '')).toEqual({ all: 0, series: 0, movies: 0 })
    // a refresh failed, the list loaded before is still shown, and so are its totals
    expect(knownTabCounts(ROWS, false, 'http 502')).toEqual({ all: 8, series: 5, movies: 3 })
  })
})
