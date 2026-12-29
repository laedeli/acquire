// The acquire REST surface. Every call carries the signed-in user's bearer;
// a 401 means the session lapsed, which the portal shell handles by signing
// the user in again.
import { words } from './words'

// What the console reads from /api/config: the realm role that makes a user an
// admin, and whether "find & grab" has a source and a client to work with.
export interface Config {
  adminRole: string
  autoGrab: boolean
  /** The repository whose docs the console links to (the server's setting, https or http). */
  docsUrl?: string
  /** The commit the server was built from; empty where it does not know it. */
  commit?: string
}

export interface Wanted {
  id: string
  tmdbId: number
  mediaType: string
  title: string
  year: number
  posterUrl: string
  /** The asker's account id: an admin gets it on every request, anyone else on their own alone. */
  requestedBy?: string
  /**
   * Who asked for it, by name, and where a request an admin handed over came from: an admin's to see on every
   * request, anyone else's on their own alone; none for a request from before, or made without a token.
   */
  requestedByName?: string
  requestedVia?: string
  requestedAt: string
  /** For a request that follows its title: following, waiting, pending, downloading, packaging, fulfilled, failed, awaiting (an admin's approval), declined. */
  status: string
  detail: string
  /** Of a request that follows no title: the reason as a code with its values, where the server knows the sentence. */
  cause?: TargetCause
  itemId: string
  updatedAt: string
  /** The title the request follows: a series' episodes or a movie acquire tracks because it was asked for. */
  titleId?: string
  /** An admin's word on a request that follows its title; none for one that follows nothing. */
  approval?: 'awaiting' | 'approved' | 'declined'
  decidedAt?: string
  /** Who decided it: "rule:" and the rule's id where a rule approved it. */
  decidedBy?: string
  /** The name of the rule that approved it, as it was named then. */
  ruleName?: string
  /** Why a request awaiting approval waits for an admin where a rule could not approve it: a code and its values. */
  wait?: WaitReason
  progress?: RequestProgress
  /** Of a series: whether exact air times are read and used (the policy in force). */
  exactAirTimes?: boolean
  /** Of a movie: when it is searched from (the policy in force); none for one without a window. */
  searchedFrom?: string
  /** Of a movie: whether its search start was still ahead when the list was read (the server's clock). */
  searchAhead?: boolean
  /** Whether what the request waits for is grabbed on its own: the search and grab settings, and the request approved. */
  autoGrab?: boolean
  /** Of a series: whether the episodes that aired before it was asked for are grabbed on their own too, not only new ones. */
  autoGrabAired?: boolean
}

/**
 * Why a request awaiting approval waits for an admin: a code of a fixed list (seasonsUnknown, seasonsOverRule,
 * weeklyLimit, startFailed, releasesOverRule, heldHidden, other) with the values it shows beside it, each where the
 * server has it.
 */
export interface WaitReason {
  code: string
  /** The series' own number of seasons, and the number the rule approves (seasonsOverRule). */
  seasons?: number
  seasonsAllowed?: number
  /** The rule's approvals a week for one person (weeklyLimit). */
  weeklyLimit?: number
  /** The largest release in MB, and the highest picture quality the rule allows (releasesOverRule), each where it sets one. */
  sizeAllowedMb?: number
  qualityAllowed?: string
  /** The catalog's item the library holds and the requester may not be told of, and the name of its library, where the
   *  server could read it (heldHidden, an admin's alone). */
  itemId?: string
  library?: string
  /** The stored text as it is (other). */
  text?: string
}

/**
 * Why a target is as it is, as a code and the values it shows: the server's detail sentence as a fixed list (see
 * targetCauseWords), beside the sentence, which is sent as it was. A number is sent where the code has one, 0 included;
 * `text` is the other system's own error text, an admin's alone. A sentence the server has no code for has no cause.
 */
export interface TargetCause {
  code: string
  downloads?: number
  downloadLimit?: number
  client?: string
  source?: string
  releasesFound?: number
  tooEarly?: number
  tries?: number
  file?: string
  /** What acquire saw of the file the library plays, of a file the catalog refused as held already: notChecked, same. */
  libraryFile?: string
  episodesCovered?: number
  episodesAllowed?: number
  release?: string
  /** How many times the target's release failed it in a row, of a cause told with its failures. */
  failures?: number
  /** What the sentence around the reason of a grab that was not made says: searchedLater, releaseBlocked; absent for neither. */
  outcome?: string
  /** The status the source answered the release file with, or the gateway answered an add with. */
  httpStatus?: number
  /** The time of day a source backs off until, as the sentence says it. */
  until?: string
  /** The largest size a release file may have, as the sentence says it. */
  sizeLimit?: string
  /** The volume a size is about (downloads, library), and the sizes as the sentence says them. */
  volume?: string
  needed?: string
  free?: string
  reserve?: string
  /** The kind of release no download client handles. */
  protocol?: string
  /** How many release downloads a source allows in a day. */
  limit?: number
  text?: string
}

/** Why the last read of a title's data failed: a code (notConfigured, noAnswer, unknownTitle, unreadable, saveFailed, other); the other system's own error text for an admin alone. */
export interface ReadError {
  code: string
  text?: string
}

/** Why the last read of a series' air times failed: a code (noLookupId, unknownSeries, seriesGone, noAnswer, unreadable, otherSeries, other); the other series' name, and the other system's own error text for an admin alone. */
export interface AirTimesError {
  code: string
  matchedSeries?: string
  text?: string
}

/** How far acquire is with the title a request follows. */
export interface RequestProgress {
  kind: 'series' | 'movie'
  tmdbStatus?: string
  /** The series still runs: more episodes are to come. */
  running: boolean
  /** No automatic grab takes anything of it: its releases name no season and episode acquire can tell (an anime, a daily show). */
  handsOff?: boolean
  /** A request created the title; how many seasons TMDB lists of a series; whether its episodes were read. */
  fromRequest?: boolean
  seasons?: number
  episodesRead?: boolean
  inventoryAt: string | null
  /** Why the last read of the title's data failed, as a code (none: it did not). */
  readError?: ReadError
  /** When the title's data is read again: sent only beside a code whose next read is dated. */
  inventoryRetryAt?: string
  /** Whether a next read of the title's data is dated at all: what a read that failed shows under. */
  readDated?: boolean
  /** When a series' air times were last read (none: never), and why the last read failed, as a code; whether they were read by the rules of this version; how many of its episodes wait for the schedule source. */
  scheduleAt?: string
  airTimesError?: AirTimesError
  airTimesRead?: boolean
  airTimeHolds?: number
  holdingsKnown: boolean
  /** Of a series' monitored episodes. */
  episodes: number
  held: number
  playable: number
  onTheWay: number
  missing: number
  failed: number
  unaired: number
  /**
   * The next episode: airDate is when it airs (an exact air time, or the air day at midnight UTC); searchedFrom is when
   * an automatic grab may take it, the server's, and absent where none would.
   */
  next?: { season: number; episode: number; title?: string; airDate: string; searchedFrom?: string }
  /** A movie's one target: its state, and the grab under way for it (grabId). */
  movie?: {
    state: string
    /** Why the target is in its state: the grab, the reason it failed. */
    detail?: string
    /** The same as a code with its values, where the server knows the sentence. */
    cause?: TargetCause
    grabId?: string
    windowAt?: string
    airDate?: string
    releaseKind?: string
    releasePending?: boolean
    /** The last search: found, none, error, seen; none where it was never searched. */
    searchOutcome?: string
  }
}

export interface Download {
  adapter: string
  clientJobId: string
  wantedId: string
  title: string
  state: string
  nativeState: string
  progressPct: number
  bytesDone: number
  bytesTotal: number
  speedBps: number
  etaSec: number | null
  seeders: number | null
  leechers: number | null
  health: number | null
  error: string
  startedAt: string
  updatedAt: string
  finishedAt: string | null
  /** Its import stopped (it failed too often, or the catalog refused it): an admin may start it again. */
  importStopped?: boolean
  /** The tracked title a download of a target grab is bound to; absent for a request's download. */
  titleId?: string
}

export interface ClientStatus {
  id?: string
  type?: string
  name: string
  reachable: boolean
  error?: string
  down_bps: number
  up_bps: number
  paused: boolean
  free_disk_bytes?: number
  detail?: Record<string, string>
}

export interface Candidate {
  title: string
  indexer: string
  protocol: string
  size: number
  seeders: number
  adapter: string
  /** The release link with its credentials removed — for display only. */
  source: string
  reason: string
  best: boolean
  score: number
  rejected: boolean
  resolution: string
  codec: string
  sourceType: string
  indexerId?: number
  guid?: string
  /** Opaque reference a grab sends back; the server resolves the real link. */
  release?: string
  /** How a target's typed search found it (id | coords | text) and what matched. */
  stage?: string
  matchedVia?: string
  /** For a target's search: the episodes the release holds (S04E07, S04E07-E08, S01) and whether it is a season pack. */
  covers?: string
  pack?: boolean
  /** When the source says it published the release. */
  pubDate?: string
}

/** A source that did not answer, with the code of why (a string: an older or newer server may send another). */
export interface NoAnswer {
  name: string
  code: string
}

/** A search's answer: what arrived, and which sources did not answer. */
export interface SearchResult {
  candidates: Candidate[]
  incomplete: string[]
  /** Why, for each source of `incomplete`; absent from an older server. */
  incompleteBy?: NoAnswer[]
}

/**
 * A grab's answer: the targets queued, how many were left out, and why: a count for each reason the server names
 * (inLibrary, onTheWay, awaiting, notFound), absent from an older server.
 */
export interface GrabAnswer {
  queued: string[]
  skipped: number
  skippedBy?: Record<string, number>
}

export interface DiscoverHit {
  tmdbId: number
  mediaType: string
  title: string
  year: number
  posterUrl: string
  overview: string
  inLibrary: boolean
}

/**
 * A title's page (GET /api/discover/movie/{id}, /api/discover/tv/{id}): what
 * TMDB says of it, and what acquire holds or wants of it. Images are TMDB's
 * at the sizes the page draws them.
 */
export interface TitlePage {
  tmdbId: number
  mediaType: 'movie' | 'series'
  title: string
  originalTitle?: string
  year: number
  overview: string
  tagline?: string
  genres: string[]
  /** A movie's minutes, or a series' episode's. */
  runtime?: number
  releaseDate?: string
  firstAirDate?: string
  lastAirDate?: string
  /** TMDB's word: Released, In Production …; Returning Series, Ended, Canceled …. */
  status?: string
  certification?: string
  posterUrl: string
  backdropUrl: string
  voteAverage: number
  voteCount: number
  cast: CastMember[]
  directors?: string[]
  creators?: string[]
  networks?: string[]
  seasonCount?: number
  episodeCount?: number
  /** A series' seasons in order, specials last (and only once some of them aired). */
  seasons?: PageSeason[]
  /** The YouTube video of its trailer. */
  trailerKey?: string
  /** The titles TMDB recommends with it, and the ones it finds alike: twenty of each at the most, in TMDB's order. */
  recommendations: RelatedTitle[]
  similar: RelatedTitle[]
  /** The catalog's answer, as a discovery hit carries it. */
  inLibrary: boolean
  libraryState: string
  /** The discovery card's rule: a role that may request, and a title the library does not hold. */
  canRequest: boolean
  /** The request there is, as the requests view reads it now. */
  request: PageRequest | null
  acquire: TitleState
}

export interface CastMember {
  name: string
  character?: string
  profileUrl?: string
}

/** A title a title's page points to, as a discovery card shows it; posterUrl is empty when TMDB has none. */
export interface RelatedTitle {
  tmdbId: number
  mediaType: 'movie' | 'series'
  title: string
  year: number
  posterUrl: string
}

export interface PageSeason {
  number: number
  name: string
  episodeCount: number
  airDate?: string
  posterUrl?: string
  special?: boolean
  /** What acquire tracks of the season; null: nothing. */
  acquire: TitlePart | null
  /** The season's one status, the server's (the library's rule told of the season); none for the specials, for a title acquire does not track and from a server that does not say it. */
  status?: LibraryStatus
}

/** Of a season, or a title: its targets, held (and playable), on the way, missing, whose last grab failed, not aired yet. */
export interface TitlePart {
  episodes: number
  held: number
  playable: number
  onTheWay: number
  missing: number
  failed: number
  unaired: number
}

export interface PageRequest {
  id: string
  status: string
  detail: string
  /** As the requests view has it (Wanted). */
  cause?: TargetCause
  approval?: 'awaiting' | 'approved' | 'declined'
  requestedAt: string
  /** This person asked for it. */
  mine: boolean
  /** Who asked for it, by name, and where it came from, as the requests view has them (Wanted). */
  requestedByName?: string
  requestedVia?: string
  /** The typed fields of a request that follows a title, as the requests view has them (Wanted): what its details read. */
  decidedBy?: string
  ruleName?: string
  wait?: WaitReason
  progress?: RequestProgress
  autoGrab?: boolean
  exactAirTimes?: boolean
  searchedFrom?: string
  searchAhead?: boolean
}

/** What acquire tracks of a title; nothing but tracked: false for one it has no record of. */
export interface TitleState extends TitlePart {
  tracked: boolean
  titleId?: string
  /** The title's one status, the server's: the same as its row of the library's list. None from a server that does not say it. */
  status?: LibraryStatus
  monitored: boolean
  followed: boolean
  holdingsKnown: boolean
  heldForApproval?: boolean
  /** As a request's progress has it: airDate is when it airs, searchedFrom when an automatic grab may take it. */
  next?: { season: number; episode: number; title?: string; airDate: string; searchedFrom?: string }
  movie?: { state: string; playable: boolean; releasePending?: boolean; releaseKind?: string; airDate?: string }
  /** acquire's own records could not be read. */
  error?: string
}


export interface QualityProfile {
  id: string
  name: string
  isDefault: boolean
  updatedAt?: string
  config: {
    preferProtocol: string
    resolutions: string[]
    preferredCodecs: string[]
    rejectTerms: string[]
    minSizeMb: number
    maxSizeMb: number
    minSeeders: number
    preferHdr: boolean
  }
}

// ── configuration ───────────────────────────────────────────────────────────

/** A secret is write-only: the API only says whether one is stored. */
export interface SecretState {
  set: boolean
  updatedAt: string | null
}

export interface DownloadClient {
  id: string
  type: string
  baseUrl: string
  auth: 'basic' | 'token' | 'none'
  username: string
  secret: SecretState
  protocols: string[]
  category: string
  remotePath: string
  localPath: string
  priority: number
  enabled: boolean
  /** Run by the addon itself and configured by its deployment: read-only here. */
  managed: boolean
  revision: number
  createdAt: string
  updatedAt: string
  status?: ClientStatus
  applyError?: string
}

export interface SyncState {
  configured: boolean
  checked: boolean
  reachable: boolean
  configApi: boolean
  revision: number
  gatewayRevision: number
  applied: string[] | null
  errors: { id: string; message: string }[] | null
  lastError?: string
}

export interface ClientList {
  revision: number
  keyConfigured: boolean
  sync: SyncState
  clients: DownloadClient[]
}

export interface ClientType {
  type: string
  protocols: string[]
  auth: string[]
  acceptsPayload: boolean
  supportsSavePath: boolean
  canPause: boolean
}

/**
 * What the console writes. secret: omit to keep the stored one, a string to
 * replace it, {clear:true} to remove it.
 */
export interface ClientInput {
  id?: string
  type?: string
  baseUrl: string
  auth: string
  username: string
  secret?: string | { clear: true }
  protocols: string[]
  category: string
  remotePath: string
  localPath: string
  priority: number
  enabled: boolean
}

export interface ClientWriteResult extends DownloadClient {
  sync: { applied: boolean; error?: string }
}

export interface ClientTestResult {
  reachable: boolean
  version: string
  error: string
  status?: ClientStatus
}

// ── search sources ──────────────────────────────────────────────────────────

export interface Categories {
  movie: number[]
  tv: number[]
}

export interface CapsCategory {
  id: number
  name: string
  subcats?: CapsCategory[]
}

export interface SearchMode {
  available: boolean
  params: string[]
}

export interface Caps {
  server: { title?: string; version?: string }
  limits: { max?: number; default?: number }
  search: SearchMode
  tvSearch: SearchMode
  movieSearch: SearchMode
  categories: CapsCategory[]
}

export interface Source {
  id: number
  /** newznab: a newznab or torznab API; definition: a site searched by a site definition. */
  kind: 'newznab' | 'definition'
  name: string
  protocol: 'usenet' | 'torrent'
  baseUrl: string
  apiPath: string
  apiKey: SecretState
  categories: Categories
  priority: number
  enabled: boolean
  queryLimitDay: number | null
  grabLimitDay: number | null
  /** Spent today (UTC). */
  usage: { queries: number; grabs: number }
  caps: Caps | null
  capsAt: string | null
  health: {
    /** cannot-run and login are a definition source's: the engine does not run it, or its login failed. */
    state: 'ok' | 'backoff' | 'limit' | 'failing' | 'disabled' | 'key' | 'cannot-run' | 'login'
    detail?: string
    failures: number
    backoffUntil: string | null
    lastError: string
  }
  /** A definition source's definition: its links, its settings form, whether it runs. */
  definition?: DefinitionView
  revision: number
  createdAt: string
  updatedAt: string
}

export interface DefinitionView {
  id: string
  name: string
  description: string
  type: string
  language: string
  links: string[]
  /** The one of the links the source uses. */
  link: string
  /** How it logs in: none, form, post, get or cookie. */
  login: string
  settings: DefinitionSetting[]
  /** Why the engine does not run it; absent when it does. */
  cannotRun?: string
  reasons?: string[]
}

/** One field of a definition's settings form. A secret's value is never sent: set says one is stored. */
export interface DefinitionSetting {
  name: string
  label: string
  type: 'text' | 'password' | 'checkbox' | 'select' | 'info' | 'info_cookie' | 'info_category_8000' | string
  options?: { value: string; label: string }[]
  default?: string
  secret: boolean
  value?: string
  set: boolean
  updatedAt?: string
}

/**
 * A definition source as the console writes it. A setting omitted keeps its
 * stored value, a string or a boolean sets it, {clear:true} removes it (a
 * secret) or puts it back to its default.
 */
export interface DefinitionInput {
  id?: number
  definition?: string
  name?: string
  link?: string
  settings?: Record<string, string | boolean | { clear: true }>
  categories?: Categories
  priority?: number
  enabled?: boolean
  queryLimitDay?: number | null
  grabLimitDay?: number | null
}

export interface SourceList {
  keyConfigured: boolean
  sources: Source[]
}

/**
 * What the console writes. apiKey: omit to keep the stored one, a string to
 * replace it, {clear:true} to remove it. A limit of null means no limit.
 */
export interface SourceInput {
  id?: number
  name: string
  protocol: string
  baseUrl: string
  apiPath: string
  apiKey?: string | { clear: true }
  categories: Categories
  priority: number
  enabled: boolean
  queryLimitDay: number | null
  grabLimitDay: number | null
}

export interface SourceWriteResult extends Source {
  capsError?: string
}

export interface SourceTestResult {
  ok: boolean
  error?: string
  items: number
  caps?: Caps
  capsError?: string
  /** A definition source's: how its login went, the first titles found, what happened. */
  login?: string
  titles?: string[]
  message?: string
}

export interface SearchSettings {
  preferProtocol: 'usenet' | 'torrent'
  storageFloorGb: number
  maxConcurrentGrabs: number
  /** Everything missing is grabbed on its own: by the sweep and from the sources' newest releases (off: only searched). */
  autoGrab: boolean
  /** The new things are grabbed on their own: what aired in the last newWithinDays days, and what was requested. */
  autoGrabNew: boolean
  newWithinDays: number
  /** How long an automatic grab waits after an air date (00:00 UTC of the day TMDB dates) when the air time is not known; 0: from the air date on. */
  airDelayHours: number
  /** Where the moment an episode airs comes from: TVmaze's public schedule — how a series airs, broadcast or streamed, when each episode airs and how long it runs —, or off: the air date alone. */
  airTimes: 'tvmaze' | 'off'
  /** How long an automatic grab waits after an episode's broadcast ends, or after it streams, when its air time is known. */
  airDelayAfterAirstampMinutes: number
  revision: number
  updatedAt?: string
  /** How far TVmaze's air times are of the series that run (read only). */
  airTimesStatus?: AirTimesStatus
}

/** How far TVmaze's air times are of the series that run, whose air times matter: read, not known to TVmaze (told by their air date), not read yet (nothing of them is grabbed on its own until they are). */
export interface AirTimesStatus {
  /** Whether air times are used: the setting, and a schedule source to ask. */
  on: boolean
  running: number
  read: number
  unknown: number
  pending: number
  /** Of pending: read by an earlier version of the rules, and read again. */
  earlier?: number
  /** Why TVmaze last failed to give a pending series' air times. */
  lastError?: string
  /** Series that ended whose air times TVmaze last failed to give. */
  failingEnded?: number
  /** Episodes of every series whose air times matter not grabbed on their own until TVmaze and TMDB agree on them, or they have an air time; heldMoved of them after TMDB moved them, until TVmaze is read again. */
  held: number
  heldMoved?: number
  /** Set when more than a third of the series that run are not known to TVmaze. */
  warning?: string
}

/**
 * How requests are taken: autoApprove approves at once a request made in the
 * console, whoever makes it; the rules approve the requests of the people
 * they name, or of everybody, within their limits. Neither: a request from
 * someone who is not an admin awaits an admin's approval.
 */
export interface RequestSettings {
  autoApprove: boolean
  rules: RequestRule[]
  revision: number
}

/** One rule that approves requests; id is "" for a new one, the server gives it one. */
export interface RequestRule {
  id: string
  name: string
  enabled: boolean
  who: 'everybody' | 'people'
  /** The subjects of the people it names. */
  people: string[]
  kinds: ('movie' | 'series')[]
  perWeek: number
  /** 0: any. */
  maxSeasons: number
  /** In GB; 0: any. */
  maxSizeGb: number
  /** '' for any. */
  maxResolution: '' | '2160p' | '1080p' | '720p' | '480p'
}

/** Someone who asked for a request, whom a rule can name. */
export interface RequestPerson {
  sub: string
  name: string
}

export interface SetupSection {
  key: string
  state: 'ready' | 'needs-setup' | 'degraded'
  summary: string
}

export interface SetupStatus {
  state: 'ready' | 'needs-setup' | 'degraded'
  sections: SetupSection[]
}

export interface FieldError {
  entity: string
  id: string
  field: string
  message: string
}

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
    /** Per-field problems from a 422, keyed by field name. */
    public fields: Record<string, string> = {},
    /** A 409 that an admin may confirm, sending the write again with ?confirm=<this>. */
    public confirm?: string,
    /** Why a site definition cannot be read (a 400), one reason each. */
    public problems: string[] = [],
    /** A 409 the console answers in its own way: "matched-anew" (a pick from the list of another film). */
    public code?: string,
  ) {
    super(message)
  }
}

export function makeApi(base: string, token: string | undefined, onUnauthorized: () => void) {
  async function call<T>(path: string, init: RequestInit = {}): Promise<T> {
    const res = await fetch(base + 'api/' + path, {
      ...init,
      headers: {
        ...(init.headers || {}),
        ...(token ? { Authorization: 'Bearer ' + token } : {}),
        ...(init.body ? { 'Content-Type': 'application/json' } : {}),
      },
    })
    if (res.status === 401) {
      onUnauthorized()
      throw new ApiError(401, words.states.sessionExpired)
    }
    if (res.status === 422) {
      // Validation: map the field list onto the form rather than showing JSON.
      const body = (await res.json().catch(() => ({}))) as { fieldErrors?: FieldError[] }
      const fields: Record<string, string> = {}
      for (const f of body.fieldErrors ?? []) fields[f.field] = fields[f.field] || f.message
      const first = body.fieldErrors?.[0]
      throw new ApiError(422, first ? `${first.field}: ${first.message}` : 'invalid', fields)
    }
    if (res.status === 409 && (res.headers.get('Content-Type') || '').includes('application/json')) {
      // A refusal an admin may confirm: its message, and what to confirm.
      const body = (await res.json().catch(() => ({}))) as { message?: string; confirm?: string; code?: string }
      throw new ApiError(409, body.message || res.statusText, {}, body.confirm, [], body.code)
    }
    if (res.status === 400 && (res.headers.get('Content-Type') || '').includes('application/json')) {
      // A site definition that cannot be read: every reason.
      const body = (await res.json().catch(() => ({}))) as { error?: string; problems?: string[] }
      throw new ApiError(400, body.error || res.statusText, {}, undefined, body.problems ?? [])
    }
    if (!res.ok) throw new ApiError(res.status, (await res.text()) || res.statusText)
    if (res.status === 204) return undefined as T
    return (await res.json()) as T
  }

  const ifMatch = (revision: number) => ({ 'If-Match': String(revision) })

  return {
    wanted: () => call<Wanted[]>('wanted'),
    request: (hit: DiscoverHit) =>
      call<Wanted>('wanted', {
        method: 'POST',
        body: JSON.stringify({
          tmdbId: hit.tmdbId,
          mediaType: hit.mediaType,
          title: hit.title,
          year: hit.year,
          posterUrl: hit.posterUrl,
        }),
      }),
    remove: (id: string) => call<void>('wanted/' + encodeURIComponent(id), { method: 'DELETE' }),
    /** An admin's word on a request that follows its title. */
    /** Approve or decline a request as it was shown (from: its approval then); one decided otherwise meanwhile answers 409. */
    approve: (id: string, from?: Wanted['approval']) =>
      call<Wanted>('wanted/' + encodeURIComponent(id) + '/approve', { method: 'POST', body: JSON.stringify({ from: from ?? 'awaiting' }) }),
    decline: (id: string, from?: Wanted['approval']) =>
      call<Wanted>('wanted/' + encodeURIComponent(id) + '/decline', { method: 'POST', body: JSON.stringify({ from: from ?? 'awaiting' }) }),
    autograb: (id: string) =>
      call<unknown>('wanted/' + encodeURIComponent(id) + '/autograb', { method: 'POST' }),
    // No client named: the server routes by what the source turns out to be.
    grabMagnet: (id: string, source: string) =>
      call<unknown>('wanted/' + encodeURIComponent(id) + '/grab', {
        method: 'POST',
        body: JSON.stringify({ source }),
      }),
    releases: (id: string) => call<SearchResult>('wanted/' + encodeURIComponent(id) + '/releases'),
    pick: (id: string, c: Candidate) =>
      call<unknown>('wanted/' + encodeURIComponent(id) + '/pick', {
        method: 'POST',
        body: JSON.stringify(c),
      }),
    discover: (q: string) => call<DiscoverHit[]>('discover?q=' + encodeURIComponent(q)),
    /** A title's page: a movie, or a series (tv, as TMDB says it). */
    title: (kind: 'movie' | 'tv', tmdbId: number) => call<TitlePage>(`discover/${kind}/${tmdbId}`),
    downloads: () => call<Download[]>('downloads'),
    clients: () => call<ClientStatus[]>('clients'),
    search: (q: string, indexerIds: number[] = []) =>
      call<SearchResult>(
        'search?q=' +
          encodeURIComponent(q) +
          (indexerIds.length ? '&indexers=' + indexerIds.join(',') : ''),
      ),
    grabFound: (c: Candidate, opts: { wantedId?: string; title?: string }) =>
      call<unknown>('search/grab', {
        method: 'POST',
        body: JSON.stringify({ ...c, wantedId: opts.wantedId || '', title2: opts.title || '' }),
      }),
    profiles: () => call<QualityProfile[]>('profiles'),
    saveProfile: (p: QualityProfile) =>
      call<QualityProfile>('profiles/' + encodeURIComponent(p.id), {
        method: 'PUT',
        body: JSON.stringify(p),
      }),
    deleteProfile: (id: string) =>
      call<void>('profiles/' + encodeURIComponent(id), { method: 'DELETE' }),
    control: (adapter: string, jobId: string, action: 'pause' | 'resume' | 'cancel' | 'import') =>
      call<unknown>(
        `downloads/${encodeURIComponent(adapter)}/${encodeURIComponent(jobId)}/${action}`,
        { method: 'POST' },
      ),
    config: () => call<Config>('config'),
    // Configuration (admin). Writes send the revision they were based on.
    setup: () => call<SetupStatus>('setup'),
    downloadClients: () => call<ClientList>('download-clients'),
    clientTypes: () => call<ClientType[]>('download-clients/types'),
    createClient: (c: ClientInput) =>
      call<ClientWriteResult>('download-clients', { method: 'POST', body: JSON.stringify(c) }),
    updateClient: (id: string, c: ClientInput, revision: number) =>
      call<ClientWriteResult>('download-clients/' + encodeURIComponent(id), {
        method: 'PUT',
        headers: ifMatch(revision),
        body: JSON.stringify(c),
      }),
    deleteClient: (id: string, revision: number) =>
      call<{ sync: { applied: boolean; error?: string } }>('download-clients/' + encodeURIComponent(id), {
        method: 'DELETE',
        headers: ifMatch(revision),
      }),
    testClient: (c: ClientInput) =>
      call<ClientTestResult>('download-clients/test', { method: 'POST', body: JSON.stringify(c) }),
    sources: () => call<SourceList>('indexers'),
    createSource: (src: SourceInput) =>
      call<SourceWriteResult>('indexers', { method: 'POST', body: JSON.stringify(src) }),
    updateSource: (id: number, src: SourceInput, revision: number) =>
      call<SourceWriteResult>('indexers/' + id, {
        method: 'PUT',
        headers: ifMatch(revision),
        body: JSON.stringify(src),
      }),
    deleteSource: (id: number, revision: number) =>
      call<void>('indexers/' + id, { method: 'DELETE', headers: ifMatch(revision) }),
    /** Test an unsaved source (or an edit; with id and no key the stored key is used). */
    testSource: (src: SourceInput) =>
      call<SourceTestResult>('indexers/test', { method: 'POST', body: JSON.stringify(src) }),
    /** Test a saved source as stored; the outcome becomes its health. */
    testStoredSource: (id: number) => call<SourceTestResult>('indexers/' + id + '/test', { method: 'POST' }),
    /** Add a source from a site definition (its YAML in definition). */
    createDefinitionSource: (src: DefinitionInput) =>
      call<SourceWriteResult>('indexers/definitions', { method: 'POST', body: JSON.stringify(src) }),
    updateDefinitionSource: (id: number, src: DefinitionInput, revision: number) =>
      call<SourceWriteResult>('indexers/' + id, {
        method: 'PUT',
        headers: ifMatch(revision),
        body: JSON.stringify(src),
      }),
    /** Test a definition source with the settings typed (with id, the stored secrets stand in for the ones not typed). */
    testDefinitionSource: (src: DefinitionInput) =>
      call<SourceTestResult>('indexers/test', { method: 'POST', body: JSON.stringify(src) }),
    searchSettings: () => call<SearchSettings>('settings/search'),
    /** Save the policy; confirm sends it again past a refusal an admin confirmed (ApiError.confirm). */
    saveSearchSettings: (s: SearchSettings, confirm = '') =>
      call<SearchSettings>('settings/search' + (confirm ? '?confirm=' + encodeURIComponent(confirm) : ''), {
        method: 'PUT',
        headers: ifMatch(s.revision),
        // The server reads the document over the policy stored: every field
        // the console edits goes.
        body: JSON.stringify({
          preferProtocol: s.preferProtocol,
          storageFloorGb: s.storageFloorGb,
          maxConcurrentGrabs: s.maxConcurrentGrabs,
          autoGrab: s.autoGrab,
          autoGrabNew: s.autoGrabNew,
          newWithinDays: s.newWithinDays,
          airDelayHours: s.airDelayHours,
          airTimes: s.airTimes,
          airDelayAfterAirstampMinutes: s.airDelayAfterAirstampMinutes,
        }),
      }),
    requestSettings: () =>
      call<RequestSettings>('settings/requests').then((r) => ({ ...r, rules: r.rules ?? [] })),
    saveRequestSettings: (s: RequestSettings) =>
      call<RequestSettings>('settings/requests', {
        method: 'PUT',
        headers: ifMatch(s.revision),
        body: JSON.stringify({ autoApprove: s.autoApprove, rules: s.rules }),
      }),
    requestPeople: () => call<RequestPerson[]>('settings/requests/people'),
    // The WANT model's read side. `missing` is the backlog: monitored, aired,
    // not held, of titles whose holdings are known — including rows in search
    // backoff, flagged rather than hidden, because a backlog view that omits
    // everything failing is the least useful version of itself.
    missing: (limit = 500) =>
      call<MissingAnswer>('missing?limit=' + limit).then((r) => ({ ...r, missing: r.missing ?? [] })),
    counts: () => call<Counts>('counts'),
    series: () => call<{ series: SeriesRow[] }>('series').then((r) => r.series ?? []),
    /** Every tracked title, movies and series: the library view's rows. */
    titles: () => call<{ titles: TitleRow[] }>('titles').then((r) => r.titles ?? []),
    /** A tracked title's page: its seasons, its targets, and discover's page of it. */
    trackedTitle: (id: string) =>
      call<TrackedTitle>('titles/' + idPath(id)).then((t) => ({ ...t, seasons: t.seasons ?? [], targets: t.targets ?? [] })),
    // Grabs bound to targets (admin): queued per episode or for a selection,
    // and a pick among one target's typed search results.
    grabTargets: (targetIds: string[]) =>
      call<GrabAnswer>('targets/grab', {
        method: 'POST',
        body: JSON.stringify({ targetIds }),
      }),
    targetReleases: (id: string) =>
      call<{ candidates: Candidate[] | null; incomplete?: string[] | null; incompleteBy?: NoAnswer[] | null }>(
        'targets/' + idPath(id) + '/search',
      ).then(
        // An answer without the two members (an older server) reads as no source without an answer.
        (r): SearchResult => ({
          candidates: r.candidates ?? [],
          incomplete: r.incomplete ?? [],
          ...(r.incompleteBy ? { incompleteBy: r.incompleteBy } : {}),
        }),
      ),
    // replace: the release replaces the file the library holds of a held target.
    pickTarget: (id: string, c: Candidate, replace = false) =>
      call<unknown>('targets/' + idPath(id) + '/pick', {
        method: 'POST',
        body: JSON.stringify(replace ? { ...c, replace: true } : c),
      }),
    reconcileHoldings: () => call<unknown>('holdings/reconcile', { method: 'POST' }),
    // Subtitles in the instance's languages: the view's header and list (any
    // signed-in user), a search, a pick, a removal and a selection put first
    // in line (admin), and their settings (admin).
    subtitleOverview: (language = '') =>
      call<SubtitleOverview>('subtitles/overview' + (language ? '?language=' + encodeURIComponent(language) : '')),
    subtitles: (tab: SubtitleStatus | '', language = '', q = '', limit = 5000) =>
      call<{ items: SubtitleItem[] | null }>(
        'subtitles?' + new URLSearchParams({ tab, language, q, limit: String(limit) }).toString(),
      ).then((r) => r.items ?? []),
    subtitleSearch: (itemId: string, language: string) =>
      call<SubtitleSearch>(`subtitles/${encodeURIComponent(itemId)}/${encodeURIComponent(language)}/search`).then(
        (r) => ({ ...r, candidates: r.candidates ?? [] }),
      ),
    pickSubtitle: (itemId: string, language: string, c: SubtitleCandidate, ids?: SubtitleIds) =>
      call<unknown>(`subtitles/${encodeURIComponent(itemId)}/${encodeURIComponent(language)}/pick`, {
        method: 'POST',
        body: JSON.stringify({ ...c, ids }),
      }),
    removeSubtitle: (itemId: string, language: string) =>
      call<void>(`subtitles/${encodeURIComponent(itemId)}/${encodeURIComponent(language)}`, { method: 'DELETE' }),
    subtitlePreview: (itemId: string, language: string) =>
      call<{ text: string }>(`subtitles/${encodeURIComponent(itemId)}/${encodeURIComponent(language)}/preview`).then(
        (r) => r.text,
      ),
    findSubtitles: (keys: SubtitleKey[]) =>
      call<{ queued: SubtitleKey[]; skipped: number }>('subtitles/find', { method: 'POST', body: JSON.stringify({ keys }) }),
    subtitleSettings: () => call<SubtitleSettings>('settings/subtitles'),
    saveSubtitleSettings: (s: SubtitleSettings) =>
      call<SubtitleSettings>('settings/subtitles', {
        method: 'PUT',
        headers: ifMatch(s.revision),
        body: JSON.stringify({ auto: s.auto, allowMachineTranslated: s.allowMachineTranslated }),
      }),
  }
}

/** What acquire knows of the library's holdings. */
export type HoldingsSummary = {
  known: number
  unknown: number
  /** Why the unknown titles' holdings are unknown, as most of them say. */
  reason?: string
  lastAt: string | null
}

export type MissingAnswer = {
  missing: MissingRow[]
  holdings: HoldingsSummary
  /** Whether everything missing is grabbed on its own (search.autoGrab). */
  autoGrab: boolean
  /** Whether the new things are grabbed on their own (search.autoGrabNew): aired in the last newWithinDays days, or requested. */
  autoGrabNew: boolean
  newWithinDays: number
  /** How long an automatic grab waits after an air date (search.airDelayHours), and after the moment an episode airs when it is known (search.airTimes). */
  airDelayHours?: number
  airTimes?: 'tvmaze' | 'off'
  airDelayAfterAirstampMinutes?: number
}

// MissingRow is one thing we want and do not have, and what is under way for it.
export type MissingRow = {
  targetId: string
  titleId: string
  title: string
  kind: string
  season: number | null
  episode: number | null
  airDate: string | null
  /** wanted | failed, or grabbed | downloaded | waiting while a grab is under way. */
  state: string
  detail: string
  /** The detail as a code with its values, where the server knows the sentence. */
  cause?: TargetCause
  /** The last search: found | none | error, and what it said. */
  searchOutcome: string
  searchDetail: string
  lastSearchAt: string | null
  searchFailures: number
  /** When the sweep looks again after searches that found nothing. */
  backoffUntil: string | null
  /** A grab asked for in the missing view waits for the grab worker. */
  grabQueued: boolean
  /** When an automatic grab may take an aired episode that is not searched yet; absent where none would. */
  searchedFrom?: string
  // False when the title carries no id an indexer will accept. Zero of 70
  // indexers accept a tmdbId, so such a row can only be searched as free text
  // and needs to say so rather than look like an ordinary miss.
  searchable: boolean
}

// SeriesRow is one tracked series with its acquisition progress.
export type SeriesRow = {
  titleId: string
  tmdbId: number
  tvdbId: number
  title: string
  year: number
  status: string
  type: string
  monitored: boolean
  episodes: number
  held: number
  missing: number
  /** Of the missing: grabbed, downloaded or waiting for the catalog. */
  inFlight: number
  unaired: number
  /** False until acquire knows what the library holds of the series. */
  holdingsKnown: boolean
  holdingsAt: string | null
  holdingsError?: string
  /** A request follows the series: what TMDB announces becomes its episodes. */
  followed?: boolean
}

/** A title's one status, the first that holds, in this order. */
export type LibraryStatus = 'notMonitored' | 'notRead' | 'unknown' | 'packaging' | 'failed' | 'missing' | 'onTheWay' | 'upcoming' | 'complete'

/**
 * TitleRow is one tracked title, a movie or a series, as the library view
 * lists it (GET /api/titles): one fact per field. The counts are disjoint:
 * missing (aired, not held, wanted or failed), on the way (a grab under way)
 * and upcoming (not aired); failed is the part of missing whose last grab
 * failed.
 */
export type TitleRow = {
  titleId: string
  kind: 'series' | 'movie'
  tmdbId: number
  tvdbId: number
  title: string
  year: number
  /** Of a series, as its status says; "" for a movie or where it says neither. */
  runs: 'running' | 'ended' | ''
  monitored: boolean
  /** A request follows the title. */
  followed: boolean
  /** Its targets; 1 for a movie. */
  episodes: number
  held: number
  missing: number
  onTheWay: number
  upcoming: number
  failed: number
  holdingsKnown: boolean
  holdingsAt: string | null
  /** The earliest air moment of what is upcoming (monitored, not held, not aired); null for none. */
  nextAirAt: string | null
  /** The numbers of the seasons with something missing, ascending. */
  seasonsMissing: number[]
  status: LibraryStatus
}

/** A target's status on a title's page, the first that holds. */
export type TargetStatus = 'held' | 'missing' | 'onTheWay' | 'failed' | 'upcoming' | 'notMonitored' | 'unknown'

/** What the last search of a target came to; '' for none. */
export type SearchResultId = 'found' | 'none' | 'error' | ''

/** One season of a tracked series' page (GET /api/titles/{id}): acquire's counts, its status, and TMDB's name and first air date. */
export type TrackedSeason = {
  season: number
  /** TMDB's name; "" where it lists none. */
  name: string
  special?: boolean
  /** False for a season TMDB lists and acquire has not read: its counts are 0. */
  read: boolean
  /** A date, "" for none. */
  airDate: string
  episodes: number
  held: number
  missing: number
  onTheWay: number
  upcoming: number
  failed: number
  status: LibraryStatus
}

/** One of a target's newest grabs, an admin's to see. */
export type TrackedGrab = {
  id: string
  state: string
  detail: string
  releaseTitle: string
  via: string
  replaces: boolean
  createdAt: string
}

/** A movie's target, or an episode, of a tracked title's page: one fact per field. */
export type TrackedTarget = {
  id: string
  season: number | null
  episode: number | null
  /** TMDB's episode title; "" for none. */
  title: string
  airDate: string | null
  /** When an automatic grab may take an episode that counts as aired and is not searched yet; absent where none would. */
  searchedFrom?: string
  status: TargetStatus
  monitored: boolean
  /** The download under way, in whole per cent; null for none. */
  progress: number | null
  lastSearchAt: string | null
  result: SearchResultId
  /** How many releases the last search found; null where it did not say. */
  releases: number | null
  bestRelease: string
  /** The server's reason for the target's state. */
  detail: string
  /** The reason as a code with its values, where the server knows the sentence. */
  cause?: TargetCause
  heldPlayable: boolean
  grabs?: TrackedGrab[]
  /** Of the title whose file it holds: the day (YYYY-MM-DD) it was seen matched anew, and a subtitle that stayed. */
  matchedAnew?: string
  subtitleSourceUnknown?: boolean
}

/** Why discover's page is not there: no TMDB id, no TMDB key, TMDB does not know it, TMDB did not answer; "" when it is. */
export type PageState = '' | 'none' | 'off' | 'unknown' | 'unreachable'

/** A tracked title's page (GET /api/titles/{id}). */
export type TrackedTitle = {
  title: TitleRow
  /** A series' seasons, the newest first, the specials last. */
  seasons: TrackedSeason[]
  targets: TrackedTarget[]
  request: PageRequest | null
  /** Discover's page of the title; null where pageState says why not. */
  page: TitlePage | null
  pageState: PageState
}

/**
 * A title's or target's id in a path: escaped, but for its colons (series:1396:s02e005), which the router
 * hands on escaped otherwise.
 */
export const idPath = (id: string) => encodeURIComponent(id).replace(/%3A/gi, ':')

export type Counts = {
  titles: number
  series: number
  movies: number
  targets: number
  held: number
  missing: number
  inFlight: number
  failed: number
  unaired: number
  inBackoff: number
  /** Monitored titles whose holdings are unknown, and their aired targets left out of missing. */
  holdingsUnknown: number
  unknownTargets: number
}

/** has · on the way · waiting · not found · needs attention: one per title and language. */
export type SubtitleStatus = 'has' | 'way' | 'waiting' | 'notfound' | 'attention'

/** The fixed lists of a subtitles item's facts: the server's values. */
export type SubtitleRetry = 'same' | 'another' | 'none'
export type SubtitleSource = 'acquire' | 'file' | 'separately' | 'ai'
export type SubtitleScript = 'hans' | 'hant'
export type SubtitleQueue = 'today' | 'daily limit' | 'downloads off' | 'not attachable'
export type SubtitleSearchState = 'asked' | 'not searched'

export type SubtitleKey = { itemId: string; language: string }

/** A subtitle a source found, ranked for one of the instance's languages. */
export type SubtitleCandidate = {
  /** The name of the source it was found at. */
  source: string
  subtitleId: string
  fileId: number
  files: number
  fileName: string
  /** The source's code: de, zh-cn, zh-tw. */
  language: string
  release: string
  downloads: number
  rating: number
  votes: number
  hearingImpaired: boolean
  foreignPartsOnly: boolean
  aiTranslated: boolean
  machineTranslated: boolean
  fromTrusted: boolean
  hashMatch: boolean
  uploaded: string
  want: string
  /** What it is attached as: de, zh-Hans, zh-Hant. */
  tag: string
  traditional: boolean
  /** file: made for this very file · release: for a release of its name · unknown: may be out of sync. */
  match: 'file' | 'release' | 'unknown'
  similarity: number
  score: number
  /** Why an automatic choice never takes it. */
  excluded?: string
  best: boolean
}

export type SubtitleItem = {
  itemId: string
  kind: string
  title: string
  titleId: string
  year: number
  season: number
  episode: number
  airedAt: string | null
  language: string
  languageName: string
  status: SubtitleStatus
  /**
   * The status line, the facts below in one string. The console does not read it; the server sends it until the next
   * minor version of the API.
   * @deprecated
   */
  detail?: string
  /** What keeps the language from the title, in acquire's own words (at most 120 characters). */
  trouble?: string
  /** The kind of the next try of a failed want: same, another, none. Empty when nothing is tried again. */
  retry?: SubtitleRetry
  /** How many tries in a row failed. */
  failures: number
  /** Where the subtitle a title has came from. Empty on a row without one. */
  source?: SubtitleSource
  /** The script of a subtitle the title has in the other characters than the language names. */
  otherScript?: SubtitleScript
  /** What a found match waits for. Empty on a row that is not one. */
  queue?: SubtitleQueue
  /** The days a match waits for the daily limit (with queue "daily limit" alone). */
  queueWaitDays?: number
  /** The search of a wanted row with no trouble: asked for, or never done. Empty on every other row. */
  search?: SubtitleSearchState
  /** The source's or the catalog's own words, for the details. */
  why?: string
  nextAt: string | null
  hasKind?: string
  /** A subtitle acquire attached, which it can remove. */
  removable: boolean
  preview: boolean
  release?: string
  match?: string
  attachedAt?: string | null
  found?: SubtitleCandidate | null
  asked: boolean
  original?: string
  /** The day (YYYY-MM-DD) the title was last seen matched to another film. */
  matchedAnew?: string
  /** A subtitle that stayed then: what it was found by was not kept. */
  subtitleSourceUnknown?: boolean
}

export type SubtitleLanguage = { tag: string; name: string; has: number; total: number }

export type SubtitleQuota = { known: boolean; allowed: number; remaining: number; resetAt: string; at: string }

export type SubtitleSettings = { auto: boolean; allowMachineTranslated: boolean; revision: number }

export type SubtitleOverview = {
  /** The subtitle source's name, as the console shows it. */
  source: string
  enabled: boolean
  configured: boolean
  missing?: string[]
  problem?: string
  languages: SubtitleLanguage[]
  /** Where the languages are set: for the whole platform, or in acquire's deployment; and the setting that names them. */
  from: { scope: 'platform' | 'deployment' | ''; setting: string }
  /**
   * The day's downloads: the automatic budget (daily), what the automatic work used of it today and has left, the
   * picks a person made today, what the account said, and what the account has left today — the one number the
   * console shows, and what a pick takes from (null while it is not known for today).
   */
  budget: { daily: number; used: number; left: number; manual: number; account?: SubtitleQuota; accountLeft: number | null }
  settings: SubtitleSettings
  counts: Partial<Record<SubtitleStatus, number>>
}

/** A movie's own ids, or a series' with the episode's season and number. */
export type SubtitleIds = { imdb?: string; tmdb?: number; season?: number; episode?: number }

export type SubtitleSearch = {
  /** The name of the source searched. */
  source: string
  itemId: string
  title: string
  language: string
  languageName: string
  hash: boolean
  release?: string
  original?: string
  candidates: SubtitleCandidate[]
  /** What the title was searched by: a pick from this list sends it back. */
  ids?: SubtitleIds
  /** The downloads the account has left today, the one number the console shows; using a candidate takes one of them. Null while not known. */
  left: number | null
  quota?: SubtitleQuota
}

export type Api = ReturnType<typeof makeApi>
