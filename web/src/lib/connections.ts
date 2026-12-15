// What the clients and search sources views say of a connection, as values: the gateway's status and revisions, what a
// test came to, a source's health, and how many sources are enabled. The views draw these; nothing here is a sentence.
import type { ClientList, ClientTestResult, DownloadClient, Source, SourceTestResult } from './api'
import { formatCount } from '@nalet/design-system'
import { clientStateWords, gatewayStatusWords, sourceHealthWords, words } from './words'

export type { Fact } from './requests'
import type { Fact } from './requests'

/** The gateway's one status: the first that holds, from not configured to in sync. */
export function gatewayStatusOf(s: ClientList['sync']): keyof typeof gatewayStatusWords {
  if (!s.configured) return 'notConfigured'
  if (!s.checked) return 'notChecked'
  if (!s.reachable) return 'unreachable'
  if (!s.configApi) return 'noConfigApi'
  if (s.gatewayRevision !== s.revision) return 'outOfSync'
  if (s.errors && s.errors.length) return 'refused'
  return 'inSync'
}

/**
 * What the clients view says of the gateway, over the list: its status, the revision stored here, the one the gateway
 * runs where it is another, the clients it refused, and whether the key that seals the credentials is set.
 */
export function gatewayFacts(list: Pick<ClientList, 'sync' | 'keyConfigured'>): Fact[] {
  const G = words.clients.gateway
  const s = list.sync
  const status = gatewayStatusOf(s)
  const out: Fact[] = [{ id: 'gateway', name: G.status, value: gatewayStatusWords[status] }]
  if (s.configured && s.checked) out.push({ id: 'revision', name: G.revision, value: formatCount(s.revision) })
  if (status === 'outOfSync') out.push({ id: 'gatewayRevision', name: G.gatewayRevision, value: formatCount(s.gatewayRevision) })
  if (status === 'refused') out.push({ id: 'refused', name: G.refused, value: (s.errors ?? []).map((e) => e.id).join(', ') })
  out.push({ id: 'key', name: G.key, value: list.keyConfigured ? G.set : G.notSet })
  return out
}

/** A client's one state in the list: disabled, refused by the gateway, not yet read, reachable or not. */
export function clientStateOf(c: Pick<DownloadClient, 'enabled' | 'applyError' | 'status'>): keyof typeof clientStateWords {
  if (!c.enabled) return 'disabled'
  if (c.applyError) return 'refused'
  if (!c.status) return 'noStatus'
  return c.status.reachable ? 'reachable' : 'unreachable'
}

/** The reason that stands under a state: the gateway's refusal, or why a client is not reachable; nothing for the rest. */
export function clientReason(c: Pick<DownloadClient, 'enabled' | 'applyError' | 'status'>): string {
  const state = clientStateOf(c)
  if (state === 'refused') return c.applyError ?? ''
  if (state === 'unreachable') return c.status?.error ?? ''
  return ''
}

/** What a client's test came to: its result, its version where it has one, and the reason where it failed. */
export function clientTestFacts(r: Pick<ClientTestResult, 'reachable' | 'version' | 'error'>): Fact[] {
  const T = words.clients.test
  const out: Fact[] = [{ id: 'result', name: T.result, value: r.reachable ? T.reachable : T.unreachable }]
  if (r.reachable && r.version) out.push({ id: 'version', name: T.version, value: r.version })
  if (!r.reachable && r.error) out.push({ id: 'reason', name: T.reason, value: r.error })
  return out
}

/**
 * What a source's test came to: its result, the releases a sample search found, a site definition's first titles, and
 * the reason or the source's own words where there are some.
 */
export function sourceTestFacts(r: SourceTestResult): Fact[] {
  const T = words.sources.test
  const out: Fact[] = [{ id: 'result', name: T.result, value: r.ok ? T.answers : T.failed }]
  if (!r.message && r.ok) out.push({ id: 'releases', name: T.releases, value: formatCount(r.items) })
  if (r.titles?.length) out.push({ id: 'titles', name: T.titles, value: r.titles.slice(0, 3).join(', ') })
  const why = r.message || (r.ok ? '' : r.error || r.capsError || '')
  if (why) out.push({ id: 'why', name: r.ok ? T.note : T.reason, value: why })
  return out
}

/** A source's one health term of the list. */
export function sourceHealthOf(s: Pick<Source, 'health'>): keyof typeof sourceHealthWords {
  switch (s.health.state) {
    case 'disabled':
      return 'disabled'
    case 'key':
      return 'keyUnreadable'
    case 'backoff':
      return 'backingOff'
    case 'limit':
      return 'limitReached'
    case 'failing':
      return 'failing'
    case 'cannot-run':
      return 'cannotRun'
    case 'login':
      return 'loginFailed'
    case 'ok':
      return 'ok'
  }
  return 'unknown'
}

/** The facts under a source's health: until when it backs off (a time, as the page reads times), and how often it failed. */
export function sourceHealthFacts(s: Pick<Source, 'health'>, time: (iso: string | null) => string): Fact[] {
  const H = words.sources.health
  const out: Fact[] = []
  if (s.health.state === 'backoff' && s.health.backoffUntil) out.push({ id: 'until', name: H.until, value: time(s.health.backoffUntil) })
  if (s.health.state === 'failing') out.push({ id: 'failures', name: H.failures, value: formatCount(s.health.failures) })
  return out
}

/** When a source's API key was stored: nothing for a source that needs none (a site definition) or has none stored, so the details leave the fact out. */
export const keyStoredAt = (s: Pick<Source, 'kind' | 'apiKey'>): string | null => (s.kind !== 'definition' && s.apiKey.set && s.apiKey.updatedAt ? s.apiKey.updatedAt : null)

/** The enabled sources by protocol, as facts: how many of each, and none as 0. */
export function enabledFacts(sources: Pick<Source, 'enabled' | 'protocol'>[]): Fact[] {
  const E = words.sources.enabled
  const on = sources.filter((s) => s.enabled)
  return [
    { id: 'usenet', name: E.usenet, value: formatCount(on.filter((s) => s.protocol === 'usenet').length) },
    { id: 'torrent', name: E.torrent, value: formatCount(on.filter((s) => s.protocol === 'torrent').length) },
  ]
}

/** What a source of a protocol is called to a person: "NZB" for usenet. */
export const protocolName = (p: string): string => (p === 'usenet' ? words.sources.nzb : p)

const unlimited = (used: number, limit: number | null) => (limit ? `${formatCount(used)} of ${formatCount(limit)}` : formatCount(used))

/**
 * What a source's row says beyond its columns, each a name and a value: where it is asked, what it is (the server's own
 * name, or the site definition's id, type and login), the categories of movies and shows, and what it spent today of
 * its limits. Health, the reason of a failure and a test's result follow in the view, which owns them.
 */
export function sourceFacts(s: Source): Fact[] {
  const W = words.sources
  const out: Fact[] = [{ id: 'address', name: W.facts.address, value: s.baseUrl.replace(/\/+$/, '') + s.apiPath }]
  if (s.kind === 'definition' && s.definition) {
    out.push(
      { id: 'definitionId', name: W.definition.id, value: s.definition.id },
      { id: 'definitionType', name: W.definition.type, value: s.definition.type || W.definition.site },
      { id: 'login', name: W.definition.login, value: s.definition.login },
    )
  } else if (s.caps?.server.title) out.push({ id: 'server', name: W.caps.server, value: s.caps.server.title })
  out.push(
    { id: 'movies', name: W.categories.movies, value: s.categories.movie.join(', ') || W.categories.all },
    { id: 'tv', name: W.categories.tv, value: s.categories.tv.join(', ') || W.categories.all },
    { id: 'queries', name: W.usage.queries, value: unlimited(s.usage.queries, s.queryLimitDay) },
    { id: 'downloads', name: W.usage.downloads, value: unlimited(s.usage.grabs, s.grabLimitDay) },
  )
  return out
}

/** What a client's row says beyond its columns: where it is reached, its folders as the client and acquire see them, its priority and why it is not reached. */
export function clientFacts(c: DownloadClient): Fact[] {
  const W = words.clients
  const out: Fact[] = [{ id: 'address', name: W.columns.address, value: c.baseUrl }]
  if (c.remotePath) out.push({ id: 'saveFolder', name: W.columns.saveFolder, value: c.remotePath })
  if (c.localPath) out.push({ id: 'acquireFolder', name: W.columns.acquireFolder, value: c.localPath })
  else if (c.remotePath) out.push({ id: 'acquireFolder', name: W.columns.acquireFolder, value: W.same })
  out.push({ id: 'priority', name: W.columns.priority, value: formatCount(c.priority) })
  const reason = clientReason(c)
  if (reason) out.push({ id: 'reason', name: W.columns.reason, value: reason })
  return out
}
