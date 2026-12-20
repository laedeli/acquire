import { describe, expect, test } from 'vitest'
import type { TargetCause, TrackedTarget, Wanted } from './api'
import { causeFacts, causeTerm } from './causes'
import { requestFacts } from './requests'
import { detailItems } from './tracked'
import { requestStatusWords, targetCauseFactWords, targetCauseWords, titleStatusWords, words } from './words'

const reason = { id: 'reason', name: 'reason' }
const pairs = (c: TargetCause | undefined, status: string[] = [], shown: Parameters<typeof causeFacts>[3] = []) =>
  causeFacts(c, reason, status, shown)?.map((f) => [f.name, f.value])

describe('the term of a target’s cause', () => {
  test('is the fixed list: each code its word, a word that stands elsewhere that entry', () => {
    expect(targetCauseWords).toEqual({
      queued: 'queued',
      waitingForSlot: 'waiting for slot',
      slotsUnknown: 'slots unknown',
      grabbed: 'grabbed',
      answerLost: 'answer lost',
      searchFailed: 'search failed',
      nothingUsable: 'nothing usable',
      releasesTooEarly: 'releases too early',
      startedAgain: 'started again',
      importWaits: 'import waits',
      handingOver: 'handing over',
      copying: 'copying',
      recordsUnreadable: 'records unreadable',
      folderMissing: 'folder missing',
      copyFailed: 'copy failed',
      handOverFailed: 'hand-over failed',
      copyStopped: 'copy stopped',
      handOverStopped: 'hand-over stopped',
      catalogNotReady: 'catalog not ready',
      fileRefused: 'file refused',
      tooManyEpisodes: 'too many episodes',
      noMatchingFile: 'no matching file',
      noVideoFile: 'no video file',
      downloadCancelled: 'download cancelled',
      downloadLost: 'download lost',
      downloadFailed: 'download failed',
      packaging: 'packaging',
      inLibrary: 'in the library',
      notInPack: 'not in the pack',
      fileNotTakenIn: 'file not taken in',
    })
    expect(targetCauseWords.packaging).toBe(titleStatusWords.packaging)
    expect(targetCauseWords.queued).toBe(words.missing.grab.queued)
    expect(targetCauseWords.grabbed).toBe(words.missing.grab.grabbed)
  })
  test('no term is a sentence: lowercase, no stop, no colon, no joined phrase', () => {
    for (const w of [...Object.values(targetCauseWords), ...Object.values(targetCauseFactWords)]) {
      expect(w, w).toBe(w.toLowerCase())
      expect(w, w).not.toMatch(/[.:;·,]| and | or /)
      expect(w.split(' ').length, w).toBeLessThanOrEqual(4)
    }
  })
  test('is none for a code the list has not, and for no cause', () => {
    expect(causeTerm({ code: 'queued' })).toBe('queued')
    expect(causeTerm({ code: 'a code of a later version' })).toBeNull()
    expect(causeTerm({ code: 'toString' })).toBeNull()
    expect(causeTerm(undefined)).toBeNull()
  })
})

describe('the facts of a target’s cause', () => {
  test('the term, then each value as a fact of its own, as the code shows them', () => {
    expect(pairs({ code: 'queued' })).toEqual([['reason', 'queued']])
    expect(pairs({ code: 'waitingForSlot', downloads: 3, downloadLimit: 3 })).toEqual([['reason', 'waiting for slot'], ['downloads', '3'], ['download limit', '3']])
    expect(pairs({ code: 'slotsUnknown', text: 'timeout' })).toEqual([['reason', 'slots unknown'], ['reason text', 'timeout']])
    expect(pairs({ code: 'grabbed', client: 'client-1', source: 'Example Source' })).toEqual([['reason', 'grabbed'], ['client', 'client-1'], ['source', 'Example Source']])
    expect(pairs({ code: 'grabbed' })).toEqual([['reason', 'grabbed']])
    expect(pairs({ code: 'searchFailed', text: 'no source answered' })).toEqual([['reason', 'search failed'], ['reason text', 'no source answered']])
    expect(pairs({ code: 'releasesTooEarly', releasesFound: 3, tooEarly: 2 })).toEqual([['reason', 'releases too early'], ['releases found', '3'], ['too early', '2']])
    expect(pairs({ code: 'nothingUsable' })).toEqual([['reason', 'nothing usable']])
    expect(pairs({ code: 'startedAgain' })).toEqual([['reason', 'started again']])
    expect(pairs({ code: 'importWaits', client: 'client-1' })).toEqual([['reason', 'import waits'], ['client', 'client-1']])
    expect(pairs({ code: 'copyStopped', tries: 5, text: 'no space left' })).toEqual([['reason', 'copy stopped'], ['tries', '5'], ['reason text', 'no space left']])
    expect(pairs({ code: 'handOverStopped', tries: 5 })).toEqual([['reason', 'hand-over stopped'], ['tries', '5']])
    expect(pairs({ code: 'fileRefused', file: 'Example.S01E02.mkv', text: 'not a video' })).toEqual([['reason', 'file refused'], ['file', 'Example.S01E02.mkv'], ['reason text', 'not a video']])
    expect(pairs({ code: 'tooManyEpisodes', episodesCovered: 9, episodesAllowed: 4 })).toEqual([['reason', 'too many episodes'], ['episodes covered', '9'], ['episodes allowed', '4']])
    expect(pairs({ code: 'notInPack', release: 'Example.Show.S01.1080p' })).toEqual([['reason', 'not in the pack'], ['release', 'Example.Show.S01.1080p']])
    expect(pairs({ code: 'fileNotTakenIn', file: 'A.mkv', text: 'HTTP 409' })).toEqual([['reason', 'file not taken in'], ['file', 'A.mkv'], ['reason text', 'HTTP 409']])
  })
  test('a failure’s count follows the cause, whatever the code', () => {
    expect(pairs({ code: 'downloadFailed', text: 'not enough space', failures: 5 })).toEqual([['reason', 'download failed'], ['reason text', 'not enough space'], ['failures', '5']])
    expect(pairs({ code: 'noVideoFile', failures: 2 })).toEqual([['reason', 'no video file'], ['failures', '2']])
  })
  test('a zero is shown as 0, a value the server did not send is not a fact', () => {
    expect(pairs({ code: 'waitingForSlot', downloads: 0, downloadLimit: 1 })).toEqual([['reason', 'waiting for slot'], ['downloads', '0'], ['download limit', '1']])
    expect(pairs({ code: 'waitingForSlot' })).toEqual([['reason', 'waiting for slot']])
    expect(pairs({ code: 'downloadFailed', failures: 0 })).toEqual([['reason', 'download failed'], ['failures', '0']])
  })
  test('a value the code does not show is not drawn', () => {
    expect(pairs({ code: 'queued', downloads: 3, text: 'x', client: 'c' })).toEqual([['reason', 'queued']])
  })
  test('the other system’s text is a fact only where the server sent it: an admin’s alone', () => {
    expect(pairs({ code: 'downloadFailed' })).toEqual([['reason', 'download failed']])
  })
  test('a term the row says already is not said twice, its values still are', () => {
    expect(pairs({ code: 'grabbed', client: 'client-1' }, ['grabbed'])).toEqual([['client', 'client-1']])
    expect(pairs({ code: 'queued' }, ['queued', 'on the way'])).toEqual([])
    expect(pairs({ code: 'queued' }, ['on the way', null as unknown as string])).toEqual([['reason', 'queued']])
  })
  test('a value the place shows already as a fact is not drawn again', () => {
    expect(pairs({ code: 'releasesTooEarly', releasesFound: 3, tooEarly: 2 }, [], ['releasesFound'])).toEqual([['reason', 'releases too early'], ['too early', '2']])
  })
  test('a code the list does not know, and no cause, are not read: the sentence is shown as it was', () => {
    expect(causeFacts({ code: 'a code of a later version', text: 'x' }, reason)).toBeNull()
    expect(causeFacts(undefined, reason)).toBeNull()
  })
})

const target = (more: Partial<TrackedTarget> = {}): TrackedTarget => ({
  id: 'a', season: 1, episode: 2, title: '', airDate: '2020-01-01', status: 'missing', monitored: true, progress: null, lastSearchAt: null, result: '', releases: null,
  bestRelease: '', detail: '', heldPlayable: false, ...more,
})

describe('a tracked title’s target', () => {
  const SENTENCE = 'download failed: not enough space'
  test('with a known code: the term and its values, never the sentence', () => {
    const items = detailItems(target({ status: 'failed', detail: SENTENCE, cause: { code: 'downloadFailed', text: 'not enough space', failures: 2 } }))
    expect(items).toEqual([
      { name: 'reason', value: 'download failed' },
      { name: 'reason text', value: 'not enough space' },
      { name: 'failures', value: '2' },
    ])
    expect(items.map((i) => i.value)).not.toContain(SENTENCE)
  })
  test('nothing usable: the term, never the sentence', () => {
    const detail = 'searched: no releases found for The Quiet Harbour S01E02'
    expect(detailItems(target({ detail, cause: { code: 'nothingUsable' } }))).toEqual([{ name: 'reason', value: 'nothing usable' }])
  })
  test('with no code: the sentence, as it was', () => {
    expect(detailItems(target({ detail: 'TMDB moved its air date' }))).toEqual([{ name: 'reason', value: 'TMDB moved its air date' }])
  })
  test('with a code the list does not know: the sentence, as it was', () => {
    expect(detailItems(target({ detail: SENTENCE, cause: { code: 'a code of a later version', text: 'x' } }))).toEqual([{ name: 'reason', value: SENTENCE }])
  })
  test('the number of releases found is not said twice: the row has it in its column', () => {
    const cause = { code: 'releasesTooEarly', releasesFound: 3, tooEarly: 3 }
    expect(detailItems(target({ cause, detail: 's' })).map((i) => i.name)).toEqual(['reason', 'releases found', 'too early'])
    expect(detailItems(target({ cause, detail: 's', releases: 3 })).map((i) => i.name)).toEqual(['reason', 'too early'])
  })
})

const movie = (more: NonNullable<Wanted['progress']>['movie']): NonNullable<Wanted['progress']> => ({
  kind: 'movie', running: false, inventoryAt: '2026-12-01T10:00:00Z', holdingsKnown: true, episodes: 0, held: 0, playable: 0, onTheWay: 0, missing: 0, failed: 0, unaired: 0, movie: more,
})
const want = (more: Partial<Wanted> = {}): Wanted => ({
  id: 'w1', tmdbId: 1, mediaType: 'movie', title: 'The Quiet Harbour', year: 2020, posterUrl: '', requestedBy: 'x', requestedAt: '2026-12-01T10:00:00Z', status: 'failed',
  detail: '', itemId: '', updatedAt: '2026-12-01T10:00:00Z', approval: 'approved', ...more,
})
const named = (w: Wanted) => requestFacts(w, true).map((f) => [f.id, f.name, f.value])

describe('a request’s movie', () => {
  const SENTENCE = 'download failed: not enough space'
  test('failed, with a known code: the reason is the term, each value a fact, never the sentence', () => {
    const w = want({ progress: movie({ state: 'failed', detail: SENTENCE, cause: { code: 'downloadFailed', text: 'not enough space', failures: 1 } }) })
    const facts = named(w)
    expect(facts.slice(0, 3)).toEqual([['reason', 'reason', 'download failed'], ['reasonText', 'reason text', 'not enough space'], ['failures', 'failures', '1']])
    expect(facts.map((f) => f[2])).not.toContain(SENTENCE)
  })
  test('on the way, it is a note, as the sentence was', () => {
    const w = want({ status: 'downloading', progress: movie({ state: 'grabbed', detail: 'grabbed NZB x via c', cause: { code: 'grabbed', client: 'client-1', source: 'Example Source' } }) })
    expect(named(w).slice(0, 3)).toEqual([['note', 'note', 'grabbed'], ['client', 'client', 'client-1'], ['source', 'source', 'Example Source']])
  })
  test('a failed target of a request that is not failed says a note', () => {
    const w = want({ status: 'waiting', progress: movie({ state: 'failed', detail: SENTENCE, cause: { code: 'downloadFailed' } }) })
    expect(named(w)[0]).toEqual(['note', 'note', 'download failed'])
  })
  test('the term the request’s status says already is not said twice, its values still are', () => {
    const w = want({ status: 'packaging', progress: movie({ state: 'downloaded', detail: 'in the library as item i; pipeline running', cause: { code: 'packaging' } }) })
    expect(named(w).map((f) => f[0])).not.toContain('note')
    expect(requestStatusWords.packaging).toBe(targetCauseWords.packaging)
    const queued = want({ status: 'waiting', progress: movie({ state: 'waiting', detail: 'x', cause: { code: 'importWaits', client: 'client-1' } }) })
    expect(named(queued).slice(0, 2)).toEqual([['note', 'note', 'import waits'], ['client', 'client', 'client-1']])
  })
  test('with no code, or a code the list does not know: the sentence, as it was', () => {
    for (const cause of [undefined, { code: 'a code of a later version' }]) {
      const w = want({ progress: movie({ state: 'failed', detail: SENTENCE, cause }) })
      expect(named(w)[0]).toEqual(['reason', 'reason', SENTENCE])
    }
  })
})
