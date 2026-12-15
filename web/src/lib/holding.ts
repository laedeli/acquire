// What acquire holds of a title or of one of its seasons, as one status of the fixed list (words.holdingStatusWords).
// One function says it for a series and for each of its seasons, in one order of checks; a movie has its own.
// Written without React so a test can run it. The tones and the drawing are in views/Title.tsx.
import type { PageSeason, TitlePage, TitlePart } from './api'
import type { holdingStatusWords } from './words'

export type HoldingStatus = keyof typeof holdingStatusWords

/**
 * The status of a series, or of a season of it, by its targets: no episodes; every one held; some missing; some on
 * the way; else some held, or none.
 */
export function partHolding(x: TitlePart): HoldingStatus {
  if (x.episodes === 0) return 'noEpisodes'
  if (x.held === x.episodes) return 'complete'
  if (x.missing > 0) return 'missing'
  if (x.onTheWay > 0) return 'onTheWay'
  return x.held > 0 ? 'partlyHeld' : 'noneHeld'
}

/**
 * What acquire holds of a title: it cannot be read; it does not track it (the library may hold one of the name); or
 * it tracks it, and the movie's target, or the series' targets, say the rest. A title held for an admin's approval
 * says so in the box's `approval` fact and the request's status, not in this one.
 */
export function holdingOf(p: TitlePage): HoldingStatus {
  const a = p.acquire
  if (a.error) return 'cantRead'
  if (!a.tracked) return p.inLibrary ? 'inLibrary' : 'notTracked'
  if (p.mediaType === 'series') return partHolding(a)
  const m = a.movie
  if (!m) return 'notRead'
  if (m.state === 'held') return m.playable ? 'complete' : 'packaging'
  if (m.state === 'grabbed' || m.state === 'downloaded' || m.state === 'waiting') return 'onTheWay'
  if (m.state === 'failed') return 'failed'
  if (a.missing > 0) return 'missing'
  if (a.unaired > 0) return 'notOut'
  if (!a.holdingsKnown) return 'notChecked'
  return a.monitored ? 'wanted' : 'notMonitored'
}

/**
 * The status of a season of a series on a title's page: the specials are not tracked; a season acquire has no
 * targets of (while it tracks the series) has no episodes; else the series' own check on the season's targets.
 * A title acquire does not track has no status to give.
 */
export function seasonHolding(s: PageSeason, tracked: boolean): HoldingStatus | null {
  if (!tracked) return null
  if (s.special) return 'notTracked'
  if (!s.acquire) return 'noEpisodes'
  return partHolding(s.acquire)
}
