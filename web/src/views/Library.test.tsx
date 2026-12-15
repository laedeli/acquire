import { renderToStaticMarkup } from 'react-dom/server'
import { afterAll, beforeAll, describe, expect, test, vi } from 'vitest'
import { DataTable } from '@nalet/design-system'
import type { TitleRow } from '../lib/api'
import { STATUS_IDS } from '../lib/library'
import { titleStatusWords, words } from '../lib/words'
import { routeFromHash } from '../Console'
import { LIBRARY_COLUMNS, LibraryTable, TITLE_STATES } from './Library'

// the table warns that its layout effects do nothing on a server
let quiet: ReturnType<typeof vi.spyOn>
beforeAll(() => {
  quiet = vi.spyOn(console, 'error').mockImplementation(() => undefined)
})
afterAll(() => quiet.mockRestore())

function title(name: string, more: Partial<TitleRow> = {}): TitleRow {
  return {
    titleId: name, kind: 'series', tmdbId: 901, tvdbId: 0, title: name, year: 2019, runs: 'running', monitored: true, followed: false,
    episodes: 24, held: 18, missing: 3, onTheWay: 1, upcoming: 2, failed: 1, holdingsKnown: true, holdingsAt: '2026-12-01T10:00:00Z',
    nextAirAt: '2027-01-05T20:00:00Z', seasonsMissing: [2, 3], status: 'failed', ...more,
  }
}

const ROWS: TitleRow[] = [
  title('The Quiet Harbour'),
  title('Down East', { kind: 'movie', episodes: 1, held: 1, missing: 0, onTheWay: 0, upcoming: 0, failed: 0, nextAirAt: null, seasonsMissing: [], status: 'complete', runs: '' }),
  title('North Quay', { tmdbId: 0, year: 0, episodes: 0, held: 0, missing: 0, onTheWay: 0, upcoming: 0, failed: 0, nextAirAt: null, seasonsMissing: [], status: 'notRead' }),
  ...STATUS_IDS.map((status, i) => title(`Signal Ridge ${i + 1}`, { status, holdingsKnown: status !== 'unknown' })),
]

/** The table's markup, drawn as a wide screen gets it: every column beside the title. */
const table = (rows = ROWS) =>
  renderToStaticMarkup(<DataTable columns={LIBRARY_COLUMNS} rows={rows} rowKey={(r) => r.titleId} aria-label="titles" />)

/** A cell's text: the markup's text nodes, its tags left out until none is left. */
function text(markup: string): string {
  let s = markup
  for (let before = ''; before !== s; ) {
    before = s
    s = s.replace(/<[^>]*>/g, '')
  }
  return s.replace(/&#x27;/g, "'").replace(/&amp;/g, '&').trim()
}
/** Each row's cells, as text. */
const cellsOf = (html: string) =>
  html
    .split('<tbody')[1]
    .split('</tr>')
    .filter((r) => r.includes('<td') || r.includes('<th'))
    .map((r) => [...r.matchAll(/<(td|th)[^>]*>([\s\S]*?)<\/\1>/g)].map((m) => text(m[2])))
/** The headers, as text. */
const headersOf = (html: string) =>
  [...html.split('<thead')[1].split('</thead>')[0].matchAll(/<th[^>]*>([\s\S]*?)<\/th>/g)].map((m) => text(m[1]))

describe('the library table', () => {
  test('has these columns, in this order', () => {
    expect(LIBRARY_COLUMNS.map((c) => c.id)).toEqual([
      'title', 'year', 'kind', 'episodes', 'held', 'missing', 'onTheWay', 'upcoming', 'seasonsMissing', 'nextAir', 'status',
    ])
    expect(headersOf(table())).toEqual([
      'title', 'year', 'kind', 'episodes', 'held', 'missing', 'on the way', 'upcoming', 'seasons missing', 'next air date', 'status',
    ])
  })

  test('sorts by title, year, missing and next air date, and by nothing else', () => {
    expect(LIBRARY_COLUMNS.filter((c) => c.sortable !== false).map((c) => c.id)).toEqual(['title', 'year', 'missing', 'nextAir'])
  })

  test('the view\'s own table has a sort button on the headers of the four and on no other', () => {
    // the table the Library view renders: the rows arrive sorted, so only manualSort and sortable make the buttons
    const html = renderToStaticMarkup(<LibraryTable rows={ROWS} sort={{ columnId: 'title', direction: 'ascending' }} onSortChange={() => {}} />)
    const heads = html.split('<thead')[1].split('</thead>')[0].split('</th>').filter((h) => h.includes('<th'))
    expect(heads.filter((h) => h.includes('<button')).length).toBe(4)
    expect(heads.filter((h) => h.includes('<button')).map((h) => text(h.slice(h.indexOf('<th'))))).toEqual(['title', 'year', 'missing', 'next air date'])
  })

  test('keeps status beside the title on a narrow screen, and moves the rest under it', () => {
    expect(LIBRARY_COLUMNS.filter((c) => c.importance === 'high').map((c) => c.id)).toEqual(['title', 'status'])
    expect(LIBRARY_COLUMNS.filter((c) => c.importance === undefined)).toEqual([])
  })

  test('one fact per cell, and no sentence in any', () => {
    const rows = cellsOf(table())
    expect(rows).toHaveLength(ROWS.length)
    const statusWords: string[] = Object.values(titleStatusWords)
    for (const cells of rows) {
      expect(cells).toHaveLength(LIBRARY_COLUMNS.length)
      const [name, year, kind, episodes, held, missing, onTheWay, upcoming, seasons, next, status] = cells
      expect(name).not.toBe('')
      expect(year).toMatch(/^(\d{4}|—no year)$/)
      expect(['series', 'movie']).toContain(kind)
      for (const n of [episodes, held, missing, onTheWay, upcoming]) expect(n).toMatch(/^\d[\d,]*$/)
      expect(seasons).toMatch(/^(\d+(, \d+)*|—none)$/)
      expect(next).toMatch(/^(\d{1,2} [a-z]{3} \d{4}|—no date)$/i)
      // a status is one value of the list, said once (warnings and errors are named for a screen reader before it)
      expect(statusWords.map((w) => [w, `warning: ${w}`, `error: ${w}`]).flat()).toContain(status)
      for (const c of cells) {
        expect(c).not.toMatch(/[.·;]\s*$|·/)
        expect(c.split(/\s+/).length).toBeLessThanOrEqual(4)
      }
    }
  })

  test('shows a zero as 0, never as the empty mark, and a count as a number', () => {
    const [harbour, east] = cellsOf(table())
    expect(harbour.slice(3, 8)).toEqual(['24', '18', '3', '1', '2'])
    expect(east.slice(3, 8)).toEqual(['1', '1', '0', '0', '0'])
    const quay = cellsOf(table())[2]
    expect(quay.slice(3, 8)).toEqual(['0', '0', '0', '0', '0'])
  })

  test('draws the counts with the system’s number cell, a zero in the look of any other count', () => {
    const html = table()
    expect(html).toContain('<span class="nc-cell-number">24</span>')
    expect(html).toContain('<span class="nc-cell-number">0</span>')
    // a count is never its dash: every count of the library is known
    expect(html).not.toContain('nc-cell-number--empty')
  })

  test('a header of more than one word wraps by the table’s option: its plain label, no line break', () => {
    expect(table()).not.toContain('<br')
    for (const c of LIBRARY_COLUMNS) expect(typeof c.header).toBe('string')
    const wrapped = LIBRARY_COLUMNS.filter((c) => c.wrapHeader).map((c) => c.header)
    expect(wrapped).toEqual(['on the way', 'seasons missing', 'next air date'])
    // a header of one word is left as it is
    expect(LIBRARY_COLUMNS.filter((c) => !c.wrapHeader).every((c) => !String(c.header).includes(' '))).toBe(true)
  })

  test('says "nothing here" one way: the empty mark, read as what it stands for, only where there is no value', () => {
    const [harbour, east, quay] = cellsOf(table())
    expect(harbour[1]).toBe('2019')
    expect(quay[1]).toBe('—no year')
    expect(harbour[8]).toBe('2, 3')
    expect(east[8]).toBe('—none')
    expect(east[9]).toBe('—no date')
    // the same markup in every empty cell, the date's too: Empty's, not DateCell's own
    const html = table([ROWS[2]])
    expect(html).not.toContain('nc-cell-date--empty')
    const marks = html.match(/<span aria-hidden="true">—<\/span>/g) ?? []
    expect(marks.length).toBe(3) // year, seasons missing, next air date; a count is never one
  })

  test('links every title to its own page, one without a TMDB id too', () => {
    const html = table()
    expect(html).toMatch(/<a class="nc-link" href="#\/library\/The%20Quiet%20Harbour">The Quiet Harbour<\/a>/)
    expect(html).toMatch(/<a class="nc-link" href="#\/library\/North%20Quay">North Quay<\/a>/)
  })
})

describe('the statuses', () => {
  test('each shows in its own state: what needs a look in warning, a failure in error, complete in success', () => {
    expect(Object.fromEntries(STATUS_IDS.map((id) => [id, TITLE_STATES[id].state]))).toEqual({
      notMonitored: 'neutral',
      notRead: 'neutral',
      unknown: 'warning',
      packaging: 'information',
      failed: 'error',
      missing: 'warning',
      onTheWay: 'information',
      upcoming: 'neutral',
      complete: 'success',
    })
  })

  test('every id the server gives has its words, from the one place for them', () => {
    for (const id of STATUS_IDS) expect(TITLE_STATES[id].text).toBe(titleStatusWords[id])
    expect(Object.keys(TITLE_STATES).sort()).toEqual([...STATUS_IDS].sort())
    expect(Object.values(titleStatusWords)).toEqual(['not monitored', 'not read', 'unknown', 'packaging', 'failed', 'missing', 'on the way', 'upcoming', 'complete'])
  })
})

describe('the console', () => {
  test('opens the library at #/library, and at #/series, the series view\'s address', () => {
    expect(routeFromHash('#/library')).toEqual({ view: 'library' })
    expect(routeFromHash('#/library?tab=movies&sort=missing')).toEqual({ view: 'library' })
    expect(routeFromHash('#/series')).toEqual({ view: 'library' })
    expect(routeFromHash('#/series?q=quay')).toEqual({ view: 'library' })
  })
  test('calls the view library in its navigation', () => {
    expect(words.library.title).toBe('library')
  })
})
