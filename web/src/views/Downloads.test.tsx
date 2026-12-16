import { describe, expect, test } from 'vitest'
import type { Download } from '../lib/api'
import { downloadStateWords } from '../lib/words'
import { DOWNLOADS_POPIN, DOWNLOAD_STATES, downloadActions, downloadColumns, downloadFacts, downloadStateOf } from './Downloads'

const job = (more: Partial<Download> = {}): Download => ({
  adapter: 'client-a', clientJobId: 'j1', wantedId: 'w1', title: 'Sample', state: 'downloading', nativeState: '', progressPct: 40, bytesDone: 400, bytesTotal: 1000,
  speedBps: 1000, etaSec: 60, seeders: 3, leechers: 1, health: null, error: '', startedAt: '', updatedAt: '', finishedAt: null, ...more,
})
const noop = () => undefined

describe('the downloads table', () => {
  test('has one fact per column, and a column of actions for an admin alone', () => {
    const base = ['title', 'client', 'state', 'progress', 'speed', 'left', 'finished']
    expect(downloadColumns({ admin: false, busy: '', onControl: noop }).map((c) => c.id)).toEqual(base)
    expect(downloadColumns({ admin: true, busy: '', onControl: noop }).map((c) => c.id)).toEqual([...base, 'actions'])
  })
  test('pins the widths at which it moves columns under the row', () => {
    expect(DOWNLOADS_POPIN).toEqual({ low: 679, medium: 470 })
  })
})

describe('a download’s state', () => {
  test('is one of the list, and one the list does not know is unknown', () => {
    for (const s of Object.keys(downloadStateWords)) expect(downloadStateOf(s)).toBe(s)
    expect(downloadStateOf('paused')).toBe('paused')
    expect(downloadStateWords.paused).toBe('paused')
    expect(downloadStateOf('paused-by-hand')).toBe('unknown')
    expect(downloadStateOf('')).toBe('unknown')
    expect(Object.keys(DOWNLOAD_STATES).sort()).toEqual(Object.keys(downloadStateWords).sort())
  })
})

describe('what a row holds beyond its columns', () => {
  test('a failure’s reason comes first, and the speed and time left are not repeated', () => {
    const f = downloadFacts(job({ state: 'failed', error: 'no space left' }))
    expect(f[0]).toMatchObject({ id: 'reason', value: 'no space left' })
    expect(f.map((x) => x.id)).not.toContain('speed')
    expect(f.map((x) => x.id)).not.toContain('left')
  })
  test('has no reason where nothing failed', () => {
    expect(downloadFacts(job()).map((x) => x.id)).not.toContain('reason')
  })
})

describe('what an admin may do with a download', () => {
  const off = (d: Download) => downloadActions(d, { onControl: noop }).filter((i) => i.disabled).map((i) => i.id)
  test('pause and resume are for a live one, start for one whose import stopped, cancel always', () => {
    expect(downloadActions(job(), { onControl: noop }).map((i) => i.id)).toEqual(['pause', 'resume', 'start', 'cancel'])
    expect(off(job())).toEqual(['start'])
    expect(off(job({ state: 'queued' }))).toEqual(['start'])
    // paused: resume is offered, pause is not
    expect(off(job({ state: 'paused' }))).toEqual(['pause', 'start'])
    expect(off(job({ state: 'completed' }))).toEqual(['pause', 'resume', 'start'])
    expect(off(job({ state: 'failed', importStopped: true }))).toEqual(['pause', 'resume'])
  })
  test('calls back with the action it names', () => {
    const calls: string[] = []
    for (const i of downloadActions(job(), { onControl: (_d, a) => calls.push(a) })) i.onSelect()
    expect(calls).toEqual(['pause', 'resume', 'import', 'cancel'])
  })
})
