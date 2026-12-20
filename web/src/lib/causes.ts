// What a target's cause says as facts: the term of its code, then each value the server sent with it, each a fact of its
// own. The one function of the missing view, a title page's targets and a request's movie. Nothing here is a sentence.
import { formatCount } from '@nalet/design-system'
import type { TargetCause } from './api'
import { causeVolumeWords, grabOutcomeWords, targetCauseFactWords as F, targetCauseWords } from './words'

/** One fact of a cause: its id, its name and its value as text; a moment the server sent is also its `date`, drawn with its time of day. */
export type CauseFact = { id: string; name: string; value: string; date?: string; time?: true }

/** The term of a cause's code; null for a code the list has no term for (and for no cause). */
export function causeTerm(cause: TargetCause | null | undefined): string | null {
  return cause && Object.hasOwn(targetCauseWords, cause.code) ? targetCauseWords[cause.code as keyof typeof targetCauseWords] : null
}

/** The values each code shows beside its term, in their order. */
const VALUES: Record<keyof typeof targetCauseWords, readonly (keyof Omit<TargetCause, 'code'>)[]> = {
  queued: [],
  waitingForSlot: ['downloads', 'downloadLimit'],
  slotsUnknown: ['text'],
  grabbed: ['client', 'source'],
  answerLost: ['text'],
  searchFailed: ['text'],
  nothingUsable: ['releasesFound'],
  releasesTooEarly: ['releasesFound', 'tooEarly'],
  startedAgain: [],
  importWaits: ['client'],
  handingOver: [],
  copying: [],
  recordsUnreadable: ['text'],
  folderMissing: [],
  copyFailed: ['text'],
  handOverFailed: ['text'],
  copyStopped: ['tries', 'text'],
  handOverStopped: ['tries', 'text'],
  catalogNotReady: ['text'],
  fileRefused: ['file', 'text'],
  tooManyEpisodes: ['episodesCovered', 'episodesAllowed'],
  noMatchingFile: [],
  noVideoFile: [],
  downloadCancelled: [],
  downloadLost: [],
  downloadFailed: ['text'],
  packaging: [],
  inLibrary: [],
  notInPack: ['release'],
  fileNotTakenIn: ['file', 'text'],
  linkRefused: ['text'],
  linkInvalid: [],
  sourceRefusedFile: ['httpStatus'],
  fileTooLarge: ['sizeLimit'],
  awaitsApproval: [],
  notMonitored: [],
  overRuleLimit: [],
  noTarget: [],
  namesNoEpisode: ['release'],
  wrongEpisode: ['release'],
  noTrackedEpisode: ['release'],
  volumeUnreadable: ['volume', 'text'],
  noRoom: ['volume', 'needed', 'free'],
  belowReserve: ['volume', 'free', 'reserve'],
  noClient: ['protocol', 'client'],
  sourceLimitReached: ['source', 'limit'],
  sourceRemoved: [],
  timedOut: [],
  fetchFailed: ['text'],
  sourceBackingOff: ['until'],
  sourceCannotRun: ['text'],
  releaseUnreadable: ['text'],
  notReleaseFile: ['protocol'],
  clientRefusedRelease: ['httpStatus', 'text'],
  gatewayFailing: ['httpStatus', 'text'],
  gatewayRefused: ['httpStatus', 'text'],
  gatewayBusy: [],
  gatewayUnreachable: ['text'],
  gatewayNotConfigured: [],
  grabFailed: ['text'],
  clientDisabled: ['client'],
  clientNotHandling: ['client', 'protocol'],
}

const NAMES: Record<keyof Omit<TargetCause, 'code'>, string> = {
  downloads: F.downloads,
  downloadLimit: F.downloadLimit,
  client: F.client,
  source: F.source,
  releasesFound: F.releasesFound,
  tooEarly: F.tooEarly,
  tries: F.tries,
  file: F.file,
  episodesCovered: F.episodesCovered,
  episodesAllowed: F.episodesAllowed,
  release: F.release,
  failures: F.failures,
  outcome: F.grab,
  httpStatus: F.httpStatus,
  until: F.until,
  untilAt: F.until,
  sizeLimit: F.sizeLimit,
  volume: F.volume,
  needed: F.needed,
  free: F.free,
  reserve: F.reserve,
  protocol: F.protocol,
  limit: F.limit,
  text: F.reasonText,
}

/** A value as the place says it: a count as a count, a number that is no count (a status) in digits as it was sent, a code of a fixed list as its term (null for one the list does not have), data as it is. */
function valueText(key: keyof Omit<TargetCause, 'code'>, v: string | number): string | null {
  if (typeof v === 'number') return key === 'httpStatus' ? String(v) : formatCount(v)
  if (key === 'outcome') return Object.hasOwn(grabOutcomeWords, v) ? grabOutcomeWords[v as keyof typeof grabOutcomeWords] : null
  if (key === 'volume') return Object.hasOwn(causeVolumeWords, v) ? causeVolumeWords[v as keyof typeof causeVolumeWords] : null
  return v
}

/**
 * The facts of a cause the list has a term for; null for any other (no cause, a code the list does not know): the
 * place shows the server's sentence then, as it did before. `reason` names the term's fact in the place (the place's
 * own name for it), `status` the words the row says already (its status, its grab): a term one of them says is not
 * said twice, and its values still are. `shown` are the values the place shows already as a fact of its own.
 */
export function causeFacts(
  cause: TargetCause | null | undefined,
  reason: { id: string; name: string },
  status: readonly (string | null | undefined)[] = [],
  shown: readonly (keyof Omit<TargetCause, 'code'>)[] = [],
): CauseFact[] | null {
  const term = causeTerm(cause)
  if (!cause || term === null) return null
  const items: CauseFact[] = []
  if (!status.includes(term)) items.push({ id: reason.id, name: reason.name, value: term })
  const values = [...VALUES[cause.code as keyof typeof targetCauseWords], 'outcome' as const, 'failures' as const]
  for (const key of values) {
    if (shown.includes(key)) continue
    // one fact `until`: the moment where the server sent it, else the time of day
    if (key === 'until' && cause.untilAt) {
      items.push({ id: key, name: NAMES[key], value: cause.untilAt, date: cause.untilAt, time: true })
      continue
    }
    const v = cause[key]
    if (v === undefined || v === null || v === '') continue
    const value = valueText(key, v)
    if (value !== null) items.push({ id: key === 'text' ? 'reasonText' : key, name: NAMES[key], value })
  }
  return items
}
