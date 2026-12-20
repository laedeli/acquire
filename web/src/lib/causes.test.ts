import { formatCount } from '@nalet/design-system'
import { describe, expect, test } from 'vitest'
import type { MissingRow, TargetCause, TrackedTarget, Wanted } from './api'
import { detailItems as missingItems } from '../views/Missing'
import { causeFacts, causeTerm } from './causes'
import { requestFacts } from './requests'
import { detailItems } from './tracked'
import {
  causeVolumeWords, clientStateWords, gatewayStatusWords, grabOutcomeWords, noAnswerWords, requestStatusWords, sourceHealthWords, targetCauseFactWords, targetCauseWords, titleStatusWords, words,
} from './words'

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
      linkRefused: 'link refused',
      linkInvalid: 'link invalid',
      sourceRefusedFile: 'source refused file',
      fileTooLarge: 'file too large',
      awaitsApproval: 'awaiting',
      notMonitored: 'not monitored',
      overRuleLimit: 'over rule limit',
      noTarget: 'no target',
      namesNoEpisode: 'names no episode',
      wrongEpisode: 'wrong episode',
      noTrackedEpisode: 'no tracked episode',
      volumeUnreadable: 'volume unreadable',
      noRoom: 'no room',
      belowReserve: 'below reserve',
      noClient: 'no client',
      sourceLimitReached: 'source limit reached',
      sourceRemoved: 'source removed',
      timedOut: 'timed out',
      fetchFailed: 'fetch failed',
      sourceBackingOff: 'source backing off',
      sourceCannotRun: 'source cannot run',
      releaseUnreadable: 'release unreadable',
      notReleaseFile: 'file invalid',
      clientRefusedRelease: 'client refused release',
      gatewayFailing: 'gateway failing',
      gatewayRefused: 'gateway refused',
      gatewayBusy: 'gateway busy',
      gatewayUnreachable: 'gateway unreachable',
      gatewayNotConfigured: 'gateway not configured',
      grabFailed: 'grab failed',
      clientDisabled: 'client disabled',
      clientNotHandling: 'client not handling',
    })
    // a state a list names has its entry there, by reference; of a gateway or a source, after the thing's word
    expect(targetCauseWords.timedOut).toBe(noAnswerWords.timedOut)
    expect(targetCauseWords.sourceBackingOff).toBe(`source ${sourceHealthWords.backingOff}`)
    expect(targetCauseWords.sourceBackingOff.endsWith(noAnswerWords.backingOff)).toBe(true)
    expect(targetCauseWords.sourceCannotRun).toBe(`source ${sourceHealthWords.cannotRun}`)
    expect(targetCauseWords.sourceCannotRun.endsWith(noAnswerWords.cannotRun)).toBe(true)
    expect(targetCauseWords.gatewayNotConfigured).toBe(`gateway ${gatewayStatusWords.notConfigured}`)
    expect(targetCauseWords.gatewayUnreachable).toBe(`gateway ${gatewayStatusWords.unreachable}`)
    expect(targetCauseWords.gatewayRefused).toBe(`gateway ${gatewayStatusWords.refused}`)
    // the thing's word, then the list's state; the grab's own refusal says who refused what
    expect(targetCauseWords.clientRefusedRelease).toBe('client refused release')
    expect(targetCauseWords.sourceRefusedFile).toBe('source refused file')
    expect(targetCauseWords.awaitsApproval).toBe(requestStatusWords.awaiting)
    expect(grabOutcomeWords).toEqual({ searchedLater: 'searched again later', releaseBlocked: 'release blocked' })
    expect(targetCauseWords.notMonitored).toBe(titleStatusWords.notMonitored)
    expect(causeVolumeWords).toEqual({ downloads: 'downloads', library: 'library', clientFolder: 'acquire folder' })
    expect(causeVolumeWords.library).toBe(words.navigation.views.library)
    expect(causeVolumeWords.clientFolder).toBe(words.clients.columns.acquireFolder)
    expect(targetCauseWords.clientDisabled).toBe(`client ${clientStateWords.disabled}`)
    expect(targetCauseWords.packaging).toBe(titleStatusWords.packaging)
    expect(targetCauseWords.queued).toBe(words.missing.grab.queued)
    expect(targetCauseWords.grabbed).toBe(words.missing.grab.grabbed)
  })
  test('no term is a sentence: lowercase, no stop, no colon, no joined phrase', () => {
    for (const w of [...Object.values(targetCauseWords), ...Object.values(targetCauseFactWords), ...Object.values(grabOutcomeWords), ...Object.values(causeVolumeWords)]) {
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
  test('why a grab was not made: the term, then each value as a fact of its own, as the code shows them', () => {
    expect(pairs({ code: 'linkRefused', text: 'the address is not allowed' })).toEqual([['reason', 'link refused'], ['reason text', 'the address is not allowed']])
    expect(pairs({ code: 'linkInvalid' })).toEqual([['reason', 'link invalid']])
    expect(pairs({ code: 'sourceRefusedFile', httpStatus: 404 })).toEqual([['reason', 'source refused file'], ['http status', '404']])
    expect(pairs({ code: 'fileTooLarge', sizeLimit: '50 MiB' })).toEqual([['reason', 'file too large'], ['size limit', '50 MiB']])
    expect(pairs({ code: 'awaitsApproval' })).toEqual([['reason', 'awaiting']])
    expect(pairs({ code: 'notMonitored' })).toEqual([['reason', 'not monitored']])
    expect(pairs({ code: 'overRuleLimit' })).toEqual([['reason', 'over rule limit']])
    expect(pairs({ code: 'noTarget' })).toEqual([['reason', 'no target']])
    expect(pairs({ code: 'namesNoEpisode', release: 'Example.Show.2020-GRP' })).toEqual([['reason', 'names no episode'], ['release', 'Example.Show.2020-GRP']])
    expect(pairs({ code: 'wrongEpisode', release: 'Example.Show.S02E05-GRP' })).toEqual([['reason', 'wrong episode'], ['release', 'Example.Show.S02E05-GRP']])
    expect(pairs({ code: 'noTrackedEpisode', release: 'Example.Show.S09E01-GRP' })).toEqual([['reason', 'no tracked episode'], ['release', 'Example.Show.S09E01-GRP']])
    expect(pairs({ code: 'volumeUnreadable', volume: 'downloads', text: 'input/output error' })).toEqual([
      ['reason', 'volume unreadable'], ['volume', 'downloads'], ['reason text', 'input/output error'],
    ])
    expect(pairs({ code: 'noRoom', needed: '80.0 GB', free: '70.0 GB' })).toEqual([
      ['reason', 'no room'], ['needed', '80.0 GB'], ['free', '70.0 GB'],
    ])
    expect(pairs({ code: 'belowReserve', free: '40.0 GB', reserve: '100.0 GB' })).toEqual([
      ['reason', 'below reserve'], ['free', '40.0 GB'], ['reserve', '100.0 GB'],
    ])
    // a number that is no count is shown as it was sent; a count is grouped
    expect(pairs({ code: 'sourceRefusedFile', httpStatus: 1503 })).toEqual([['reason', 'source refused file'], ['http status', '1503']])
    expect(pairs({ code: 'sourceLimitReached', source: 'Source A', limit: 1503 })).toEqual([['reason', 'source limit reached'], ['source', 'Source A'], ['limit', formatCount(1503)]])
    expect(pairs({ code: 'belowReserve', volume: 'downloads', free: '12.5 GB', reserve: '20.0 GB' })).toEqual([
      ['reason', 'below reserve'], ['volume', 'downloads'], ['free', '12.5 GB'], ['reserve', '20.0 GB'],
    ])
    expect(pairs({ code: 'noClient' })).toEqual([['reason', 'no client']])
    expect(pairs({ code: 'noClient', protocol: 'usenet' })).toEqual([['reason', 'no client'], ['protocol', 'usenet']])
    expect(pairs({ code: 'noClient', client: 'Client One' })).toEqual([['reason', 'no client'], ['client', 'Client One']])
    expect(pairs({ code: 'sourceLimitReached', source: 'Source A', limit: 25 })).toEqual([['reason', 'source limit reached'], ['source', 'Source A'], ['limit', '25']])
    expect(pairs({ code: 'sourceRemoved' })).toEqual([['reason', 'source removed']])
    expect(pairs({ code: 'grabFailed', text: 'fetching the release: no answer' })).toEqual([['reason', 'grab failed'], ['reason text', 'fetching the release: no answer']])
  })
  test('acquire’s own texts of a grab that was not made: the term, then each value as a fact of its own', () => {
    expect(pairs({ code: 'timedOut' })).toEqual([['reason', 'timed out']])
    expect(pairs({ code: 'fetchFailed', text: 'the source did not answer' })).toEqual([['reason', 'fetch failed'], ['reason text', 'the source did not answer']])
    expect(pairs({ code: 'sourceBackingOff', until: '14:30 UTC' })).toEqual([['reason', 'source backing off'], ['until', '14:30 UTC']])
    expect(pairs({ code: 'sourceCannotRun', text: 'needs a browser' })).toEqual([['reason', 'source cannot run'], ['reason text', 'needs a browser']])
    expect(pairs({ code: 'releaseUnreadable', text: 'unexpected EOF' })).toEqual([['reason', 'release unreadable'], ['reason text', 'unexpected EOF']])
    expect(pairs({ code: 'notReleaseFile', protocol: 'usenet' })).toEqual([['reason', 'file invalid'], ['protocol', 'usenet']])
    expect(pairs({ code: 'notReleaseFile', protocol: 'torrent' })).toEqual([['reason', 'file invalid'], ['protocol', 'torrent']])
    expect(pairs({ code: 'clientRefusedRelease', httpStatus: 502, text: 'the client rejected the source' })).toEqual([
      ['reason', 'client refused release'], ['http status', '502'], ['reason text', 'the client rejected the source'],
    ])
    expect(pairs({ code: 'gatewayFailing', httpStatus: 503, text: 'the client is down' })).toEqual([
      ['reason', 'gateway failing'], ['http status', '503'], ['reason text', 'the client is down'],
    ])
    expect(pairs({ code: 'gatewayRefused', httpStatus: 400, text: 'malformed add' })).toEqual([['reason', 'gateway refused'], ['http status', '400'], ['reason text', 'malformed add']])
    expect(pairs({ code: 'gatewayRefused', text: 'no such client' })).toEqual([['reason', 'gateway refused'], ['reason text', 'no such client']])
    expect(pairs({ code: 'gatewayBusy' })).toEqual([['reason', 'gateway busy']])
    expect(pairs({ code: 'gatewayUnreachable', text: 'connection refused' })).toEqual([['reason', 'gateway unreachable'], ['reason text', 'connection refused']])
    expect(pairs({ code: 'gatewayNotConfigured' })).toEqual([['reason', 'gateway not configured']])
    // a status is a number that is no count: it is shown in digits as it was sent
    expect(pairs({ code: 'gatewayFailing', httpStatus: 1503 })).toEqual([['reason', 'gateway failing'], ['http status', '1503']])
  })
  test('their grab outcome shows as the fact `grab`', () => {
    expect(pairs({ code: 'timedOut', outcome: 'searchedLater' })).toEqual([['reason', 'timed out'], ['grab', 'searched again later']])
    expect(pairs({ code: 'clientRefusedRelease', httpStatus: 502, outcome: 'releaseBlocked' })).toEqual([
      ['reason', 'client refused release'], ['http status', '502'], ['grab', 'release blocked'],
    ])
    expect(pairs({ code: 'sourceBackingOff', until: '09:05 UTC', outcome: 'searchedLater' })).toEqual([
      ['reason', 'source backing off'], ['until', '09:05 UTC'], ['grab', 'searched again later'],
    ])
  })
  test('a non-admin’s answer has no text: the same term and values without the fact `reason text`', () => {
    for (const code of ['fetchFailed', 'sourceCannotRun', 'releaseUnreadable', 'clientRefusedRelease', 'gatewayFailing', 'gatewayRefused', 'gatewayUnreachable']) {
      const names = causeFacts({ code, httpStatus: 502 }, reason)?.map((f) => f.name)
      expect(names, code).not.toContain('reason text')
      expect(names?.[0], code).toBe('reason')
    }
    expect(pairs({ code: 'gatewayFailing', httpStatus: 503 })).toEqual([['reason', 'gateway failing'], ['http status', '503']])
    expect(pairs({ code: 'fetchFailed' })).toEqual([['reason', 'fetch failed']])
  })
  test('a code of a later server keeps the sentence, whatever its outcome', () => {
    expect(causeFacts({ code: 'gatewayAsksForSomethingNew', httpStatus: 400, outcome: 'searchedLater' }, reason)).toBeNull()
  })
  test('a state part 2 has a code for keeps that code and its values', () => {
    expect(pairs({ code: 'waitingForSlot', downloads: 3, downloadLimit: 3, outcome: 'releaseBlocked' })).toEqual([
      ['reason', 'waiting for slot'], ['downloads', '3'], ['download limit', '3'], ['grab', 'release blocked'],
    ])
  })
  test('the sentence around a grab’s reason is the fact `grab`, one term of two', () => {
    expect(pairs({ code: 'linkInvalid', outcome: 'searchedLater' })).toEqual([['reason', 'link invalid'], ['grab', 'searched again later']])
    expect(pairs({ code: 'linkInvalid', outcome: 'releaseBlocked' })).toEqual([['reason', 'link invalid'], ['grab', 'release blocked']])
    expect(pairs({ code: 'linkInvalid' })).toEqual([['reason', 'link invalid']])
    // a status of a later server is left out, not drawn as it came
    expect(pairs({ code: 'linkInvalid', outcome: 'aLaterOutcome' })).toEqual([['reason', 'link invalid']])
    expect(pairs({ code: 'sourceRefusedFile', httpStatus: 503, outcome: 'searchedLater' })).toEqual([
      ['reason', 'source refused file'], ['http status', '503'], ['grab', 'searched again later'],
    ])
  })
  test('a volume of a later server is left out; a name and a size are drawn as they came', () => {
    expect(pairs({ code: 'noRoom', volume: 'a later volume', needed: '80.0 GB', free: 'x Y' })).toEqual([['reason', 'no room'], ['needed', '80.0 GB'], ['free', 'x Y']])
    expect(pairs({ code: 'sourceLimitReached', source: 'SOURCE a', limit: 0 })).toEqual([['reason', 'source limit reached'], ['source', 'SOURCE a'], ['limit', '0']])
  })
  test('a search that took nothing shows how many releases it found, 0 as 0, and none where the server did not send it', () => {
    expect(pairs({ code: 'nothingUsable', releasesFound: 4 })).toEqual([['reason', 'nothing usable'], ['releases found', '4']])
    expect(pairs({ code: 'nothingUsable', releasesFound: 0 })).toEqual([['reason', 'nothing usable'], ['releases found', '0']])
    expect(pairs({ code: 'nothingUsable', releasesFound: 1503 })).toEqual([['reason', 'nothing usable'], ['releases found', formatCount(1503)]])
    expect(pairs({ code: 'nothingUsable' })).toEqual([['reason', 'nothing usable']])
    // the column of a tracked title has the count already
    expect(pairs({ code: 'nothingUsable', releasesFound: 4 }, [], ['releasesFound'])).toEqual([['reason', 'nothing usable']])
  })
  test('the storage check names the place it measured, one term of the list; a place of a later server is left out', () => {
    expect(pairs({ code: 'belowReserve', volume: 'library', free: '40.0 GB', reserve: '100.0 GB' })).toEqual([
      ['reason', 'below reserve'], ['volume', 'library'], ['free', '40.0 GB'], ['reserve', '100.0 GB'],
    ])
    expect(pairs({ code: 'noRoom', volume: 'clientFolder', needed: '80.0 GB', free: '70.0 GB' })).toEqual([
      ['reason', 'no room'], ['volume', 'acquire folder'], ['needed', '80.0 GB'], ['free', '70.0 GB'],
    ])
    expect(pairs({ code: 'volumeUnreadable', volume: 'clientFolder', text: 'input/output error' })).toEqual([
      ['reason', 'volume unreadable'], ['volume', 'acquire folder'], ['reason text', 'input/output error'],
    ])
    expect(pairs({ code: 'belowReserve', volume: 'a later place', free: '40.0 GB', reserve: '100.0 GB' })).toEqual([
      ['reason', 'below reserve'], ['free', '40.0 GB'], ['reserve', '100.0 GB'],
    ])
  })
  test('a source that backs off shows the fact `until` once: the moment where the server sent it, else the time of day', () => {
    const at = '2026-12-20T14:30:00Z'
    expect(causeFacts({ code: 'sourceBackingOff', until: '14:30 UTC', untilAt: at }, reason)).toEqual([
      { id: 'reason', name: 'reason', value: 'source backing off' }, { id: 'until', name: 'until', value: at, date: at, time: true },
    ])
    expect(causeFacts({ code: 'sourceBackingOff', until: '14:30 UTC' }, reason)).toEqual([
      { id: 'reason', name: 'reason', value: 'source backing off' }, { id: 'until', name: 'until', value: '14:30 UTC' },
    ])
    expect(causeFacts({ code: 'sourceBackingOff', untilAt: at }, reason)?.filter((f) => f.name === 'until')).toEqual([{ id: 'until', name: 'until', value: at, date: at, time: true }])
    expect(causeFacts({ code: 'sourceBackingOff', until: '14:30 UTC', untilAt: at, outcome: 'searchedLater' }, reason)?.map((f) => f.name)).toEqual(['reason', 'until', 'grab'])
    // a moment of a code that does not show `until` is not drawn
    expect(pairs({ code: 'fetchFailed', untilAt: at })).toEqual([['reason', 'fetch failed']])
  })
  test('a fetch that ran out of time is the term of the grab’s timed out; a named client that cannot take the grab has a term and its values', () => {
    expect(pairs({ code: 'timedOut', outcome: 'searchedLater' })).toEqual([['reason', 'timed out'], ['grab', 'searched again later']])
    expect(pairs({ code: 'clientDisabled', client: 'client-1' })).toEqual([['reason', 'client disabled'], ['client', 'client-1']])
    expect(pairs({ code: 'clientNotHandling', client: 'client-1', protocol: 'torrent' })).toEqual([
      ['reason', 'client not handling'], ['client', 'client-1'], ['protocol', 'torrent'],
    ])
    // a name is drawn as it came, and a value the code does not show is left out
    expect(pairs({ code: 'clientDisabled', client: 'Client ONE', protocol: 'torrent', text: 'x' })).toEqual([['reason', 'client disabled'], ['client', 'Client ONE']])
    expect(pairs({ code: 'clientNotHandling', client: 'client-1', protocol: 'torrent', outcome: 'releaseBlocked' })).toEqual([
      ['reason', 'client not handling'], ['client', 'client-1'], ['protocol', 'torrent'], ['grab', 'release blocked'],
    ])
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

const missingRow = (more: Partial<MissingRow> = {}): MissingRow => ({
  targetId: 't1', titleId: 'series:1', title: 'Example Show', kind: 'series', season: 1, episode: 2, airDate: '2020-01-01T00:00:00Z', state: 'wanted', detail: '',
  searchOutcome: '', searchDetail: '', lastSearchAt: null, searchFailures: 0, backoffUntil: null, grabQueued: false, searchable: true, ...more,
})

describe('why a grab was not made, in each place that draws a cause', () => {
  const SENTENCE = 'not grabbed for now: the source answered HTTP 503 for the release file; searched again later'
  const cause = { code: 'sourceRefusedFile', httpStatus: 503, outcome: 'searchedLater' }
  const facts = [['reason', 'source refused file'], ['http status', '503'], ['grab', 'searched again later']]
  test('the missing view: the term and each value, never the sentence', () => {
    const items = missingItems(missingRow({ detail: SENTENCE, cause }))
    expect(items.map((i) => [i.name, i.value])).toEqual(facts)
    expect(items.map((i) => i.value)).not.toContain(SENTENCE)
  })
  test('a title’s page: the term and each value, never the sentence', () => {
    const items = detailItems(target({ detail: SENTENCE, cause }))
    expect(items.map((i) => [i.name, i.value])).toEqual(facts)
  })
  test('a request’s row: the term and each value, never the sentence', () => {
    const w = want({ status: 'waiting', progress: movie({ state: 'waiting', detail: SENTENCE, cause }) })
    expect(named(w).slice(0, 3)).toEqual([['note', 'note', 'source refused file'], ['httpStatus', 'http status', '503'], ['outcome', 'grab', 'searched again later']])
    expect(named(w).map((f) => f[2])).not.toContain(SENTENCE)
  })
  test('the other outcome, and the text only an admin gets', () => {
    const blocked = { code: 'linkRefused', outcome: 'releaseBlocked', text: 'the address is not allowed' }
    expect(missingItems(missingRow({ detail: 's', cause: blocked })).map((i) => [i.name, i.value])).toEqual([
      ['reason', 'link refused'], ['reason text', 'the address is not allowed'], ['grab', 'release blocked'],
    ])
    const noText = { code: 'linkRefused', outcome: 'releaseBlocked' }
    expect(missingItems(missingRow({ detail: 's', cause: noText })).map((i) => i.name)).toEqual(['reason', 'grab'])
  })
  test('a back-off with its moment: the fact `until` is that moment, drawn as a date, in each place', () => {
    const at = '2026-12-20T14:30:00Z'
    const backOff = { code: 'sourceBackingOff', until: '14:30 UTC', untilAt: at, outcome: 'searchedLater' }
    const items = [{ name: 'reason', value: 'source backing off' }, { name: 'until', value: at, date: at }, { name: 'grab', value: 'searched again later' }]
    expect(missingItems(missingRow({ detail: 's', cause: backOff }))).toEqual(items)
    expect(detailItems(target({ detail: 's', cause: backOff }))).toEqual(items)
    const w = want({ status: 'waiting', progress: movie({ state: 'waiting', detail: 's', cause: backOff }) })
    expect(requestFacts(w, true).filter((f) => f.name === 'until')).toEqual([{ id: 'until', name: 'until', value: at, date: at, time: true }])
    // without the moment (an older server): the time of day, as before
    const old = { code: 'sourceBackingOff', until: '14:30 UTC', outcome: 'searchedLater' }
    expect(missingItems(missingRow({ detail: 's', cause: old })).filter((i) => i.name === 'until')).toEqual([{ name: 'until', value: '14:30 UTC' }])
  })
  test('acquire’s own text of a grab not made is facts in each place; a non-admin’s answer has no text', () => {
    const SENT = 'not grabbed: gateway add 502: the client rejected the source; that release is blocked for it'
    const refused = { code: 'clientRefusedRelease', outcome: 'releaseBlocked', httpStatus: 502, text: 'the client rejected the source' }
    const { text: _text, ...noText } = refused
    const admin = [['reason', 'client refused release'], ['http status', '502'], ['reason text', 'the client rejected the source'], ['grab', 'release blocked']]
    const other = [['reason', 'client refused release'], ['http status', '502'], ['grab', 'release blocked']]
    for (const [cause, facts] of [[refused, admin], [noText, other]] as const) {
      expect(missingItems(missingRow({ detail: SENT, cause })).map((i) => [i.name, i.value])).toEqual(facts)
      expect(detailItems(target({ detail: SENT, cause })).map((i) => [i.name, i.value])).toEqual(facts)
      const w = want({ status: 'waiting', progress: movie({ state: 'waiting', detail: SENT, cause }) })
      expect(named(w).map((f) => f[2])).not.toContain(SENT)
      expect(named(w).slice(0, 2)).toEqual([['note', 'note', 'client refused release'], ['httpStatus', 'http status', '502']])
    }
  })
  test('a code the list does not know keeps showing the sentence in each place', () => {
    const unknown = { code: 'aCodeOfALaterVersion', outcome: 'searchedLater' }
    expect(missingItems(missingRow({ detail: SENTENCE, cause: unknown })).map((i) => [i.name, i.value])).toEqual([['reason', SENTENCE]])
    expect(detailItems(target({ detail: SENTENCE, cause: unknown })).map((i) => [i.name, i.value])).toEqual([['reason', SENTENCE]])
    expect(named(want({ progress: movie({ state: 'failed', detail: SENTENCE, cause: unknown }) }))[0]).toEqual(['reason', 'reason', SENTENCE])
  })
  test('the term a row says already is not said twice, the grab still is', () => {
    const w = want({ status: 'awaiting', progress: movie({ state: 'waiting', detail: 's', cause: { code: 'awaitsApproval', outcome: 'releaseBlocked' } }) })
    const facts = named(w)
    expect(facts.map((f) => f[0])).not.toContain('note')
    expect(facts).toContainEqual(['outcome', 'grab', 'release blocked'])
  })
})
