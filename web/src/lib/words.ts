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

/** A target's one status on a title's page, by the id the server gives (GET /api/titles/{id}). */
export const targetStatusWords = {
  held: 'held',
  missing: 'missing',
  onTheWay: 'on the way',
  failed: 'failed',
  upcoming: 'upcoming',
  notMonitored: 'not monitored',
  unknown: 'unknown',
} as const

/** A grab's one state on a target's row, by the id the server gives (GET /api/titles/{id}, a target's newest grabs). */
export const grabStateWords = {
  pending: 'pending',
  grabbed: 'grabbed',
  downloaded: 'downloaded',
  imported: 'imported',
  failed: 'failed',
  unknown: 'unknown',
} as const

/** What started a grab, by the id the server gives; a value this list does not know reads "other". */
export const grabViaWords = {
  sweep: 'sweep',
  rss: 'new releases',
  missing: 'missing view',
  pick: 'picked',
  search: 'search',
  request: 'request',
  replace: 'replace',
  other: 'other',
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
    noDate: 'no date',
  },
  /** A tracked title's page (views/Title.tsx, views/Tracked.tsx). */
  titlePage: {
    /** The way back: where the page was opened from. */
    backTo: 'back to {place}',
    backToLibrary: 'back to library',
    /** The head's button where a request is possible. */
    request: 'request',
    loading: 'loading the title…',
    notFound: 'no such title',
    notFoundLine: 'acquire does not track it.',
    loadFailed: "this title can't be shown",
    tryAgain: 'try again',
    refreshFailed: "couldn't refresh the title",
    /** The kind of a title, over its name. */
    kind: { series: 'series', movie: 'movie' },
    sections: { facts: 'facts', seasons: 'seasons', episodes: 'episodes', target: 'target' },
    /** The head's list of names and values. */
    facts: {
      label: 'what acquire tracks of the title',
      status: 'status',
      kind: 'kind',
      year: 'year',
      runs: 'runs',
      monitored: 'monitored',
      requestedBy: 'requested by',
      holdingsChecked: 'holdings checked',
      episodes: 'episodes',
      held: 'held',
      missing: 'missing',
      onTheWay: 'on the way',
      upcoming: 'upcoming',
      failed: 'failed',
      nextAirDate: 'next air date',
    },
    runs: { running: 'running', ended: 'ended' },
    yes: 'yes',
    no: 'no',
    /** The value of holdings checked while acquire has not asked the catalog. */
    unknown: 'unknown',
    /** Read for what a dash stands for. */
    noYear: 'no year',
    noRuns: 'no value',
    noRequester: 'no name',
    noDate: 'no date',
    seasons: {
      tableLabel: 'seasons',
      columns: {
        season: 'season',
        name: 'name',
        aired: 'aired',
        episodes: 'episodes',
        held: 'held',
        missing: 'missing',
        onTheWay: 'on the way',
        upcoming: 'upcoming',
        status: 'status',
      },
      noName: 'no name',
      noAired: 'no date',
      empty: 'no seasons yet',
      actions: 'actions',
      actionsFor: 'actions for season {season}',
      /** The name an episodes table has by its season. */
      episodesOf: 'episodes of season {season}',
    },
    episodes: {
      tableLabel: 'episodes',
      movieLabel: 'target',
      columns: {
        number: 'no.',
        title: 'title',
        aired: 'aired',
        status: 'status',
        progress: 'progress',
        lastSearch: 'last search',
        result: 'result',
        releases: 'releases',
      },
      empty: 'no target yet',
      noNumber: 'no number',
      noTitle: 'no title',
      noAired: 'no date',
      noProgress: 'no download',
      noSearch: 'not searched',
      noResult: 'not searched',
      noReleases: 'not counted',
      actions: 'actions',
      /** A row's name for its menu and its details toggle: "S04E07", or the movie. */
      rowName: { movie: 'the movie' },
    },
    result: { found: 'found', none: 'nothing found', error: 'failed' },
    /** The names of the facts in a row's details. */
    details: { reason: 'reason', bestRelease: 'best release' },
    grabs: {
      label: 'newest grabs',
      columns: { when: 'grabbed', release: 'release', via: 'via', state: 'state' },
    },
    actions: {
      pick: 'pick a release',
      grab: 'grab now',
      replace: 'replace the file',
      grabAll: 'grab all missing',
      /** The toolbar's heading: what the page holds to grab. */
      toolbar: 'episodes of the title',
      toolbarHeading: '{n} missing',
      grabSelected: 'grab {n} selected',
      selectAll: 'select all {n}',
    },
    confirm: {
      title: 'grab {n} missing',
      body: 'a search and grab of the best release is queued for each, one after another.',
      yes: 'grab {n}',
      no: 'cancel',
    },
    /** A grab that sent everything and skipped nothing: one fact, "8 queued". */
    toast: { queued: '{n} queued' },
    /**
     * A grab that skipped or did not send some: a banner titled with one of two terms, and what it came to as
     * names and counts. Its reason, where there is one, is in the banner's details.
     */
    grabOutcome: {
      partly: 'grab partly queued',
      none: 'grab not queued',
      label: 'grab result',
      queued: 'queued',
      skipped: 'skipped',
      notSent: 'not sent',
    },
    picked: 'picked a release for {name}',
    replaced: 'picked a release to replace the file of {name}',
    /** Why discover's part of the page is not there. */
    pageState: {
      off: 'TMDB is not set up',
      unknown: "TMDB doesn't know this title",
      unreachable: "TMDB doesn't answer",
    },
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
    noDate: 'no date',
    noSearchAgain: 'no search planned',
    noAsked: 'not asked',
    /** The names of the facts in a row's details. */
    details: { reason: 'reason', searchNote: 'search note', searchBy: 'search by', catalogNote: 'catalog note' },
    searchByText: 'text only',
  },
  subtitles: {
    groupMovies: 'movies',
    columns: { nextTry: 'next try' },
    /** Read for what the empty mark stands for. */
    noNextTry: 'no try planned',
    noAired: 'no date',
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
