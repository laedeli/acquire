import { describe, expect, test } from 'vitest'
import type { SideNavGroup, SideNavView } from '@nalet/design-system'
import type { Wanted } from './lib/api'
import { requestsNeedingAdmin, waitsForAdmin } from './lib/requests'
import { underWayCount } from './lib/downloads'
import { navGroups } from './Console'

const want = (id: string, status: string): Wanted => ({
  id, tmdbId: 1, mediaType: 'tv', title: 'The Quiet Harbour', year: 2020, posterUrl: '', requestedBy: 'x', requestedAt: '2026-12-01T10:00:00Z', status,
  detail: '', itemId: '', updatedAt: '',
})
const mixed = [
  want('a', 'awaiting'), want('b', 'awaiting'), want('c', 'failed'),
  want('d', 'following'), want('e', 'downloading'), want('f', 'fulfilled'), want('g', 'declined'), want('h', 'pending'), want('i', 'something new'),
]
const calm = mixed.filter((w) => !waitsForAdmin(w))

const entry = (groups: SideNavGroup[], name: string): SideNavView => groups.flatMap((g) => g.views).find((v) => v.name === name)!
const none = new Map<string, never>()

describe('the number beside requests', () => {
  test('an admin with 2 awaiting approval, 1 failed and others: 3, with the attention mark', () => {
    const v = entry(navGroups(true, mixed, 0, none), 'requests')
    expect(v.count).toBe(3)
    expect(v.attention).toBe(true)
    // the navigation says the word itself: no label of our own
    expect(v.label).toBeUndefined()
  })
  test('with none of both: no number and no mark', () => {
    const v = entry(navGroups(true, calm, 0, none), 'requests')
    expect(calm.length).toBeGreaterThan(3)
    expect(v.count).toBeUndefined()
    expect(v.attention).toBeUndefined()
    expect(entry(navGroups(true, [], 0, none), 'requests').count).toBeUndefined()
  })
  test('someone who is not an admin gets no number, and no mark', () => {
    const v = entry(navGroups(false, mixed, 0, none), 'requests')
    expect(v.count).toBeUndefined()
    expect(v.attention).toBeUndefined()
  })
  test('one rule: the states the status column calls awaiting and failed', () => {
    expect(mixed.filter(waitsForAdmin).map((w) => w.id)).toEqual(['a', 'b', 'c'])
    expect(requestsNeedingAdmin(mixed, true)).toBe(3)
    expect(requestsNeedingAdmin(mixed, false)).toBeUndefined()
  })
  test('the number beside downloads stays the downloads under way, unmarked', () => {
    const v = entry(navGroups(true, mixed, 6, none), 'downloads')
    expect(v.count).toBe(6)
    expect(v.attention).toBeUndefined()
    expect(entry(navGroups(true, mixed, 0, none), 'downloads').count).toBe(0)
  })
  test('a paused download is in the number beside downloads', () => {
    const rows = [{ state: 'paused' }, { state: 'queued' }, { state: 'completed' }, { state: 'failed' }, { state: 'something new' }]
    expect(entry(navGroups(true, mixed, underWayCount(rows), none), 'downloads').count).toBe(2)
    expect(underWayCount([{ state: 'paused' }])).toBe(1)
  })
  test('a setup view keeps its own mark and label', () => {
    const v = entry(navGroups(true, calm, 0, new Map([['indexers', 'needs-setup' as const]])), 'search sources')
    expect(v.attention).toBe(true)
    expect(v.label).toContain('search sources')
  })
})
