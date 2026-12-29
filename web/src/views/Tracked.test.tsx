import { renderToStaticMarkup } from 'react-dom/server'
import { afterAll, beforeAll, describe, expect, test, vi } from 'vitest'
import { DataTable } from '@nalet/design-system'
import type { LibraryStatus, TargetStatus, TitleRow, TrackedSeason, TrackedTarget, TrackedTitle } from '../lib/api'
import { grabStateWords, grabViaWords, targetStatusWords, titleStatusWords } from '../lib/words'
import { DatedFacts } from '../components/Bits'
import { detailItems, grabStateOf, grabViaText } from '../lib/tracked'
import type { TrackedGrab } from '../lib/api'
import { EPISODE_WIDTHS, GRAB_COLUMNS, GRAB_STATES, TARGET_STATES, TitleFacts, seasonColumns, targetColumns } from './Tracked'

// the table warns that its layout effects do nothing on a server
let quiet: ReturnType<typeof vi.spyOn>
beforeAll(() => {
  quiet = vi.spyOn(console, 'error').mockImplementation(() => undefined)
})
afterAll(() => quiet.mockRestore())

const season = (n: number, more: Partial<TrackedSeason> = {}): TrackedSeason => ({
  season: n, name: `Season ${n}`, read: true, airDate: '2020-01-01', episodes: 8, held: 8, missing: 0, onTheWay: 0, upcoming: 0, failed: 0, status: 'complete', ...more,
})
const target = (id: string, status: TargetStatus, more: Partial<TrackedTarget> = {}): TrackedTarget => ({
  id, season: 1, episode: 1, title: 'Low Tide', airDate: '2020-01-01', status, monitored: true, progress: null, lastSearchAt: null, result: '', releases: null,
  bestRelease: '', detail: '', heldPlayable: false, ...more,
})

const SEASONS: TrackedSeason[] = [
  season(4, { name: 'The Long Night', episodes: 8, held: 2, upcoming: 6, status: 'upcoming' }),
  season(3, { episodes: 8, held: 0, missing: 8, status: 'missing' }),
  season(2, { episodes: 8, held: 5, missing: 2, onTheWay: 1, failed: 1, status: 'failed' }),
  season(1),
  season(5, { read: false, episodes: 0, held: 0, airDate: '', status: 'notRead' }),
  season(0, { name: 'Specials', special: true, episodes: 2, held: 1, missing: 1, status: 'missing' }),
]

function text(markup: string): string {
  let s = markup
  for (let before = ''; before !== s; ) {
    before = s
    s = s.replace(/<[^>]*>/g, '')
  }
  return s.replace(/&#x27;/g, "'").replace(/&amp;/g, '&').trim()
}
const cellsOf = (html: string) =>
  html
    .split('<tbody')[1]
    .split('</tr>')
    .filter((r) => r.includes('<td') || r.includes('<th'))
    .map((r) => [...r.matchAll(/<(td|th)[^>]*>([\s\S]*?)<\/\1>/g)].map((m) => text(m[2])))
const headersOf = (html: string) =>
  [...html.split('<thead')[1].split('</thead>')[0].matchAll(/<th[^>]*>([\s\S]*?)<\/th>/g)].map((m) => text(m[1]))

/** A status cell's word: a warning or an error is named for a screen reader before it. */
const word = (cell: string | undefined) => (cell ?? '').replace(/^(warning|error): /, '')

const noop = () => undefined
const seasonsTable = (admin = false) =>
  renderToStaticMarkup(
    <DataTable<TrackedSeason> columns={seasonColumns(admin, '', noop, () => 0)} rows={SEASONS} rowKey={(s) => String(s.season)} aria-label="seasons" manualSort />,
  )
const targetsTable = (rows: TrackedTarget[], admin = false, movie = false) =>
  renderToStaticMarkup(
    <DataTable<TrackedTarget> columns={targetColumns({ admin, movie, busy: '', onPick: noop, onGrab: noop, onReplace: noop })} rows={rows} rowKey={(t) => t.id} aria-label="episodes" />,
  )

describe('the seasons table', () => {
  test('has one column for each fact, in this order', () => {
    expect(seasonColumns(false, '', noop, () => 0).map((c) => c.id)).toEqual(['season', 'name', 'aired', 'episodes', 'held', 'missing', 'onTheWay', 'upcoming', 'status'])
    expect(headersOf(seasonsTable())).toEqual(['season', 'name', 'aired', 'episodes', 'held', 'missing', 'on the way', 'upcoming', 'status'])
  })
  test('is drawn in the order it is given: the newest first, the specials last', () => {
    expect(cellsOf(seasonsTable()).map((r) => r[0])).toEqual(['4', '3', '2', '1', '5', '0'])
  })
  test('shows the number, then the metadata source’s name where it is not just the number', () => {
    const rows = cellsOf(seasonsTable())
    expect(rows[0][1]).toBe('The Long Night')
    expect(rows[1][1]).not.toBe('Season 3')
    expect(rows[5][1]).toBe('Specials')
  })
  test('shows a count of zero as 0, in every count column', () => {
    const rows = cellsOf(seasonsTable())
    // season 3: held 0, on the way 0, upcoming 0
    expect(rows[1].slice(3, 8)).toEqual(['8', '0', '8', '0', '0'])
    // season 1, complete: nothing missing, on the way or upcoming
    expect(rows[3].slice(3, 8)).toEqual(['8', '8', '0', '0', '0'])
  })
  test('shows a season acquire has not read with the status "not read" and counts of 0', () => {
    const row = cellsOf(seasonsTable())[4]
    expect(row[0]).toBe('5')
    expect(word(row.at(-1))).toBe('not read')
    expect(row.slice(3, 8)).toEqual(['0', '0', '0', '0', '0'])
  })
  test('puts one word of the list in each status cell, never a phrase', () => {
    const statuses = cellsOf(seasonsTable()).map((r) => word(r.at(-1)))
    expect(statuses).toEqual(['upcoming', 'missing', 'failed', 'complete', 'not read', 'missing'])
    for (const s of statuses) expect(Object.values(titleStatusWords)).toContain(s)
  })
  test('marks a name or a date that is not there with the shared empty mark, read for what it stands for', () => {
    const html = seasonsTable()
    expect(html).toContain('no name')
    expect(html).toContain('no date')
  })
  test('adds a column of actions for an admin alone', () => {
    expect(headersOf(seasonsTable(false))).not.toContain('actions')
    expect(headersOf(seasonsTable(true))).toContain('actions')
    expect(seasonsTable(true)).toContain('actions for season 4')
  })
})

describe('the episodes table', () => {
  const ROWS: TrackedTarget[] = [
    target('e1', 'held', { episode: 1, title: 'Paper Weather' }),
    target('e2', 'missing', { episode: 2, lastSearchAt: '2026-12-14T10:00:00Z', result: 'found', releases: 7, bestRelease: 'The.Hollow.Compass.S01E02' }),
    target('e3', 'missing', { episode: 3, lastSearchAt: '2026-12-14T10:00:00Z', result: 'none', releases: 0 }),
    target('e4', 'onTheWay', { episode: 4, progress: 62, lastSearchAt: '2026-12-14T10:00:00Z', result: 'found', releases: 3 }),
    target('e5', 'failed', { episode: 5, result: 'error', lastSearchAt: '2026-12-14T10:00:00Z', detail: 'the release was removed by its source before it finished' }),
    target('e6', 'upcoming', { episode: 6, airDate: '2027-01-03' }),
    target('e7', 'notMonitored', { episode: 7, title: '' }),
  ]
  test('has these columns, in this order', () => {
    expect(targetColumns({ admin: false, busy: '', onPick: noop, onGrab: noop, onReplace: noop }).map((c) => c.id)).toEqual([
      'number', 'title', 'aired', 'status', 'progress', 'lastSearch', 'result', 'releases',
    ])
    expect(headersOf(targetsTable(ROWS))).toEqual(['no.', 'title', 'aired', 'status', 'progress', 'last search', 'result', 'releases'])
  })
  test('shows the episode’s number alone, its status as a word of the list', () => {
    const rows = cellsOf(targetsTable(ROWS))
    expect(rows.map((r) => r[0])).toEqual(['1', '2', '3', '4', '5', '6', '7'])
    const statuses = rows.map((r) => word(r[3]))
    expect(statuses).toEqual(['held', 'missing', 'missing', 'on the way', 'failed', 'upcoming', 'not monitored'])
    for (const s of statuses) expect(Object.values(targetStatusWords)).toContain(s)
  })
  test('shows a download’s progress in per cent, a search’s result as a term and the count of releases as a number', () => {
    const rows = cellsOf(targetsTable(ROWS))
    expect(rows[3][4]).toBe('62%')
    expect(rows[1].slice(6)).toEqual(['found', '7'])
    expect(rows[2].slice(6)).toEqual(['nothing found', '0'])
    expect(rows[4][6]).toBe('failed')
  })
  test('shows a search that found nothing as "0" releases, and a target never searched as a dash', () => {
    const rows = cellsOf(targetsTable(ROWS))
    expect(rows[2][7]).toBe('0')
    const html = targetsTable(ROWS)
    for (const read of ['no download', 'not searched', 'no title']) expect(html).toContain(read)
  })
  test('draws the releases and the seasons’ counts with the system’s number cell: a zero in the look of any count, an unknown count as its dash', () => {
    const html = targetsTable(ROWS)
    expect(html).toContain('<span class="nc-cell-number">0</span>')
    expect(html).toContain('<span class="nc-cell-number">7</span>')
    // never searched: the cell's own dash and word, not a word of the console's
    expect(html).toContain('<span class="nc-cell-number nc-cell-number--empty"><span aria-hidden="true">—</span><span class="nc-sr-only">no value</span></span>')
    expect(html).not.toContain('not counted')
    const seasons = seasonsTable()
    expect(seasons).toContain('<span class="nc-cell-number">0</span>')
    expect(seasons).not.toContain('nc-cell-number--empty')
  })
  test('puts free text only in a row’s details, never in a cell', () => {
    const html = targetsTable(ROWS)
    expect(html).not.toContain('the release was removed')
    expect(html).not.toContain('The.Hollow.Compass')
  })
  test('adds the checkbox and the menu for an admin alone', () => {
    expect(headersOf(targetsTable(ROWS, false))).not.toContain('actions')
    expect(headersOf(targetsTable(ROWS, true))).toContain('actions')
    expect(targetsTable(ROWS, true)).toContain('actions S02E01'.replace('S02E01', 'S01E02'))
  })
  test('draws a movie’s one target without the columns that are always empty for it', () => {
    const movie = target('movie:2003', 'held', { season: null, episode: null, title: '' })
    const html = targetsTable([movie], false, true)
    expect(headersOf(html)).toEqual(['aired', 'status', 'progress', 'last search', 'result', 'releases'])
    expect(word(cellsOf(html)[0][1])).toBe('held')
    expect(html).not.toContain('no number')
    expect(html).not.toContain('no title')
    expect(targetColumns({ admin: true, movie: true, busy: '', onPick: noop, onGrab: noop, onReplace: noop }).map((c) => c.id)).toEqual([
      'aired', 'status', 'progress', 'lastSearch', 'result', 'releases', 'actions',
    ])
  })
  test('a series’ columns, and a movie’s, have each a width but the title, which takes what is left', () => {
    const cols = targetColumns({ admin: false, busy: '', onPick: noop, onGrab: noop, onReplace: noop })
    expect(Object.fromEntries(cols.map((c) => [c.id, c.width]))).toEqual({
      number: EPISODE_WIDTHS.number, title: undefined, aired: EPISODE_WIDTHS.aired, status: EPISODE_WIDTHS.status, progress: EPISODE_WIDTHS.progress,
      lastSearch: EPISODE_WIDTHS.lastSearch, result: EPISODE_WIDTHS.result, releases: EPISODE_WIDTHS.releases,
    })
  })
  test('has a Status for each status of the list, and no other', () => {
    const states: TargetStatus[] = ['held', 'missing', 'onTheWay', 'failed', 'upcoming', 'notMonitored', 'unknown']
    expect(Object.keys(TARGET_STATES).sort()).toEqual([...states].sort())
  })
})

describe('the facts', () => {
  const row = (more: Partial<TitleRow> = {}): TitleRow => ({
    titleId: 'series:7', kind: 'series', tmdbId: 7, tvdbId: 0, title: 'The Hollow Compass', year: 2020, runs: 'running', monitored: true, followed: true,
    episodes: 20, held: 12, missing: 3, onTheWay: 2, upcoming: 0, failed: 0, holdingsKnown: true, holdingsAt: '2026-12-01T10:00:00Z',
    nextAirAt: null, seasonsMissing: [], status: 'missing', ...more,
  })
  const title = (r: TitleRow): TrackedTitle => ({ title: r, seasons: [], targets: [], request: null, page: null, pageState: 'none' })
  const names = (html: string) => [...html.matchAll(/<dt[^>]*>([\s\S]*?)<\/dt>/g)].map((m) => text(m[1]))
  const values = (html: string) => [...html.matchAll(/<dd[^>]*>([\s\S]*?)<\/dd>/g)].map((m) => text(m[1]))

  test('are a list of names and values, in order, with no sentence', () => {
    const html = renderToStaticMarkup(<TitleFacts title={title(row())} admin />)
    expect(names(html)).toEqual([
      'status', 'kind', 'year', 'runs', 'monitored', 'requested by', 'holdings asked', 'episodes', 'held', 'missing', 'on the way', 'upcoming', 'failed', 'next air date',
    ])
    for (const v of values(html)) expect(v.length).toBeLessThan(24)
  })
  test('show 0 for what there is none of, and a dash that is read for a date that is not there', () => {
    const html = renderToStaticMarkup(<TitleFacts title={title(row())} admin />)
    const v = Object.fromEntries(names(html).map((n, i) => [n, values(html)[i]]))
    expect(v.upcoming).toBe('0')
    expect(v.failed).toBe('0')
    expect(html).toContain('no date')
    expect(word(v.status)).toBe('missing')
  })
  test('leave out who requested it for a person who is not an admin', () => {
    expect(names(renderToStaticMarkup(<TitleFacts title={title(row())} admin={false} />))).not.toContain('requested by')
  })
  test('say "unknown" for holdings never checked, for each status a title can have', () => {
    const html = renderToStaticMarkup(<TitleFacts title={title(row({ holdingsAt: null, status: 'unknown' }))} admin />)
    const v = Object.fromEntries(names(html).map((n, i) => [n, values(html)[i]]))
    expect(v['holdings asked']).toBe('unknown')
    expect(word(v.status)).toBe('unknown')
    const all: LibraryStatus[] = ['notMonitored', 'notRead', 'unknown', 'failed', 'missing', 'onTheWay', 'upcoming', 'complete']
    for (const s of all) {
      const h = renderToStaticMarkup(<TitleFacts title={title(row({ status: s }))} admin />)
      expect(word(values(h)[0])).toBe(titleStatusWords[s])
    }
  })
})

describe('no value', () => {
  test('is one mark in every cell of a date: Empty’s, never DateCell’s own', () => {
    const none = target('x', 'missing', { airDate: null, lastSearchAt: null })
    const html = targetsTable([none])
    const seasonHtml = renderToStaticMarkup(
      <DataTable<TrackedSeason> columns={seasonColumns(false, '', noop, () => 0)} rows={[season(5, { read: false, airDate: '', episodes: 0, status: 'notRead' })]} rowKey={(s) => String(s.season)} aria-label="seasons" manualSort />,
    )
    const noDates: TitleRow = {
      titleId: 'series:7', kind: 'series', tmdbId: 7, tvdbId: 0, title: 'The Hollow Compass', year: 2020, runs: 'running', monitored: true, followed: true,
      episodes: 20, held: 12, missing: 3, onTheWay: 2, upcoming: 0, failed: 0, holdingsKnown: true, holdingsAt: '2026-12-01T10:00:00Z',
      nextAirAt: null, seasonsMissing: [], status: 'missing',
    }
    const facts = renderToStaticMarkup(<TitleFacts title={{ title: noDates, seasons: [], targets: [], request: null, page: null, pageState: 'none' }} admin={false} />)
    for (const [name, markup] of [['episodes', html], ['seasons', seasonHtml], ['facts', facts]] as const) {
      expect(markup, name).toContain('<span aria-hidden="true">—</span><span class="acq__sr">')
      // DateCell's own empty mark is another one (smaller, dimmer)
      expect(markup, name).not.toContain('nc-cell-date--empty')
    }
  })
})

describe('the details of an episode row', () => {
  const FROM = '2026-12-20T06:00:00Z'
  const facts = (t: TrackedTarget) => renderToStaticMarkup(<DatedFacts items={detailItems(t)} read="no date" />)

  test('say `searched from` with its moment and time of day, where the server sent it', () => {
    const html = facts(target('a', 'missing', { searchedFrom: FROM }))
    // the words a reader sees, not the markup's own machine-readable time
    const seen = html.replace(/<[^>]*>/g, ' ')
    expect(seen).toContain('searched from')
    expect(seen).toMatch(/\d{2}:\d{2}/)
  })
  test('say nothing of it where the server sent none', () => {
    expect(facts(target('a', 'missing', { detail: 'gone' }))).not.toContain('searched from')
  })
  test('say `matched anew` with its day alone, and the source of an older subtitle', () => {
    const items = detailItems(target('a', 'held', { matchedAnew: '2026-12-20', subtitleSourceUnknown: true }))
    expect(items.map((f) => [f.name, f.value])).toEqual([['matched anew', '2026-12-20'], ['source of subtitle', 'unknown']])
    const seen = facts(target('a', 'held', { matchedAnew: '2026-12-20' })).replace(/<[^>]*>/g, ' ')
    expect(seen).toContain('matched anew')
    expect(seen).not.toMatch(/\d{2}:\d{2}/)
    expect(seen).not.toContain('source of subtitle')
  })
  test('say neither of a title not matched anew', () => {
    const html = facts(target('a', 'held'))
    expect(html).not.toContain('matched anew')
    expect(html).not.toContain('source of subtitle')
  })
})

describe('the newest grabs of a target', () => {
  const grab = (more: Partial<TrackedGrab> = {}): TrackedGrab => ({ id: 'g1', state: 'imported', detail: '', releaseTitle: 'The.Hollow.Compass.S01E02', via: 'sweep', replaces: false, createdAt: '2026-12-01T10:00:00Z', ...more })
  const table = (rows: TrackedGrab[]) => renderToStaticMarkup(<DataTable<TrackedGrab> columns={GRAB_COLUMNS} rows={rows} rowKey={(g) => g.id} aria-label="newest grabs" />)

  test('has the grab’s date, release, way and state, one fact each', () => {
    expect(headersOf(table([grab()]))).toEqual(['grabbed', 'release', 'via', 'status'])
  })
  test('says the state as a term of the list, never the server’s raw id', () => {
    const states = ['pending', 'grabbed', 'downloaded', 'imported', 'failed']
    const rows = cellsOf(table(states.map((state, i) => grab({ id: `g${i}`, state }))))
    expect(rows.map((r) => word(r[3]))).toEqual(states)
    for (const r of rows) expect(Object.values(grabStateWords)).toContain(word(r[3]))
    expect(word(cellsOf(table([grab({ state: 'in limbo' })]))[0][3])).toBe('unknown')
    expect(Object.keys(GRAB_STATES).sort()).toEqual(Object.keys(grabStateWords).sort())
  })
  test('says how it started in the list’s words, and anything else as "other"', () => {
    for (const via of Object.keys(grabViaWords)) expect(grabViaText(via)).toBe(grabViaWords[via as keyof typeof grabViaWords])
    expect(grabViaText('rss')).toBe('new releases')
    expect(grabViaText('something new')).toBe('other')
    expect(grabViaText('')).toBe('other')
    expect(cellsOf(table([grab({ via: 'pick' })]))[0][2]).toBe('picked')
    expect(grabStateOf('imported')).toBe('imported')
    expect(grabStateOf('')).toBe('unknown')
  })
  test('draws a date it has none of with the one mark', () => {
    expect(table([grab({ createdAt: '' })])).toContain('<span aria-hidden="true">—</span><span class="acq__sr">no date</span>')
  })
})
