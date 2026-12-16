// @vitest-environment jsdom
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, test } from 'vitest'
import { DataTable } from '@nalet/design-system'
import type { Download } from '../lib/api'
import { downloadBar, downloadsPercent, howFarOf, isStalled, percent, requestBar } from '../lib/progress'
import { downloadStateWords } from '../lib/words'
import { Progress } from './Bits'
import { downloadColumns } from '../views/Downloads'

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
  test('a download with no speed and a queued one are paused: they wait', () => {
    expect(downloadBar(job({ speedBps: 0 }))).toEqual({ state: 'paused' })
    expect(downloadBar(job({ state: 'queued', speedBps: 0 }))).toEqual({ state: 'paused' })
    expect(downloadBar(job({ state: 'queued' }))).toEqual({ state: 'paused' })
  })
  test('a paused download is drawn as the design system’s paused bar, and is never stalled at no speed', () => {
    expect(downloadBar(job({ state: 'paused', speedBps: 0 }))).toEqual({ state: 'paused' })
    expect(isStalled(job({ state: 'paused', speedBps: 0 }))).toBe(false)
    expect(isStalled(job({ state: 'paused', speedBps: 5 }))).toBe(false)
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
  test('failed where the request failed, else running', () => {
    expect(requestBar('failed')).toEqual({ state: 'failed' })
    expect(requestBar('downloading')).toEqual({ state: 'running' })
    expect(requestBar('following')).toEqual({ state: 'running' })
    expect(requestBar('downloading', [job()])).toEqual({ state: 'running' })
  })
  test('paused where the request downloads and all of its downloads are queued or stalled, as its status column says', () => {
    expect(requestBar('downloading', [job({ state: 'queued', speedBps: 0 })])).toEqual({ state: 'paused' })
    expect(requestBar('downloading', [job({ speedBps: 0 }), job({ state: 'queued', speedBps: 0 })])).toEqual({ state: 'paused' })
    expect(requestBar('downloading', [job({ speedBps: 0 }), job({ speedBps: 10 })])).toEqual({ state: 'running' })
    expect(requestBar('following', [job({ state: 'queued', speedBps: 0 })])).toEqual({ state: 'running' })
  })
})

describe('how far a request is by all of its downloads', () => {
  const running = job({ speedBps: 9e6 })
  const queued = job({ state: 'queued', speedBps: 0 })
  test('one running and one queued: running, whichever is listed first', () => {
    expect(howFarOf([queued, running])).toBe('running')
    expect(howFarOf([running, queued])).toBe('running')
  })
  test('all queued: queued', () => {
    expect(howFarOf([queued, job({ state: 'queued' })])).toBe('queued')
  })
  test('all paused: paused, never stalled; paused among queued: queued; paused among a moving one: running', () => {
    const paused = job({ state: 'paused', speedBps: 0 })
    expect(howFarOf([paused, job({ state: 'paused', speedBps: 0 })])).toBe('paused')
    expect(howFarOf([paused, queued])).toBe('queued')
    expect(howFarOf([paused, running])).toBe('running')
    expect(requestBar('downloading', [paused])).toEqual({ state: 'paused' })
  })
  test('downloading with a summed speed of 0: stalled; one moving among them: running', () => {
    expect(howFarOf([job({ speedBps: 0 })])).toBe('stalled')
    expect(howFarOf([job({ speedBps: 0 }), queued])).toBe('stalled')
    expect(howFarOf([job({ speedBps: 0 }), job({ speedBps: 10 })])).toBe('running')
  })
  test('one failed and one running: what the running one says; a failed one alone: none', () => {
    expect(howFarOf([job({ state: 'failed' }), running])).toBe('running')
    expect(howFarOf([job({ state: 'failed' }), queued])).toBe('queued')
    expect(howFarOf([job({ state: 'failed' })])).toBeNull()
  })
  test('no download: none', () => {
    expect(howFarOf([])).toBeNull()
  })
  test('its per cent is of the bytes of all under way where each reports its size, else the first one’s', () => {
    expect(downloadsPercent([job({ state: 'queued', bytesDone: 0, bytesTotal: 1000 }), job({ bytesDone: 1000, bytesTotal: 1000 })])).toBe(50)
    expect(downloadsPercent([job({ state: 'failed', bytesDone: 0, bytesTotal: 9000 }), job({ bytesDone: 500, bytesTotal: 1000 })])).toBe(50)
    expect(downloadsPercent([job({ bytesTotal: 0, progressPct: 33 }), job({ bytesDone: 500, bytesTotal: 1000 })])).toBe(33)
    // a paused download's bytes count as a download that is not done
    expect(downloadsPercent([job({ state: 'paused', bytesDone: 250, bytesTotal: 1000 }), job({ bytesDone: 750, bytesTotal: 1000 })])).toBe(50)
    expect(downloadsPercent([])).toBeNull()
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
  test('a stalled or queued bar is drawn paused and gives the name and the per cent alone: the status is the state column’s', () => {
    const stalled = dom(renderToStaticMarkup(<Progress name="Sample" value={40} bar={downloadBar(job({ speedBps: 0 }))} />))
    expect(stalled.querySelector('.nc-progress')?.getAttribute('data-state')).toBe('paused')
    expect(bar(stalled).getAttribute('aria-valuetext')).toBe('40%')
    expect(stalled.querySelector('.nc-progress__words:not(.nc-progress__percent)')).toBeNull()
    const queued = dom(renderToStaticMarkup(<Progress name="Sample" value={0} bar={downloadBar(job({ state: 'queued', speedBps: 0, progressPct: 0 }))} />))
    expect(queued.querySelector('.nc-progress')?.getAttribute('data-state')).toBe('paused')
    expect(bar(queued).getAttribute('aria-valuetext')).toBe('0%')
  })
  test('a failed bar is failed, keeps its name and value, and is spoken as its per cent alone, not "stopped at"', () => {
    const el = dom(renderToStaticMarkup(<Progress name="Sample" value={40} bar={downloadBar(job({ state: 'failed' }))} />))
    expect(el.querySelector('.nc-progress')?.getAttribute('data-state')).toBe('failed')
    expect(bar(el).getAttribute('aria-label')).toBe('Sample')
    expect(bar(el).value).toBe(40)
    expect(bar(el).getAttribute('aria-valuetext')).toBe('40%')
    expect(el.querySelector('.nc-progress__message')).toBeNull()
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
  test('one status per row: the state column says stalled or failed, the bar writes no status text', () => {
    const el = dom(html([job({ state: 'queued', speedBps: 0 }), job({ clientJobId: 'j2', speedBps: 0 }), job({ clientJobId: 'j3', state: 'failed' })]))
    const rows = [...el.querySelectorAll('tbody tr')]
    expect(rows.map((r) => r.querySelector('.nc-status')?.textContent?.replace(/^.*?:/, '').trim())).toEqual(['queued', 'stalled', 'failed'])
    expect(el.querySelector('.nc-progress__message')).toBeNull()
    // the paused look has no word of its own here: the bar's only text is the per cent
    expect([...el.querySelectorAll('.nc-progress__words:not(.nc-progress__percent)')]).toHaveLength(0)
    expect([...el.querySelectorAll('progress')].map((p) => p.getAttribute('aria-valuetext'))).toEqual(['40%', '40%', '40%'])
    expect([...el.querySelectorAll('.nc-progress')].map((b) => b.getAttribute('data-state'))).toEqual(['paused', 'paused', 'failed'])
  })
})
