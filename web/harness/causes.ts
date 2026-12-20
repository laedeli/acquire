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
  { name: 'nothing-usable', state: 'wanted', detail: 'searched: no releases found for Invented Show S01E02', cause: { code: 'nothingUsable' }, tracked: 'missing' },
  { name: 'started-again', state: 'downloaded', detail: 'downloaded; started again by an admin', cause: { code: 'startedAgain' }, tracked: 'onTheWay' },
  { name: 'text-only', state: 'failed', detail: 'not grabbed for now: the gateway is down; searched again later', tracked: 'failed' },
  { name: 'unknown-code', state: 'failed', detail: 'a sentence a newer server wrote', cause: { code: 'aCodeFromANewerServer' }, tracked: 'failed' },
]

const without = (on: boolean, c?: TargetCause) => (on ? c : undefined)

/** The samples as rows of the missing view; `cause` only when the harness sends causes. */
export function causeRows(causes: boolean): MissingRow[] {
  return CAUSE_SAMPLES.map((s, i) => ({
    targetId: `cause-${s.name}`, titleId: `series:cause-${i}`, title: `Cause sample ${s.name}`, kind: 'series', season: 1, episode: i + 1,
    airDate: '2020-01-01T00:00:00Z', state: s.state, detail: s.detail, searchOutcome: '', searchDetail: '', lastSearchAt: null,
    searchFailures: 0, backoffUntil: null, grabQueued: false, searchable: true, cause: without(causes, s.cause),
  }))
}

/** The samples as targets of one tracked title (series:cause); the first sample is the first episode. */
export const CAUSE_TITLE = 'series:cause'
export function causeTargets(base: TrackedTarget[], causes: boolean): TrackedTarget[] {
  return CAUSE_SAMPLES.map((s, i) => ({ ...base[i % base.length], status: s.tracked, detail: s.detail, cause: without(causes, s.cause) }))
}

/** The samples as requests (movies): id request-90 and on. */
export function causeRequests(causes: boolean, make: (i: number, s: CauseSample, cause?: TargetCause) => Wanted): Wanted[] {
  return CAUSE_SAMPLES.map((s, i) => make(90 + i, s, without(causes, s.cause)))
}
