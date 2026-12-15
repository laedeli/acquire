import { describe, expect, test } from 'vitest'
import type { SubtitleCandidate, SubtitleItem } from '../lib/api'
import { words } from '../lib/words'
import { detailItems, groupName, hasDetails, subtitleFacts } from './Subtitles'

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
    languageName: 'German', status: 'waiting', detail: '', nextAt: null, removable: false, preview: false, asked: false, ...more,
  }
}

const names = (items: { name: string }[]) => items.map((i) => i.name)

describe('the facts of a version', () => {
  test('a found version shows each fact apart, in this order, named from the words', () => {
    const items = subtitleFacts(item({ found: found({ hashMatch: true, hearingImpaired: true, traditional: true, fileName: 'other.srt' }) }), SOURCE)
    expect(items).toEqual([
      { name: 'source', value: 'Source A' },
      { name: 'release', value: 'Harbour.S01E03.1080p' },
      { name: 'fit', value: 'matches this release' },
      { name: 'fingerprint', value: 'matches' },
      { name: 'downloads', value: '12,345' },
      { name: 'rating', value: '7.6' },
      { name: 'hearing impaired', value: 'yes' },
      { name: 'script', value: 'Traditional' },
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
      { name: 'fit', value: 'matches this file' },
    ])
  })

  test('a row with nothing behind it has no facts', () => {
    expect(subtitleFacts(item(), SOURCE)).toEqual([])
  })

  test('the names are the words\' own', () => {
    expect(Object.values(words.subtitles.facts)).toEqual([
      'source', 'release', 'fit', 'fingerprint', 'downloads', 'rating', 'hearing impaired', 'script', 'file', 'reported', 'original', 'added',
    ])
  })
})

describe('the note', () => {
  test('is the server\'s status line, named "note", first, and shown whole', () => {
    const r = item({ detail: 'came with the file', found: found() })
    expect(detailItems(r, SOURCE, true)[0]).toEqual({ name: 'note', value: 'came with the file' })
    expect(detailItems(r, SOURCE, false)).toEqual([{ name: 'note', value: 'came with the file' }])
  })
  test('is left out when the server sent none', () => {
    expect(names(detailItems(item({ found: found() }), SOURCE, true))[0]).toBe('source')
  })
})

describe('whether a row has details', () => {
  test('a status line is enough', () => {
    expect(hasDetails(item({ detail: 'not searched yet' }), SOURCE)).toBe(true)
  })
  test('a row that needs attention has them when it has facts', () => {
    expect(hasDetails(item({ status: 'attention', found: found() }), SOURCE)).toBe(true)
  })
  test('a row that does not need attention, without a status line, has none, whatever facts it holds', () => {
    expect(hasDetails(item({ status: 'waiting', found: found() }), SOURCE)).toBe(false)
  })
  test('a row without a status line or facts has none', () => {
    expect(hasDetails(item({ status: 'attention' }), SOURCE)).toBe(false)
  })
})

describe('the group header', () => {
  test('is the name alone: the table writes the count beside it', () => {
    expect(groupName([item({ season: 2 })], 't1:2')).toBe('The Quiet Harbour S02')
    expect(groupName([item({ kind: 'movie' })], 'movies')).toBe('movies')
  })
})
