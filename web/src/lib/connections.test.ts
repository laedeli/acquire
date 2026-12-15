import { describe, expect, test } from 'vitest'
import type { ClientList, DownloadClient, Source } from './api'
import { clientReason, clientStateOf, clientTestFacts, enabledFacts, gatewayFacts, gatewayStatusOf, keyStoredAt, protocolName, sourceHealthFacts, sourceHealthOf, sourceTestFacts } from './connections'
import { clientStateWords, gatewayStatusWords, sourceHealthWords } from './words'

const sync = (more: Partial<ClientList['sync']> = {}): ClientList['sync'] => ({ configured: true, checked: true, reachable: true, configApi: true, revision: 4, gatewayRevision: 4, applied: [], errors: null, ...more })

describe('the gateway’s status', () => {
  test('is the first that holds, from not configured to in sync', () => {
    expect(gatewayStatusOf(sync({ configured: false }))).toBe('notConfigured')
    expect(gatewayStatusOf(sync({ checked: false }))).toBe('notChecked')
    expect(gatewayStatusOf(sync({ reachable: false }))).toBe('unreachable')
    expect(gatewayStatusOf(sync({ configApi: false }))).toBe('noConfigApi')
    expect(gatewayStatusOf(sync({ gatewayRevision: 3 }))).toBe('outOfSync')
    expect(gatewayStatusOf(sync({ errors: [{ id: 'client-2', message: 'x' }] }))).toBe('refused')
    expect(gatewayStatusOf(sync())).toBe('inSync')
    expect(Object.keys(gatewayStatusWords)).toHaveLength(7)
  })
  test('has facts: its status, the revisions where they are known, the clients refused, the key', () => {
    expect(gatewayFacts({ sync: sync(), keyConfigured: true }).map((f) => `${f.name}=${f.value}`)).toEqual(['gateway=in sync', 'revision=4', 'ACQUIRE_CONFIG_KEY=set'])
    expect(gatewayFacts({ sync: sync({ gatewayRevision: 3 }), keyConfigured: false }).map((f) => `${f.name}=${f.value}`)).toEqual([
      'gateway=out of sync', 'revision=4', 'gateway revision=3', 'ACQUIRE_CONFIG_KEY=not set',
    ])
    expect(gatewayFacts({ sync: sync({ errors: [{ id: 'a', message: '' }, { id: 'b', message: '' }] }), keyConfigured: true }).find((f) => f.id === 'refused')?.value).toBe('a, b')
    expect(gatewayFacts({ sync: sync({ configured: false }), keyConfigured: true }).map((f) => f.id)).toEqual(['gateway', 'key'])
  })
})

describe('a client’s state', () => {
  const c = (more: Partial<DownloadClient> = {}) => ({ enabled: true, applyError: '', status: { name: 'a', reachable: true, down_bps: 0, up_bps: 0, paused: false }, ...more }) as DownloadClient
  test('is one term of the list', () => {
    expect(clientStateOf(c({ enabled: false }))).toBe('disabled')
    expect(clientStateOf(c({ applyError: 'refused it' }))).toBe('refused')
    expect(clientStateOf(c({ status: undefined }))).toBe('noStatus')
    expect(clientStateOf(c())).toBe('reachable')
    expect(clientStateOf(c({ status: { name: 'a', reachable: false, error: 'timeout', down_bps: 0, up_bps: 0, paused: false } }))).toBe('unreachable')
    expect(Object.values(clientStateWords)).toEqual(['disabled', 'refused', 'no status', 'reachable', 'unreachable'])
  })
  test('has a reason only where it was refused or is not reachable', () => {
    expect(clientReason(c({ applyError: 'refused it' }))).toBe('refused it')
    expect(clientReason(c({ status: { name: 'a', reachable: false, error: 'timeout', down_bps: 0, up_bps: 0, paused: false } }))).toBe('timeout')
    expect(clientReason(c())).toBe('')
    expect(clientReason(c({ enabled: false, applyError: 'x' }))).toBe('')
  })
  test('a test is a result, a version where there is one, and the error where it failed', () => {
    expect(clientTestFacts({ reachable: true, version: '4.6', error: '' }).map((f) => `${f.name}=${f.value}`)).toEqual(['result=reachable', 'version=4.6'])
    expect(clientTestFacts({ reachable: true, version: '', error: '' }).map((f) => f.name)).toEqual(['result'])
    expect(clientTestFacts({ reachable: false, version: '', error: 'connection refused' }).map((f) => `${f.name}=${f.value}`)).toEqual(['result=unreachable', 'reason=connection refused'])
    // an error string next to a reachable result is not shown: the client answered
    expect(clientTestFacts({ reachable: true, version: '4.6', error: 'stale warning' }).map((f) => f.name)).toEqual(['result', 'version'])
  })
})

const source = (more: Partial<Source> = {}): Source => ({ enabled: true, protocol: 'usenet', health: { state: 'ok', failures: 0, backoffUntil: null, lastError: '' }, ...more }) as Source

describe('a source', () => {
  test('has one health term of the list', () => {
    const by = (state: Source['health']['state']) => sourceHealthOf(source({ health: { state, failures: 1, backoffUntil: null, lastError: '' } }))
    expect(by('ok')).toBe('ok')
    expect(by('disabled')).toBe('disabled')
    expect(by('key')).toBe('keyUnreadable')
    expect(by('backoff')).toBe('backingOff')
    expect(by('limit')).toBe('limitReached')
    expect(by('failing')).toBe('failing')
    expect(by('cannot-run')).toBe('cannotRun')
    expect(by('login')).toBe('loginFailed')
    expect(Object.keys(sourceHealthWords)).toHaveLength(9)
  })
  test('a health state the list does not know reads "unknown", never "ok"', () => {
    const by = (state: string) => sourceHealthOf(source({ health: { state: state as Source['health']['state'], failures: 0, backoffUntil: null, lastError: '' } }))
    expect(by('something new')).toBe('unknown')
    expect(by('')).toBe('unknown')
    expect(sourceHealthWords.unknown).toBe('unknown')
  })
  test('its key is dated only where one is stored: a site definition needs none', () => {
    const key = (kind: Source['kind'], set: boolean) => keyStoredAt({ kind, apiKey: { set, updatedAt: '2026-11-01T10:00:00Z' } } as Source)
    expect(key('newznab', true)).toBe('2026-11-01T10:00:00Z')
    expect(key('newznab', false)).toBeNull()
    expect(key('definition', true)).toBeNull()
    expect(key('definition', false)).toBeNull()
  })
  test('says until when it backs off and how often it failed, each a fact, with the time as the page reads times', () => {
    const t = (iso: string | null) => `at ${iso}`
    expect(sourceHealthFacts(source({ health: { state: 'backoff', failures: 2, backoffUntil: 'T', lastError: '' } }), t)).toEqual([{ id: 'until', name: 'until', value: 'at T' }])
    expect(sourceHealthFacts(source({ health: { state: 'failing', failures: 3, backoffUntil: null, lastError: '' } }), t)).toEqual([{ id: 'failures', name: 'failures', value: '3' }])
    expect(sourceHealthFacts(source(), t)).toEqual([])
  })
  test('a test is a result, the releases found, the first titles and the reason', () => {
    expect(sourceTestFacts({ ok: true, items: 12 }).map((f) => `${f.name}=${f.value}`)).toEqual(['result=answers', 'releases=12'])
    expect(sourceTestFacts({ ok: false, items: 0, error: 'HTTP 401' }).map((f) => `${f.name}=${f.value}`)).toEqual(['result=failed', 'releases=0'.replace('releases=0', 'reason=HTTP 401')])
    const d = sourceTestFacts({ ok: true, items: 0, message: 'login ok, 3 found', titles: ['A', 'B', 'C', 'D'] })
    expect(d.map((f) => `${f.name}=${f.value}`)).toEqual(['result=answers', 'titles=A, B, C', 'note=login ok, 3 found'])
    for (const f of [...d, ...sourceTestFacts({ ok: false, items: 0, capsError: 'x' })]) expect(f.value).not.toContain('·')
  })
  test('the enabled ones are counted by protocol, a zero as 0', () => {
    expect(enabledFacts([source(), source({ protocol: 'torrent', enabled: false })]).map((f) => `${f.name}=${f.value}`)).toEqual(['usenet enabled=1', 'torrent enabled=0'])
  })
  test('usenet is called NZB, a torrent a torrent', () => {
    expect(protocolName('usenet')).toBe('NZB')
    expect(protocolName('torrent')).toBe('torrent')
  })
})
