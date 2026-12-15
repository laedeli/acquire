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
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type MouseEvent, type ReactNode } from 'react'
import { Badge, Button, EmptyState, Heading, KeepCase, Spinner, Text, type BadgeTone } from '@nalet/design-system'
import { ArrowLeft, ExternalLink, Play } from 'lucide-react'
import { ApiError, type Api, type PageSeason, type RelatedTitle, type TitlePage, type TitlePart, type TrackedTitle } from '../lib/api'
import { markRequested, refOf, titleAddress, type Origin, type TitleRef } from '../lib/discover'
import { ago, requestedLine } from '../lib/format'
import { backLabel, offersRequest, trackedIdOf } from '../lib/tracked'
import { words } from '../lib/words'
import { DateOrEmpty, NoPicture, Progress, StatusBadge, TmdbNotice } from '../components/Bits'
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
        ? `back to ${from.name || 'the previous title'}`
        : trackedId
          ? backLabel('library')
          : query.trim()
            ? `back to “${query.trim()}”`
            : 'back to discover'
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
    const status = error instanceof ApiError ? error.status : 0
    const title = trackedId
      ? status === 404
        ? W.notFound
        : W.loadFailed
      : status === 404
        ? "TMDB doesn't know this title"
        : status === 503
          ? "TMDB isn't set up"
          : status === 502
            ? "TMDB doesn't answer"
            : "this title can't be shown"
    return (
      <div className="acq-title">
        {back}
        <EmptyState
          illustration="error"
          title={title}
          description={error.message}
          headingLevel={2}
          actions={
            status === 404 || status === 503 ? undefined : (
              <Button variant="primary" onClick={() => setAttempt((n) => n + 1)}>
                try again
              </Button>
            )
          }
        />
      </div>
    )
  }
  if (!page && !tracked) {
    return (
      <div className="acq-title">
        {back}
        <div className="acq-title__loading" role="status">
          <Spinner />
          <Text variant="muted">{trackedId ? W.loading : 'reading it from TMDB…'}</Text>
        </div>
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
            <img className="acq-title__poster" src={p.posterUrl} alt={`poster of ${p.title}`} />
          ) : (
            <NoPicture of={p.mediaType} className="acq-title__poster" />
          )}
          <div className="acq-title__intro">
            <div className="acq-title__kind">{p.mediaType}</div>
            <Heading level={2} id="acq-title-name">
              {p.title}
              {p.year > 0 && <span className="acq-title__year">{p.year}</span>}
            </Heading>
            {p.originalTitle && <div className="acq__sub">original title: {p.originalTitle}</div>}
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
                <span>{facts(p).join(' · ')}</span>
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
                  trailer on youtube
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
        <p className="acq-title__overview">{p.overview || 'TMDB has no overview of it.'}</p>
      )}

      {tracked ? (
        <Tracked api={api} title={tracked} admin={admin} onChanged={reload} />
      ) : (
        <>
          <section className="acq-title__section" aria-labelledby="acq-title-acquire">
            <h3 className="acq-title__h" id="acq-title-acquire">
              in acquire
            </h3>
            <InAcquire p={p} onNavigate={onNavigate} />
          </section>

          {p.mediaType === 'series' && (p.seasons?.length ?? 0) > 0 && (
            <section className="acq-title__section" aria-labelledby="acq-title-seasons">
              <h3 className="acq-title__h" id="acq-title-seasons">
                seasons
              </h3>
              <ul className="acq-title__seasons">
                {p.seasons!.map((s) => (
                  <Season key={s.number} s={s} tracked={p.acquire.tracked} title={p.title} />
                ))}
              </ul>
            </section>
          )}
        </>
      )}

      {p.cast.length > 0 && (
        <section className="acq-title__section" aria-labelledby="acq-title-cast">
          <h3 className="acq-title__h" id="acq-title-cast">
            cast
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

      <Related id="acq-title-recommended" heading="recommended" titles={p.recommendations} query={query} onOpen={(ref) => onOpen(ref, p.title)} />
      <Related id="acq-title-similar" heading="similar" titles={p.similar} query={query} onOpen={(ref) => onOpen(ref, p.title)} />

      <section className="acq-title__section" aria-labelledby="acq-title-about">
        <h3 className="acq-title__h" id="acq-title-about">
          about
        </h3>
        <dl className="acq-title__about">
          {people && people.length > 0 && (
            <>
              <dt>{p.mediaType === 'movie' ? 'directed by' : 'created by'}</dt>
              <dd>{people.join(', ')}</dd>
            </>
          )}
          {p.networks && p.networks.length > 0 && (
            <>
              <dt>{p.networks.length === 1 ? 'network' : 'networks'}</dt>
              <dd>{p.networks.join(', ')}</dd>
            </>
          )}
          {p.releaseDate && (
            <>
              <dt>released</dt>
              <dd className="acq__mono">
                <DateOrEmpty value={p.releaseDate} read={W.noDate} relative={false} />
              </dd>
            </>
          )}
          {p.firstAirDate && (
            <>
              <dt>first aired</dt>
              <dd className="acq__mono">
                <DateOrEmpty value={p.firstAirDate} read={W.noDate} relative={false} />
              </dd>
            </>
          )}
          {p.lastAirDate && (
            <>
              <dt>last aired</dt>
              <dd className="acq__mono">
                <DateOrEmpty value={p.lastAirDate} read={W.noDate} relative={false} />
              </dd>
            </>
          )}
          <dt>tmdb</dt>
          <dd className="acq__mono">
            {p.mediaType === 'movie' ? 'movie' : 'tv'} {p.tmdbId}
          </dd>
        </dl>
      </section>

      <TmdbNotice />
    </article>
  )
}

/**
 * The card's request button, and its feedback: a request that exists shows
 * its state instead, and when it was asked for — for an admin by whom, where
 * the server names them, and where it came from, as the requests view says
 * it; a title the library holds is not requestable; someone whose role may
 * not request sees why.
 */
function RequestAction({ p, admin, asking, onRequest }: { p: TitlePage; admin: boolean; asking: boolean; onRequest: () => void }) {
  if (p.request) {
    const r = p.request
    return (
      <span className="acq-title__requested">
        <StatusBadge status={r.status} />
        <Text variant="muted">
          {admin && r.requestedByName
            ? requestedLine(r.requestedAt, r.requestedByName, r.requestedVia)
            : `${r.mine ? 'you asked for it' : 'asked for'} ${ago(r.requestedAt)}`}
        </Text>
      </span>
    )
  }
  if (p.inLibrary) {
    return <Button disabled>in library</Button>
  }
  if (!p.canRequest) {
    return (
      <span className="acq-title__requested">
        <Button variant="primary" disabled>
          request
        </Button>
        <Text variant="muted">your account may not request titles</Text>
      </span>
    )
  }
  return (
    <Button variant="primary" loading={asking} onClick={onRequest}>
      request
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
                <span className="acq-title__related-sub">{[r.year || '', r.mediaType].filter(Boolean).join(' · ')}</span>
              </a>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

/** The line of facts under the title: a series' years, its length, seasons, genres, TMDB's rating, status. */
function facts(p: TitlePage): string[] {
  const out: string[] = []
  const status = (p.status || '').toLowerCase()
  if (p.mediaType === 'movie') {
    if (p.runtime) out.push(duration(p.runtime))
  } else {
    const ended = status === 'ended' || status === 'canceled'
    const last = Number((p.lastAirDate || '').slice(0, 4))
    if (p.year) out.push(ended && last && last !== p.year ? `${p.year}–${last}` : ended ? String(p.year) : `since ${p.year}`)
    if (p.seasonCount) out.push(counted(p.seasonCount, 'season', 'seasons'))
    if (p.episodeCount) out.push(counted(p.episodeCount, 'episode', 'episodes'))
    if (p.runtime) out.push(`${duration(p.runtime)} an episode`)
  }
  if (p.genres.length) out.push(p.genres.join(', ').toLowerCase())
  if (p.voteCount > 0) out.push(`tmdb ${p.voteAverage.toFixed(1)}`)
  if (status && status !== 'released') out.push(status)
  return out
}

function duration(minutes: number): string {
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  return h ? `${h}h${m ? ` ${m}m` : ''}` : `${m}m`
}

function counted(n: number, one: string, many: string): string {
  return `${n} ${n === 1 ? one : many}`
}

/** What acquire holds of a title, in a word and its tone: the badge of the "in acquire" section. */
function holding(p: TitlePage): { tone: BadgeTone; text: string } {
  const a = p.acquire
  if (a.error) return { tone: 'amber', text: "can't be read" }
  if (!a.tracked) return p.inLibrary ? { tone: 'green', text: 'in the library' } : { tone: 'neutral', text: 'not tracked' }
  if (p.mediaType === 'movie') {
    const m = a.movie
    if (!m) return { tone: 'neutral', text: a.heldForApproval ? 'awaiting approval' : 'not read yet' }
    if (m.state === 'held') return { tone: 'green', text: m.playable ? 'in the library' : 'being packaged' }
    if (m.state === 'grabbed' || m.state === 'downloaded' || m.state === 'waiting') return { tone: 'blue', text: 'on its way' }
    if (m.state === 'failed') return { tone: 'amber', text: 'the last grab failed' }
    if (a.missing > 0) return { tone: 'amber', text: 'missing' }
    if (a.unaired > 0) return { tone: 'neutral', text: 'not out yet' }
    if (!a.holdingsKnown) return { tone: 'neutral', text: 'not checked yet' }
    return { tone: 'neutral', text: a.monitored ? 'wanted' : 'not monitored' }
  }
  if (a.episodes === 0) return { tone: 'neutral', text: a.heldForApproval ? 'awaiting approval' : 'no episodes yet' }
  if (a.held === a.episodes) return { tone: 'green', text: 'in the library' }
  if (a.missing > 0) return { tone: 'amber', text: `${a.missing} missing` }
  if (a.onTheWay > 0) return { tone: 'blue', text: 'on its way' }
  return { tone: 'neutral', text: a.held > 0 ? 'partly in the library' : 'none in the library' }
}

/** Of a season, or a series: held of all, and the rest in words. */
function partWords(x: TitlePart): string {
  const parts = [`${x.held} of ${counted(x.episodes, 'episode', 'episodes')} in the library`]
  if (x.onTheWay) parts.push(`${x.onTheWay} on the way`)
  if (x.missing) parts.push(`${x.missing} missing` + (x.failed ? ` (the last grab of ${x.failed} failed)` : ''))
  if (x.unaired) parts.push(`${x.unaired} not aired yet`)
  return parts.join(' · ')
}

/** The "in acquire" section: the request there is, and what the library holds of the title. */
function InAcquire({ p, onNavigate }: { p: TitlePage; onNavigate: (view: string) => void }) {
  const a = p.acquire
  const h = holding(p)
  const lines: string[] = []
  if (a.error) {
    lines.push(a.error)
  } else if (!a.tracked) {
    lines.push(
      'acquire has no record of it' +
        (p.inLibrary
          ? '; the library holds a title of this name'
          : p.libraryState === 'unknown'
            ? '; whether the library holds it could not be asked'
            : '; a request makes acquire follow it'),
    )
  } else {
    if (p.mediaType === 'series' && a.episodes > 0) lines.push(partWords(a))
    if (p.mediaType === 'movie' && a.movie?.state !== 'held' && a.unaired > 0)
      lines.push(
        a.movie?.releasePending
          ? 'TMDB dates no release of it to watch at home yet'
          : a.movie?.airDate
            ? `comes out on ${a.movie.airDate.slice(0, 10)}`
            : 'not out yet',
      )
    if (a.next) lines.push(`next: S${pad(a.next.season)}E${pad(a.next.episode)} on ${a.next.airDate.slice(0, 10)}`)
    if (a.heldForApproval) lines.push('nothing of it is searched or grabbed until an admin approves a request for it')
    else if (!a.monitored) lines.push('acquire tracks it, but does not monitor it')
    if (!a.holdingsKnown) lines.push('the catalog has not said yet what the library holds of it')
  }
  return (
    <div className="acq-title__state">
      <div className="acq-title__state-head">
        <Badge tone={h.tone} dot>
          {h.text}
        </Badge>
        {p.request && (
          <>
            <span className="acq__sub">request</span>
            <StatusBadge status={p.request.status} />
          </>
        )}
      </div>
      {p.mediaType === 'series' && a.tracked && a.episodes > 0 && <Progress name={p.title} value={(a.held / a.episodes) * 100} />}
      {lines.map((l) => (
        <div className="acq__sub" key={l}>
          {l}
        </div>
      ))}
      {p.request && (
        <div className="acq-title__request">
          {/* a series it follows: its detail says the counts above again */}
          <div className="acq__sub">{p.request.status === 'following' && a.episodes > 0 ? '' : p.request.detail}</div>
          <Button size="sm" variant="ghost" onClick={() => onNavigate('requests')}>
            open requests
          </Button>
        </div>
      )}
    </div>
  )
}

const pad = (n: number) => String(n).padStart(2, '0')

/** One season: TMDB's poster, name and episodes, and what acquire holds of it. */
function Season({ s, tracked, title }: { s: PageSeason; tracked: boolean; title: string }) {
  // TMDB names most seasons "Season 3"; a name of its own is shown beside the number.
  const named = s.name && !/^season \d+$/i.test(s.name) && !s.special ? s.name : ''
  const x = s.acquire
  let state: ReactNode = null
  if (s.special) state = <div className="acq__sub">acquire does not track specials</div>
  else if (tracked && !x) state = <div className="acq__sub">acquire has no episodes of it yet</div>
  else if (x && x.episodes > 0 && x.held === x.episodes)
    state = (
      <Badge tone="green" dot>
        in the library
      </Badge>
    )
  else if (x)
    state = (
      <>
        <Progress name={`${title} ${s.special ? 'specials' : `season ${s.number}`}`} value={x.episodes ? (x.held / x.episodes) * 100 : 0} />
        <div className="acq__sub">{partWords(x)}</div>
      </>
    )
  return (
    <li className="acq-title__season">
      {s.posterUrl ? (
        <img src={s.posterUrl} alt="" loading="lazy" />
      ) : (
        <NoPicture of="series" className="acq-title__season-blank" words={false} />
      )}
      <div className="acq-title__season-body">
        <div className="acq__mono acq-title__season-name">
          {s.special ? 'specials' : `season ${s.number}`}
          {named && <span className="acq__quiet"> · {named}</span>}
        </div>
        <div className="acq__sub">
          {counted(s.episodeCount, 'episode', 'episodes')}
          {s.airDate ? ` · ${s.airDate.slice(0, 4)}` : ''}
        </div>
        {state}
      </div>
    </li>
  )
}
