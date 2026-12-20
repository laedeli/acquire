import { describe, expect, test } from 'vitest'
import { DOWNLOAD_SORT_COLUMNS, downloadsViewFrom } from './downloads'
import { REQUEST_SORT_COLUMNS, requestsViewFrom } from './requests'
import { byStatus, momentOf, sortFrom } from './sorting'

describe('the order a kept place holds', () => {
  const down = { columnId: 'requested', direction: 'descending' }
  test('is read back as it was left, for each sortable column and each direction', () => {
    for (const columnId of REQUEST_SORT_COLUMNS) for (const direction of ['ascending', 'descending']) {
      expect(requestsViewFrom({ sort: { columnId, direction } }).sort).toEqual({ columnId, direction })
    }
    for (const columnId of DOWNLOAD_SORT_COLUMNS) for (const direction of ['ascending', 'descending']) {
      expect(downloadsViewFrom({ sort: { columnId, direction } }).sort).toEqual({ columnId, direction })
    }
  })
  test('sorts requests by title, requested and status, and downloads by title, finished and state', () => {
    expect([...REQUEST_SORT_COLUMNS]).toEqual(['title', 'requested', 'status'])
    expect([...DOWNLOAD_SORT_COLUMNS]).toEqual(['title', 'finished', 'state'])
  })
  test('is no order chosen where the place holds none, or null', () => {
    expect(requestsViewFrom(undefined).sort).toBeNull()
    expect(requestsViewFrom({ tab: 'open' }).sort).toBeNull()
    expect(requestsViewFrom({ sort: null }).sort).toBeNull()
    expect(downloadsViewFrom(undefined).sort).toBeNull()
    expect(downloadsViewFrom({ sort: null }).sort).toBeNull()
  })
  test('is no order chosen where the column is not one the list sorts by', () => {
    expect(requestsViewFrom({ sort: { columnId: 'year', direction: 'ascending' } }).sort).toBeNull()
    expect(requestsViewFrom({ sort: { columnId: 'finished', direction: 'ascending' } }).sort).toBeNull()
    expect(requestsViewFrom({ sort: { columnId: 3, direction: 'ascending' } }).sort).toBeNull()
    expect(downloadsViewFrom({ sort: { columnId: 'requested', direction: 'ascending' } }).sort).toBeNull()
    expect(downloadsViewFrom({ sort: { columnId: 'speed', direction: 'ascending' } }).sort).toBeNull()
  })
  test('is no order chosen where the direction is not one', () => {
    expect(requestsViewFrom({ sort: { ...down, direction: 'sideways' } }).sort).toBeNull()
    expect(requestsViewFrom({ sort: { columnId: 'requested' } }).sort).toBeNull()
    expect(downloadsViewFrom({ sort: { columnId: 'title', direction: 1 } }).sort).toBeNull()
  })
  test('is no order chosen where it is not an object', () => {
    for (const odd of ['requested', 5, true, [], ['requested', 'ascending']]) expect(sortFrom(odd, ['requested'])).toBeNull()
  })
  test('leaves the rest of the place as it was', () => {
    expect(requestsViewFrom({ tab: 'open', q: 'x', status: 'pending', sort: down })).toEqual({ tab: 'open', q: 'x', status: 'pending', sort: down })
    expect(downloadsViewFrom({ tab: 'failed', q: 'x', state: 'failed', sort: { columnId: 'state', direction: 'ascending' } })).toEqual({
      tab: 'failed', q: 'x', state: 'failed', sort: { columnId: 'state', direction: 'ascending' },
    })
  })
})

describe('a date as its moment', () => {
  test('is the same moment in any way it is written, and nothing where there is none or it cannot be read', () => {
    expect(momentOf('2026-12-01T10:00:00Z')).toBe(momentOf('2026-12-01T11:00:00+01:00'))
    expect(momentOf('2026-12-02T10:00:00Z')! > momentOf('2026-12-01T23:00:00Z')!).toBe(true)
    expect(momentOf('')).toBeNull()
    expect(momentOf(null)).toBeNull()
    expect(momentOf(undefined)).toBeNull()
    expect(momentOf('not a date')).toBeNull()
  })
})

describe('the order of two statuses', () => {
  const spec = (state: 'error' | 'warning' | 'information' | 'neutral' | 'success', text: string) => ({ state, text })
  test('puts the most urgent state first, and two terms of one state by the term', () => {
    const list = [spec('success', 'fulfilled'), spec('neutral', 'pending'), spec('error', 'failed'), spec('neutral', 'declined'), spec('information', 'following'), spec('warning', 'stalled')]
    expect(list.sort(byStatus).map((s) => s.text)).toEqual(['failed', 'stalled', 'following', 'declined', 'pending', 'fulfilled'])
  })
})
