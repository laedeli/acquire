// The library view's logic, apart from its drawing: what its address keeps,
// how it filters and sorts the titles in memory, the tabs' totals, and where a
// title's row leads. Pure functions, so each is tested on its own.
import type { LibraryStatus, TitleRow } from './api'

export type LibraryTab = 'all' | 'series' | 'movies'
export type LibrarySort = 'title' | 'year' | 'missing' | 'nextAir'
export type SortDir = 'ascending' | 'descending'

/** What the address keeps of the view: the tab, the search, the facets and the sort. */
export type LibraryQuery = {
  tab: LibraryTab
  q: string
  status: LibraryStatus | ''
  runs: '' | 'running' | 'ended'
  request: '' | 'followed' | 'none'
  sort: LibrarySort
  dir: SortDir
}

/** The status ids, in the order the server tries them: the facet's options. */
export const STATUS_IDS: readonly LibraryStatus[] = [
  'notMonitored', 'notRead', 'unknown', 'failed', 'missing', 'onTheWay', 'upcoming', 'complete',
]
const TABS: readonly LibraryTab[] = ['all', 'series', 'movies']
export const SORTS: readonly LibrarySort[] = ['title', 'year', 'missing', 'nextAir']
/** The direction each sort starts in: the most missing first, the soonest to air first. */
export const SORT_DIR: Readonly<Record<LibrarySort, SortDir>> = {
  title: 'ascending',
  year: 'ascending',
  missing: 'descending',
  nextAir: 'ascending',
}

export const DEFAULT_QUERY: LibraryQuery = { tab: 'all', q: '', status: '', runs: '', request: '', sort: 'title', dir: 'ascending' }

const pick = <T extends string>(v: string | null, from: readonly T[], or: T): T => (v != null && (from as readonly string[]).includes(v) ? (v as T) : or)

/**
 * The view's state from an address: #/library?tab=…&q=…&status=…&runs=…&request=…&sort=…&dir=….
 * The series view's old address, #/series, is the series tab. A value the view does not know is its default.
 */
export function parseLibrary(hash: string): LibraryQuery {
  const bare = hash.replace(/^#\/?/, '')
  const at = bare.indexOf('?')
  const path = at >= 0 ? bare.slice(0, at) : bare
  const p = new URLSearchParams(at >= 0 ? bare.slice(at + 1) : '')
  const sort = pick(p.get('sort'), SORTS, 'title')
  return {
    tab: path === 'series' ? 'series' : pick(p.get('tab'), TABS, 'all'),
    q: p.get('q') ?? '',
    status: pick(p.get('status'), STATUS_IDS, ''),
    runs: pick(p.get('runs'), ['running', 'ended'] as const, ''),
    request: pick(p.get('request'), ['followed', 'none'] as const, ''),
    sort,
    dir: pick(p.get('dir'), ['ascending', 'descending'] as const, SORT_DIR[sort]),
  }
}

/** The address of a state: #/library, with only what differs from the defaults. */
export function libraryAddress(s: LibraryQuery): string {
  const p = new URLSearchParams()
  if (s.tab !== 'all') p.set('tab', s.tab)
  if (s.q) p.set('q', s.q)
  if (s.status) p.set('status', s.status)
  if (s.runs) p.set('runs', s.runs)
  if (s.request) p.set('request', s.request)
  if (s.sort !== 'title') p.set('sort', s.sort)
  if (s.dir !== SORT_DIR[s.sort]) p.set('dir', s.dir)
  const query = p.toString()
  return '#/library' + (query ? '?' + query : '')
}

/** Whether a title belongs on a tab. */
export const inTab = (r: TitleRow, tab: LibraryTab) => tab === 'all' || (tab === 'series' ? r.kind === 'series' : r.kind === 'movie')

/** The tabs' totals: every title, the series, the movies. */
export function tabCounts(rows: readonly TitleRow[]): Record<LibraryTab, number> {
  let series = 0
  for (const r of rows) if (r.kind === 'series') series++
  return { all: rows.length, series, movies: rows.length - series }
}

/** A title the search finds: by its title, its year or its TMDB id. */
export function matches(r: TitleRow, q: string): boolean {
  const needle = q.trim().toLowerCase()
  if (!needle) return true
  return r.title.toLowerCase().includes(needle) || (r.year > 0 && String(r.year) === needle) || (r.tmdbId > 0 && String(r.tmdbId) === needle)
}

/** The titles the tab, the search and the facets keep, in the server's order. */
export function filterTitles(rows: readonly TitleRow[], s: LibraryQuery): TitleRow[] {
  return rows.filter(
    (r) =>
      inTab(r, s.tab) &&
      (!s.status || r.status === s.status) &&
      (!s.runs || r.runs === s.runs) &&
      (!s.request || r.followed === (s.request === 'followed')) &&
      matches(r, s.q),
  )
}

const time = (iso: string | null) => (iso ? new Date(iso).getTime() : NaN)

/**
 * The titles in the order asked for. The server's order is the title's (its
 * sort title); every other sort keeps it among equals. A title without a year
 * or a next air date comes last either way.
 */
export function sortTitles(rows: readonly TitleRow[], sort: LibrarySort, dir: SortDir): TitleRow[] {
  const at = new Map(rows.map((r, i) => [r, i]))
  const sign = dir === 'ascending' ? 1 : -1
  const key = (r: TitleRow): number =>
    sort === 'year' ? (r.year > 0 ? r.year : NaN) : sort === 'missing' ? r.missing : sort === 'nextAir' ? time(r.nextAirAt) : at.get(r)!
  return [...rows].sort((a, b) => {
    const x = key(a)
    const y = key(b)
    if (Number.isNaN(x) !== Number.isNaN(y)) return Number.isNaN(x) ? 1 : -1
    if (!Number.isNaN(x) && x !== y) return (x - y) * sign
    return at.get(a)! - at.get(b)!
  })
}

/**
 * "Clear all": the search, the facets and the sort back to their defaults; the
 * tab stays, as the tabs are not filters.
 */
export const cleared = (s: LibraryQuery): LibraryQuery => ({
  ...s,
  q: '',
  status: '',
  runs: '',
  request: '',
  sort: DEFAULT_QUERY.sort,
  dir: DEFAULT_QUERY.dir,
})

/**
 * A column's header pressed: its sort, in the direction the table asks for
 * (a second press turns it). A column the view does not sort by changes nothing.
 */
export function sortedByHeader(s: LibraryQuery, next: { columnId: string; direction: SortDir }): LibraryQuery {
  const id = next.columnId as LibrarySort
  return SORTS.includes(id) ? { ...s, sort: id, dir: next.direction } : s
}

/** A sort picked in the filter bar's select: that sort, in the direction it starts in. */
export function sortedBySelect(s: LibraryQuery, value: string): LibraryQuery {
  const id = value as LibrarySort
  return SORTS.includes(id) ? { ...s, sort: id, dir: SORT_DIR[id] } : s
}

/** The filter bar's result count: the titles shown of those on the tab. */
export const resultCount = (rows: readonly TitleRow[], shown: number, tab: LibraryTab) => ({ shown, total: tabCounts(rows)[tab] })

/**
 * The tabs' totals, or none while they are not known: before the first load
 * ends, and after it failed. A 0 then would say the library is empty.
 */
export function knownTabCounts(rows: readonly TitleRow[], loading: boolean, loadError: string): Record<LibraryTab, number> | undefined {
  return rows.length > 0 || (!loading && !loadError) ? tabCounts(rows) : undefined
}

/** The numbers of the seasons with something missing: "3", "2, 3"; "" for none. */
export const seasonsText = (r: TitleRow) => r.seasonsMissing.join(', ')

/**
 * Where a title's row leads. Until a tracked title has a page of its own, the
 * page discover has of it, by its TMDB id; nowhere for a title without one.
 */
export function titleHref(r: TitleRow): string | null {
  if (!(r.tmdbId > 0)) return null
  return `#/discover/${r.kind === 'movie' ? 'movie' : 'tv'}/${r.tmdbId}`
}
