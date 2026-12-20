// What a target's cause says as facts: the term of its code, then each value the server sent with it, each a fact of its
// own. The one function of the missing view, a title page's targets and a request's movie. Nothing here is a sentence.
import { formatCount } from '@nalet/design-system'
import type { TargetCause } from './api'
import { targetCauseFactWords as F, targetCauseWords } from './words'

/** One fact of a cause: its id, its name and its value as text. */
export type CauseFact = { id: string; name: string; value: string }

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
  nothingUsable: [],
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
  text: F.reasonText,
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
  const values = [...VALUES[cause.code as keyof typeof targetCauseWords], 'failures' as const]
  for (const key of values) {
    if (shown.includes(key)) continue
    const v = cause[key]
    if (v === undefined || v === null || v === '') continue
    items.push({ id: key === 'text' ? 'reasonText' : key, name: NAMES[key], value: typeof v === 'number' ? formatCount(v) : v })
  }
  return items
}
