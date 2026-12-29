import { describe, expect, test } from 'vitest'
import type { SubtitleCandidate, SubtitleItem } from '../lib/api'
import { words } from '../lib/words'
import { detailItems, groupName, hasDetails, rowFacts, subtitleFacts } from './Subtitles'

const SOURCE = 'the subtitle source'

function found(more: Partial<SubtitleCandidate> = {}): SubtitleCandidate {
  return {
    source: 'Source A', subtitleId: '1', fileId: 2, files: 1, fileName: 'harbour.s01e03.de.srt', language: 'de', release: 'Harbour.S01E03.1080p',
    downloads: 12345, rating: 7.64, votes: 9, hearingImpaired: false, foreignPartsOnly: false, aiTranslated: false, machineTranslated: false,
    fromTrusted: false, hashMatch: false, uploaded: '2026-01-01T00:00:00Z', want: 'de', tag: 'de', traditional: false, match: 'release',
    similarity: 0.9, score: 1000, best: true, ...more,
  }
}

function item(more: Partial<SubtitleItem> = {}): SubtitleItem {
  return {
    itemId: 'i1', kind: 'episode', title: 'The Quiet Harbour', titleId: 't1', year: 2020, season: 1, episode: 3, airedAt: null, language: 'de',
    languageName: 'German', status: 'waiting', failures: 0, nextAt: null, removable: false, preview: false, asked: false, ...more,
  }
}

const names = (items: { name: string }[]) => items.map((i) => i.name)

describe('the facts of a version', () => {
  test('a found version shows each fact apart, in this order, named from the words', () => {
    const items = subtitleFacts(item({ found: found({ hashMatch: true, hearingImpaired: true, traditional: true, fileName: 'other.srt' }) }), SOURCE)
    expect(items).toEqual([
      { name: 'source', value: 'Source A' },
      { name: 'release', value: 'Harbour.S01E03.1080p' },
      { name: 'fit', value: 'release' },
      { name: 'fingerprint', value: 'matches' },
      { name: 'downloads', value: '12,345' },
      { name: 'rating', value: '7.6' },
      { name: 'hearing impaired', value: 'yes' },
      { name: 'script', value: 'traditional' },
      { name: 'file', value: 'other.srt' },
    ])
  })

  test('no value holds two facts: nothing is joined', () => {
    const items = subtitleFacts(
      item({ found: found({ hashMatch: true, hearingImpaired: true }), why: '3 found', original: 'a.srt', attachedAt: '2026-12-10T00:00:00Z' }),
      SOURCE,
    )
    for (const i of items) expect(i.value).not.toMatch(/ · |\(its fingerprint\)|rated|downloads/)
    expect(names(items)).toEqual(expect.arrayContaining(['reported', 'original', 'added']))
  })

  test('a flag is shown only where it is set, and a rating only where there are votes', () => {
    const items = subtitleFacts(item({ found: found({ votes: 0, fileName: 'Harbour.S01E03.1080p' }) }), SOURCE)
    expect(names(items)).toEqual(['source', 'release', 'fit', 'downloads'])
  })

  test('the file is shown only when it is not the release\'s name', () => {
    expect(names(subtitleFacts(item({ found: found({ fileName: 'Harbour.S01E03.1080p' }) }), SOURCE))).not.toContain('file')
  })

  test('the source name falls back to the overview\'s when the version has none', () => {
    expect(subtitleFacts(item({ found: found({ source: '' }) }), 'Source B')[0]).toEqual({ name: 'source', value: 'Source B' })
  })

  test('a subtitle acquire attached shows its source, release and fit from the row', () => {
    const items = subtitleFacts(item({ status: 'has', release: 'Harbour.WEB', match: 'file' }), 'Source B')
    expect(items).toEqual([
      { name: 'source', value: 'Source B' },
      { name: 'release', value: 'Harbour.WEB' },
      { name: 'fit', value: 'file' },
    ])
  })

  test('a row with nothing behind it has no facts', () => {
    expect(subtitleFacts(item(), SOURCE)).toEqual([])
  })

  test('the names are the words\' own', () => {
    expect(Object.values(words.subtitles.facts)).toEqual([
      'trouble', 'retry', 'failures', 'origin', 'other script', 'search', 'queue', 'wait',
      'source', 'release', 'fit', 'fingerprint', 'downloads', 'rating', 'hearing impaired', 'script', 'file', 'reported', 'original', 'added',
      'matched anew', 'source of subtitle',
    ])
  })
})

/** A row of each state the server sends, with what its facts say: name → value, in order. */
const STATES: [string, Partial<SubtitleItem>, [string, string][]][] = [
  ['has: with the file', { status: 'has', source: 'file' }, [['origin', 'file']]],
  ['has: added by acquire', { status: 'has', source: 'acquire' }, [['origin', 'acquire']]],
  ['has: added separately', { status: 'has', source: 'separately' }, [['origin', 'added separately']]],
  ['has: made by AI', { status: 'has', source: 'ai' }, [['origin', 'AI']]],
  ['found: in today\'s downloads', { status: 'way', queue: 'today' }, [['queue', 'today']]],
  ['found: not attachable', { status: 'waiting', queue: 'not attachable' }, [['queue', 'not attachable']]],
  ['found: downloads off', { status: 'waiting', queue: 'downloads off' }, [['queue', 'downloads off']]],
  ['found: the daily limit', { status: 'waiting', queue: 'daily limit', queueWaitDays: 3 }, [['queue', 'daily limit'], ['wait', '3 days']]],
  ['found: the daily limit, one day', { status: 'waiting', queue: 'daily limit', queueWaitDays: 1 }, [['queue', 'daily limit'], ['wait', '1 day']]],
  ['wanted: asked', { status: 'way', asked: true, search: 'asked' }, [['search', 'asked']]],
  ['wanted: with trouble', { status: 'waiting', trouble: 'search failed' }, [['trouble', 'search failed']]],
  ['wanted: never searched', { status: 'waiting', search: 'not searched' }, [['search', 'not searched']]],
  ['wanted: plain', { status: 'waiting' }, []],
  ['not found', { status: 'notfound', trouble: 'nothing found' }, [['trouble', 'nothing found']]],
  ['not found, the other script', { status: 'notfound', trouble: 'nothing found', otherScript: 'hant' }, [['trouble', 'nothing found'], ['other script', 'traditional']]],
  ['wanted, the other script', { status: 'waiting', otherScript: 'hans' }, [['other script', 'simplified']]],
  ['failed: another version', { status: 'attention', trouble: 'refused by catalog', retry: 'another', failures: 2 },
    [['trouble', 'refused by catalog'], ['retry', 'another version'], ['failures', '2']]],
  ['failed: none yet', { status: 'attention', trouble: 'refused by source', retry: 'none', failures: 1 },
    [['trouble', 'refused by source'], ['retry', 'none'], ['failures', '1']]],
  ['failed: the same version', { status: 'attention', trouble: 'not in catalog', retry: 'same', failures: 0 },
    [['trouble', 'not in catalog'], ['retry', 'same version'], ['failures', '0']]],
  ['failed: nothing tried again', { status: 'attention', trouble: 'can\'t read the file', failures: 5 }, [['trouble', 'can\'t read the file'], ['failures', '5']]],
]

describe('a row\'s own facts', () => {
  test.each(STATES)('%s: each fact apart, name and value', (_, more, expected) => {
    expect(rowFacts(item(more)).map((f) => [f.name, f.value])).toEqual(expected)
  })

  test('no value holds two facts, and none is the server\'s status line', () => {
    for (const [, more] of STATES) {
      const r = item({ ...more, detail: 'x · y' })
      for (const f of detailItems(r, SOURCE, true)) expect(f.value).not.toContain(' · ')
      expect(names(detailItems(r, SOURCE, true))).not.toContain('note')
      expect(detailItems(r, SOURCE, true).map((f) => f.value)).not.toContain('x · y')
    }
  })

  test('the status line is not read: a row with one and no facts has no details', () => {
    expect(rowFacts(item({ detail: 'came with the file' }))).toEqual([])
    expect(hasDetails(item({ detail: 'not searched yet' }), SOURCE)).toBe(false)
    expect(hasDetails(item({ detail: 'not searched yet', search: 'not searched' }), SOURCE)).toBe(true)
  })

  test('a value the lists do not hold is not drawn', () => {
    const r = item({ retry: 'sometime' as never, source: 'elsewhere' as never, otherScript: 'x' as never, queue: 'later' as never, search: 'maybe' as never })
    expect(rowFacts(r)).toEqual([])
  })

  test('the failures of a row that did not fail are not drawn, nor a wait without the daily limit', () => {
    expect(names(rowFacts(item({ status: 'waiting', failures: 3, queue: 'today', queueWaitDays: 2 })))).toEqual(['queue'])
  })

  test('the details of a row that failed hold its own facts first, then the version\'s', () => {
    const r = item({ status: 'attention', trouble: 'refused by catalog', retry: 'another', failures: 1, found: found() })
    expect(names(detailItems(r, SOURCE, true))).toEqual(['trouble', 'retry', 'failures', 'source', 'release', 'fit', 'downloads', 'rating', 'file'])
    expect(names(detailItems(r, SOURCE, false))).toEqual(['trouble', 'retry', 'failures'])
  })

  test('a title matched anew says the day, and where an older subtitle\'s source is not known, that', () => {
    const r = item({ status: 'has', matchedAnew: '2026-12-20', subtitleSourceUnknown: true })
    expect(rowFacts(r).map((f) => [f.name, f.value ?? f.date])).toEqual([['matched anew', '2026-12-20'], ['source of subtitle', 'unknown']])
    expect(rowFacts(r)[0].day).toBe(true)
    expect(hasDetails(r, SOURCE)).toBe(true)
    expect(names(rowFacts(item({ status: 'has', matchedAnew: '2026-12-20' })))).toEqual(['matched anew'])
    expect(rowFacts(item({ status: 'has' }))).toEqual([])
  })

  test('the words are the lists\'', () => {
    expect(words.subtitles.retry).toEqual({ same: 'same version', another: 'another version', none: 'none' })
    expect(words.subtitles.origin).toEqual({ acquire: 'acquire', file: 'file', separately: 'added separately', ai: 'AI' })
    expect(words.subtitles.script).toEqual({ hans: 'simplified', hant: 'traditional' })
  })
})

describe('whether a row has details', () => {
  test('a fact of its own is enough', () => {
    expect(hasDetails(item({ trouble: 'search failed' }), SOURCE)).toBe(true)
  })
  test('a row that failed has them when it has facts', () => {
    expect(hasDetails(item({ status: 'attention', failures: 0 }), SOURCE)).toBe(true)
  })
  test('a row that did not fail and has no fact of its own has none, whatever facts of a version it holds', () => {
    expect(hasDetails(item({ status: 'waiting', found: found() }), SOURCE)).toBe(false)
  })
})

describe('the group header', () => {
  test('is the name alone: the table writes the count beside it', () => {
    expect(groupName([item({ season: 2 })], 't1:2')).toBe('The Quiet Harbour S02')
    expect(groupName([item({ kind: 'movie' })], 'movies')).toBe('movies')
  })
})
