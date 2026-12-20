// A list view's place, kept in its history entry while a title's page is open: its own state (the tab, the search,
// the sort of the missing view), how many rows were shown, how far the content was scrolled, and which title was
// opened. The browser's back button, and the page's own "back to …" link, which goes back in the history too, find the
// list as it was left; a link opens it fresh, and a reload keeps what the history entry kept. The library keeps its filter in its address as well
// (lib/library.ts); the rest of its place is kept here.
import { useEffect, useLayoutEffect, useRef, useSyncExternalStore, type RefObject } from 'react'
import { flushSync } from 'react-dom'
import { remember } from './discover'

const KEY = 'acquireView'

/** What a history entry keeps of the list left from it. */
export type Kept = {
  view: string
  /** The view's own state, as the view wrote it; the view checks what it reads. */
  state: Record<string, unknown>
  /** How many rows were shown (the table grows a hundred at a time; coming back it draws them at once). */
  shown: number
  /** How far the content was scrolled. */
  top: number
  /** The address of the title's page that was opened: its row is brought into view. */
  opened: string
  /** How far the opened title's row was below the top of the scrolled box: the place is kept by this row, not by `top` alone. */
  offset?: number
  /** Which of the rows that link to that title was opened (a title can have many rows: its episodes), counted from the first. */
  which?: number
  /**
   * A few rows next to the opened one, for when the opened row has left the list: the nearest row after and before it, and,
   * where those link the same title, the nearest row on each side that links another title. At most `NEAR`.
   */
  near?: Neighbour[]
}

/** A row kept beside the opened one: what identifies it, as for the opened row, and how far it was below the top of the box. */
export type Neighbour = { opened: string; which: number; offset: number }

/** How many neighbours at most a history entry keeps. */
const NEAR = 4

type Keeper = { view: string; root: () => HTMLElement | null; state: () => Record<string, unknown> }
let keeper: Keeper | null = null

/** The data rows a table has drawn (not its header, groups or details). */
export const rowsShown = (root: HTMLElement) => root.querySelectorAll('tr[data-kind="row"]').length

/** The box the console scrolls a view's content in. */
export const scrollBoxOf = (root: HTMLElement): HTMLElement | null => root.closest('.acq__main')?.parentElement ?? null

/**
 * The view on show says how to read its place, for when a title's page is opened from it. `state` is read at that
 * moment.
 */
export function useKeepView(view: string, root: RefObject<HTMLElement | null>, state: () => Record<string, unknown>) {
  const latest = useRef(state)
  latest.current = state
  useEffect(() => {
    const me: Keeper = { view, root: () => root.current, state: () => latest.current() }
    keeper = me
    // the link pressed last: its handler runs after this one, and asks which row it was
    const pressed = (e: Event) => {
      pressedLink = e.target instanceof Element ? e.target.closest('a') : null
    }
    document.addEventListener('click', pressed, true)
    return () => {
      document.removeEventListener('click', pressed, true)
      if (keeper === me) keeper = null
    }
  }, [view, root])
}
let pressedLink: Element | null = null

/** Keep the place of the view on show in the current history entry: called as a title's page is opened from it. */
export function keepView(opened: string) {
  const k = keeper
  const root = k?.root()
  if (!k || !root) return
  const box = scrollBoxOf(root)
  const which = Math.max(0, linksTo(root, opened).findIndex((a) => a === pressedLink))
  pressedLink = null
  const link = openedLink(root, opened, which)
  const offset = box && link ? Math.round(link.getBoundingClientRect().top - box.getBoundingClientRect().top) : undefined
  const near = box && link ? neighboursOf(root, box, link, opened) : []
  const kept: Kept = { view: k.view, state: k.state(), shown: rowsShown(root), top: box?.scrollTop ?? 0, opened, offset, which }
  if (near.length) kept.near = near
  remember(KEY, kept)
}

/** The address a link opens: the part of its `href` from the `#`. */
const addressOf = (a: Element) => {
  const href = a.getAttribute('href') ?? ''
  const at = href.indexOf('#')
  return at >= 0 ? href.slice(at) : href
}

/** The neighbours of the opened row (see `Kept.near`), in the order they are tried coming back: after, before, another title after, another title before. */
function neighboursOf(root: HTMLElement, box: HTMLElement, link: Element, opened: string): Neighbour[] {
  const mine = link.closest('tr')
  if (!mine) return []
  const rows = [...root.querySelectorAll('tr[data-kind="row"], tr[data-kind="group"]')]
    .map((tr) => ({ tr, a: tr.querySelector<HTMLAnchorElement>('a[href]') }))
    .filter((r): r is { tr: Element; a: HTMLAnchorElement } => !!r.a && addressOf(r.a) !== '')
  const at = rows.findIndex((r) => r.tr === mine)
  if (at < 0) return []
  const top = box.getBoundingClientRect().top
  const keep = (r: { a: HTMLAnchorElement }): Neighbour => {
    const address = addressOf(r.a)
    return { opened: address, which: Math.max(0, linksTo(root, address).indexOf(r.a)), offset: Math.round(r.a.getBoundingClientRect().top - top) }
  }
  const other = (step: number) => {
    for (let i = at + step; i >= 0 && i < rows.length; i += step) if (addressOf(rows[i].a) !== opened) return rows[i]
    return undefined
  }
  const picked = [rows[at + 1], rows[at - 1], other(1), other(-1)]
  const out: Neighbour[] = []
  for (const r of picked) if (r && !out.some((n) => n.opened === addressOf(r.a) && n.which === keep(r).which)) out.push(keep(r))
  return out.slice(0, NEAR)
}

/** The links of the rows that open the title's page. */
const linksTo = (root: HTMLElement, opened: string) =>
  opened ? [...root.querySelectorAll('a')].filter((a) => a.getAttribute('href')?.endsWith(opened)) : []

/** The link of the opened title's row. */
const openedLink = (root: HTMLElement, opened: string, which = 0) => {
  const all = linksTo(root, opened)
  return all[which] ?? all[0]
}

const num = (v: unknown, or = 0) => (typeof v === 'number' && Number.isFinite(v) && v >= 0 ? Math.round(v) : or)

/** The place a history entry's state keeps of a view; null for none, and for another view's. */
export function keptOf(state: unknown, view: string): Kept | null {
  const k = state && typeof state === 'object' ? (state as Record<string, unknown>)[KEY] : null
  if (!k || typeof k !== 'object') return null
  const o = k as Record<string, unknown>
  if (o.view !== view) return null
  const out: Kept = {
    view,
    state: o.state && typeof o.state === 'object' && !Array.isArray(o.state) ? (o.state as Record<string, unknown>) : {},
    shown: num(o.shown),
    top: num(o.top),
    opened: typeof o.opened === 'string' ? o.opened : '',
    offset: typeof o.offset === 'number' && Number.isFinite(o.offset) ? Math.round(o.offset) : undefined,
    which: num(o.which),
  }
  const near = neighboursKept(o.near)
  if (near.length) out.near = near
  return out
}

/** The neighbours a history entry kept: those that are whole (an address, a count, a finite distance), at most `NEAR`. */
function neighboursKept(value: unknown): Neighbour[] {
  if (!Array.isArray(value)) return []
  const out: Neighbour[] = []
  for (const n of value.slice(0, NEAR)) {
    if (!n || typeof n !== 'object') continue
    const v = n as Record<string, unknown>
    if (typeof v.opened !== 'string' || v.opened === '') continue
    if (typeof v.offset !== 'number' || !Number.isFinite(v.offset)) continue
    out.push({ opened: v.opened, which: num(v.which), offset: Math.round(v.offset) })
  }
  return out
}

/** How many rows a list draws the first time, coming back: the rows it showed when it was left, and never fewer than a page. */
export const initialRows = (kept: Kept | null, page: number) => Math.max(page, kept?.shown ?? 0)

/**
 * Bring a list to where it was left: scroll to where it was and, where the opened title's row is not in view, to it. The
 * rows were drawn at the count they were left with (`initialRows`), so nothing grows here.
 */
export function restorePlace(root: HTMLElement, kept: Kept) {
  const box = scrollBoxOf(root)
  if (!box) return
  box.scrollTop = kept.top
  const anchor = anchorOf(root, kept)
  if (!anchor) return
  if (anchor.offset !== undefined) {
    anchorOn(root, kept)
    return
  }
  const at = anchor.link.getBoundingClientRect()
  const within = box.getBoundingClientRect()
  if (at.top < within.top || at.bottom > within.bottom) anchor.link.scrollIntoView({ block: 'center' })
}

/**
 * The row a list is anchored on coming back, the one choice `restorePlace`, `anchorOn` and `holdPlace` all go by: the
 * opened row where it is in the list; else the first neighbour kept that is (after, before, another title after, another
 * title before), with its own kept distance; else none, and the old scroll top stands.
 */
export function anchorOf(root: HTMLElement, kept: Kept): { link: Element; offset: number | undefined } | null {
  const near = kept.near ?? []
  const all = linksTo(root, kept.opened)
  // with neighbours kept, a row of the same title that is not the opened one's place is no stand-in for it
  const link = near.length ? all[kept.which ?? 0] : openedLink(root, kept.opened, kept.which)
  if (link) return { link, offset: kept.offset }
  for (const n of near) {
    const found = openedLink(root, n.opened, n.which)
    if (found) return { link: found, offset: n.offset }
  }
  return null
}

/**
 * Scroll so that the anchor row (`anchorOf`: the opened title's row, or a neighbour's where that has left) is as far
 * below the top of the box as when the list was left. The row, not the scroll top, is what is kept: a table lays its rows
 * out again once it knows its width (on a narrow box its columns fold under the row), and the same scroll top is then
 * another row.
 */
export function anchorOn(root: HTMLElement, kept: Kept) {
  const box = scrollBoxOf(root)
  const anchor = anchorOf(root, kept)
  if (!box || !anchor || anchor.offset === undefined) return
  const now = anchor.link.getBoundingClientRect().top - box.getBoundingClientRect().top
  if (Math.abs(now - anchor.offset) >= 1) box.scrollTop += now - anchor.offset
}

/** Whether a kept place has a row to hold on: the opened row's distance, or a neighbour's. */
export const holdsRow = (kept: Kept) => kept.offset !== undefined || (kept.near?.length ?? 0) > 0

/** How long the place is held on its row after coming back, at most, and the frames the table gets to lay itself out. */
const HOLD_MS = 1500

/** The widths (rem-normalised px, as the table reads them) at and below which a table moves columns under the row: its `popinBelow`. */
export type Popin = { low?: number; medium?: number }

/** The widths the design system's table folds at where a view gives none: low and medium columns, and its narrow look. */
const FOLD_LOW = 720
const FOLD_MEDIUM = 480

/** The width below which a filter bar collapses its filters behind a button (the design system's `collapseBelow`, which no view changes). */
const FILTERBAR_COLLAPSE = 640

/** The width of an element's content as the design system's components read it: rem-normalised px. */
function contentWidth(el: HTMLElement): number {
  const style = getComputedStyle(el)
  const rem = parseFloat(getComputedStyle(document.documentElement).fontSize) || 16
  return ((el.clientWidth - (parseFloat(style.paddingLeft) || 0) - (parseFloat(style.paddingRight) || 0)) * 16) / rem
}

/**
 * Whether the first layout of the view, painted as it is, is already the final one: then the view need not be hidden
 * for its place to come back. The design system's components read their own width after their first paint: the table
 * folds columns under the row, the filter bar collapses its filters behind a button (and is a hundred pixels shorter).
 * The first layout is final where no filter bar is narrower than it collapses at, and the table is wider than every width
 * it folds at or has folded already (it stood as a loading table before its rows came, and read its width then). A table
 * not found, or no `popinBelow` given, is not known to be final.
 */
export function firstLayoutIsFinal(root: HTMLElement, popin: Popin | undefined): boolean {
  if (!popin) return false
  const table = root.querySelector('tr[data-kind="row"]')?.closest<HTMLElement>('.nc-dt')
  if (!table) return false
  for (const bar of root.querySelectorAll<HTMLElement>('.nc-filterbar:not(.nc-filterbar--narrow)')) {
    if (contentWidth(bar) < FILTERBAR_COLLAPSE) return false
  }
  if (contentWidth(table) > Math.max(popin.low ?? FOLD_LOW, popin.medium ?? FOLD_MEDIUM, FOLD_MEDIUM)) return true
  return table.classList.contains('nc-dt--narrow') || table.querySelector('.nc-dt__popin') !== null
}

/**
 * Hold the restored place while the table settles its layout, with the view hidden (its place in the page kept) until
 * then, so the first thing painted is the final layout at the place: no wide layout flashing before the narrow one.
 * Where the first layout is final already (`firstLayoutIsFinal`) the caller says `hide: false`: the view stays shown and
 * only the anchoring below runs. `onReveal` is called when the view is shown again, just before it is. The
 * row stays anchored on every later change of the view's size until the admin's first input after the view is shown, or
 * `HOLD_MS` pass. An input while the view is still hidden does not count: there was nothing to see or to scroll. A touch
 * that began before the reveal is ended by its first `touchmove` after it (not by `scroll`: the anchor's own scrolling
 * fires that).
 */
export function holdPlace(root: HTMLElement, kept: Kept, how: { hide?: boolean; onReveal?: () => void } = {}): boolean {
  const box = scrollBoxOf(root)
  if (!box || typeof ResizeObserver === 'undefined') return false
  const hide = how.hide ?? true
  if (hide) root.style.visibility = 'hidden'
  let stopped = false
  let shown = false
  const reveal = () => {
    if (shown) return
    shown = true
    // what stood in the view's place goes before the view is shown again: never both in one frame
    try {
      how.onReveal?.()
    } finally {
      if (hide) root.style.visibility = ''
    }
  }
  const watcher = new ResizeObserver(() => {
    if (!stopped) anchorOn(root, kept)
  })
  const stop = () => {
    stopped = true
    watcher.disconnect()
    for (const e of INPUT) box.removeEventListener(e, onInput)
    clearTimeout(timer)
    reveal()
  }
  const onInput = () => {
    if (shown) stop()
  }
  const timer = setTimeout(stop, HOLD_MS)
  for (const e of INPUT) box.addEventListener(e, onInput, { passive: true })
  watcher.observe(root)
  // the table's first layout, its width, and its second layout with the folded columns: three frames at most
  requestAnimationFrame(() =>
    requestAnimationFrame(() =>
      requestAnimationFrame(() => {
        try {
          if (!stopped) anchorOn(root, kept)
        } finally {
          reveal()
        }
      }),
    ),
  )
  return hide
}
const INPUT = ['wheel', 'touchstart', 'touchmove', 'pointerdown', 'keydown']

/**
 * Restore the place once, before the browser paints the view's rows (`ready`). Returns what the table is given: its
 * `growing`, the page size, which stays as it is, and its `growingStart`, the rows the list was left with (a page for a
 * first visit), which the table draws first. "Show more" then adds a page. `popin` is the table's `popinBelow`: with it the
 * view is hidden only where its first layout is not the final one (`firstLayoutIsFinal`); while it is hidden, the view's
 * `HoldingList` draws its loading list in its place (`useHolding`).
 */
export function useRestorePlace(
  root: RefObject<HTMLElement | null>,
  kept: Kept | null,
  ready: boolean,
  page: number,
  popin?: Popin,
): { growing: number; growingStart: number } {
  const done = useRef(false)
  useLayoutEffect(() => {
    if (done.current || !kept || !ready || !root.current) return
    done.current = true
    const view = root.current
    restorePlace(view, kept)
    if (!holdsRow(kept)) return
    const hide = !firstLayoutIsFinal(view, popin)
    const hidden = holdPlace(view, kept, { hide, onReveal: () => flushSync(() => holdOf(view, false)) })
    // set here, in the layout effect: the loading list is committed before the first paint
    if (hidden) holdOf(view, true)
  }, [root, kept, ready, popin])
  return { growing: page, growingStart: initialRows(kept, page) }
}

// The views that are hidden for their place to come back. Kept outside the views: the loading list in a hidden view's place
// is the only thing that draws again when it comes and goes, not the view and its rows.
const held = new Set<HTMLElement>()
const heldListeners = new Set<() => void>()
function holdOf(view: HTMLElement, on: boolean) {
  if (on === held.has(view)) return
  if (on) held.add(view)
  else held.delete(view)
  for (const l of [...heldListeners]) l()
}

/** Whether the view with this root is hidden for its place to come back: where its loading list is drawn (`HoldingList`). */
export function useHolding(root: RefObject<HTMLElement | null>): boolean {
  return useSyncExternalStore(
    (l) => {
      heldListeners.add(l)
      return () => void heldListeners.delete(l)
    },
    () => !!root.current && held.has(root.current),
    () => false,
  )
}
