// Why a target is as it is, as the server sends it from stage 3 on: the sentence it has stored (`detail`) and, where it
// knows the sentence, a code with its values (`cause`). One sample for each shape the console draws; `?causes=off` sends
// the same rows without the `cause`, as the server did before (the picture to compare).
import type { MissingRow, TargetCause, TargetStatus, TrackedTarget, Wanted } from '../src/lib/api'

export interface CauseSample {
  /** The name of the sample in the pictures and in after-facts.txt. */
  name: string
  /** The row's own state in the missing view and the request's movie state. */
  state: 'wanted' | 'grabbed' | 'downloaded' | 'waiting' | 'failed'
  /** The sentence the server stores. */
  detail: string
  cause?: TargetCause
  /** The tracked title's status of the target. */
  tracked: TargetStatus
  /** Whether the sample is also a request (a movie of the requests view); true unless it says false. */
  request?: boolean
}

const tail = '; the download stays in its client, the release blocked for it'

export const CAUSE_SAMPLES: CauseSample[] = [
  { name: 'queued', state: 'wanted', detail: 'queued for a search and grab', cause: { code: 'queued' }, tracked: 'missing' },
  {
    name: 'waiting-for-slot', state: 'waiting', detail: 'queued: refusing grab: 3 download(s) already in flight (cap 3)',
    cause: { code: 'waitingForSlot', downloads: 3, downloadLimit: 3 }, tracked: 'missing',
  },
  {
    name: 'grabbed', state: 'grabbed', detail: 'grabbed NZB S01E02 from source-a via client-1',
    cause: { code: 'grabbed', client: 'client-1', source: 'source-a' }, tracked: 'onTheWay',
  },
  { name: 'search-failed', state: 'failed', detail: 'search failed: no source answered', cause: { code: 'searchFailed', text: 'no source answered' }, tracked: 'failed' },
  {
    name: 'releases-too-early', state: 'wanted',
    detail: 'searched: 3 release(s) found for Invented Show S01E02, 3 of them published before it aired — most likely fakes, not taken on their own; pick one under pick a release if you are sure',
    cause: { code: 'releasesTooEarly', releasesFound: 3, tooEarly: 3 }, tracked: 'missing',
  },
  {
    name: 'copy-stopped', state: 'failed',
    detail: 'downloaded, not in the library: copying into the library failed 5 times, so acquire stopped trying; start it again once that is fixed (no space left)',
    cause: { code: 'copyStopped', tries: 5, text: 'no space left' }, tracked: 'failed',
  },
  {
    name: 'file-refused', state: 'failed', detail: `the catalog refused Invented.S01E02.mkv: not a video${tail}`,
    cause: { code: 'fileRefused', file: 'Invented.S01E02.mkv', text: 'not a video' }, tracked: 'failed',
  },
  { name: 'packaging', state: 'downloaded', detail: 'in the library as item it-1; pipeline running', cause: { code: 'packaging' }, tracked: 'onTheWay' },
  {
    name: 'packaging-not-taken-over', request: false, state: 'downloaded',
    detail: 'in the library as item it-1; pipeline running; not taken over: the title keeps the name a person gave it',
    cause: { code: 'packaging', text: 'the title keeps the name a person gave it' }, tracked: 'onTheWay',
  },
  {
    name: 'file-refused-not-checked', request: false, state: 'failed',
    detail: `the catalog refused Invented.S01E03.mkv, the library's file not checked: held as another item${tail}`,
    cause: { code: 'fileRefused', file: 'Invented.S01E03.mkv', libraryFile: 'notChecked', text: 'held as another item' }, tracked: 'failed',
  },
  { name: 'nothing-usable', state: 'wanted', detail: 'searched: no releases found for Invented Show S01E02', cause: { code: 'nothingUsable' }, tracked: 'missing' },
  { name: 'started-again', state: 'downloaded', detail: 'downloaded; started again by an admin', cause: { code: 'startedAgain' }, tracked: 'onTheWay' },
  { name: 'text-only', state: 'failed', detail: 'the download client answered with a text no rule knows', tracked: 'failed' },
  { name: 'unknown-code', state: 'failed', detail: 'a sentence a newer server wrote', cause: { code: 'aCodeFromANewerServer' }, tracked: 'failed' },

  // a grab that was not made: the reason's own code; the sentence around it adds `outcome` (searched again later, release blocked, neither)
  {
    name: 'grab-link-refused', state: 'wanted', detail: 'not grabbed: release link refused: the address is not allowed; that release is blocked for it',
    cause: { code: 'linkRefused', outcome: 'releaseBlocked', text: 'the address is not allowed' }, tracked: 'missing',
  },
  {
    name: 'grab-source-refused-file', state: 'wanted', detail: 'not grabbed for now: the source answered HTTP 503 for the release file; searched again later',
    cause: { code: 'sourceRefusedFile', outcome: 'searchedLater', httpStatus: 503 }, tracked: 'missing',
  },
  {
    name: 'grab-file-too-large', state: 'wanted', detail: 'not grabbed: the an NZB is larger than 50 MiB; that release is blocked for it',
    cause: { code: 'fileTooLarge', outcome: 'releaseBlocked', sizeLimit: '50 MiB' }, tracked: 'missing',
  },
  {
    name: 'grab-awaits-approval', state: 'wanted', detail: "not grabbed: its request awaits an admin's approval: approve it in the requests view first",
    cause: { code: 'awaitsApproval' }, tracked: 'missing',
  },
  {
    name: 'grab-wrong-episode', state: 'wanted', detail: 'not grabbed: Example.Show.S02E05.1080p-GRP does not hold S01E02',
    cause: { code: 'wrongEpisode', release: 'Example.Show.S02E05.1080p-GRP' }, tracked: 'missing',
  },
  {
    name: 'grab-no-room', state: 'wanted',
    detail: 'not grabbed: waiting for room: this NZB needs 60.0 GB on the downloads volume (twice its 20.0 GB, for the archive and its unpacking, and the 20.0 GB reserve) and 31.0 GB is free',
    cause: { code: 'noRoom', volume: 'downloads', needed: '60.0 GB', free: '31.0 GB' }, tracked: 'missing',
  },
  {
    name: 'grab-below-reserve', state: 'wanted', detail: 'not grabbed: refusing grab: 40.0 GB free is below the 100.0 GB floor',
    cause: { code: 'belowReserve', free: '40.0 GB', reserve: '100.0 GB' }, tracked: 'missing',
  },
  {
    name: 'grab-not-monitored', state: 'wanted', detail: 'not grabbed: acquire no longer watches it: nothing of it is grabbed on its own',
    cause: { code: 'notMonitored' }, tracked: 'missing',
  },
  {
    name: 'grab-volume-unreadable', state: 'wanted', detail: 'not grabbed: refusing grab: the downloads volume: statfs /downloads: input/output error',
    cause: { code: 'volumeUnreadable', volume: 'downloads', text: 'statfs /downloads: input/output error' }, tracked: 'missing',
  },
  {
    name: 'grab-no-client', state: 'wanted', detail: 'not grabbed: no download client handles usenet — add one under download clients',
    cause: { code: 'noClient', protocol: 'usenet' }, tracked: 'missing',
  },
  {
    name: 'grab-source-limit', state: 'wanted', detail: 'not grabbed: Source A has used its 25 release downloads for today: daily release download limit reached',
    cause: { code: 'sourceLimitReached', source: 'Source A', limit: 25 }, tracked: 'missing',
  },
  {
    name: 'grab-waiting-for-slot', state: 'wanted', detail: 'not grabbed: refusing grab: 3 download(s) already in flight (cap 3)',
    cause: { code: 'waitingForSlot', downloads: 3, downloadLimit: 3 }, tracked: 'missing',
  },
  {
    name: 'grab-failed', state: 'wanted', detail: 'not grabbed for now: the client answered with a text no rule knows; searched again later',
    cause: { code: 'grabFailed', outcome: 'searchedLater', text: 'the client answered with a text no rule knows' }, tracked: 'missing',
  },

  // acquire's own texts of a grab that was not made: the state they say, with the other system's words as the text; rows of
  // the missing view and of the title's page, not requests (as requests they would make the list longer than the table draws)
  {
    name: 'grab-fetch-failed', request: false, state: 'wanted', detail: 'not grabbed for now: fetching the release: the source did not answer; searched again later',
    cause: { code: 'fetchFailed', outcome: 'searchedLater', text: 'the source did not answer' }, tracked: 'missing',
  },
  {
    name: 'grab-source-backing-off', request: false, state: 'wanted', detail: 'not grabbed for now: fetching the release: the source is backing off until 14:30 UTC; searched again later',
    cause: { code: 'sourceBackingOff', outcome: 'searchedLater', until: '14:30 UTC' }, tracked: 'missing',
  },
  {
    name: 'grab-source-cannot-run', request: false, state: 'wanted', detail: 'not grabbed for now: fetching the release: cannot run here: needs a browser; searched again later',
    cause: { code: 'sourceCannotRun', outcome: 'searchedLater', text: 'needs a browser' }, tracked: 'missing',
  },
  {
    name: 'grab-release-unreadable', request: false, state: 'wanted', detail: 'not grabbed for now: reading the release: unexpected EOF; searched again later',
    cause: { code: 'releaseUnreadable', outcome: 'searchedLater', text: 'unexpected EOF' }, tracked: 'missing',
  },
  {
    name: 'grab-file-invalid', request: false, state: 'wanted', detail: 'not grabbed for now: the release link did not return an NZB; searched again later',
    cause: { code: 'notReleaseFile', outcome: 'searchedLater', protocol: 'usenet' }, tracked: 'missing',
  },
  {
    name: 'grab-release-refused', request: false, state: 'wanted', detail: 'not grabbed: gateway add 502: the client rejected the source; that release is blocked for it',
    cause: { code: 'clientRefusedRelease', outcome: 'releaseBlocked', httpStatus: 502, text: 'the client rejected the source' }, tracked: 'missing',
  },
  {
    name: 'grab-gateway-failing', request: false, state: 'wanted', detail: 'not grabbed for now: gateway add 503: the client is down; searched again later',
    cause: { code: 'gatewayFailing', outcome: 'searchedLater', httpStatus: 503, text: 'the client is down' }, tracked: 'missing',
  },
  {
    name: 'grab-gateway-refused', request: false, state: 'wanted', detail: 'not grabbed: gateway add 400: malformed add',
    cause: { code: 'gatewayRefused', httpStatus: 400, text: 'malformed add' }, tracked: 'missing',
  },
  {
    name: 'grab-gateway-busy', request: false, state: 'wanted', detail: 'not grabbed for now: the download gateway is busy with other large adds (retry after 30s); searched again later',
    cause: { code: 'gatewayBusy', outcome: 'searchedLater' }, tracked: 'missing',
  },
  {
    name: 'grab-gateway-unreachable', request: false, state: 'wanted', detail: 'not grabbed for now: the download gateway cannot be reached: connection refused; searched again later',
    cause: { code: 'gatewayUnreachable', outcome: 'searchedLater', text: 'connection refused' }, tracked: 'missing',
  },
  {
    name: 'grab-gateway-not-configured', request: false, state: 'wanted', detail: 'not grabbed: download gateway not configured',
    cause: { code: 'gatewayNotConfigured' }, tracked: 'missing',
  },
  {
    name: 'grab-timed-out', request: false, state: 'wanted', detail: 'not grabbed for now: context canceled; searched again later',
    cause: { code: 'timedOut', outcome: 'searchedLater' }, tracked: 'missing',
  },
]

/** What the server sends: the other system's text for an admin alone (TargetCause.WithoutText). */
const without = (on: boolean, admin: boolean, c?: TargetCause) => {
  if (!on || !c) return undefined
  if (admin || c.text === undefined) return c
  const { text: _text, ...rest } = c
  return rest
}

/** The samples as rows of the missing view; `cause` only when the harness sends causes. */
export function causeRows(causes: boolean, admin = true): MissingRow[] {
  return CAUSE_SAMPLES.map((s, i) => ({
    targetId: `cause-${s.name}`, titleId: `series:cause-${i}`, title: `Cause sample ${s.name}`, kind: 'series', season: 1, episode: i + 1,
    airDate: '2020-01-01T00:00:00Z', state: s.state, detail: s.detail, searchOutcome: '', searchDetail: '', lastSearchAt: null,
    searchFailures: 0, backoffUntil: null, grabQueued: false, searchable: true, cause: without(causes, admin, s.cause),
  }))
}

/** The samples as targets of one tracked title (series:cause); the first sample is the first episode. */
export const CAUSE_TITLE = 'series:cause'
export function causeTargets(base: TrackedTarget[], causes: boolean, admin = true): TrackedTarget[] {
  return CAUSE_SAMPLES.map((s, i) => ({ ...base[i % base.length], status: s.tracked, detail: s.detail, cause: without(causes, admin, s.cause) }))
}

/**
 * Requests that follow no title, whose file was not taken in: the sentence for an admin, its plain words for anyone else
 * (store.PlainLine), and the cause.
 */
const UNTITLED: { name: string; detail: string; plain: string; cause: TargetCause }[] = [
  {
    name: 'refused', plain: 'file refused',
    detail: "the catalog refused Invented.Film.2020.mkv, the library's file is the same: held as another item",
    cause: { code: 'fileRefused', file: 'Invented.Film.2020.mkv', libraryFile: 'same', text: 'held as another item' },
  },
  {
    name: 'name taken', plain: 'file name taken', detail: 'another file lies in the arrivals where Invented.Film.2021.mkv goes',
    cause: { code: 'fileNameTaken', file: 'Invented.Film.2021.mkv' },
  },
]
export function untitledRequests(causes: boolean, make: (i: number, name: string, detail: string, cause?: TargetCause) => Wanted, admin = true): Wanted[] {
  return UNTITLED.map((s, i) => make(85 + i, `Untitled sample ${s.name}`, admin ? s.detail : s.plain, without(causes, admin, s.cause)))
}

/** The samples as requests (movies): id request-90 and on. */
export function causeRequests(causes: boolean, make: (i: number, s: CauseSample, cause?: TargetCause) => Wanted, admin = true): Wanted[] {
  return CAUSE_SAMPLES.filter((s) => s.request !== false).map((s, i) => make(90 + i, s, without(causes, admin, s.cause)))
}
