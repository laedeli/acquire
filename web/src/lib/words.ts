// The console's words: what a person reads, written once, lowercase in the
// design system's voice. A view takes its words from its own block here, so
// the same thing is said the same way everywhere and can be found in one place.

/** A title's one status in the library, by the id the server gives (GET /api/titles). */
export const titleStatusWords = {
  notMonitored: 'not monitored',
  notRead: 'not read',
  unknown: 'unknown',
  failed: 'failed',
  missing: 'missing',
  onTheWay: 'on the way',
  upcoming: 'upcoming',
  complete: 'complete',
} as const

export const words = {
  library: {
    /** The view's name, in the navigation and as its heading. */
    title: 'library',
    tabsLabel: 'filter the library by kind',
    tabs: { all: 'all', series: 'series', movies: 'movies' },
    tableLabel: 'tracked titles',
    columns: {
      title: 'title',
      year: 'year',
      kind: 'kind',
      episodes: 'episodes',
      held: 'held',
      missing: 'missing',
      onTheWay: 'on the way',
      upcoming: 'upcoming',
      seasonsMissing: 'seasons missing',
      nextAirDate: 'next air date',
      status: 'status',
    },
    kind: { series: 'series', movie: 'movie' },
    search: { label: 'search titles', placeholder: 'title, year or tmdb id' },
    facets: {
      status: 'status',
      runs: 'runs',
      request: 'request',
      any: 'all',
    },
    runs: { running: 'running', ended: 'ended' },
    request: { followed: 'followed', none: 'not followed' },
    sort: {
      label: 'sort',
      title: 'title',
      year: 'year',
      missing: 'missing',
      nextAir: 'next air date',
    },
    loading: 'loading the library…',
    loadFailed: "couldn't load the library",
    loadFailedLine: 'the list of tracked titles could not be read.',
    refreshFailed: "couldn't refresh the library",
    tryAgain: 'try again',
    empty: 'no titles yet',
    emptyLine: 'a title requested in discover is tracked here.',
    noMatch: 'no titles match',
    noMatchLine: 'nothing in this list fits the search and filters.',
    clearFilters: 'clear filters',
    /** What the search and facets leave of the tab: "312 of 2,500". */
    resultCount: '{shown} of {total}',
    /** Read for what the table's empty mark stands for: no year, no season missing. */
    noYear: 'no year',
    noSeasons: 'none',
  },
  missing: {
    groupMovies: 'movies',
    columns: { grab: 'grab', search: 'search', searchAgain: 'next search', lastAsked: 'last asked' },
    /** What the toolbar counts on a tab: "12 missing". */
    heading: { missing: 'missing', way: 'on their way', attention: 'need attention' },
    /** Where a grab stands, one word. */
    grab: { queued: 'queued', grabbed: 'grabbed', downloaded: 'downloaded', waiting: 'waiting', failed: 'failed' },
    /**
     * What the last search came to. "seen in list" is no search: the release
     * was noticed in a source's list of newest releases before its window
     * opened, and is searched first when it does.
     */
    search: { found: 'found', none: 'nothing found', error: 'failed', seen: 'seen in list' },
    /** Read for what the empty mark stands for. */
    noGrab: 'no grab',
    noSearch: 'not searched',
    /** The names of the facts in a row's details. */
    details: { reason: 'reason', searchNote: 'search note', searchBy: 'search by', catalogNote: 'catalog note' },
    searchByText: 'text only',
  },
  subtitles: {
    groupMovies: 'movies',
    columns: { nextTry: 'next try' },
    /** What the toolbar counts on a tab: "12 not found". */
    heading: { attention: 'need attention', notfound: 'not found', waiting: 'waiting', way: 'on their way', has: 'with subtitles' },
    /** The server's status line for the row, as the data gives it. */
    note: 'note',
    /** The names of the facts of a version, in a row's details. */
    facts: {
      source: 'source',
      release: 'release',
      fit: 'fit',
      fingerprint: 'fingerprint',
      downloads: 'downloads',
      rating: 'rating',
      hearingImpaired: 'hearing impaired',
      script: 'script',
      file: 'file',
      reported: 'reported',
      original: 'original',
      added: 'added',
    },
    /** The values the flags take: shown only where they are set. */
    values: { matches: 'matches', yes: 'yes', traditional: 'Traditional' },
  },
} as const
