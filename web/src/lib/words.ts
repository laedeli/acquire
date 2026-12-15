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

/** A request's one status, by the id the server gives (GET /api/wanted); a value this list does not know reads "unknown". */
export const requestStatusWords = {
  following: 'following',
  waiting: 'waiting',
  pending: 'pending',
  downloading: 'downloading',
  packaging: 'packaging',
  fulfilled: 'fulfilled',
  failed: 'failed',
  awaiting: 'awaiting',
  declined: 'declined',
  unknown: 'unknown',
} as const

/**
 * What acquire holds of a title or of one of its seasons, one status of a title's page (its "in acquire" box and its
 * seasons table). A status is one term without a count; a word another list has for the same thing is that list's.
 */
export const holdingStatusWords = {
  cantRead: "can't be read",
  inLibrary: 'in the library',
  notTracked: 'not tracked',
  notRead: titleStatusWords.notRead,
  noEpisodes: 'no episodes',
  complete: titleStatusWords.complete,
  packaging: requestStatusWords.packaging,
  onTheWay: titleStatusWords.onTheWay,
  failed: titleStatusWords.failed,
  missing: titleStatusWords.missing,
  notOut: 'not out',
  notChecked: 'not checked',
  wanted: 'wanted',
  notMonitored: titleStatusWords.notMonitored,
  partlyHeld: 'partly held',
  noneHeld: 'none held',
} as const

/** Who grabs what a request waits for. */
export const grabbedWords = { own: 'on its own', admin: 'by an admin' } as const

/** What a series grabbed on its own is grabbed from: the episodes that air from now on, or the ones that aired already too. */
export const grabbedFromWords = { new: 'new episodes', all: 'every episode' } as const

/** Why nothing of a request is grabbed on its own. */
export const heldBackWords = {
  off: 'disabled in settings',
  cinema: 'dated in cinemas only',
  unnumbered: 'releases not numbered',
} as const

/** A download's one state, by the id the server gives (GET /api/downloads); a value this list does not know reads "unknown". */
export const downloadStateWords = {
  queued: 'queued',
  downloading: 'downloading',
  completed: 'completed',
  imported: 'imported',
  failed: 'failed',
  unknown: 'unknown',
} as const

/** The download gateway's one status, the first that holds. */
export const gatewayStatusWords = {
  notConfigured: 'not configured',
  notChecked: 'not checked',
  unreachable: 'unreachable',
  noConfigApi: 'no configuration API',
  outOfSync: 'out of sync',
  refused: 'refused',
  inSync: 'in sync',
} as const

/** A download client's one state in the list. */
export const clientStateWords = {
  disabled: 'disabled',
  refused: 'refused',
  noStatus: 'no status',
  reachable: 'reachable',
  unreachable: 'unreachable',
} as const

/** A search source's one health term. */
export const sourceHealthWords = {
  ok: 'ok',
  disabled: 'disabled',
  keyUnreadable: 'key unreadable',
  backingOff: 'backing off',
  limitReached: 'limit reached',
  failing: 'failing',
  cannotRun: 'cannot run',
  loginFailed: 'login failed',
  unknown: 'unknown',
} as const

/** The subtitle source's one status. */
export const subtitleSourceWords = {
  off: 'disabled',
  notSetUp: 'not set up',
  notWorking: 'not working',
  signedIn: 'signed in',
  setUp: 'set up',
} as const

export const words = {
  /**
   * What every view says when a read or a send fails: one term of the list by cause, `try again`, and the server's own
   * text under details (the dialogs' `details`).
   */
  states: {
    tryAgain: 'try again',
    cause: {
      signedOut: 'signed out',
      notAllowed: 'not allowed',
      notFound: 'not found',
      serverError: 'server error',
      unreachable: 'unreachable',
      failed: 'failed',
    },
  },
  discover: { empty: 'no titles', facts: { label: 'title', year: 'year', kind: 'kind' } },
  settings: {
    save: 'save',
    saved: 'saved',
    on: 'on',
    off: 'off',
    yes: 'yes',
    no: 'no',
    searchAndGrab: {
      title: 'search and grab',
      /** The one sentence under the heading; the heading leads to the docs. */
      intro: 'what is searched first, and what is grabbed on its own.',
      docs: 'what-is-grabbed-on-its-own',
      searchFirst: { label: 'search first', hint: 'the other protocol only when this finds nothing', usenet: 'usenet', torrent: 'torrent' },
      floor: { label: 'free space floor (GB)', hint: 'grabs are refused below this' },
      concurrent: { label: 'downloads at once', hint: 'in flight across all clients' },
      grabNew: { label: 'new and requested', hint: 'aired within the days below, or requested' },
      newWithin: { label: 'new within (days)', hint: 'how recently an episode aired to count as new' },
      delayDate: { label: 'delay after air date (hours)', hint: '0: from the air date on' },
      airTimes: { label: 'exact air times', hint: "off: the air date alone", tvmaze: 'TVmaze', off: 'off' },
      delayStamp: { label: 'delay after it airs (minutes)', hint: '0: from then on' },
      everything: { label: 'everything missing', hint: 'the backlog too; off: only searched' },
    },
    airTimes: {
      label: "TVmaze's air times",
      read: 'read',
      unknown: 'not known to TVmaze',
      notRead: 'not read yet',
      readAgain: 'read again',
      held: 'episodes held',
      heldMoved: 'held after a move',
      failingEnded: 'ended, no answer',
      lastError: 'last error',
    },
    requests: {
      title: 'requests',
      intro: 'who may request, and what is approved on its own.',
      docs: 'approval',
      approval: { label: 'approval', hint: "an admin's own request is always at once", at: 'at once', admin: 'by an admin' },
      /** Said once for the rules, not under each field. */
      overLimit: 'a request over a limit waits for an admin and says why.',
      rule: {
        name: { label: 'name', hint: 'shown on each request it approves' },
        active: { label: 'active' },
        appliesTo: { label: 'applies to', hint: 'every user: anyone with the role of a user', people: 'named people', everybody: 'every user' },
        kinds: { label: 'kinds', movies: 'movies', series: 'series' },
        people: { label: 'people', hint: 'those who asked for a request before', none: 'nobody asked for a request yet' },
        perPerson: { label: 'requests per person, 7 days', hint: 'counted over every rule' },
        maxSeasons: { label: 'most seasons', hint: '0: no limit' },
        maxSize: { label: 'largest release, GB', hint: '0: no limit' },
        maxQuality: { label: 'highest quality', hint: 'any: no limit', any: 'any' },
        add: 'add a rule',
        remove: 'remove this rule',
      },
    },
    subtitles: {
      title: 'subtitles',
      intro: 'new arrivals first, then the rest, up to the daily limit.',
      docs: 'the-daily-limit-and-what-waits',
      facts: {
        languages: 'languages',
        languagesSet: 'languages set',
        forAcquire: 'for acquire',
        forPlatform: 'for the platform',
        source: 'source',
        noName: 'the subtitle source',
        status: 'status',
        missing: 'missing setting',
        problem: 'problem',
        allowed: 'account downloads a day',
        left: 'account left today',
        daily: 'automatic downloads a day',
        used: 'automatic used today',
      },
      downloading: { label: 'downloading', hint: 'off: only what you find or pick is downloaded' },
      machine: { label: 'machine translations', hint: 'translated by a machine or AI, as a source marks them', allowed: 'allowed', picked: 'picked only' },
    },
    profile: {
      docs: 'the-console',
      profiles: 'profiles',
      default: 'default',
      none: 'no profiles',
      preferProtocol: { label: 'prefer protocol', hint: 'which kind of source wins when both are available', usenet: 'usenet (NZB first)', torrent: 'torrent first', any: 'no preference' },
      resolutions: { label: 'resolutions', hint: 'the first listed wins; unticked: never preferred' },
      codecs: { label: 'preferred codecs', hint: 'comma separated, e.g. x265, hevc' },
      reject: { label: 'reject terms', hint: 'a release with one of these in its name is never grabbed' },
      minSize: { label: 'min size (MB)', hint: 'anything smaller is treated as junk' },
      maxSize: { label: 'max size (MB)', hint: 'keeps 70 GB remuxes out' },
      minSeeders: { label: 'min seeders', hint: 'torrents only' },
      hdr: 'prefer HDR and Dolby Vision',
    },
  },
  clients: {
    title: 'clients',
    /** The one sentence under the heading. */
    intro: 'a grab goes to the enabled client that handles its protocol, lowest priority first.',
    empty: 'no clients',
    add: 'add client',
    onlyAdmin: 'download clients are managed by an admin',
    gateway: { status: 'gateway', revision: 'revision', gatewayRevision: 'gateway revision', refused: 'refused', key: 'ACQUIRE_CONFIG_KEY', set: 'set', notSet: 'not set' },
    test: { result: 'result', version: 'version', reason: 'reason', reachable: 'reachable', unreachable: 'unreachable', testing: 'testing…' },
    tableLabel: 'download clients',
    columns: { client: 'client', type: 'type', address: 'address', handles: 'handles', saveFolder: 'save folder', acquireFolder: 'acquire folder', priority: 'priority', credentials: 'credentials', stored: 'stored', state: 'status', reason: 'reason', actions: 'actions' },
    actions: { enable: 'enable', disable: 'disable', test: 'test', edit: 'edit', remove: 'remove' },
    /** Read for what the empty mark stands for. */
    noDate: 'no date',
    same: 'same',
    noSecret: 'no credentials',
    credentials: { stored: 'stored', missing: 'missing', none: 'none' },
    managed: 'managed',
    hints: {
      id: 'fixed once saved; the first of a type is named after it',
      idSaved: 'fixed',
      address: 'where the gateway reaches it, e.g. http://worker:6789',
      secretStored: 'stored; type to replace it',
      secretNew: 'stored encrypted; never shown again',
      saveFolder: 'e.g. /downloads; empty: the default of the client',
      acquireFolder: 'the same folder in acquire; empty: the same path',
      priority: 'lower is tried first',
    },
    labels: { saveFolder: "save folder, client's view", acquireFolder: "same folder, acquire's view" },
  },
  sources: {
    nzb: 'NZB',
    onlyAdmin: 'search sources are managed by an admin',
    /** The one sentence under the heading. */
    intro: 'within a protocol, a source with a lower priority is asked first.',
    asked: { name: 'asked first', usenet: 'usenet', torrent: 'torrent' },
    enabled: { usenet: 'usenet enabled', torrent: 'torrent enabled' },
    test: { result: 'result', answers: 'answers', failed: 'failed', releases: 'releases', titles: 'titles', note: 'note', reason: 'reason' },
    health: { until: 'until', failures: 'failures' },
    definition: { name: 'name', id: 'id', type: 'type', login: 'login', description: 'description', site: 'site' },
    tableLabel: 'search sources',
    columns: { source: 'source', protocol: 'protocol', type: 'type', health: 'health', priority: 'priority', credentials: 'credentials', stored: 'stored', actions: 'actions' },
    type: { newznab: 'search api', definition: 'site definition' },
    credentials: { stored: 'stored', none: 'none' },
    actions: { enable: 'enable', disable: 'disable', test: 'test', edit: 'edit', remove: 'remove' },
    /** The names of the facts in a row's details. */
    facts: { address: 'address', reason: 'reason' },
    /** The line of the empty list. */
    empty: 'no search sources',
    add: 'add source',
    caps: { server: 'server', read: 'caps read', tvSearch: 'tv search', movieSearch: 'movie search' },
    /** The one sentence over the definition's form. */
    addIntro: 'paste a site definition, or pick its .yml file; its settings come next.',
    categories: { movies: 'movies', tv: 'tv', all: 'all' },
    usage: { queries: 'queries', downloads: 'downloads' },
    key: 'ACQUIRE_CONFIG_KEY',
    set: 'set',
    notSet: 'not set',
    /** Read for what the empty mark stands for. */
    noSecrets: 'none needed',
    noDate: 'no date',
    hints: { priority: 'lower is asked first', limit: 'empty: no limit', newDefinition: 'its secret settings are typed again' },
  },
  /**
   * The console's dialogs: a title that is the action and the thing, facts as
   * a name and a value, `cancel` and one button with the verb. A failure is
   * one status word; the server's own text stands under details.
   */
  dialog: {
    cancel: 'cancel',
    failed: 'failed',
    empty: 'empty',
    details: 'details',
    names: {
      title: 'title', status: 'status', download: 'download', client: 'client', source: 'source', request: 'request', stays: 'stays', goes: 'goes',
      release: 'release', following: 'following', key: 'key', usageCounters: 'usage counters', confirmation: 'confirmation',
    },
    removeRequest: { title: 'remove request', verb: 'remove', ends: 'ends' },
    magnet: { title: 'grab magnet', verb: 'grab', label: 'magnet or .torrent URL' },
    cancelDownload: { title: 'remove download', verb: 'remove', request: 'wanted', release: 'blocked' },
    removeClient: { title: 'remove client', verb: 'remove', goes: 'credentials', stays: 'finished downloads' },
    removeSource: { title: 'remove search source', verb: 'remove', removed: 'removed', stays: 'grab history' },
    saveSettings: { title: 'save search and grab', verb: 'save', needed: 'needed' },
  },
  /** The setup notice over requests and search: a status, the parts that are open, and the way to them. */
  setup: {
    needs: 'setup incomplete',
    degraded: 'setup degraded',
    names: { missing: 'missing', degraded: 'degraded', parts: 'parts' },
    /** The name of the group of the platform's own summaries under details. */
    summary: 'summary',
    configure: 'configure',
    parts: { sources: 'search sources', clients: 'clients', 'grab-policy': 'search and grab' },
    /** The side navigation's word, for a screen reader, for a setup view whose part is missing; a degraded part is announced `names.degraded`. */
    needsSetup: 'needs setup',
  },
  requests: {
    title: 'requests',
    tableLabel: 'requests',
    columns: { title: 'title', requested: 'requested', requestedBy: 'requested by', status: 'status', grab: 'grab', from: 'from', progress: 'progress', actions: 'actions' },
    /** Read for what the empty mark stands for. */
    noDate: 'no date',
    noName: 'no name',
    noGrab: 'nothing to grab',
    noFrom: 'not a series',
    noProgress: 'no download',
    empty: 'no requests',
    actions: { approve: 'approve', decline: 'decline', findGrab: 'find & grab', releases: 'releases', magnet: 'magnet', remove: 'remove' },
    /** The names of the facts in a row's details. */
    facts: {
      reason: 'reason',
      note: 'note',
      via: 'via',
      heldBack: 'held back',
      episodes: 'episodes',
      held: 'held',
      onTheWay: 'on the way',
      missing: 'missing',
      upcoming: 'upcoming',
      failedGrabs: 'failed grabs',
      nextEpisode: 'next episode',
      nextAir: 'next air date',
    },
  },
  downloads: {
    title: 'downloads',
    columns: { title: 'title', client: 'client', state: 'status', progress: 'progress', speed: 'speed', left: 'time left', finished: 'finished', actions: 'actions' },
    noDate: 'no date',
    noSize: 'no size',
    noValue: 'no value',
    noSpeed: 'not moving',
    noLeft: 'no estimate',
    noFinish: 'not finished',
    empty: 'no downloads',
    /** A downloading download that moves at no speed: its status in the state column, in place of "downloading". */
    progress: { stalled: 'stalled' },
    actions: { pause: 'pause', resume: 'resume', start: 'start again', cancel: 'remove' },
    /** The names of the facts in a row's details, and of a request's under way. */
    facts: { reason: 'reason', done: 'done', size: 'size', speed: 'speed', left: 'time left', seeders: 'seeders', health: 'health', clientState: 'client status' },
    /** The client's own numbers, over the list. */
    clients: { client: 'client', status: 'status', down: 'down', freeDisk: 'free disk', reachable: 'reachable', unreachable: 'unreachable', paused: 'paused', reason: 'reason' },
  },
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
    empty: 'no titles',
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
    sections: { facts: 'facts', seasons: 'seasons', episodes: 'episodes', target: 'target', inAcquire: 'in acquire' },
    /** The names of the facts of the "in acquire" box that the head's facts do not have, and its buttons. */
    box: {
      label: 'what acquire holds of the title',
      nextEpisode: 'next episode',
      airs: 'airs',
      homeRelease: 'home release',
      approval: 'approval',
      openRequests: 'open requests',
      /** The disclosure that holds the server's own text. */
      details: 'details',
    },
    /** The head's list of names and values. */
    facts: {
      label: 'what acquire tracks of the title',
      status: 'status',
      kind: 'kind',
      year: 'year',
      runs: 'runs',
      monitored: 'monitored',
      requestedBy: 'requested by',
      holdingsChecked: 'holdings asked',
      episodes: 'episodes',
      held: 'held',
      missing: 'missing',
      onTheWay: 'on the way',
      upcoming: 'upcoming',
      failed: 'failed',
      nextAirDate: 'next air date',
    },
    runs: { running: 'running', ended: 'ended' },
    /** The names of the facts under a title's name on a page opened from discover. */
    page: {
      label: 'facts of the title',
      runtime: 'runtime',
      firstAired: 'first aired',
      lastAired: 'last aired',
      seasons: 'seasons',
      episodes: 'episodes',
      episodeLength: 'episode length',
      genres: 'genres',
      rating: 'rating',
      status: 'status',
    },
    /** The names of the facts of a request on that page, and who asked when the person asked themself. */
    asked: { label: 'request', requested: 'requested', requestedBy: 'requested by', via: 'via', you: 'you' },
    yes: 'yes',
    no: 'no',
    /** The value of holdings asked while acquire has not asked the catalog. */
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
        failed: 'failed',
        status: 'status',
        progress: 'progress',
      },
      /** The season row of the specials. */
      specials: 'specials',
      noName: 'no name',
      noAired: 'no date',
      noCount: 'no value',
      noProgress: 'no progress',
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
      columns: { when: 'grabbed', release: 'release', via: 'via', state: 'status' },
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
  search: {
    placeholder: 'title or release name',
    search: 'search',
    columns: { release: 'release', protocol: 'protocol', source: 'source', size: 'size', seeders: 'seeders', score: 'score' },
    rejected: 'rejected',
    /** Read for what the empty mark stands for. */
    noSeeders: 'not a torrent',
    empty: 'no releases',
    scope: { name: 'sources', all: 'all enabled', selected: '{n} selected' },
    noAnswer: 'no answer from',
    grab: { button: 'grab', request: 'request', created: 'created', forRequest: 'for request' },
  },
  missing: {
    groupMovies: 'movies',
    columns: { status: 'status', grab: 'grab', search: 'search', searchAgain: 'next search', lastAsked: 'last asked' },
    tabsLabel: 'filter missing by status',
    /** What the toolbar counts on a tab: "12 missing". */
    heading: { missing: 'missing', way: 'on the way', attention: 'need attention' },
    /** Where a grab stands, one word. */
    grab: { queued: 'queued', grabbed: 'grabbed', downloaded: 'downloaded', waiting: 'waiting', failed: 'failed' },
    /**
     * What the last search came to. "seen in list" is no search: the release
     * was noticed in a source's list of newest releases before its window
     * opened, and is searched first when it does.
     */
    search: { found: 'found', none: 'nothing found', error: 'failed', seen: 'seen in list' },
    title: 'missing',
    subtitle: 'aired, monitored, and not in the library',
    /** A toast: how many of the targets asked for were skipped because the library holds them or a grab is under way. */
    skipped: 'skipped',
    /** A toast: the catalog is asked what the library holds, and the list follows. */
    asking: 'asking the catalog',
    errors: { grab: "couldn't queue the grab", reconcile: "couldn't ask the catalog" },
    /** The facts over the list. */
    header: {
      label: 'the list and what is grabbed',
      held: 'held',
      series: 'series',
      movies: 'movies',
      holdingsAsked: 'holdings asked',
      listed: 'listed',
    },
    policy: {
      names: { mode: 'grabbed on its own', newWithin: 'new within', after: 'after', delay: 'delay', delayByDate: 'delay by date' },
      mode: { all: 'everything', new: 'new and requested', none: 'nothing' },
      after: { airDate: 'air date', broadcastEnd: 'broadcast end' },
      day: 'day',
      days: 'days',
      hour: 'hour',
      hours: 'hours',
      minute: 'minute',
      minutes: 'minutes',
    },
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
    columns: { nextTry: 'next try', version: 'version' },
    tabsLabel: 'filter subtitles by status',
    version: { ai: 'AI', traditional: 'Traditional' },
    noVersion: 'plain',
    header: {
      label: 'titles and downloads',
      left: 'account left today',
      automatic: 'automatic today',
      renews: 'renews',
      languagesSet: 'languages set',
      forAcquire: 'for acquire',
      forPlatform: 'for the platform',
      listed: 'listed',
    },
    toast: { queued: 'queued', skipped: 'have subtitles already', removed: 'removed' },
    dialog: { preview: 'preview', details: 'details' },
    /** Read for what the empty mark stands for. */
    noNextTry: 'no try planned',
    noAired: 'no date',
    /** What the toolbar counts on a tab: "12 not found". */
    heading: { attention: 'need attention', notfound: 'not found', waiting: 'waiting', way: 'on the way', has: 'with subtitles' },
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
