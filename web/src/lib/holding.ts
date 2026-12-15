// What acquire holds of a title or of one of its seasons, as one status of the fixed list (words.holdingStatusWords).
// It is the library's status of a title (words.titleStatusWords; the server's rule is LibraryStatus), checked in the
// library's order, so a title reads the same in the library and on its page: not monitored, not read, unknown, failed,
// missing, on the way, upcoming; else complete. A movie has one more term, packaging, the requests list's own.
// Written without React so a test can run it. The tones and the drawing are in views/Title.tsx.
import type { PageSeason, TitlePage, TitlePart, TitleState } from './api'
import type { holdingStatusWords } from './words'

export type HoldingStatus = keyof typeof holdingStatusWords
/** A status the box and the table draw as a status cell: all but "can't be read", which is a banner. */
export type ShownStatus = Exclude<HoldingStatus, 'cantRead'>

/**
 * The status of a series, or of a season of it, by the title's state and the targets of the part: not monitored; no
 * targets (not read); holdings not known, or held for an admin's approval (unknown); then failed, missing, on the way,
 * upcoming; else complete.
 */
export function partHolding(x: TitlePart, a: Pick<TitleState, 'monitored' | 'holdingsKnown' | 'heldForApproval'>): ShownStatus {
  if (!a.monitored) return 'notMonitored'
  if (x.episodes === 0) return 'notRead'
  if (!a.holdingsKnown || a.heldForApproval) return 'unknown'
  if (x.failed > 0) return 'failed'
  if (x.missing > 0) return 'missing'
  if (x.onTheWay > 0) return 'onTheWay'
  if (x.unaired > 0) return 'upcoming'
  return 'complete'
}

/**
 * What acquire holds of a title: it cannot be read; it does not track it (the library may hold one of the name); or
 * it tracks it, and the series' targets, or the movie's, say the rest in the order of partHolding. A movie held but not
 * playable is packaging; its state decides on the way and failed. A tracked, monitored movie of known holdings that is
 * none of these is complete, as the library says it (the server counts nothing against it).
 */
export function holdingOf(p: TitlePage): HoldingStatus {
  const a = p.acquire
  if (a.error) return 'cantRead'
  if (!a.tracked) return p.inLibrary ? 'inLibrary' : 'notTracked'
  if (p.mediaType === 'series') return partHolding(a, a)
  const m = a.movie
  if (!a.monitored) return 'notMonitored'
  if (!m || a.episodes === 0) return 'notRead'
  if (!a.holdingsKnown || a.heldForApproval) return 'unknown'
  if (m.state === 'held') return m.playable ? 'complete' : 'packaging'
  if (m.state === 'failed' || a.failed > 0) return 'failed'
  if (a.missing > 0) return 'missing'
  if (m.state === 'grabbed' || m.state === 'downloaded' || m.state === 'waiting' || a.onTheWay > 0) return 'onTheWay'
  if (a.unaired > 0) return 'upcoming'
  return 'complete'
}

/**
 * The status of a season of a series on a title's page: the specials are not tracked; else the series' own check on the
 * season's targets (a season acquire has none of, while it tracks the series, is not read). A title acquire does not
 * track has no status to give.
 */
export function seasonHolding(s: PageSeason, a: TitleState | null): ShownStatus | null {
  if (!a) return null
  if (s.special) return 'notTracked'
  if (!a.monitored) return 'notMonitored'
  if (!s.acquire) return 'notRead'
  return partHolding(s.acquire, a)
}
