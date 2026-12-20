// What the settings view says of how far TVmaze's air times are, and of the subtitle source and its account, as names
// and values; and where each section's long explanation is. The view draws these; nothing here is a sentence.
import { formatCount } from '@nalet/design-system'
import type { AirTimesStatus, SubtitleOverview } from './api'
import { subtitleSourceWords, words } from './words'

import type { Fact } from './requests'
export type { Fact }

/** What the server says of where the docs are (`docsUrl`) and which commit runs (`commit`). */
export type DocsSource = { docsUrl?: string; commit?: string }

/**
 * The part of the docs a section's heading leads to, of the version that runs: `<docsUrl>/blob/<commit>/docs/acquire.md#<anchor>`,
 * of the default branch where the server does not know its commit. None until the server has said where the docs are:
 * the console has no address of its own.
 */
export function docsLink(anchor: string, src: DocsSource | null | undefined): string | undefined {
  const base = src?.docsUrl?.replace(/\/+$/, '')
  if (!base) return undefined
  return `${base}/blob/${src?.commit || 'main'}/docs/acquire.md#${anchor}`
}

/**
 * How far TVmaze's air times are of the series that run, as the server counts them, a count each: how many of them are
 * read, not known to TVmaze, not read yet, read again, how many episodes are held for TVmaze, how many of them after
 * TMDB moved them, and how many series that ended TVmaze did not answer for. Nothing where the air times are off.
 */
export function airTimesFacts(st: AirTimesStatus | undefined): Fact[] {
  if (!st || !st.on) return []
  const A = words.settings.airTimes
  const earlier = st.earlier ?? 0
  const out: Fact[] = [
    { id: 'read', name: A.read, value: `${formatCount(st.read)} of ${formatCount(st.running)}` },
    { id: 'unknown', name: A.unknown, value: formatCount(st.unknown) },
    { id: 'notRead', name: A.notRead, value: formatCount(Math.max(0, st.pending - earlier)) },
    { id: 'readAgain', name: A.readAgain, value: formatCount(earlier) },
    { id: 'held', name: A.held, value: formatCount(st.held) },
    { id: 'heldMoved', name: A.heldMoved, value: formatCount(st.heldMoved ?? 0) },
    { id: 'failingEnded', name: A.failingEnded, value: formatCount(st.failingEnded ?? 0) },
  ]
  if (st.pending && st.lastError) out.push({ id: 'lastError', name: A.lastError, value: st.lastError })
  return out
}

/** The subtitle source's one status: disabled, not set up, not working, signed in, or set up. */
export function subtitleSourceStatusOf(o: SubtitleOverview): keyof typeof subtitleSourceWords {
  if (!o.enabled) return 'off'
  if (!o.configured) return 'notSetUp'
  if (o.problem) return 'notWorking'
  return o.budget.account?.known ? 'signedIn' : 'setUp'
}

/**
 * The subtitle source as names and values: its name, its status, the settings it misses or why it does not work where
 * that is so, how many downloads its account allows a day and has left today, and what the automatic downloads may use.
 */
export function subtitleSourceFacts(o: SubtitleOverview | null): Fact[] {
  const S = words.settings.subtitles.facts
  if (!o) return []
  const status = subtitleSourceStatusOf(o)
  const out: Fact[] = [
    { id: 'source', name: S.source, value: o.source || S.noName },
    { id: 'status', name: S.status, value: subtitleSourceWords[status] },
  ]
  if (status === 'notSetUp' && o.missing?.length) out.push({ id: 'missing', name: S.missing, value: o.missing.map((m) => `subtitles.opensubtitles.${m}`).join(', ') })
  if (status === 'notWorking') out.push({ id: 'problem', name: S.problem, value: o.problem ?? '' })
  if (status === 'signedIn' && o.budget.account) {
    out.push({ id: 'allowed', name: S.allowed, value: formatCount(o.budget.account.allowed) }, { id: 'left', name: S.left, value: formatCount(o.budget.account.remaining) })
  }
  out.push({ id: 'daily', name: S.daily, value: formatCount(o.budget.daily) }, { id: 'used', name: S.used, value: formatCount(o.budget.used) })
  return out
}

/** Where the languages are set, as one term of two: acquire's own setting, or the platform's. */
export const languageScope = (o: SubtitleOverview): string => {
  const S = words.settings.subtitles.facts
  return o.from.scope === 'deployment' ? S.fromAcquire : S.fromPlatform
}

/**
 * The languages every title is to have: their names; where the data says where they are set, the scope as a fact
 * of its own and the setting's key, as the server sends it, as another.
 */
export function languageFacts(o: SubtitleOverview | null): Fact[] {
  const S = words.settings.subtitles.facts
  if (!o) return []
  const out: Fact[] = [{ id: 'languages', name: S.languages, value: o.languages.map((l) => l.name).join(', ') }]
  if (o.from?.setting) {
    out.push({ id: 'languagesFrom', name: S.languagesFrom, value: languageScope(o) }, { id: 'languagesSetting', name: S.languagesSetting, value: o.from.setting })
  }
  return out
}
