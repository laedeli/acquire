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
    /** Read for what the table's empty mark stands for: a count of zero, no year, no season missing. */
    zero: '0',
    noYear: 'no year',
    noSeasons: 'none',
  },
} as const
