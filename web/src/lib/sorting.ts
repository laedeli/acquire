// How the worklists order their rows by a column, and how an order is read back from a kept place. The table sorts the
// rows itself (names by its own collator, an empty value last); what a column sorts by is what its cell shows.
import { STATE_SEVERITY, type DataTableColumn, type DataTableSort, type FilterSelectDef, type StateSpec } from '@nalet/design-system'
import { words } from './words'

/**
 * The orders a list's columns offer, in the table's order: the columns that have a sort button (the table's own rule: not
 * `sortable: false`, a value or a comparator to sort by) and a name. Each has the direction its first press sets.
 */
export function sortChoices<T>(columns: readonly DataTableColumn<T>[]): { id: string; label: string; first: DataTableSort['direction'] }[] {
  return columns.flatMap((c) =>
    c.sortable !== false && (c.sortValue || c.compare) && typeof c.header === 'string'
      ? [{ id: c.id, label: c.header, first: c.firstSortDirection ?? 'ascending' }]
      : [],
  )
}

/**
 * The filter bar's choice of the order, the same way in every list that sorts: a select `sort`, one option for each order the
 * columns offer, by the column's own header. It reads and writes the one state the headers write, and choosing a column sets
 * what a first press on its header sets. `opening` is the list's opening order: a column's, which is then the choice's empty
 * value, or none (`null`, the order the server gives), which is then the option `default`.
 */
export function sortFilter<T>(p: {
  columns: readonly DataTableColumn<T>[]
  sort: DataTableSort | null
  onSort: (next: DataTableSort | null) => void
  opening: DataTableSort | null
}): FilterSelectDef {
  const choices = sortChoices(p.columns)
  const empty = p.opening ? p.opening.columnId : ''
  return {
    type: 'select',
    id: 'sort',
    label: words.library.sort.label,
    value: p.sort ? p.sort.columnId : empty,
    emptyValue: empty,
    onChange: (v) => {
      const c = choices.find((o) => o.id === v)
      p.onSort(c ? { columnId: c.id, direction: c.first } : null)
    },
    options: [...(p.opening ? [] : [{ value: '', label: words.sort.default }]), ...choices.map((c) => ({ value: c.id, label: c.label }))],
  }
}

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
