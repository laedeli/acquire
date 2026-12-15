// Discover's titles for the stand-in shell (stub.ts): what a search finds and
// what a title's page says, with pictures drawn here — posters, backdrops,
// faces — so nothing is fetched and nothing shown is anyone's. Every title,
// person, network and line is invented.
import type { DiscoverHit, LibraryStatus, PageRequest, PageSeason, RelatedTitle, TitlePage, TitlePart, TitleState } from '../src/lib/api'

const svg = (w: number, h: number, body: string) =>
  'data:image/svg+xml;charset=utf-8,' +
  encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">${body}</svg>`)

const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')

/** A poster: a field of colour, a shape, the title in words of a line each. */
export function poster(title: string, hue: number, w = 342, h = 513): string {
  const words = title.split(' ')
  const size = Math.round(w / 8)
  const lines = words
    .map((word, i) => `<text x="${w * 0.09}" y="${h * 0.62 + i * size * 1.15}" font-family="monospace" font-weight="700" font-size="${size}" fill="hsl(${hue} 40% 92%)">${esc(word.toLowerCase())}</text>`)
    .join('')
  return svg(
    w,
    h,
    `<defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="hsl(${hue} 45% 38%)"/><stop offset="1" stop-color="hsl(${(hue + 40) % 360} 50% 12%)"/></linearGradient></defs>` +
      `<rect width="${w}" height="${h}" fill="url(#g)"/>` +
      `<circle cx="${w * 0.7}" cy="${h * 0.28}" r="${w * 0.22}" fill="hsl(${(hue + 180) % 360} 70% 70%)" opacity="0.85"/>` +
      `<rect x="0" y="${h * 0.4}" width="${w}" height="${h * 0.012}" fill="hsl(${hue} 40% 92%)" opacity="0.5"/>` +
      lines,
  )
}

/** A backdrop: a wide horizon of the title's colours. */
export function backdrop(hue: number, w = 1280, h = 720): string {
  return svg(
    w,
    h,
    `<defs><linearGradient id="s" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="hsl(${hue} 55% 55%)"/><stop offset="1" stop-color="hsl(${(hue + 30) % 360} 50% 18%)"/></linearGradient></defs>` +
      `<rect width="${w}" height="${h}" fill="url(#s)"/>` +
      `<circle cx="${w * 0.74}" cy="${h * 0.42}" r="${h * 0.2}" fill="hsl(${(hue + 180) % 360} 80% 78%)" opacity="0.9"/>` +
      `<path d="M0 ${h * 0.7} L${w * 0.2} ${h * 0.52} L${w * 0.42} ${h * 0.66} L${w * 0.63} ${h * 0.48} L${w} ${h * 0.68} L${w} ${h} L0 ${h} Z" fill="hsl(${(hue + 20) % 360} 45% 12%)"/>` +
      `<path d="M0 ${h * 0.82} L${w * 0.3} ${h * 0.7} L${w * 0.55} ${h * 0.8} L${w} ${h * 0.74} L${w} ${h} L0 ${h} Z" fill="hsl(${(hue + 20) % 360} 40% 7%)"/>`,
  )
}

/** A face: a head and shoulders in a muted colour, with the initials. */
export function face(name: string, hue: number, w = 185, h = 278): string {
  const initials = name
    .split(' ')
    .map((p) => p[0])
    .join('')
    .toLowerCase()
  return svg(
    w,
    h,
    `<rect width="${w}" height="${h}" fill="hsl(${hue} 18% 22%)"/>` +
      `<circle cx="${w / 2}" cy="${h * 0.38}" r="${w * 0.24}" fill="hsl(${hue} 22% 48%)"/>` +
      `<path d="M${w * 0.12} ${h} Q${w / 2} ${h * 0.52} ${w * 0.88} ${h} Z" fill="hsl(${hue} 22% 40%)"/>` +
      `<text x="${w / 2}" y="${h * 0.42}" text-anchor="middle" font-family="monospace" font-weight="700" font-size="${w * 0.16}" fill="hsl(${hue} 30% 88%)">${esc(initials)}</text>`,
  )
}

const FIRST = ['Ada', 'Bruno', 'Carla', 'Dario', 'Elin', 'Fenna', 'Greta', 'Hugo', 'Ines', 'Jarno', 'Kira', 'Lio', 'Mara', 'Nils', 'Orla', 'Pim']
const LAST = ['Examplar', 'Samplewood', 'Mockridge', 'Inventa', 'Fictorius', 'Draftley', 'Stubbins', 'Placeholm']
const ROLES = ['the keeper', 'the cartographer', 'the ferryman', 'the archivist', 'the night clerk', 'the surveyor', 'the signal operator', 'the beekeeper', 'the inspector', 'the twin', 'the stranger', 'the mayor']
const GENRES = ['Drama', 'Mystery', 'Comedy', 'Adventure', 'Science Fiction', 'Thriller']

const person = (i: number) => `${FIRST[(i * 5) % FIRST.length]} ${LAST[(i * 3) % LAST.length]}`
const hueOf = (id: number) => (id * 47) % 360

/** What a search finds: invented titles, the series of mock.ts among them, with posters drawn here. */
export function discoverHits(titles: { tmdbId: number; title: string; year: number }[], q: string): DiscoverHit[] {
  return titles.map((s, i) => ({
    tmdbId: s.tmdbId,
    mediaType: i % 3 === 0 ? 'movie' : 'series',
    title: s.title,
    year: s.year,
    posterUrl: i % 7 === 5 ? '' : poster(s.title, hueOf(s.tmdbId)),
    overview: `Made up for “${q}”.`,
    inLibrary: i % 4 === 1,
  }))
}

const part = (episodes: number, held: number, more: Partial<TitlePart> = {}): TitlePart => ({
  episodes, held, playable: held, onTheWay: 0, missing: 0, failed: 0, unaired: 0, ...more,
})

const untracked: TitleState = { tracked: false, monitored: false, followed: false, holdingsKnown: false, ...part(0, 0) }

/** A title acquire tracks because it was just requested: followed once approved, held for the approval until then, its holdings not asked yet. */
const requestedTitle = (titleId: string, r: PageRequest): TitleState => {
  const approved = r.approval !== 'awaiting'
  return { ...untracked, tracked: true, titleId, monitored: approved, followed: approved, heldForApproval: !approved, status: approved ? 'notRead' : 'notMonitored' }
}

/**
 * Series whose page shows a status of the title and of its seasons that their counts cannot tell, or that no other
 * page shows: what the server answers (its one rule), written out here. parts are the seasons' counts (null: acquire
 * has none), statuses the seasons' and status the title's.
 */
const SERIES_CASES: Record<number, { parts: (TitlePart | null)[]; statuses: LibraryStatus[]; status: LibraryStatus; monitored?: boolean; holdingsKnown?: boolean }> = {
  // an aired episode added since the holdings were read (season 3: its counts say complete), a season none of whose targets is monitored (season 2: its counts say missing)
  7101: { parts: [part(10, 10), part(8, 5, { missing: 3 }), part(8, 8), part(8, 2, { unaired: 6 })], statuses: ['complete', 'notMonitored', 'unknown', 'upcoming'], status: 'unknown' },
  7102: { parts: [part(10, 10), part(8, 6, { onTheWay: 2 }), part(8, 8), part(8, 8)], statuses: ['complete', 'onTheWay', 'complete', 'complete'], status: 'onTheWay' },
  7103: { parts: [part(10, 10), part(8, 5, { missing: 3 }), part(8, 8), part(8, 8)], statuses: ['notMonitored', 'notMonitored', 'notMonitored', 'notMonitored'], status: 'notMonitored', monitored: false },
  7104: { parts: [null, null, null, null], statuses: ['notRead', 'notRead', 'notRead', 'notRead'], status: 'notRead' },
  7105: { parts: [part(10, 10), part(8, 3, { missing: 5 }), part(8, 8), part(8, 8)], statuses: ['unknown', 'unknown', 'unknown', 'unknown'], status: 'unknown', holdingsKnown: false },
}

/** The search's other hits as a title's page points to them, each opening its own page here. */
const relatedOf = (hits: DiscoverHit[]): RelatedTitle[] =>
  hits.map((h) => ({ tmdbId: h.tmdbId, mediaType: h.mediaType === 'movie' ? 'movie' : 'series', title: h.title, year: h.year, posterUrl: h.posterUrl }))

/**
 * A title's page for a search's hit (its place in the results says what
 * acquire holds of it), or for an id no search found: a title of its own.
 * It recommends the search's other titles of its kind, and finds every other
 * one alike, the last first — one of them without a poster; the hit without
 * a backdrop finds none alike, so that row is not drawn.
 */
export function titlePage(
  kind: 'movie' | 'tv',
  id: number,
  hits: DiscoverHit[],
  requests: Map<string, PageRequest>,
  /** The title the library tracks under this id: its page names it, and dates it, as the library does. */
  tracked?: { title: string; year: number },
): TitlePage {
  const i = hits.findIndex((h) => h.tmdbId === id && (h.mediaType === 'movie') === (kind === 'movie'))
  const hit = hits[i]
  const title = tracked?.title ?? hit?.title ?? (kind === 'movie' ? 'The Paper Lantern' : 'Signal Assembly')
  const year = tracked?.year ?? hit?.year ?? 2024
  const hue = hueOf(id)
  const others = hits.filter((h) => !(h.tmdbId === id && (h.mediaType === 'movie') === (kind === 'movie')))
  const cast = Array.from({ length: kind === 'movie' ? 10 : 8 }, (_, n) => ({
    name: person(id + n),
    character: ROLES[(id + n) % ROLES.length],
    profileUrl: n === 6 ? undefined : face(person(id + n), (hue + n * 30) % 360),
  }))
  const base = {
    tmdbId: id,
    title,
    year,
    genres: [GENRES[id % GENRES.length], GENRES[(id + 2) % GENRES.length]],
    posterUrl: hit ? hit.posterUrl : poster(title, hue),
    backdropUrl: i === 4 ? '' : backdrop(hue),
    voteAverage: 5.8 + ((id % 30) / 10),
    voteCount: 120 + (id % 900),
    cast,
    recommendations: relatedOf(others.filter((h) => (h.mediaType === 'movie') === (kind === 'movie'))),
    similar: i === 4 ? [] : relatedOf(others.slice().reverse()),
    // 7110: a movie the library holds; 7109: one an account may not request
    inLibrary: (hit?.inLibrary ?? false) || id === 7110,
    libraryState: hit?.inLibrary || id === 7110 ? 'in-library' : 'not-in-library',
    canRequest: !(hit?.inLibrary ?? false) && id !== 7110 && id !== 7109,
    request: requests.get(`${kind}-${id}`) ?? null,
  }
  if (kind === 'movie') {
    const page: TitlePage = {
      ...base,
      mediaType: 'movie',
      overview:
        'A keeper of lanterns on a quiet coast finds that the light she tends answers someone across the water. ' +
        'Over one winter she learns who, and what the old harbour logbooks left out.',
      tagline: 'Some lights are meant to be answered.',
      runtime: 96 + (id % 40),
      releaseDate: `${year}-0${1 + (id % 9)}-1${id % 9}`,
      status: 'Released',
      certification: ['PG-13', '12', 'R'][id % 3],
      directors: [person(id + 20)],
      trailerKey: i === 6 ? undefined : 'aB3dE5fG7hJ',
      acquire: untracked,
    }
    if (id === 4242) {
      // a movie that is not out: followed, its target waiting, TMDB dating no release to watch at home yet
      page.request = {
        id: `request-${id}`, status: 'waiting', approval: 'approved', mine: false, requestedByName: 'Orla Stubbins',
        detail: 'searched from the day it is out', requestedAt: new Date(Date.now() - 3 * 86_400_000).toISOString(),
      }
      page.canRequest = false
      page.acquire = {
        ...untracked, ...part(1, 0, { unaired: 1 }), tracked: true, titleId: `movie:${id}`, monitored: true, followed: true, holdingsKnown: true,
        movie: { state: 'wanted', playable: false, releasePending: true }, status: 'upcoming',
      }
    } else if (id === 7106 || id === 7107) {
      // held and not played by the library yet; wanted, aired
      const held = id === 7106
      page.acquire = {
        ...untracked, ...part(1, held ? 1 : 0, held ? { playable: 0 } : { missing: 1 }), tracked: true, titleId: `movie:${id}`, monitored: true, holdingsKnown: true,
        movie: { state: held ? 'held' : 'wanted', playable: false }, status: held ? 'packaging' : 'missing',
      }
      page.canRequest = false
    } else if (page.request) page.acquire = requestedTitle(`movie:${id}`, page.request)
    else if (page.inLibrary) {
      page.acquire = {
        ...untracked, ...part(1, 1), tracked: true, titleId: `movie:${id}`, monitored: true, holdingsKnown: true,
        movie: { state: 'held', playable: true }, status: 'complete',
      }
    }
    return page
  }

  // A series: its seasons, and — as its place in the results says — what
  // acquire holds of each.
  const tmdbSeasons = [
    { number: 1, episodeCount: 10, airDate: `${year}-09-01` },
    { number: 2, episodeCount: 8, airDate: `${year + 1}-09-06` },
    { number: 3, episodeCount: 8, airDate: `${year + 2}-10-02` },
    { number: 4, episodeCount: 8, airDate: `${year + 3}-11-14` },
  ]
  const following = i === 2 || !hit
  const made = SERIES_CASES[id]
  const held: (TitlePart | null)[] | null = made
    ? made.parts
    : following
      ? [part(10, 10), part(8, 5, { onTheWay: 1, missing: 2, failed: 1 }), part(8, 0, { missing: 8 }), part(8, 2, { playable: 1, unaired: 6 })]
      : base.inLibrary
        ? [part(10, 10), part(8, 8), part(8, 8), part(8, 8)]
        : null
  const statuses: LibraryStatus[] | null = made ? made.statuses : following ? ['complete', 'failed', 'missing', 'upcoming'] : base.inLibrary ? ['complete', 'complete', 'complete', 'complete'] : null
  const seasons: PageSeason[] = tmdbSeasons.map((s, n) => ({
    ...s,
    name: n === 2 ? 'The Long Night' : `Season ${s.number}`,
    posterUrl: n === 3 ? undefined : poster(`${title} ${s.number}`, (hue + n * 25) % 360, 185, 278),
    acquire: held ? held[n] : null,
    ...(statuses ? { status: statuses[n] } : {}),
  }))
  seasons.push({ number: 0, name: 'Specials', episodeCount: 2, airDate: `${year + 1}-12-24`, special: true, acquire: null })
  const total = held?.reduce<TitlePart>(
    (t, x) => !x ? t : ({
      episodes: t.episodes + x.episodes, held: t.held + x.held, playable: t.playable + x.playable, onTheWay: t.onTheWay + x.onTheWay,
      missing: t.missing + x.missing, failed: t.failed + x.failed, unaired: t.unaired + x.unaired,
    }),
    part(0, 0),
  )
  const request: PageRequest | null =
    base.request ??
    (following
      ? {
          id: `request-${id}`, status: 'following', approval: 'approved', mine: false,
          // handed over by an admin script for someone who asked in another request app
          requestedByName: 'Orla Stubbins', requestedVia: 'another request app',
          detail: '34 episodes: 17 in the library, 1 on the way, 10 missing (the last grab of 1 failed), 6 not aired yet; next S04E03 on ' +
            new Date(Date.now() + 5 * 86_400_000).toISOString().slice(0, 10),
          requestedAt: new Date(Date.now() - 12 * 86_400_000).toISOString(),
        }
      : null)
  return {
    ...base,
    request,
    mediaType: 'series',
    overview:
      'In a harbour town where the ferries stopped running, a night clerk keeps the station open for travellers who never ' +
      'quite arrive. Each season follows one crossing, and what it costs the people who wait for it.',
    tagline: following ? 'The last ferry is never the last.' : undefined,
    runtime: 44 + (id % 15),
    firstAirDate: `${year}-09-01`,
    lastAirDate: following ? `${year + 3}-11-28` : `${year + 3}-12-19`,
    status: following ? 'Returning Series' : 'Ended',
    certification: 'TV-14',
    creators: [person(id + 30), person(id + 31)],
    networks: ['Example Network'],
    seasonCount: 4,
    episodeCount: 34,
    seasons,
    trailerKey: following ? 'kL9mN1pQ3rS' : undefined,
    acquire:
      total && held
        ? {
            ...total, tracked: true, titleId: `series:${id}`, monitored: made?.monitored ?? true, followed: following, holdingsKnown: made?.holdingsKnown ?? true,
            status: made ? made.status : following ? 'failed' : 'complete',
            next: following ? { season: 4, episode: 3, airDate: new Date(Date.now() + 5 * 86_400_000).toISOString() } : undefined,
          }
        : base.request
          ? requestedTitle(`series:${id}`, base.request)
          : untracked,
  }
}
