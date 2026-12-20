import { describe, expect, test } from 'vitest'
import type { MissingRow } from '../lib/api'
import { detailItems, hasDetails } from './Missing'

function row(more: Partial<MissingRow> = {}): MissingRow {
  return {
    targetId: 't1', titleId: 'x1', title: 'The Quiet Harbour', kind: 'series', season: 4, episode: 7, airDate: '2026-12-01T00:00:00Z',
    state: 'wanted', detail: '', searchOutcome: '', searchDetail: '', lastSearchAt: null, searchFailures: 0, backoffUntil: null,
    grabQueued: false, searchable: true, ...more,
  }
}

const SENTENCE = 'search failed: no source answered'

describe('a missing row’s reason', () => {
  test('with a known code: the term, each value a fact of its own, never the sentence', () => {
    const items = detailItems(row({ detail: SENTENCE, cause: { code: 'searchFailed', text: 'no source answered' } }))
    expect(items).toEqual([
      { name: 'reason', value: 'search failed' },
      { name: 'reason text', value: 'no source answered' },
    ])
    expect(items.map((i) => i.value)).not.toContain(SENTENCE)
  })
  test('where the server sent no text of the other system’s (not an admin), the term alone', () => {
    expect(detailItems(row({ detail: SENTENCE, cause: { code: 'searchFailed' } }))).toEqual([{ name: 'reason', value: 'search failed' }])
  })
  test('each code with values shows them: the slots, the releases, the file', () => {
    expect(detailItems(row({ state: 'wanted', detail: 'q', cause: { code: 'waitingForSlot', downloads: 0, downloadLimit: 3 } }))).toEqual([
      { name: 'reason', value: 'waiting for slot' },
      { name: 'downloads', value: '0' },
      { name: 'download limit', value: '3' },
    ])
    expect(detailItems(row({ detail: 's', cause: { code: 'releasesTooEarly', releasesFound: 3, tooEarly: 2 } })).map((i) => [i.name, i.value])).toEqual([
      ['reason', 'releases too early'], ['releases found', '3'], ['too early', '2'],
    ])
    expect(detailItems(row({ state: 'failed', detail: 's', cause: { code: 'fileRefused', file: 'Example.S01E02.mkv', text: 'not a video' } })).map((i) => [i.name, i.value])).toEqual([
      ['reason', 'file refused'], ['file', 'Example.S01E02.mkv'], ['reason text', 'not a video'],
    ])
    expect(detailItems(row({ state: 'failed', detail: 's', cause: { code: 'copyStopped', tries: 5, text: 'no space left' } })).map((i) => [i.name, i.value])).toEqual([
      ['reason', 'copy stopped'], ['tries', '5'], ['reason text', 'no space left'],
    ])
  })
  test('why a grab was not made: the term, each value and the grab as facts of their own, in the missing view', () => {
    const SENT = 'not grabbed for now: the source answered HTTP 503 for the release file; searched again later'
    const cause = { code: 'sourceRefusedFile', httpStatus: 503, outcome: 'searchedLater' }
    const items = detailItems(row({ detail: SENT, cause }))
    expect(items.map((i) => [i.name, i.value])).toEqual([['reason', 'source refused file'], ['http status', '503'], ['grab', 'searched again later']])
    expect(items.map((i) => i.value)).not.toContain(SENT)
    expect(detailItems(row({ detail: 's', cause: { code: 'noRoom', volume: 'downloads', needed: '60.0 GB', free: '31.0 GB', outcome: 'releaseBlocked' } })).map((i) => [i.name, i.value])).toEqual([
      ['reason', 'no room'], ['volume', 'downloads'], ['needed', '60.0 GB'], ['free', '31.0 GB'], ['grab', 'release blocked'],
    ])
    // the other system's text only where the server sent it
    expect(detailItems(row({ detail: 's', cause: { code: 'grabFailed' } }))).toEqual([{ name: 'reason', value: 'grab failed' }])
    // a grab that was not made is drawn with the grab column's own status beside: the fact `grab` is the sentence's, not the column's
    expect(detailItems(row({ grabQueued: true, detail: 's', cause: { code: 'linkInvalid', outcome: 'releaseBlocked' } })).map((i) => [i.name, i.value])).toEqual([
      ['reason', 'link invalid'], ['grab', 'release blocked'],
    ])
  })
  test('a row with a search note shows the count of releases once, as the note; a row with none shows the fact', () => {
    const cause = { code: 'nothingUsable', releasesFound: 4 }
    const note = '4 release(s), none an automatic grab takes'
    expect(detailItems(row({ detail: 's', searchDetail: note, cause })).map((i) => [i.name, i.value])).toEqual([
      ['reason', 'nothing usable'], ['search note', note],
    ])
    expect(detailItems(row({ detail: 's', cause })).map((i) => [i.name, i.value])).toEqual([
      ['reason', 'nothing usable'], ['releases found', '4'],
    ])
    expect(detailItems(row({ detail: 's', cause: { code: 'nothingUsable', releasesFound: 0 } })).map((i) => [i.name, i.value])).toEqual([
      ['reason', 'nothing usable'], ['releases found', '0'],
    ])
  })
  test('with no code: the sentence, as it was', () => {
    expect(detailItems(row({ detail: 'TMDB moved its air date' }))).toEqual([{ name: 'reason', value: 'TMDB moved its air date' }])
  })
  test('with a code the list does not know: the sentence, as it was', () => {
    expect(detailItems(row({ detail: SENTENCE, cause: { code: 'a code of a later version', text: 'x' } }))).toEqual([{ name: 'reason', value: SENTENCE }])
  })
  test('the term the row’s grab says already is not said twice: queued, grabbed; its values still are', () => {
    expect(detailItems(row({ grabQueued: true, detail: 'queued for a search and grab', cause: { code: 'queued' } }))).toEqual([])
    expect(hasDetails(row({ grabQueued: true, detail: 'queued for a search and grab', cause: { code: 'queued' } }))).toBe(false)
    expect(detailItems(row({ state: 'grabbed', detail: 'g', cause: { code: 'grabbed', client: 'client-1', source: 'Example Source' } }))).toEqual([
      { name: 'client', value: 'client-1' },
      { name: 'source', value: 'Example Source' },
    ])
    // a term the row does not say is drawn: queued by the worker, not asked here
    expect(detailItems(row({ detail: 'queued for a search and grab', cause: { code: 'queued' } }))).toEqual([{ name: 'reason', value: 'queued' }])
  })
})
