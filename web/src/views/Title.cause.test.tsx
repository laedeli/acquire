// @vitest-environment jsdom
// What the title page's details say of a request whose movie has a cause: the term and its values, never the sentence.
import { describe, expect, test } from 'vitest'
import type { PageRequest, TitlePage } from '../lib/api'
import { requestDetailFacts } from './Title'

const page = (request: PageRequest) =>
  ({
    mediaType: 'movie', tmdbId: 7, title: 'The Hollow Compass', year: 2024, overview: '', genres: [], voteCount: 0, voteAverage: 0, status: 'Released',
    cast: [], recommendations: [], similar: [], posterUrl: '', backdropUrl: '', inLibrary: false, libraryState: 'not-in-library', canRequest: true,
    seasons: [], acquire: { tracked: true, monitored: true, followed: true, holdingsKnown: true, status: 'failed', episodes: 1, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 1, unaired: 0 },
    request,
  }) as unknown as TitlePage

const request = (status: string, movie: NonNullable<NonNullable<PageRequest['progress']>['movie']>): PageRequest => ({
  id: 'w1', status, detail: 'the sentence', requestedAt: '2026-12-01T10:00:00Z', mine: false, approval: 'approved',
  progress: { kind: 'movie', running: false, inventoryAt: '2026-12-01T10:00:00Z', holdingsKnown: true, episodes: 0, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0, unaired: 0, movie },
})

const SENTENCE = 'download failed: not enough space'

describe('the title page’s request details', () => {
  test('a movie with a known code: the reason is the term, a value each fact, an admin gets the other system’s text', () => {
    const f = requestDetailFacts(page(request('failed', { state: 'failed', detail: SENTENCE, cause: { code: 'downloadFailed', text: 'not enough space' } })), true)
    expect(f.slice(0, 2)).toEqual([{ id: 'reason', name: 'reason', value: 'download failed' }, { id: 'reasonText', name: 'reason text', value: 'not enough space' }])
    expect(f.map((x) => x.value)).not.toContain(SENTENCE)
  })
  test('why a grab was not made: the term, each value and the grab, never the sentence', () => {
    const SENT = 'not grabbed: the an NZB is larger than 50 MiB; that release is blocked for it'
    const f = requestDetailFacts(page(request('waiting', { state: 'waiting', detail: SENT, cause: { code: 'fileTooLarge', sizeLimit: '50 MiB', outcome: 'releaseBlocked' } })), true)
    expect(f.slice(0, 3)).toEqual([
      { id: 'note', name: 'note', value: 'file too large' }, { id: 'sizeLimit', name: 'size limit', value: '50 MiB' }, { id: 'outcome', name: 'grab', value: 'release blocked' },
    ])
    expect(f.map((x) => x.value)).not.toContain(SENT)
  })
  test('anyone else gets the term alone: the text is not sent', () => {
    const f = requestDetailFacts(page(request('failed', { state: 'failed', detail: SENTENCE, cause: { code: 'downloadFailed' } })), false)
    expect(f.filter((x) => x.id === 'reason' || x.id === 'reasonText')).toEqual([{ id: 'reason', name: 'reason', value: 'download failed' }])
  })
  test('with no code, or one the list does not know: the sentence, as it was', () => {
    for (const cause of [undefined, { code: 'a code of a later version' }]) {
      const f = requestDetailFacts(page(request('failed', { state: 'failed', detail: SENTENCE, cause })), true)
      expect(f[0]).toEqual({ id: 'reason', name: 'reason', value: SENTENCE })
    }
  })
  test('a term the request’s status says already is not said twice', () => {
    const f = requestDetailFacts(page(request('packaging', { state: 'downloaded', detail: 'in the library as item i; pipeline running', cause: { code: 'packaging' } })), true)
    expect(f.map((x) => x.id)).not.toContain('note')
  })
})
