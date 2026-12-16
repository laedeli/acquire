import { renderToStaticMarkup } from 'react-dom/server'
import type { ReactElement } from 'react'
import { Language } from '@nalet/design-system'
import { afterEach, describe, expect, test, vi } from 'vitest'
import type { ClientStatus } from '../lib/api'
import { words } from '../lib/words'
import { ClientTable, DATE_WITH_TIME, DateOrEmpty, TitleLink, clientDetailValue, clientErrorFacts } from './Bits'

const client = (more: Partial<ClientStatus> = {}): ClientStatus => ({ id: 'client-1', name: 'client-1', reachable: true, down_bps: 0, up_bps: 0, paused: false, ...more })

describe('the clients’ own numbers over the downloads', () => {
  test('a number a client does not have is nothing, and so is an empty one', () => {
    expect(clientDetailValue(client({ detail: { servers: '2' } }), 'servers')).toBe('2')
    expect(clientDetailValue(client({ detail: { servers: '' } }), 'servers')).toBeUndefined()
    expect(clientDetailValue(client(), 'servers')).toBeUndefined()
  })
  test('the table shows the empty mark read "no value" where a number is missing, never "no size"', () => {
    const html = renderToStaticMarkup(<ClientTable clients={[client({ detail: { active_news_servers: '2' } }), client({ id: 'client-2', name: 'client-2' })]} />)
    expect(html).toContain(words.downloads.noValue)
    expect(html).not.toContain(words.downloads.noSize)
  })
  test('the error a client reports is a fact of its row’s details, and a client without one has none', () => {
    expect(clientErrorFacts(client({ reachable: false, error: 'connection refused' }))).toEqual([{ id: 'reason', name: 'reason', value: 'connection refused' }])
    expect(clientErrorFacts(client())).toEqual([])
    expect(clientErrorFacts(client({ error: '' }))).toEqual([])
  })
})

describe('a name that opens a title’s page', () => {
  test('is the system’s text link, with no class or look of the console’s own', () => {
    const html = renderToStaticMarkup(<TitleLink id="series:7">The Name</TitleLink>)
    expect(html).toMatch(/^<a [^>]*class="nc-link"/)
    expect(html).toContain('href=')
    expect(html).toContain('The Name')
  })
})

describe('a date with its time of day', () => {
  test('is the one form with hours and minutes; without a time it is the date alone', () => {
    const iso = '2026-12-15T14:05:00Z'
    const withTime = renderToStaticMarkup(<DateOrEmpty value={iso} read="no date" time />)
    const dateOnly = renderToStaticMarkup(<DateOrEmpty value={iso} read="no date" />)
    const shown = (html: string) => /<time[^>]*>([^<]*)<\/time>/.exec(html)?.[1] ?? ''
    expect(shown(withTime)).toMatch(/\d{2}:\d{2}/)
    expect(shown(dateOnly)).not.toMatch(/\d{2}:\d{2}/)
    expect(DATE_WITH_TIME).toMatchObject({ hour: '2-digit', minute: '2-digit' })
  })
  test('none is the shared empty mark', () => {
    expect(renderToStaticMarkup(<DateOrEmpty value={null} read="not finished" time />)).toContain('not finished')
  })
})

// The date cell keeps one formatter per language tag, so each zone has its own tag here.
const ZONES = { 'America/New_York': 'en-IE', 'Asia/Tokyo': 'en-AU' } as const
const inZone = (zone: keyof typeof ZONES, el: ReactElement) => {
  vi.stubEnv('TZ', zone)
  const html = renderToStaticMarkup(<Language lang={ZONES[zone]}>{el}</Language>)
  return { text: /<time[^>]*>([^<]*)<\/time>/.exec(html)?.[1] ?? '', title: /<time[^>]*title="([^"]*)"/.exec(html)?.[1] ?? '', html }
}

describe('a day without a time of day', () => {
  afterEach(() => vi.unstubAllEnvs())
  const DAYS = ['2026-12-20', '2026-12-20T00:00:00Z', '2026-12-20T00:00:00.000Z', '2026-12-20T00:00:00.000000Z']
  test.each(Object.keys(ZONES) as (keyof typeof ZONES)[])('is that day in %s, in both forms, and its tooltip has no time', (zone) => {
    for (const value of DAYS) {
      const { text, title } = inZone(zone, <DateOrEmpty value={value} read="no date" day />)
      expect(text, value).toBe('20 Dec 2026')
      expect(title, value).not.toMatch(/\d:\d\d/)
    }
  })
  test('with another time of day it is a moment: it follows the zone, and is not cut', () => {
    const value = '2026-12-20T15:30:00Z'
    expect(inZone('America/New_York', <DateOrEmpty value={value} read="no date" day />).text).toBe('20 Dec 2026')
    expect(inZone('Asia/Tokyo', <DateOrEmpty value={value} read="no date" day />).text).toBe('21 Dec 2026')
    const late = '2026-12-20T23:00:00Z'
    expect(inZone('Asia/Tokyo', <DateOrEmpty value={late} read="no date" day />).text).toBe('21 Dec 2026')
  })
  test('a moment follows the zone', () => {
    expect(inZone('America/New_York', <DateOrEmpty value="2026-12-20T00:00:00Z" read="no date" />).text).toBe('19 Dec 2026')
    expect(inZone('Asia/Tokyo', <DateOrEmpty value="2026-12-20T00:00:00Z" read="no date" />).text).toBe('20 Dec 2026')
    expect(inZone('Asia/Tokyo', <DateOrEmpty value="2026-12-20T15:30:00Z" read="no date" time />).text).toMatch(/21 Dec 2026, (00|24):30/)
  })
  test('a day with no value shows the empty text', () => {
    const html = renderToStaticMarkup(<DateOrEmpty value={null} read="no date" day />)
    expect(html).toContain('no date')
    expect(html).not.toContain('<time')
    expect(renderToStaticMarkup(<DateOrEmpty value="" read="no date" day />)).toContain('no date')
  })
})
