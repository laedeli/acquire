// What a request row says, as values: its status, who grabs what it waits for and from where, why nothing is grabbed on
// its own, and the facts behind its details. The view draws these; nothing here is a sentence.
import type { Download, Wanted } from './api'
import { bytes, eta, health, speed } from './format'
import { formatCount } from '@nalet/design-system'
import { grabbedWords, grabbedFromWords, heldBackWords, requestStatusWords, words } from './words'

const W = words.requests

/** One fact of a row's details: its name, and its value as text; a date also names the moment, which the view draws in the console's date form. */
export type Fact = { id: string; name: string; value: string; date?: string }

/** A request's status as the list has it: a status the list does not know is "unknown". */
export function requestStatusOf(status: string): keyof typeof requestStatusWords {
  return status in requestStatusWords && status !== 'unknown' ? (status as keyof typeof requestStatusWords) : 'unknown'
}

/** Whether a request waits for an admin: its status, as the list shows it, is awaiting (approval) or failed. */
export const waitsForAdmin = (w: Wanted): boolean => {
  const s = requestStatusOf(w.status)
  return s === 'awaiting' || s === 'failed'
}

/** The number the navigation shows beside the requests: those that wait for an admin, and only for an admin; none for zero. */
export const requestsNeedingAdmin = (rows: Wanted[], admin: boolean): number | undefined => {
  const n = admin ? rows.filter(waitsForAdmin).length : 0
  return n > 0 ? n : undefined
}

/** A request that follows a series: grabbed episode by episode, never as a whole. */
export const followsSeries = (w: Wanted) => w.progress?.kind === 'series'

/**
 * Whether what the request waits for is still to be grabbed: it follows its title, is not fulfilled, and is neither
 * declined nor awaiting an admin's approval (nothing of that is searched or grabbed until it is decided).
 */
const open = (w: Wanted) => !!w.progress && w.status !== 'fulfilled' && w.approval !== 'declined' && w.approval !== 'awaiting'

/** A movie TMDB dates in cinemas only is never grabbed on its own. */
const cinemaOnly = (w: Wanted) => w.progress?.movie?.releaseKind === 'theatrical'

/** Whether the movie's grab is waiting for its date, searched, or failed: the states in which it is grabbed at all. */
const movieGrabbable = (w: Wanted) => w.status === 'waiting' || w.status === 'pending' || w.status === 'failed'

/**
 * Who grabs what the request waits for: on its own as the server says (autoGrab), else an admin. Nothing for a request
 * that is fulfilled, declined or awaiting approval, and nothing for a movie that is on the way already.
 */
export function grabbedOf(w: Wanted): keyof typeof grabbedWords | null {
  if (!open(w)) return null
  if (w.progress!.kind === 'series') return w.autoGrab ? 'own' : 'admin'
  if (!movieGrabbable(w)) return null
  return w.autoGrab && !cinemaOnly(w) ? 'own' : 'admin'
}

/** Of a series grabbed on its own: the new episodes alone, or every episode that aired already as well. */
export function fromOf(w: Wanted): keyof typeof grabbedFromWords | null {
  if (grabbedOf(w) !== 'own' || w.progress!.kind !== 'series') return null
  return w.autoGrabAired ? 'all' : 'new'
}

/** Why nothing of it is grabbed on its own, one term of the list; nothing where something is, or nothing is asked of it. */
export function heldBackOf(w: Wanted): keyof typeof heldBackWords | null {
  if (!open(w) || grabbedOf(w) !== 'admin') return null
  if (w.progress!.kind === 'movie') return cinemaOnly(w) ? 'cinema' : w.autoGrab ? null : 'off'
  return w.progress!.handsOff ? 'unnumbered' : 'off'
}

/** The row's progress in per cent: that of its downloads under way (downloadsPercent), else a series' share held; nothing for a movie not downloading. */
export function progressOf(w: Wanted, downloadsPct: number | null): number | null {
  if (downloadsPct != null) return Math.max(0, Math.min(100, Math.round(downloadsPct)))
  const p = w.progress
  if (p?.kind === 'series' && p.episodes > 0) return Math.round((p.held / p.episodes) * 100)
  return null
}

/** What a download's numbers are, as facts: the size, the speed, what is left, the people it comes from. */
export function telemetryFacts(d: Download): Fact[] {
  const N = words.downloads.facts
  const items: Fact[] = []
  if (d.bytesTotal) items.push({ id: 'done', name: N.done, value: bytes(d.bytesDone) || '0 B' }, { id: 'size', name: N.size, value: bytes(d.bytesTotal) })
  if (speed(d.speedBps)) items.push({ id: 'speed', name: N.speed, value: speed(d.speedBps) })
  if (eta(d.etaSec)) items.push({ id: 'left', name: N.left, value: eta(d.etaSec) })
  if (d.seeders != null) items.push({ id: 'seeders', name: N.seeders, value: formatCount(d.seeders) })
  else if (health(d.health)) items.push({ id: 'health', name: N.health, value: health(d.health) })
  if (d.nativeState) items.push({ id: 'clientState', name: N.clientState, value: d.nativeState })
  return items
}

/**
 * What a request row says beyond its columns, each as a fact: the server's note (the reason of a failure), where an
 * admin's request came from, why it is not grabbed on its own, how much of a series is held, its failed grabs, its next
 * episode and the day it airs, and the numbers of its download.
 */
export function requestFacts(w: Wanted, admin: boolean, d?: Download): Fact[] {
  const F = W.facts
  const items: Fact[] = []
  // the server's own explanation, free text, in the details alone: the reason of a failure, else a note (why it waits,
  // the rule that approved it, the declined text, when a movie is searched from, what could not be read)
  if (w.detail) items.push(w.status === 'failed' ? { id: 'reason', name: F.reason, value: w.detail } : { id: 'note', name: F.note, value: w.detail })
  if (admin && w.requestedVia) items.push({ id: 'via', name: F.via, value: w.requestedVia })
  const held = heldBackOf(w)
  if (held) items.push({ id: 'heldBack', name: F.heldBack, value: heldBackWords[held] })
  const p = w.progress
  if (p?.kind === 'series') {
    items.push({ id: 'episodes', name: F.episodes, value: formatCount(p.episodes) })
    items.push({ id: 'held', name: F.held, value: formatCount(p.held) })
    items.push({ id: 'onTheWay', name: F.onTheWay, value: formatCount(p.onTheWay) })
    items.push({ id: 'missing', name: F.missing, value: formatCount(p.missing) })
    items.push({ id: 'upcoming', name: F.upcoming, value: formatCount(p.unaired) })
    items.push({ id: 'failedGrabs', name: F.failedGrabs, value: formatCount(p.failed) })
    if (p.next) {
      items.push({ id: 'nextEpisode', name: F.nextEpisode, value: `S${String(p.next.season).padStart(2, '0')}E${String(p.next.episode).padStart(2, '0')}` })
      items.push({ id: 'nextAir', name: F.nextAir, value: p.next.airDate, date: p.next.airDate })
    }
  }
  if (d) items.push(...telemetryFacts(d))
  return items
}

/** Whether a row has anything to open. */
export const hasRequestDetails = (w: Wanted, admin: boolean, d?: Download) => requestFacts(w, admin, d).length > 0
