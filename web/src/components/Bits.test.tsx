import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, test } from 'vitest'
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
