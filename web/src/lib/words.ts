// The console's words: what a person reads, written once, lowercase in the
// design system's voice. A view takes its words from its own block here, so
// the same thing is said the same way everywhere and can be found in one place.

/** A title's one status in the library, by the id the server gives (GET /api/titles). */
export const titleStatusWords = {
  notMonitored: 'not monitored',
  notRead: 'not read',
  unknown: 'unknown',
  packaging: 'packaging',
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
  inLibrary: 'in library',
  notTracked: 'not tracked',
  notMonitored: titleStatusWords.notMonitored,
  notRead: titleStatusWords.notRead,
  unknown: titleStatusWords.unknown,
  failed: titleStatusWords.failed,
  missing: titleStatusWords.missing,
  onTheWay: titleStatusWords.onTheWay,
  upcoming: titleStatusWords.upcoming,
  complete: titleStatusWords.complete,
  packaging: titleStatusWords.packaging,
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
  paused: 'paused',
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

/**
 * Why a target a grab asked for was not queued, by the key of the server's `skippedBy` (POST /api/targets/grab); a key
 * this list does not know is summed under "other". Each term is the list's word for the same state where there is one.
 */
export const skipReasonWords = {
  inLibrary: holdingStatusWords.inLibrary,
  onTheWay: titleStatusWords.onTheWay,
  awaiting: requestStatusWords.awaiting,
  notFound: 'not found',
  other: 'other',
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

/**
 * Why a search source did not answer, by the code the server sends (`incompleteBy[].code` of a search); a code this
 * list does not know reads "failed". A state the sources list names has its word, referenced from there (backing off,
 * limit reached, cannot run, key unreadable, login failed); a source that cannot be reached is a client that cannot be
 * reached. `timed out` and `rate limited` are the search's own.
 */
export const noAnswerWords = {
  backingOff: sourceHealthWords.backingOff,
  queryLimit: sourceHealthWords.limitReached,
  cannotRun: sourceHealthWords.cannotRun,
  settingsUnreadable: sourceHealthWords.keyUnreadable,
  timedOut: 'timed out',
  signInRefused: sourceHealthWords.loginFailed,
  rateLimited: 'rate limited',
  unreachable: clientStateWords.unreachable,
  failed: titleStatusWords.failed,
} as const

/** The subtitle source's one status. */
export const subtitleSourceWords = {
  off: 'disabled',
  notSetUp: 'not set up',
  notWorking: 'not working',
  signedIn: 'signed in',
  setUp: 'set up',
} as const

/** How a subtitle fits a title's file, by the id the server gives (`match`); a value this list does not know reads "title only". */
export const fitWords = {
  file: 'file',
  release: 'release',
  titleOnly: 'title only',
} as const

export const words = {
  /** The side navigation: its groups and its views, in the order shown (Console.tsx). */
  navigation: {
    groups: { work: 'work', find: 'find', setup: 'setup' },
    views: {
      requests: 'requests',
      downloads: 'downloads',
      missing: 'missing',
      library: 'library',
      subtitles: 'subtitles',
      search: 'search',
      discover: 'discover',
      indexers: 'search sources',
      clients: 'clients',
      settings: 'settings',
    },
    /** In a setup view's place while the config cannot be read. */
    unreachable: {
      title: 'acquire unreachable',
      descriptionLine: "who may change the setup isn't known until acquire answers. this view opens then; it asks again every few seconds.",
    },
  },
  /**
   * What every view says when a read or a send fails: one term of the list by cause, `try again`, and the server's own
   * text under details (the dialogs' `details`).
   */
  states: {
    tryAgain: 'try again',
    /** The text of a read refused with 401, which a view shows under details. */
    sessionExpired: 'session expired',
    cause: {
      signedOut: 'signed out',
      notAllowed: 'not allowed',
      notFound: 'not found',
      serverError: 'server error',
      unreachable: 'unreachable',
      /** A source the console reads from is not set up (the list's word for off). */
      disabled: 'disabled',
      failed: 'failed',
    },
  },
  /** What the lists that sort share (lib/sorting.ts): the option of the order the server gives, where a list opens with it. */
  sort: { default: 'default' },
  discover: { empty: 'no titles', placeholder: 'search a movie or show to request…', facts: { label: 'title', year: 'year', kind: 'kind' } },
  /** What stands in a picture's place where a title has none (components/Bits.tsx). */
  noPicture: { noPhoto: 'no photo', noPoster: 'no poster' },
  /** The credit the catalog's terms ask for wherever its data is shown (components/Bits.tsx). */
  tmdbNoticeLine: 'Titles, pictures and details from TMDB. This product uses the TMDB API but is not endorsed or certified by TMDB.',
  /** The release picker's dialog (components/ReleasePicker.tsx); its columns and its button are the search view's. */
  releasePicker: {
    title: 'releases for {title}',
    seasonPack: 'season pack',
    empty: 'no releases found.',
  },
  /** The subtitle picker's dialog (components/SubtitlePicker.tsx); its columns are the subtitles' facts. */
  subtitlePicker: {
    comesInParts: 'comes in {n} parts',
    foreignPartsOnly: 'only parts in another language',
    unusable: 'unusable',
    traditional: 'traditional',
    useThisOne: 'use this one',
    searchAgain: 'search again',
    noRating: '—',
    /** The languages whose name the data gives otherwise, by tag. */
    languages: { 'zh-Hans': 'Chinese (Simplified)', 'zh-Hant': 'Chinese (Traditional)', 'pt-BR': 'Portuguese (Brazil)', 'pt-PT': 'Portuguese' },
    /** How the search was made, under details, as facts: names and values; `{left}` and `{allowed}` are filled in. */
    how: {
      searchedBy: 'searched by',
      byFile: 'file fingerprint, title, language',
      byTitle: 'title, language',
      noFingerprint: 'no fingerprint',
      release: 'release',
      account: 'account left today',
      accountValue: '{left} of {allowed}',
    },
    /** What using a version costs: `{n}` is what the account has left. */
    using: {
      unknown: ' Using one takes 1 of today’s downloads.',
      none: ' None of today’s downloads are left.',
      some: ' Using one takes 1 of the {n} {what} left today.',
      download: 'download',
      downloads: 'downloads',
    },
    addFailed: 'Couldn’t add it.',
    searchFailed: 'Couldn’t search.',
    foundForFile: 'Versions found for this file.',
    foundForTitle: 'Versions found for this title.',
    nothingIn: 'Nothing in {language} for this title.',
  },
  settings: {
    save: 'save',
    /** The footer of a settings form: the signal, the quiet button and the one emphasized button. */
    unsaved: 'unsaved changes',
    cancel: 'cancel',
    saveChanges: 'save changes',
    /** The toast of a save that sent nothing, and the toast of a save that worked. */
    noChanges: 'no changes',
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
      label: 'air times',
      read: 'read',
      unknown: 'not known',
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
        /** Where the languages come from: the scope as one of two terms, and (in settings only) the setting's key as the server sends it. */
        languagesFrom: 'languages from',
        languagesSetting: 'languages setting',
        fromPlatform: 'platform',
        fromAcquire: 'acquire',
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
      docs: 'the-quality-profile',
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
    /** What a save says of the gateway: `{id}` and `{error}` are filled in. */
    sync: {
      saved: '{id} saved and live on the gateway.',
      savedNotApplied: '{id} saved, but the gateway has not applied it yet: {error}',
      notApplied: 'saved, but the gateway has not applied it: {error}',
      unknown: 'unknown',
    },
    /** The names of the fields of the client's dialog that its table has no column for. */
    form: {
      addTitle: 'add download client',
      editTitle: 'edit {id}',
      id: 'id',
      authentication: 'authentication',
      username: 'username',
      token: 'token',
      password: 'password',
      removeSecret: 'remove the stored secret',
      category: 'category',
    },
  },
  /** What the clients' and the search sources' dialogs say alike. */
  form: { checkFields: 'check the highlighted fields.', enabled: 'enabled' },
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
    /** The dialogs that add and edit a source; `{name}`, `{error}`, `{reason}`, `{n}` and `{total}` are filled in. */
    form: {
      addTitle: 'add search source',
      editTitle: 'edit {name}',
      addDefinition: 'add from a site definition',
      add: 'add',
      protocolUsenet: 'usenet (newznab)',
      protocolTorrent: 'torrent (torznab)',
      addressHint: 'the source’s base address, without the API path or key',
      addressPlaceholder: 'https://',
      apiPath: 'api path',
      apiPathHint: '/api for most sources',
      apiKey: 'api key',
      keyStored: 'a key is stored; type to replace it',
      keyNew: 'stored encrypted; never shown again; empty for a public source',
      removeKey: 'remove the stored key',
      movieCategories: 'movie categories',
      tvCategories: 'tv categories',
      categoriesFromCaps: 'from the source’s caps; empty searches every category',
      categoriesFree: 'category ids, comma separated; test to list the source’s own',
      queriesPerDay: 'queries per day',
      downloadsPerDay: 'downloads per day',
      limitHint: 'empty: no limit',
      definition: 'definition',
      definitionHint: "YAML, as the community's collection writes it",
      definitionPlaceholder: 'id: …\nname: …\nlinks:\n  - https://…',
      pickFile: 'pick a .yml file',
      fileTooLarge: 'larger than 1 MiB',
      notReadable: 'the site definition cannot be read:',
      newNotReadable: 'the new definition cannot be read:',
      typeToReplace: 'type to replace it',
      secretNew: 'stored encrypted; never shown again',
      removeStored: 'remove the stored {name}',
      link: 'link',
      linkHint: "the site's address to use, of the ones the definition names",
      replace: 'replace the definition with a newer version',
      newDefinition: 'new definition',
      cannotRunLine: 'cannot run here: {reason}',
      added: '{name} added',
      saved: '{name} saved.',
      savedNoCaps: '{name} saved, but its caps could not be read: {error}',
      secrets: '{n} of {total} stored',
    },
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
    /** A part's state, the value of its fact: the fixed list of what can be open. A degraded part is also what the side navigation's screen-reader word says for one. */
    partState: { 'needs-setup': 'missing', degraded: 'degraded' },
    /** The name of the group of the platform's own summaries under details. */
    summary: 'summary',
    configure: 'configure',
    parts: { sources: 'search sources', clients: 'clients', 'grab-policy': 'search and grab', subtitles: 'subtitles' },
    /** The side navigation's word, for a screen reader, for a setup view whose part is missing; a degraded part is announced `partState.degraded`. */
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
    /** What the search and the status filter leave of a tab: nothing. */
    noMatch: 'no matches',
    /** The tabs, each a term of the fixed list; "open" is every request that is none of awaiting, failed, fulfilled, declined. */
    tabs: { all: 'all', awaiting: 'awaiting', failed: 'failed', open: 'open', fulfilled: 'fulfilled' },
    tabsLabel: 'filter requests by status',
    /** What the search reaches: the name of who asked only for an admin. */
    search: { label: 'search requests', placeholder: 'title, year, name', placeholderUser: 'title, year' },
    /** The status filter: its name, and the choice that keeps every status. */
    facets: { status: 'status', any: 'all' },
    actions: { approve: 'approve', decline: 'decline', findGrab: 'find & grab', releases: 'releases', magnet: 'magnet', remove: 'remove' },
    /** The unit of a number the rule has in megabytes (size allowed): the number as the settings take it, then this. */
    units: { megabytes: 'MB' },
    /** The names of the facts in a row's details. */
    facts: {
      reason: 'reason',
      note: 'note',
      approvedBy: 'approved by',
      waitingWhy: 'wait reason',
      /** The values a wait reason shows beside its term, where the server sent them. */
      seasonsAllowed: 'seasons allowed',
      weeklyLimit: 'weekly limit',
      sizeAllowed: 'size allowed',
      qualityAllowed: 'quality allowed',
      /** The library that holds what a requester may not be told of. */
      library: 'library',
      waitReasonText: 'wait reason text',
      untilApproved: 'until approved',
      titleData: 'title data',
      readError: 'read error',
      /** Another system's own error text: only an admin gets it. */
      readErrorText: 'read error text',
      readAgain: 'read again',
      via: 'via',
      heldBack: 'held back',
      airTimes: 'air times',
      airTimesError: 'air times error',
      airTimesErrorText: 'air times error text',
      matchedSeries: 'matched series',
      heldForAirTime: 'held for air time',
      cinemaRelease: 'cinema release',
      releaseKind: 'release kind',
      searchedFrom: 'searched from',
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
    /** What the search and the state filter leave of a tab: nothing. */
    noMatch: 'no matches',
    /** The tabs, each a term of the fixed list; "active" is every download that is none of failed, completed, imported. */
    tabs: { all: 'all', failed: 'failed', active: 'active', completed: 'completed', imported: 'imported' },
    tabsLabel: 'filter downloads by status',
    /** What the search reaches: the name the title column shows. */
    search: { label: 'search downloads', placeholder: 'title' },
    /** The state filter, named as the column is: its name, and the choice that keeps every state. */
    facets: { state: 'status', any: 'all' },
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
    search: { label: 'search titles', placeholder: 'title, year or id' },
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
    /** The value of the fact `request` where the account may not request. */
    notAllowed: 'not allowed',
    previousTitle: 'the previous title',
    backToQuery: 'back to “{query}”',
    backToDiscover: 'back to discover',
    posterOf: 'poster of {title}',
    originalTitle: 'original title:',
    trailer: 'trailer',
    noOverview: 'no overview',
    /** The names of the lines under "about". */
    about: { directedBy: 'directed by', createdBy: 'created by', network: 'network', networks: 'networks', released: 'released', id: 'id', tv: 'tv' },
    refreshFailed: "couldn't refresh the title",
    /** The kind of a title, over its name. */
    kind: { series: 'series', movie: 'movie' },
    sections: {
      facts: 'facts',
      seasons: 'seasons',
      episodes: 'episodes',
      target: 'target',
      inAcquire: 'in acquire',
      cast: 'cast',
      about: 'about',
      recommended: 'recommended',
      similar: 'similar',
    },
    /** The names of the facts of the "in acquire" box that the head's facts do not have, and its buttons. */
    box: {
      label: 'what acquire holds of the title',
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
    noStatus: 'no status',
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
      /** One fact for each reason a target was left out, where there is one: the names are `skipReasonWords`. */
      reasons: skipReasonWords,
    },
    picked: 'picked a release for {name}',
    replaced: 'picked a release to replace the file of {name}',
    /** Why discover's part of the page is not there. */
    pageState: {
      off: 'title details not set up',
      unknown: 'title details not found',
      unreachable: 'title details unreachable',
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
    /** The fact of a search whose server names no reason: the sources, joined. */
    noAnswer: 'no answer from',
    /** The label of the group of facts that names each source without an answer, for assistive technology. */
    noAnswerGroup: 'no answer',
    grab: { button: 'grab', request: 'request', created: 'created', forRequest: 'for request' },
  },
  missing: {
    groupMovies: 'movies',
    columns: { episode: 'episode', status: 'status', grab: 'grab', search: 'search', searchAgain: 'next search', lastAsked: 'last asked', actions: 'actions' },
    tabsLabel: 'filter missing by status',
    /** The status a row needs attention for; the others are the title statuses'. */
    needsAttention: 'failed',
    /** The tabs that no count heading has a word for. */
    tabs: { unaired: 'not yet aired', unknown: "can't be checked" },
    /** The label of the table, the list's own and the selection's. */
    tableLabel: 'missing episodes and movies',
    actionsFor: 'actions for {name}',
    grabAll: 'grab all {n}',
    askAgain: 'ask the catalog again',
    showThem: 'show them',
    /** Why the catalog cannot say what the library holds; `{them}` is `it` or `them`. */
    holdings: {
      notAskedOne: "it hasn't been asked of the catalog yet",
      notAskedMany: "they haven't been asked of the catalog yet",
      withoutIdentity: 'the catalog holds {them} without an identity',
      noIdentityAnswer: "the catalog doesn't answer holdings by identity yet",
      refused: "the catalog refused acquire's sign-in",
      noAnswer: "the catalog didn't answer",
      cannotSay: "the catalog couldn't say what the library holds of {them}",
      it: 'it',
      them: 'them',
    },
    /** What a grab queued, by the kind and the count: "8 episodes and 2 movies queued". */
    queued: { episode: 'episode', both: '{episodes} and {movies} queued', one: '{what} queued' },
    /** The banner of a refresh that failed over the list on screen; the time it was loaded follows. */
    staleRefresh: "couldn't refresh the list; it shows what was loaded",
    /** The banner of the titles that can't be checked. */
    unknown: {
      reason: 'what most of them say: {reason}',
      notAsked: 'acquire has not asked the catalog about them yet.',
      one: "title can't",
      many: "titles can't",
      line: '{n} {what} be checked: {reason}.',
      left: '{n} of their aired episodes are not in this list.',
      loadFailed: "couldn't load the titles.",
      tableLabel: "titles that can't be checked",
      none: 'every series can be checked',
      movieOne: 'is a movie',
      movieMany: 'are movies',
      movies: "{n} more {what}, which this list doesn't show.",
    },
    /** The empty states of the list. */
    states: {
      unairedTitle: '{n} not yet aired',
      unairedLine: "episodes that haven't aired and requested movies that aren't out yet aren't missing. each joins this list on the day it comes out.",
      loadFailedTitle: "couldn't load the missing list",
      loadFailedLine: 'the backlog could not be read. the list fills in once it can.',
      uncheckableTitle: 'nothing can be checked yet',
      uncheckableLine: "the library's holdings are unknown for all {n} titles, so nothing is known to be missing.",
      doneTitle: 'nothing missing',
      doneSomeUnknownLine: "nothing is missing of the titles whose holdings are known. {n} can't be checked.",
      doneLine: 'every aired, monitored episode and movie is in the library — or nothing is monitored yet.',
      noMatches: 'no matches',
      noAttentionTitle: 'nothing failed',
      noAttentionLine: 'no grab has failed.',
      noWayTitle: 'nothing on the way',
      noWayLine: 'no grab is under way right now.',
    },
    /** The search and the facets over the list. */
    filters: { placeholder: 'search titles or S04E07', aired: 'aired', anyTime: 'any time', week: 'this week', month: 'this month', older: 'older' },
    /** What the toolbar counts on a tab: "12 missing". */
    heading: { missing: 'missing', way: 'on the way', attention: 'failed' },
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
    /** A toast: the catalog is asked what the library holds, and the list follows. */
    asking: 'asking the catalog',
    errors: { reconcile: "couldn't ask the catalog" },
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
    columns: { language: 'language', nextTry: 'next try', version: 'version' },
    tabsLabel: 'filter subtitles by status',
    /** The status a row with subtitles has; the others are the lists' words. */
    hasSubtitles: 'has subtitles',
    /** What a movie is called in a row's name where it has no title. */
    aMovie: 'a movie',
    allLanguages: 'all languages',
    settings: 'settings',
    openSettings: 'open settings',
    pickVersion: 'pick a version',
    /** The label of the table, the list's own and the selection's. */
    tableLabel: 'titles and their subtitles',
    /** What the selection's button and a group's button say; `{language}` keeps its case. */
    find: { subtitles: 'find subtitles for {n} selected', language: 'find {language} for {n} selected', all: 'find all {n}' },
    added: 'Added {name}.',
    nothingToPreview: 'Nothing to preview.',
    errors: {
      queue: 'Couldn’t queue them.',
      remove: 'Couldn’t remove the {language} subtitle.',
      preview: 'Couldn’t load it: {reason}',
      refresh: 'Couldn’t refresh the list. It shows what was loaded before.',
      loadFailedTitle: "couldn't load the subtitles",
      loadFailedLine: 'The list couldn’t be read. It fills in once it can.',
    },
    /** The banners over the list. */
    banners: {
      off: 'Subtitles are disabled, so nothing new is searched for.',
      offDetails: 'subtitles.enabled is off',
      notSetUp: '{source} isn’t set up, so nothing is downloaded. Settings shows what’s missing.',
      missingDetails: 'missing: subtitles.opensubtitles.{keys}',
      problem: 'Subtitles can’t be looked for right now.',
      manual: 'Automatic downloads are off. Only what you find or pick is downloaded.',
    },
    /** The empty states of the list, by tab and by setup. */
    empty: {
      attentionTitle: 'nothing failed',
      attentionManualLine: 'Automatic downloads are off, so subtitles are downloaded when you find or pick them. Titles that no source has are under “not found”; found ones wait for you under “waiting”.',
      attentionAutoLine: 'Subtitles are downloaded on their own. Titles that no source has are under “not found”; found ones that wait for a later day are under “waiting”.',
      notfoundTitle: 'every search found one',
      notfoundLine: 'Every title searched so far has a match in each language.',
      waitingTitle: 'nothing waiting',
      waitingLine: 'Everything found so far is downloaded or on the way.',
      wayTitle: 'nothing on the way',
      wayLine: 'Nothing is downloading right now.',
      hasTitle: 'no subtitles yet',
      hasLine: 'Titles show up here, one row per language, once they have a subtitle.',
      notSetUpTitle: "subtitles aren't set up",
      notSetUpLine: 'Settings shows what’s missing.',
      disabledTitle: 'subtitles are disabled',
      disabledLine: 'Subtitles are disabled, so nothing is searched for.',
      noMatchesLine: 'Nothing in this list fits the search and the language.',
    },
    version: { ai: 'AI', traditional: 'traditional' },
    noVersion: 'plain',
    header: {
      label: 'titles and downloads',
      left: 'account left today',
      renews: 'renews',
      listed: 'listed',
    },
    toast: { queued: 'queued', skipped: 'have subtitles already', removed: 'removed' },
    dialog: { preview: 'preview', details: 'details' },
    /** Read for what the empty mark stands for. */
    noNextTry: 'no try planned',
    noAired: 'no date',
    /** What the toolbar counts on a tab: "12 not found". */
    heading: { attention: 'failed', notfound: 'not found', waiting: 'waiting', way: 'on the way', has: 'with subtitles' },
    /**
     * The names of the facts of a row and of the version behind it, in a row's details. `origin` is where the subtitle
     * a title has came from; `source` is the service a version comes from, so the two are not named alike.
     */
    facts: {
      trouble: 'trouble',
      retry: 'retry',
      failures: 'failures',
      origin: 'origin',
      otherScript: 'other script',
      search: 'search',
      queue: 'queue',
      wait: 'wait',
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
      // of a title the catalog matched to another film, on its page too: the day it was seen, and a subtitle that stayed
      // because what it was found by was not kept
      matchedAnew: 'matched anew',
      subtitleSource: 'source of subtitle',
    },
    /** The values the flags take: shown only where they are set. */
    values: { matches: 'matches', yes: 'yes', traditional: 'traditional', unknown: 'unknown' },
    /** The fixed lists of a row's facts, by the server's value. */
    retry: { same: 'same version', another: 'another version', none: 'none' },
    origin: { acquire: 'acquire', file: 'file', separately: 'added separately', ai: 'AI' },
    script: { hans: 'simplified', hant: 'traditional' },
    queue: { today: 'today', 'daily limit': 'daily limit', 'downloads off': 'downloads off', 'not attachable': 'not attachable' },
    /** A wanted row's search; "not searched" is the missing view's word for the same thing (`noSearch`). */
    search: { asked: 'asked', 'not searched': 'not searched' },
    /** The days a match waits for the daily limit: "1 day", "3 days". */
    waitDays: { one: '{n} day', other: '{n} days' },
  },
} as const

/*
 * The terms of a request's details (lib/requests.ts), each a fixed list. A word the console has already is that word,
 * not written twice.
 */

/** What stands for the rule that approved a request when it has no name. */
export const approvedByWords = { rule: 'a rule' } as const

/** What a request awaiting approval means for the title: nothing of it is searched, or acquire goes on with it as before. */
export const untilApprovedWords = { notSearched: words.missing.noSearch, trackedBefore: 'tracked as before' } as const

/** Where the data of a followed title stands, while it is not read: being read, or the last read failed. */
export const titleDataWords = { reading: 'reading', failed: 'read failed' } as const

/** Where the air times of a series stand while they are not read. */
export const airTimesWords = { notRead: 'not read' } as const

/*
 * The causes the server names by a code (the code is the API's value, the term the console's word). A code this list
 * has no term for reads as `other`.
 */

/** Why a request awaiting approval waits for an admin, by the code the server sends (`wait.code`). */
export const waitReasonWords = {
  seasonsUnknown: 'seasons unknown',
  seasonsOverRule: 'too many seasons',
  weeklyLimit: 'weekly limit reached',
  startFailed: 'start failed',
  releasesOverRule: 'releases over limit',
  heldHidden: 'held, not for requester',
  other: 'other',
} as const

/**
 * Why a target is as it is, by the code the server sends (`cause.code` of a missing row, a tracked target, a request's
 * movie). A word that stands elsewhere is that entry. A code this list has no term for is not read: the server's sentence
 * (`detail`) is shown as it is.
 */
export const targetCauseWords = {
  queued: words.missing.grab.queued,
  waitingForSlot: 'waiting for slot',
  slotsUnknown: 'slots unknown',
  grabbed: words.missing.grab.grabbed,
  answerLost: 'answer lost',
  searchFailed: 'search failed',
  nothingUsable: 'nothing usable',
  releasesTooEarly: 'releases too early',
  startedAgain: 'started again',
  importWaits: 'import waits',
  handingOver: 'handing over',
  copying: 'copying',
  recordsUnreadable: 'records unreadable',
  folderMissing: 'folder missing',
  copyFailed: 'copy failed',
  handOverFailed: 'hand-over failed',
  copyStopped: 'copy stopped',
  handOverStopped: 'hand-over stopped',
  catalogNotReady: 'catalog not ready',
  fileRefused: 'file refused',
  fileNameTaken: 'file name taken',
  tooManyEpisodes: 'too many episodes',
  noMatchingFile: 'no matching file',
  noVideoFile: 'no video file',
  downloadCancelled: 'download cancelled',
  downloadLost: 'download lost',
  downloadFailed: 'download failed',
  packaging: titleStatusWords.packaging,
  inLibrary: 'in the library',
  notInPack: 'not in the pack',
  fileNotTakenIn: 'file not taken in',
  // why a grab was not made
  linkRefused: 'link refused',
  linkInvalid: 'link invalid',
  sourceRefusedFile: 'source refused file',
  fileTooLarge: 'file too large',
  awaitsApproval: requestStatusWords.awaiting,
  notMonitored: titleStatusWords.notMonitored,
  overRuleLimit: 'over rule limit',
  noTarget: 'no target',
  namesNoEpisode: 'names no episode',
  wrongEpisode: 'wrong episode',
  noTrackedEpisode: 'no tracked episode',
  volumeUnreadable: 'volume unreadable',
  noRoom: 'no room',
  belowReserve: 'below reserve',
  noClient: 'no client',
  sourceLimitReached: 'source limit reached',
  sourceRemoved: 'source removed',
  // acquire's own texts of a grab that was not made: a state of the grab is that entry; a state of the gateway or a
  // source is the thing's word and then the entry of its list (a row of a target is not that thing)
  timedOut: noAnswerWords.timedOut,
  fetchFailed: 'fetch failed',
  sourceBackingOff: `source ${sourceHealthWords.backingOff}`,
  sourceCannotRun: `source ${sourceHealthWords.cannotRun}`,
  releaseUnreadable: 'release unreadable',
  notReleaseFile: 'file invalid',
  clientRefusedRelease: 'client refused release',
  gatewayFailing: 'gateway failing',
  gatewayRefused: `gateway ${gatewayStatusWords.refused}`,
  gatewayBusy: 'gateway busy',
  gatewayUnreachable: `gateway ${gatewayStatusWords.unreachable}`,
  gatewayNotConfigured: `gateway ${gatewayStatusWords.notConfigured}`,
  grabFailed: 'grab failed',
} as const

/** What the sentence around the reason of a grab that was not made says, by the code the server sends (`cause.outcome`): the status of the fact `grab`. */
export const grabOutcomeWords = { searchedLater: 'searched again later', releaseBlocked: 'release blocked' } as const

/** What acquire saw of the file the library plays, by the code the server sends (`cause.libraryFile`). */
export const libraryFileWords = { notChecked: 'not checked', same: 'same file' } as const

/** The volume a cause is about, by the code the server sends (`cause.volume`). */
export const causeVolumeWords = { downloads: 'downloads' } as const

/** The names of the values a target's cause shows beside its term, where the server sent them. */
export const targetCauseFactWords = {
  downloads: 'downloads',
  downloadLimit: 'download limit',
  client: 'client',
  source: 'source',
  releasesFound: 'releases found',
  tooEarly: 'too early',
  tries: 'tries',
  file: 'file',
  /** The file the library plays the title from. */
  libraryFile: 'library file',
  episodesCovered: 'episodes covered',
  episodesAllowed: 'episodes allowed',
  release: 'release',
  failures: 'failures',
  /** What the sentence around a grab's reason says: the fact `grab` and its status. */
  grab: 'grab',
  httpStatus: 'http status',
  until: 'until',
  sizeLimit: 'size limit',
  volume: 'volume',
  needed: 'needed',
  free: 'free',
  reserve: 'reserve',
  protocol: 'protocol',
  limit: 'limit',
  /** Another system's own error text: only an admin gets it. */
  reasonText: 'reason text',
} as const

/** Why the last read of a title's data failed, by the code the server sends (`progress.readError.code`). */
export const readErrorWords = {
  notConfigured: 'not configured',
  noAnswer: 'no answer',
  unknownTitle: 'title unknown',
  unreadable: 'unreadable',
  saveFailed: 'save failed',
  other: 'other',
} as const

/** Why the last read of a series' air times failed, by the code the server sends (`progress.airTimesError.code`). */
export const airTimesErrorWords = {
  noLookupId: 'no lookup id',
  unknownSeries: 'series unknown',
  seriesGone: 'series gone',
  noAnswer: 'no answer',
  unreadable: 'unreadable',
  otherSeries: 'other series',
  other: 'other',
} as const

/** How a movie comes out to watch at home, by the kind the server gives. */
export const releaseKindWords = { digital: 'digital', physical: 'disc', tv: 'tv' } as const

/** What the last search of a movie came to, by the outcome the server gives; a movie never searched has the missing view's word. */
export const lastSearchWords = {
  found: words.missing.search.found,
  none: words.missing.search.none,
  error: words.missing.search.error,
  seen: words.missing.search.seen,
  notSearched: words.missing.noSearch,
} as const
