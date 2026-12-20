// How the worklists order their rows by a column, and how an order is read back from a kept place. The table sorts the
// rows itself (names by its own collator, an empty value last); what a column sorts by is what its cell shows.
import { STATE_SEVERITY, type DataTableSort, type StateSpec } from '@nalet/design-system'

/**
 * The order a history entry kept: a column the list can sort by, in a direction. Anything else (none kept, null, a
 * column that is not one of `sortable`, a direction that is not one) is no order chosen, which is the list as it comes.
 */
export function sortFrom(saved: unknown, sortable: readonly string[]): DataTableSort | null {
  const o = saved as { columnId?: unknown; direction?: unknown } | null | undefined
  if (!o || typeof o !== 'object') return null
  if (typeof o.columnId !== 'string' || !sortable.includes(o.columnId)) return null
  return o.direction === 'ascending' || o.direction === 'descending' ? { columnId: o.columnId, direction: o.direction } : null
}

/** A date as its moment, for sorting: nothing where there is none or it cannot be read (the table puts that last). */
export function momentOf(value: string | null | undefined): number | null {
  if (!value) return null
  const t = Date.parse(value)
  return Number.isNaN(t) ? null : t
}

const terms = new Intl.Collator('en', { numeric: true, sensitivity: 'base' })

/**
 * The order of two statuses as their cells show them: the most urgent state first, as the missing view's status
 * column does; two terms of one state by the term, so a term stands together.
 */
export const byStatus = (a: StateSpec, b: StateSpec): number => STATE_SEVERITY[b.state] - STATE_SEVERITY[a.state] || terms.compare(a.text, b.text)
