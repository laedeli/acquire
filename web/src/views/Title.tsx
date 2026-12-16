// A title's page, opened from a discovery card: what TMDB says of a movie or a
// series — its backdrop, poster, facts, overview, seasons, cast, the titles
// TMDB recommends with it and finds alike, and its trailer — and what acquire
// holds or wants of it: the request there is, and what the library holds of
// it as acquire's targets say, season by season for a series. The request
// action is the card's: the same call and the same rule, and once a request
// exists its state in the button's place. Its address is
// #/discover/movie/<id> or #/discover/tv/<id>, carrying the search it came
// from. A recommended or similar title opens its own page, carrying the same
// search; each page goes back to where it was opened from — the page before
// it, or the list.
import { fill } from '../lib/fill'
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type MouseEvent, type ReactNode } from 'react'
import {
  Badge,
  Banner,
  Button,
  DataTable,
  Facts,
  Heading,
  IdentifierCell,
  KeepCase,
  NumberCell,
  StatusCell,
  Text,
  defineStates,
  formatCount,
  type DataTableColumn,
} from '@nalet/design-system'
import { ArrowLeft, ExternalLink, Play } from 'lucide-react'
import { ApiError, type Api, type PageRequest, type PageSeason, type RelatedTitle, type TitlePage, type TitlePart, type TitleState, type TrackedTitle } from '../lib/api'
import { discoverFacts, markRequested, refOf, titleAddress, type Origin, type TitleRef } from '../lib/discover'
import { holdingOf, seasonHolding, type ShownStatus } from '../lib/holding'
import { releaseFacts, requestFacts, requestStatusOf, sameMoment, type Fact } from '../lib/requests'
import { backLabel, offersRequest, trackedIdOf } from '../lib/tracked'
import { holdingStatusWords, requestStatusWords, words } from '../lib/words'
import { CardFacts, DateOrEmpty, Empty, NoPicture, Progress, TmdbNotice } from '../components/Bits'
import { DelayedLoading, LoadFailed } from '../components/States'
import { titleFailure } from '../lib/states'
import { REQUEST_STATES } from './Requests'
import { Tracked } from './Tracked'

const W = words.titlePage

export function Title({
  api,
  at,
  trackedId,
  tick,
  query,
  from,
  admin,
  onBack,
  onOpen,
  onShown,
  onNavigate,
  refresh,
}: {
  api: Api
  /** The title discover names by its TMDB id; a title acquire tracks shows its tracked page. */
  at?: TitleRef
  /** The title acquire tracks, by its id: #/library/<id>. One of the two is given. */
  trackedId?: string
  /** The console's live changes: the tracked page reads the title again. */
  tick: number
  /** An admin sees who asked for the request there is, by name. */
  admin: boolean
  /** The search the page was opened from, which the list it goes back to shows. */
  query: string
  /** Where the page was opened from: "back" goes there, and says so; null goes to the list. */
  from: Origin | null
  /** Back to where the page was opened from; where there is no such place, to the address given. */
  onBack: (fallback?: string) => void
  /** Open the page of a title this one points to, from this one (its name). */
  onOpen: (ref: TitleRef, from: string) => void
  /** The page's data arrived and is drawn: it may go to where it was left. */
  onShown: () => void
  /** Open another view of the console (the requests). */
  onNavigate: (view: string) => void
  /** The lists the side navigation counts, after a request. */
  refresh: () => void
}) {
  // a title acquire tracks has its tracked page, which carries discover's; one it does not has discover's alone
  const [page, setPage] = useState<TitlePage | null>(null)
  const [tracked, setTracked] = useState<TrackedTitle | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const [attempt, setAttempt] = useState(0)
  const [asking, setAsking] = useState(false)
  const [requestError, setRequestError] = useState('')
  const kind = at?.kind
  const tmdbId = at?.id

  /** The title as acquire says it now: tracked, or — a discovery address of a title it does not track — discover's page. */
  const read = useCallback(async (): Promise<{ tracked: TrackedTitle | null; page: TitlePage | null }> => {
    if (trackedId) return { tracked: await api.trackedTitle(trackedId), page: null }
    const ref = { kind: kind!, id: tmdbId! }
    try {
      return { tracked: await api.trackedTitle(trackedIdOf(ref)), page: null }
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 404)) throw e
      return { tracked: null, page: await api.title(ref.kind, ref.id) }
    }
  }, [api, trackedId, kind, tmdbId])

  useEffect(() => {
    let live = true
    setPage(null)
    setTracked(null)
    setError(null)
    read()
      .then((v) => {
        if (!live) return
        setTracked(v.tracked)
        setPage(v.page)
      })
      .catch((e: Error) => {
        if (live) setError(e)
      })
    return () => {
      live = false
    }
  }, [read, attempt])

  // Once, when the page is first drawn with its data — not when a request
  // reads it again.
  const shown = useRef(false)
  useLayoutEffect(() => {
    if (!(page || tracked) || shown.current) return
    shown.current = true
    onShown()
  }, [page, tracked, onShown])

  // After a request or a grab, and when the console says something changed: the page again, as acquire says it now, in place.
  const reload = useCallback(() => {
    read()
      .then((v) => {
        setTracked(v.tracked)
        setPage(v.page)
      })
      .catch(() => undefined)
  }, [read])
  const firstTick = useRef(tick)
  useEffect(() => {
    if (tick !== firstTick.current) {
      firstTick.current = tick
      reload()
    }
  }, [tick, reload])

  async function request(p: TitlePage) {
    setAsking(true)
    setRequestError('')
    try {
      const ref = at ?? refOf(p)
      const w = await api.request({
        tmdbId: p.tmdbId,
        mediaType: p.mediaType,
        title: p.title,
        year: p.year,
        posterUrl: p.posterUrl,
        overview: p.overview,
        inLibrary: p.inLibrary,
      })
      markRequested(ref)
      const asked = {
        id: w.id,
        status: w.status,
        detail: w.detail,
        approval: w.approval,
        requestedAt: w.requestedAt,
        mine: true,
        requestedByName: w.requestedByName,
        requestedVia: w.requestedVia,
        decidedBy: w.decidedBy,
        ruleName: w.ruleName,
        waitReason: w.waitReason,
        progress: w.progress,
        autoGrab: w.autoGrab,
        exactAirTimes: w.exactAirTimes,
        searchedFrom: w.searchedFrom,
        searchAhead: w.searchAhead,
      }
      if (tracked) setTracked({ ...tracked, request: asked, page: tracked.page ? { ...tracked.page, request: asked } : null })
      else setPage({ ...p, request: asked })
      refresh()
      reload()
    } catch (e) {
      setRequestError(String((e as Error).message || e))
    } finally {
      setAsking(false)
    }
  }

  // The way back stays in reach while the page scrolls: a bar held at the top
  // of the box the layout scrolls the content in. It says where it goes: the
  // title's page this one was opened from, or the list.
  // A tracked title's page opened from a view of the console goes back to it; one opened by its own address, to the library.
  const backText =
    from?.from === 'view'
      ? backLabel(from.view)
      : from?.from === 'title'
        ? fill(W.backTo, { place: from.name || W.previousTitle })
        : trackedId
          ? backLabel('library')
          : query.trim()
            ? fill(W.backToQuery, { query: query.trim() })
            : W.backToDiscover
  const back = (
    <div className="acq-title__bar">
      <Button
        className="acq-title__back"
        variant="ghost"
        size="sm"
        leading={<ArrowLeft size={15} />}
        onClick={() => onBack(trackedId ? '#/library' : undefined)}
      >
        {backText}
      </Button>
    </div>
  )

  if (error) {
    const failure = titleFailure(error, !!trackedId)
    return (
      <div className="acq-title">
        {back}
        {/* trying again cannot help where the title is not there or the source is switched off */}
        <LoadFailed
          failure={failure}
          headingLevel={2}
          onRetry={failure.cause === 'notFound' || failure.cause === 'disabled' ? undefined : () => setAttempt((n) => n + 1)}
        />
      </div>
    )
  }
  if (!page && !tracked) {
    return (
      <div className="acq-title">
        {back}
        <DelayedLoading />
      </div>
    )
  }

  // discover's page: a tracked title carries it, or nothing of it (no TMDB id, TMDB not answering)
  const p = tracked ? tracked.page : page
  if (!p) {
    // a tracked title without discover's page: its name, and what acquire tracks of it
    const t = tracked!
    return (
      <article className="acq-title" aria-labelledby="acq-title-name">
        {back}
        <header className="acq-title__plain">
          <div className="acq-title__kind">{t.title.kind}</div>
          <Heading level={2} id="acq-title-name">
            {t.title.title}
            {t.title.year > 0 && <span className="acq-title__year">{t.title.year}</span>}
          </Heading>
          {t.pageState !== 'none' && t.pageState !== '' && <Text variant="muted">{W.pageState[t.pageState]}</Text>}
        </header>
        <Tracked api={api} title={t} admin={admin} onChanged={reload} />
      </article>
    )
  }
  const people = p.mediaType === 'movie' ? p.directors : p.creators
  return (
    <article className="acq-title" aria-labelledby="acq-title-name">
      {back}
      <header className="acq-title__hero">
        {p.backdropUrl && <img className="acq-title__backdrop" src={p.backdropUrl} alt="" />}
        <div className="acq-title__shade" />
        <div className="acq-title__head">
          {p.posterUrl ? (
            <img className="acq-title__poster" src={p.posterUrl} alt={fill(W.posterOf, { title: p.title })} />
          ) : (
            <NoPicture of={p.mediaType} className="acq-title__poster" />
          )}
          <div className="acq-title__intro">
            <div className="acq-title__kind">{p.mediaType}</div>
            <Heading level={2} id="acq-title-name">
              {p.title}
              {p.year > 0 && <span className="acq-title__year">{p.year}</span>}
            </Heading>
            {p.originalTitle && <div className="acq__sub">{W.originalTitle} {p.originalTitle}</div>}
            {/* a tracked title's facts are names and values under its head (views/Tracked.tsx) */}
            {tracked ? (
              p.certification && (
                <div className="acq-title__facts">
                  <Badge>
                    <KeepCase>{p.certification}</KeepCase>
                  </Badge>
                </div>
              )
            ) : (
              <div className="acq-title__facts">
                <Facts items={pageFacts(p)} columns={2} aria-label={W.page.label} />
                {p.certification && (
                  <Badge>
                    <KeepCase>{p.certification}</KeepCase>
                  </Badge>
                )}
              </div>
            )}
            {p.tagline && <p className="acq-title__tagline">{p.tagline}</p>}
            <div className="acq-title__actions">
              {/* a tracked title's request is in the head's facts and in the requests view: the head offers one only where it is possible */}
              {tracked ? (
                offersRequest(tracked, p) && (
                  <Button variant="primary" loading={asking} onClick={() => void request(p)}>
                    {W.request}
                  </Button>
                )
              ) : (
                <RequestAction p={p} admin={admin} asking={asking} onRequest={() => void request(p)} />
              )}
              {p.trailerKey && (
                <Button
                  leading={<Play size={15} />}
                  trailing={<ExternalLink size={13} />}
                  onClick={() =>
                    window.open('https://www.youtube.com/watch?v=' + encodeURIComponent(p.trailerKey!), '_blank', 'noopener,noreferrer')
                  }
                >
                  {W.trailer}
                </Button>
              )}
            </div>
            {requestError && <Text variant="muted">{requestError}</Text>}
          </div>
        </div>
      </header>

      {tracked ? (
        p.overview && <p className="acq-title__overview">{p.overview}</p>
      ) : (
        <p className="acq-title__overview">{p.overview || W.noOverview}</p>
      )}

      {tracked ? (
        <Tracked api={api} title={tracked} admin={admin} onChanged={reload} />
      ) : (
        <>
          <section className="acq-title__section" aria-labelledby="acq-title-acquire">
            <h3 className="acq-title__h" id="acq-title-acquire">
              {W.sections.inAcquire}
            </h3>
            <InAcquire p={p} admin={admin} onNavigate={onNavigate} />
          </section>

          {p.mediaType === 'series' && (p.seasons?.length ?? 0) > 0 && (
            <section className="acq-title__section" aria-labelledby="acq-title-seasons">
              <h3 className="acq-title__h" id="acq-title-seasons">
                {W.sections.seasons}
              </h3>
              <Seasons seasons={p.seasons!} acquire={p.acquire.tracked && !p.acquire.error ? p.acquire : null} />
            </section>
          )}
        </>
      )}

      {p.cast.length > 0 && (
        <section className="acq-title__section" aria-labelledby="acq-title-cast">
          <h3 className="acq-title__h" id="acq-title-cast">
            {W.sections.cast}
          </h3>
          {/* a row that scrolls sideways, by keyboard too */}
          <ul className="acq-title__cast" tabIndex={0} aria-labelledby="acq-title-cast">
            {p.cast.map((c, i) => (
              <li key={i}>
                {c.profileUrl ? <img src={c.profileUrl} alt="" loading="lazy" /> : <NoPicture of="person" className="acq-title__face" />}
                <span className="acq-title__name">{c.name}</span>
                {c.character && <span className="acq-title__role">{c.character}</span>}
              </li>
            ))}
          </ul>
        </section>
      )}

      <Related id="acq-title-recommended" heading={W.sections.recommended} titles={p.recommendations} query={query} onOpen={(ref) => onOpen(ref, p.title)} />
      <Related id="acq-title-similar" heading={W.sections.similar} titles={p.similar} query={query} onOpen={(ref) => onOpen(ref, p.title)} />

      <section className="acq-title__section" aria-labelledby="acq-title-about">
        <h3 className="acq-title__h" id="acq-title-about">
          {W.sections.about}
        </h3>
        <dl className="acq-title__about">
          {people && people.length > 0 && (
            <>
              <dt>{p.mediaType === 'movie' ? W.about.directedBy : W.about.createdBy}</dt>
              <dd>{people.join(', ')}</dd>
            </>
          )}
          {p.networks && p.networks.length > 0 && (
            <>
              <dt>{p.networks.length === 1 ? W.about.network : W.about.networks}</dt>
              <dd>{p.networks.join(', ')}</dd>
            </>
          )}
          {p.releaseDate && (
            <>
              <dt>{W.about.released}</dt>
              <dd className="acq__mono">
                <DateOrEmpty value={p.releaseDate} read={W.noDate} relative={false} day />
              </dd>
            </>
          )}
          {/* an untracked series says these two days in its head's facts; a tracked page's head has no such facts */}
          {tracked && p.firstAirDate && (
            <>
              <dt>{W.page.firstAired}</dt>
              <dd className="acq__mono">
                <DateOrEmpty value={p.firstAirDate} read={W.noDate} relative={false} day />
              </dd>
            </>
          )}
          {tracked && p.lastAirDate && (
            <>
              <dt>{W.page.lastAired}</dt>
              <dd className="acq__mono">
                <DateOrEmpty value={p.lastAirDate} read={W.noDate} relative={false} day />
              </dd>
            </>
          )}
          <dt>{W.about.id}</dt>
          <dd className="acq__mono">
            {p.mediaType === 'movie' ? W.kind.movie : W.about.tv} {p.tmdbId}
          </dd>
        </dl>
      </section>

      <TmdbNotice />
    </article>
  )
}

/** A request's status as the requests list shows it: the same states, a status the list does not know reads "unknown". */
function RequestStatus({ status }: { status: string }) {
  return <StatusCell {...REQUEST_STATES[requestStatusOf(status)]} />
}

/**
 * What the page says of a request, a name and a value each: when it was asked for; by whom (an admin sees the name
 * the server gives, the person who asked sees "you"); and, for an admin, where it came from.
 */
export function askedFacts(r: PageRequest, admin: boolean): { id: string; name: string; value: ReactNode }[] {
  const A = W.asked
  const by = admin && r.requestedByName ? r.requestedByName : r.mine ? A.you : ''
  return [
    { id: 'requested', name: A.requested, value: <DateOrEmpty value={r.requestedAt} read={W.noDate} time /> },
    ...(by ? [{ id: 'requestedBy', name: A.requestedBy, value: by }] : []),
    ...(admin && r.requestedByName && r.requestedVia ? [{ id: 'via', name: A.via, value: r.requestedVia }] : []),
  ]
}

/**
 * The card's request button, and its feedback: a request that exists shows
 * its state instead, and when it was asked for — for an admin by whom, where
 * the server names them, and where it came from, as the requests view says
 * it; a title the library holds shows its status; someone whose role may not
 * request has the fact request: not allowed.
 */
function RequestAction({ p, admin, asking, onRequest }: { p: TitlePage; admin: boolean; asking: boolean; onRequest: () => void }) {
  if (p.request) {
    const r = p.request
    return (
      <span className="acq-title__requested">
        <RequestStatus status={r.status} />
        <Facts items={askedFacts(r, admin)} aria-label={W.asked.label} />
      </span>
    )
  }
  if (p.inLibrary) return <StatusCell {...HOLDING_STATES.inLibrary} />
  if (!p.canRequest) return <Facts items={[{ id: 'request', name: W.request, value: W.notAllowed }]} aria-label={W.asked.label} />
  return (
    <Button variant="primary" loading={asking} onClick={onRequest}>
      {W.request}
    </Button>
  )
}

/**
 * A row of the titles a page points to — recommended, or similar —, which
 * scrolls sideways as the cast does; none is drawn for no titles. A card is
 * the link to its title's page, carrying the page's search: a plain click
 * opens it in place, as a discovery card does, and one that asks for a new
 * tab or window goes by the link. The request action is on the page it opens.
 */
function Related({
  id,
  heading,
  titles,
  query,
  onOpen,
}: {
  id: string
  heading: string
  titles: RelatedTitle[] | undefined
  query: string
  onOpen: (ref: TitleRef) => void
}) {
  if (!titles?.length) return null
  function open(e: MouseEvent<HTMLAnchorElement>, ref: TitleRef) {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    onOpen(ref)
  }
  return (
    <section className="acq-title__section" aria-labelledby={id}>
      <h3 className="acq-title__h" id={id}>
        {heading}
      </h3>
      {/* a row that scrolls sideways, by keyboard too */}
      <ul className="acq-title__related" tabIndex={0} aria-labelledby={id}>
        {titles.map((r) => {
          const ref = refOf(r)
          return (
            <li key={`${ref.kind}-${r.tmdbId}`}>
              <a
                className="acq-title__related-card"
                href={window.location.pathname + window.location.search + titleAddress(ref, query)}
                onClick={(e) => open(e, ref)}
              >
                {r.posterUrl ? (
                  <img src={r.posterUrl} alt="" loading="lazy" />
                ) : (
                  <NoPicture of={r.mediaType === 'movie' ? 'movie' : 'series'} className="acq-title__related-blank" />
                )}
                <span className="acq-title__related-name">{r.title}</span>
                <CardFacts items={discoverFacts(r)} label={`${words.discover.facts.label} ${r.title}`} />
              </a>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

/**
 * The facts under the title, a name and a value each: a movie's runtime; a series' first and last day it aired,
 * seasons, episodes and the length of an episode; the genres, the rating and the status. A fact the page's data does
 * not give is left out. The days are said here and nowhere else on the page, in the console's date form.
 */
export function pageFacts(p: TitlePage): { id: string; name: string; value: ReactNode }[] {
  const F = W.page
  const out: { id: string; name: string; value: ReactNode }[] = []
  const add = (id: keyof typeof F, value: ReactNode) => out.push({ id, name: F[id], value })
  const day = (at: string) => <DateOrEmpty value={at} read={W.noDate} relative={false} day />
  const status = (p.status || '').toLowerCase()
  if (p.mediaType === 'movie') {
    if (p.runtime) add('runtime', duration(p.runtime))
  } else {
    // the day where TMDB gives one; else the year, which is all the page's data has
    if (p.firstAirDate) add('firstAired', day(p.firstAirDate))
    else if (p.year) add('firstAired', String(p.year))
    if (p.lastAirDate && p.lastAirDate !== p.firstAirDate) add('lastAired', day(p.lastAirDate))
    if (p.seasonCount) add('seasons', formatCount(p.seasonCount))
    if (p.episodeCount) add('episodes', formatCount(p.episodeCount))
    if (p.runtime) add('episodeLength', duration(p.runtime))
  }
  if (p.genres.length) add('genres', p.genres.join(', ').toLowerCase())
  if (p.voteCount > 0) add('rating', p.voteAverage.toFixed(1))
  if (status && status !== 'released') add('status', status)
  return out
}

function duration(minutes: number): string {
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  return h ? `${h}h${m ? ` ${m}m` : ''}` : `${m}m`
}

/** A status of the "in acquire" box and of the seasons' table as the design system's Status shows it; the words are the list's. */
export const HOLDING_STATES = defineStates<ShownStatus>({
  inLibrary: { state: 'success', text: holdingStatusWords.inLibrary },
  notTracked: { state: 'neutral', text: holdingStatusWords.notTracked },
  notMonitored: { state: 'neutral', text: holdingStatusWords.notMonitored },
  notRead: { state: 'neutral', text: holdingStatusWords.notRead },
  unknown: { state: 'warning', text: holdingStatusWords.unknown },
  failed: { state: 'error', text: holdingStatusWords.failed },
  missing: { state: 'warning', text: holdingStatusWords.missing },
  onTheWay: { state: 'information', text: holdingStatusWords.onTheWay },
  upcoming: { state: 'neutral', text: holdingStatusWords.upcoming },
  complete: { state: 'success', text: holdingStatusWords.complete },
  packaging: { state: 'information', text: holdingStatusWords.packaging },
})

/** A status as the design system's Status shows it; the empty mark where the answer gives none (or a term this console does not know). */
function HoldingCell({ status }: { status: ShownStatus | null }) {
  return status !== null && status in HOLDING_STATES ? <StatusCell {...HOLDING_STATES[status]} /> : <Empty read={W.noStatus} />
}

/** How many episodes of a series are held, on the way, missing, upcoming and failed (its episodes stand in the head's facts). */
export function partFacts(x: TitlePart): { id: string; name: string; value: string }[] {
  const F = W.facts
  return [
    { id: 'held', name: F.held, value: formatCount(x.held) },
    { id: 'onTheWay', name: F.onTheWay, value: formatCount(x.onTheWay) },
    { id: 'missing', name: F.missing, value: formatCount(x.missing) },
    { id: 'upcoming', name: F.upcoming, value: formatCount(x.unaired) },
    { id: 'failed', name: F.failed, value: formatCount(x.failed) },
  ]
}

const pad = (n: number) => String(n).padStart(2, '0')

/** A request's facts as the page draws them: a date in the console's date form, the day alone. */
const shown = (facts: Fact[]): { id: string; name: string; value: ReactNode }[] =>
  facts.map((f) => ({ id: f.id, name: f.name, value: f.date ? <DateOrEmpty value={f.date} read={W.noDate} relative={false} time={f.time} day={f.day} /> : f.value }))

/**
 * What the "in acquire" box says beside its status, a name and a value each, in this order: a series' episodes held,
 * on the way, missing, upcoming and failed; the next episode and its next air date; a movie's release facts, the
 * list's own (a cinema release and no home release date; a home release, its day and its kind; or no date); and, where the status is unknown, its causes: holdings asked (the catalog has
 * not said what the library holds) and approval (awaiting). A fact the status says is not said again, and a fact the
 * data cannot prove is left out.
 */
export function holdingFacts(p: TitlePage): { id: string; name: string; value: ReactNode }[] {
  const a = p.acquire
  const B = W.box
  const out: { id: string; name: string; value: ReactNode }[] = []
  const R = words.requests.facts
  if (a.error) return out
  if (!a.tracked) {
    // the library could not be asked: what it holds of the name is not known
    if (!p.inLibrary && p.libraryState === 'unknown') out.push({ id: 'inLibrary', name: holdingStatusWords.inLibrary, value: W.unknown })
    return out
  }
  if (p.mediaType === 'series' && a.episodes > 0) out.push(...partFacts(a))
  if (a.next) {
    out.push({ id: 'nextEpisode', name: R.nextEpisode, value: `S${pad(a.next.season)}E${pad(a.next.episode)}` })
    out.push({ id: 'nextAir', name: R.nextAir, value: <DateOrEmpty value={a.next.airDate} read={W.noDate} relative={false} day /> })
    // the search window opens later only where the title has a delay
    if (a.next.windowAt && !sameMoment(a.next.windowAt, a.next.airDate)) {
      out.push({ id: 'searchedFrom', name: R.searchedFrom, value: <DateOrEmpty value={a.next.windowAt} read={W.noDate} relative={false} time /> })
    }
  }
  if (p.mediaType === 'movie' && a.movie && a.movie.state !== 'held' && a.unaired > 0) {
    // the list's function (releaseFacts): cinemas only, or at home with its kind, or no date; a release not dated yet has no day
    out.push(...shown(releaseFacts(a.movie.releasePending ? { ...a.movie, airDate: undefined } : a.movie)))
  }
  // the status "unknown" has two causes; each is a fact. No other status has one: they say themselves.
  if (holdingOf(p) === 'unknown') {
    if (!a.holdingsKnown) out.push({ id: 'holdingsChecked', name: W.facts.holdingsChecked, value: W.unknown })
    if (a.heldForApproval) out.push({ id: 'approval', name: B.approval, value: requestStatusWords.awaiting })
  }
  return out
}

/**
 * The facts of a request under the title's details whose name the page's other fact lists give in another name:
 * `failed grabs` is the box's `failed`, `runs` the head's `status`.
 */
const SAID_AS: Record<string, string> = { failedGrabs: W.facts.failed, runs: W.page.status }

/**
 * What the request says under details: the facts of the requests list's row (requestFacts, from the typed fields of the
 * page's request), less those the page says elsewhere already: the head's facts (the seasons, the episodes, the status),
 * the box (the counts, the next episode and its air date, the release, the holdings asked) and the request's own facts
 * (who asked, and via what). No fact is said twice on a page. A request with no typed fields says its text, as the list does.
 */
export function requestDetailFacts(p: TitlePage, admin: boolean): Fact[] {
  const r = p.request
  if (!r) return []
  const said = new Set<string>([...pageFacts(p), ...holdingFacts(p), ...askedFacts(r, admin)].map((f) => f.name))
  return requestFacts(r, admin).filter((f) => !said.has(f.name) && !said.has(SAID_AS[f.id] ?? ''))
}

/** The "in acquire" section: the request there is, and what the library holds of the title. */
function InAcquire({ p, admin, onNavigate }: { p: TitlePage; admin: boolean; onNavigate: (view: string) => void }) {
  const a = p.acquire
  const facts = holdingFacts(p)
  const detail = shown(requestDetailFacts(p, admin))
  const status = holdingOf(p)
  return (
    <div className="acq-title__state">
      <div className="acq-title__state-head">
        {status === 'cantRead' ? (
          // acquire's own records could not be read: the term, and the server's text under details, as a failure is shown
          <Banner state="error" details={<Facts items={[{ id: 'reason', name: W.details.reason, value: a.error ?? '' }]} />}>
            {holdingStatusWords.cantRead}
          </Banner>
        ) : (
          <HoldingCell status={status} />
        )}
      </div>
      {p.mediaType === 'series' && a.tracked && !a.error && a.episodes > 0 && <Progress name={p.title} value={(a.held / a.episodes) * 100} />}
      {facts.length > 0 && <Facts items={facts} columns={2} aria-label={W.box.label} />}
      {p.request && (
        <div className="acq-title__request">
          <Button size="sm" variant="ghost" onClick={() => onNavigate('requests')}>
            {W.box.openRequests}
          </Button>
        </div>
      )}
      {detail.length > 0 && (
        <details className="acq__details">
          <summary>{W.box.details}</summary>
          <div className="acq__sub">
            <Facts items={detail} />
          </div>
        </details>
      )}
    </div>
  )
}

/** A season's name where it has one of its own: TMDB names most seasons "Season 3", and the specials need none. */
export function seasonOwnName(s: PageSeason): string {
  return s.name && !/^season \d+$/i.test(s.name) && !s.special ? s.name : ''
}

/**
 * The columns of the seasons' table, one fact each: season (the specials say so), name (only where a season has one of
 * its own), aired (the year), episodes; and, for a title acquire tracks, held, on the way, missing, upcoming, failed,
 * its status and, in a row whose episodes are not all held, the bar. Counts are right-aligned, a zero is a 0. A title
 * acquire does not track has no counts and no status to show, so those columns are left out.
 */
export function pageSeasonColumns(acquire: TitleState | null, named: boolean): DataTableColumn<PageSeason>[] {
  const C = W.seasons.columns
  const tracked = acquire !== null
  const count = (id: string, header: string, importance: 'high' | 'medium' | 'low', value: (x: TitlePart) => number): DataTableColumn<PageSeason> => ({
    id,
    header,
    ...(header.includes(' ') ? { wrapHeader: true } : {}),
    align: 'right',
    importance,
    sortable: false,
    cell: (s) => <NumberCell value={s.acquire ? value(s.acquire) : null} />,
  })
  return [
    { id: 'season', header: C.season, align: 'right', importance: 'high', sortable: false, cell: (s) => <IdentifierCell title={s.special ? W.seasons.specials : String(s.number)} /> },
    ...(named
      ? [{ id: 'name', header: C.name, importance: 'medium' as const, sortable: false, cell: (s: PageSeason) => seasonOwnName(s) || <Empty read={W.seasons.noName} /> }]
      : []),
    { id: 'aired', header: C.aired, align: 'right', importance: 'low', sortable: false, cell: (s) => (s.airDate ? s.airDate.slice(0, 4) : <Empty read={W.seasons.noAired} />) },
    {
      id: 'episodes',
      header: C.episodes,
      align: 'right',
      importance: 'medium',
      sortable: false,
      cell: (s) => <NumberCell value={tracked && s.acquire ? s.acquire.episodes : s.episodeCount} />,
    },
    ...(tracked
      ? [
          count('held', C.held, 'medium', (x) => x.held),
          count('onTheWay', C.onTheWay, 'low', (x) => x.onTheWay),
          count('missing', C.missing, 'high', (x) => x.missing),
          count('upcoming', C.upcoming, 'low', (x) => x.unaired),
          count('failed', C.failed, 'low', (x) => x.failed),
          {
            id: 'status',
            header: C.status,
            importance: 'high' as const,
            sortable: false,
            cell: (s: PageSeason) => <HoldingCell status={seasonHolding(s, acquire)} />,
          },
          {
            id: 'progress',
            header: C.progress,
            importance: 'medium' as const,
            sortable: false,
            cell: (s: PageSeason) => {
              const x = s.acquire
              return x && x.episodes > 0 && x.held < x.episodes ? (
                <Progress name={`${C.season} ${s.number}`} value={(x.held / x.episodes) * 100} />
              ) : (
                <Empty read={W.seasons.noProgress} />
              )
            },
          },
        ]
      : []),
  ]
}

/** The seasons of a series, one table, a row a season. */
function Seasons({ seasons, acquire }: { seasons: PageSeason[]; acquire: TitleState | null }) {
  return (
    <DataTable<PageSeason>
      aria-label={W.seasons.tableLabel}
      columns={pageSeasonColumns(acquire,seasons.some((s) => seasonOwnName(s)))}
      rows={seasons}
      rowKey={(s) => String(s.number)}
      manualSort
      stickyHeader={false}
      dense
    />
  )
}
