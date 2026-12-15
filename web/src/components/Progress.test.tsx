// @vitest-environment jsdom
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, test } from 'vitest'
import { DataTable } from '@nalet/design-system'
import type { Download } from '../lib/api'
import { downloadBar, percent, requestBar } from '../lib/progress'
import { downloadStateWords, words } from '../lib/words'
import { Progress } from './Bits'
import { downloadColumns } from '../views/Downloads'

const P = words.downloads.progress
const job = (more: Partial<Download> = {}): Download => ({
  adapter: 'client-a', clientJobId: 'j1', wantedId: 'w1', title: 'Sample', state: 'downloading', nativeState: '', progressPct: 40, bytesDone: 400, bytesTotal: 1000,
  speedBps: 1000, etaSec: 60, seeders: 3, leechers: 1, health: null, error: '', startedAt: '', updatedAt: '', finishedAt: null, ...more,
})
const dom = (html: string) => {
  const d = document.createElement('div')
  d.innerHTML = html
  return d
}
const bar = (el: ReturnType<typeof dom>) => el.querySelector('progress') as HTMLProgressElement

describe('what a download’s bar says from its row', () => {
  test('a running download runs', () => {
    expect(downloadBar(job())).toEqual({ state: 'running' })
  })
  test('a download with no speed is stalled, and a queued one waits: both the design system’s paused state', () => {
    expect(downloadBar(job({ speedBps: 0 }))).toEqual({ state: 'paused', valueText: P.stalled })
    expect(downloadBar(job({ state: 'queued', speedBps: 0 }))).toEqual({ state: 'paused', valueText: P.queued })
  })
  test('a failed download is failed, whatever its speed', () => {
    expect(downloadBar(job({ state: 'failed', speedBps: 0 }))).toEqual({ state: 'failed' })
    expect(downloadBar(job({ state: 'failed' }))).toEqual({ state: 'failed' })
  })
  test('a finished download has a full bar that runs', () => {
    expect(downloadBar(job({ state: 'completed', speedBps: 0 }))).toEqual({ state: 'running' })
    expect(downloadBar(job({ state: 'imported', speedBps: 0 }))).toEqual({ state: 'running' })
  })
  test('every state of the list gives a bar', () => {
    for (const s of Object.keys(downloadStateWords)) expect(downloadBar(job({ state: s }))).toHaveProperty('state')
  })
})

describe('what a request’s bar says', () => {
  test('its download’s, else failed where the request failed, else running', () => {
    expect(requestBar('downloading', job({ speedBps: 0 }))).toEqual({ state: 'paused', valueText: P.stalled })
    expect(requestBar('failed', undefined)).toEqual({ state: 'failed' })
    expect(requestBar('following', undefined)).toEqual({ state: 'running' })
  })
})

describe('the progress bar', () => {
  test('is named by what progresses and carries its value, with no joined phrase in the name', () => {
    const el = dom(renderToStaticMarkup(<Progress name="Sample" value={62.4} />))
    expect(bar(el).getAttribute('aria-label')).toBe('Sample')
    expect(bar(el).value).toBe(62)
    expect(bar(el).max).toBe(100)
    expect(bar(el).getAttribute('aria-valuetext')).toBe('62%')
    expect(el.querySelector('.nc-progress')?.getAttribute('data-state')).toBe('running')
  })
  test('keeps its value between 0 and 100', () => {
    expect(percent(-4)).toBe(0)
    expect(percent(140)).toBe(100)
    expect(percent(Number.NaN)).toBe(0)
  })
  test('a stalled bar is paused and says stalled; a queued one says queued', () => {
    const stalled = dom(renderToStaticMarkup(<Progress name="Sample" value={40} bar={downloadBar(job({ speedBps: 0 }))} />))
    expect(stalled.querySelector('.nc-progress')?.getAttribute('data-state')).toBe('paused')
    expect(bar(stalled).getAttribute('aria-valuetext')).toBe(`${P.stalled}, 40%`)
    const queued = dom(renderToStaticMarkup(<Progress name="Sample" value={0} bar={downloadBar(job({ state: 'queued', speedBps: 0, progressPct: 0 }))} />))
    expect(bar(queued).getAttribute('aria-valuetext')).toBe(`${P.queued}, 0%`)
  })
  test('a failed bar is failed, and keeps its name and value', () => {
    const el = dom(renderToStaticMarkup(<Progress name="Sample" value={40} bar={downloadBar(job({ state: 'failed' }))} />))
    expect(el.querySelector('.nc-progress')?.getAttribute('data-state')).toBe('failed')
    expect(bar(el).getAttribute('aria-label')).toBe('Sample')
    expect(bar(el).value).toBe(40)
  })
  test('has no animation of its own: the console’s own bar and its classes are gone', () => {
    const el = dom(renderToStaticMarkup(<Progress name="Sample" value={40} />))
    expect(el.querySelector('.acq__bar, .acq__bar-fill, [role="progressbar"]')).toBeNull()
  })
})

describe('the progress column of the downloads table', () => {
  const html = (rows: Download[]) =>
    renderToStaticMarkup(<DataTable<Download> columns={downloadColumns({ admin: false, busy: '', onControl: () => undefined })} rows={rows} rowKey={(d) => d.clientJobId} aria-label="downloads" />)
  test('names each bar by its download, with the state of its row', () => {
    const el = dom(html([job(), job({ clientJobId: 'j2', title: 'Second', speedBps: 0 }), job({ clientJobId: 'j3', title: 'Third', state: 'failed' })]))
    const bars = [...el.querySelectorAll('.nc-progress')]
    expect(bars.map((b) => b.querySelector('progress')?.getAttribute('aria-label'))).toEqual(['Sample', 'Second', 'Third'])
    expect(bars.map((b) => b.getAttribute('data-state'))).toEqual(['running', 'paused', 'failed'])
  })
})
