import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { AppLayout, EmptyState, Icon, Toaster, type SideNavGroup } from '@nalet/design-system'
import {
  Captions,
  Compass,
  Download as DownloadIcon,
  HardDrive,
  Inbox,
  Library as LibraryIcon,
  Rss,
  Search as SearchIcon,
  SearchX,
  Settings as SettingsIcon,
} from 'lucide-react'
// The console's styles: the design system's and its own layout. The build
// emits them as one stylesheet, assets/console.css, which the portal links
// when it mounts the console.
import '@nalet/design-system/styles.css'
import './app.css'
import {
  makeApi,
  type ClientStatus,
  type Config,
  type Download,
  type SetupSection,
  type Source,
  type Wanted,
} from './lib/api'
import { useWindowFit } from './lib/fit'
import { debounce, useEventStream } from './lib/stream'
import { realmRoles } from './lib/format'
import { requestsNeedingAdmin } from './lib/requests'
import { Requests } from './views/Requests'
import { Downloads } from './views/Downloads'
import { underWayCount } from './lib/downloads'
import { Discover } from './views/Discover'
import { Title } from './views/Title'
import { listAddress, originOf, recordOrigin, recordTop, titleAddress, topOf, type Origin, type TitleRef } from './lib/discover'
import { Indexers } from './views/Indexers'
import { Clients } from './views/Clients'
import { SetupBanner, markWord, useSetup, viewsNeedingSetup } from './components/SetupBanner'
import { Missing } from './views/Missing'
import { Subtitles } from './views/Subtitles'
import { Library } from './views/Library'
import { parseLibrary } from './lib/library'
import { keepView } from './lib/viewstate'
import { parseTrackedAddress } from './lib/tracked'
import { TitleLinks } from './components/Bits'
import { words } from './lib/words'
import { LOADING, afterRead, failureOf, type Load } from './lib/states'
import { Search } from './views/Search'
import { Settings } from './views/Settings'

const FALLBACK_POLL_MS = 30_000
const CONFIG_RETRY_MS = 5_000

// The console's views, in the groups of its side navigation: work — what was
// asked for, what is on the way and what is still owed —, find, and setup,
// which only an admin gets. Each view has its own address, so a link, a row of
// the portal's search or the back button leads straight to it: a hash route
// inside the portal's route for the app (/portal/app/acquire#/downloads), which
// the shell's own router leaves alone. A view's address is #/ and its id. The
// app opens on the first view, and that is where its tile leads.
const NAV = words.navigation
const GROUPS = [
  {
    // the group's id is its address of old; its name is what the navigation shows
    id: 'work',
    name: NAV.groups.work,
    views: [
      { id: 'requests', name: NAV.views.requests, icon: Inbox },
      { id: 'downloads', name: NAV.views.downloads, icon: DownloadIcon },
      { id: 'missing', name: NAV.views.missing, icon: SearchX },
      { id: 'library', name: NAV.views.library, icon: LibraryIcon },
      { id: 'subtitles', name: NAV.views.subtitles, icon: Captions },
    ],
  },
  {
    id: 'find',
    name: NAV.groups.find,
    views: [
      { id: 'search', name: NAV.views.search, icon: SearchIcon },
      { id: 'discover', name: NAV.views.discover, icon: Compass },
    ],
  },
  {
    id: 'setup',
    name: NAV.groups.setup,
    views: [
      { id: 'indexers', name: NAV.views.indexers, icon: Rss },
      { id: 'clients', name: NAV.views.clients, icon: HardDrive },
      { id: 'settings', name: NAV.views.settings, icon: SettingsIcon },
    ],
  },
] as const

type View = (typeof GROUPS)[number]['views'][number]['id']

/**
 * The navigation: the groups this person may open, each view with its icon, its name and its address, and the two
 * numbers someone acts on: the requests that wait for an admin (an admin's alone; the entry carries the navigation's
 * attention mark while there are some) and the downloads under way.
 */
export function navGroups(admin: boolean, wanted: Wanted[], active: number, needSetup: Map<string, SetupSection['state']>): SideNavGroup[] {
  const counts: Partial<Record<View, number>> = { requests: requestsNeedingAdmin(wanted, admin), downloads: active }
  return GROUPS.filter((g) => admin || g.id !== 'setup').map((g) => ({
    name: g.name,
    views: g.views.map((v) => {
      // a setup view whose section is not ready carries the navigation's own mark
      const state = g.id === 'setup' ? needSetup.get(v.id) : undefined
      return {
        href: address(v.id),
        name: v.name,
        icon: <Icon icon={v.icon} />,
        count: counts[v.id],
        // a number that waits for an admin is marked; the navigation says the word itself
        ...(v.id === 'requests' && counts.requests ? { attention: true } : {}),
        // the state's own word: a part that works in part is announced degraded, a missing one needs setup
        ...(state ? { attention: true, label: `${v.name}, ${markWord(state)}` } : {}),
      }
    }),
  }))
}

const VIEWS: readonly View[] = GROUPS.flatMap((g) => g.views.map((v) => v.id))
const FIRST: View = GROUPS[0].views[0].id
/** The views of the setup group: an admin's. */
const SETUP: readonly View[] = GROUPS.filter((g) => g.id === 'setup').flatMap((g) => g.views.map((v) => v.id))

const isView = (id: string): id is View => (VIEWS as readonly string[]).includes(id)
const address = (view: View) => '#/' + view

/**
 * Where the address leads: a view, and in discover a title's page —
 * #/discover/movie/<tmdb id> or #/discover/tv/<tmdb id> —, which keeps
 * discover current in the navigation, with where the page was opened from
 * (its history entry's origin; null for none). In the library a title acquire
 * tracks has its page too, #/library/<title id>; so has one discover names, when
 * acquire tracks it (the page itself finds that out).
 */
type Route = { view: View; title?: TitleRef; from?: Origin | null; trackedId?: string }

/**
 * The address the series view had, #/series: the library on its series tab,
 * whose address takes its place in the history.
 */
const OLD_SERIES = 'series'

/** The route the address names; the first view where it names none. */
export function routeFromHash(hash = window.location.hash): Route {
  const [id, kind, tmdb] = hash.replace(/^#\/?/, '').split('?')[0].split('/')
  if (id === OLD_SERIES) return { view: 'library' }
  if (!isView(id)) return { view: FIRST }
  if (id === 'library') {
    const trackedId = parseTrackedAddress(hash)
    return trackedId ? { view: id, trackedId, from: originOf(window.history.state) } : { view: id }
  }
  if (id === 'discover' && (kind === 'movie' || kind === 'tv') && /^[1-9]\d{0,9}$/.test(tmdb ?? '')) {
    return { view: id, title: { kind, id: Number(tmdb) }, from: originOf(window.history.state) }
  }
  return { view: id }
}

/**
 * The search discover shows: the one its address carries (#/discover?q=, a
 * title's page's too), else the page's own (?q=, from a search's "Request
 * this" row).
 */
function queryFromAddress(): string {
  const hash = window.location.hash
  const at = hash.indexOf('?')
  const q = at >= 0 ? new URLSearchParams(hash.slice(at + 1)).get('q') : null
  return q ?? new URLSearchParams(window.location.search).get('q') ?? ''
}

/**
 * Console is the whole acquire UI, and the portal shell is its only host: the
 * shell mounts it in place and supplies the proxied API base and the signed-in
 * user's token. It never runs a sign-in itself — the shell already did, and a
 * 401 is handed back to it through onUnauthorized.
 */
export function Console({
  apiBase,
  token,
  isAdmin,
  onUnauthorized,
}: {
  apiBase: string
  token: string | undefined
  isAdmin?: boolean
  onUnauthorized?: () => void
}) {
  const [config, setConfig] = useState<Config | null>(null)
  // The config could not be read yet: it is asked for again until it is.
  const [configFailed, setConfigFailed] = useState(false)
  const [route, setRoute] = useState<Route>(routeFromHash)
  const view = route.view

  // Keep the address bar and the view in step, so a link lands on the right
  // view and back/forward behave.
  const open = useCallback((id: string) => {
    if (!isView(id)) return
    setRoute({ view: id })
    if (window.location.hash !== address(id)) window.location.hash = address(id)
  }, [])
  // An address that arrives from outside the library — a link, back and
  // forward — opens it anew, as that address says.
  const [libraryKey, setLibraryKey] = useState(0)
  useEffect(() => {
    const onHash = () => {
      setRoute(routeFromHash())
      setLibraryKey((n) => n + 1)
    }
    window.addEventListener('hashchange', onHash)
    return () => window.removeEventListener('hashchange', onHash)
  }, [])

  // A discovery card opens its title's page, and a title's page the pages of
  // the titles it points to: each an entry of its own in the history, which
  // records where it was opened from (lib/discover.ts). The list's place is
  // kept for the way back, and a title's page's in its own entry when another
  // is opened from it (or it is left by its "back"). A page's "back" is the
  // browser's when the page was opened in the console, so the page or the
  // list before it comes back as it was, where it was left; from a link, it
  // opens the list of the search the address carries.
  const listTop = useRef<number | null>(null)
  // the view whose list was left for a title's page: its place is brought back to it
  const listView = useRef('')
  // the view's root, inside the box the layout scrolls the content in
  const content = useRef<HTMLDivElement>(null)
  const scrolled = () => content.current?.parentElement?.scrollTop ?? 0
  const openTitle = useCallback((ref: TitleRef, q: string) => {
    listTop.current = scrolled()
    listView.current = 'discover'
    window.location.hash = titleAddress(ref, q)
    recordOrigin({ from: 'list' })
  }, [])
  // A name of a title in a view — a library row, a missing group, a request, a
  // download — opens its tracked page, an entry of the history of its own that
  // records the view it was opened from; the way back brings the list as it was
  // left: its address holds the tab, the search, the facets and the sort.
  const viewRef = useRef<View>(FIRST)
  const openTracked = useCallback((href: string) => {
    listTop.current = scrolled()
    listView.current = viewRef.current
    // the list's place goes in its own history entry, before the title's page makes the next
    keepView(href)
    window.location.hash = href
    recordOrigin({ from: 'view', view: viewRef.current })
  }, [])
  // From a title's page, the search it carries goes along; the list's place
  // stays the one it was left at, and this page's is kept in its own entry
  // before the new one is made.
  const openFromTitle = useCallback((ref: TitleRef, name: string) => {
    recordTop(scrolled())
    window.location.hash = titleAddress(ref, queryFromAddress())
    recordOrigin({ from: 'title', name })
  }, [])
  const back = useCallback((fallback?: string) => {
    if (originOf(window.history.state)) {
      // forward again finds the page where it was left too
      recordTop(scrolled())
      window.history.back()
      return
    }
    window.location.hash = fallback ?? listAddress(queryFromAddress())
  }, [])
  // A title's page whose data arrived goes to where it was left, as its
  // history entry says: only now has it the height to be scrolled in. A page
  // not left yet stays at its top.
  const titleShown = useCallback(() => {
    const top = topOf(window.history.state)
    const box = content.current?.parentElement
    if (top != null && box) box.scrollTop = top
  }, [])
  // A search ran: the list's address carries it, in place of the entry it had.
  const searched = useCallback((q: string) => {
    const to = listAddress(q)
    if (window.location.hash !== to) {
      window.history.replaceState(window.history.state, '', window.location.pathname + window.location.search + to)
    }
  }, [])
  // The library's tab, search, facets or sort changed: its address takes the
  // place of the entry it had (#/series too), so a reload or a link opens it
  // as it is.
  const libraryAddressed = useCallback((to: string) => {
    if (window.location.hash !== to) {
      window.history.replaceState(window.history.state, '', window.location.pathname + window.location.search + to)
    }
  }, [])
  const [wanted, setWanted] = useState<Wanted[]>([])
  const [downloads, setDownloads] = useState<Download[]>([])
  const [clients, setClients] = useState<ClientStatus[]>([])
  const [sources, setSources] = useState<Source[]>([])
  // The stored search preference, not a guess: the search sources view explains
  // the search order from it.
  const [preferProtocol, setPreferProtocol] = useState<'usenet' | 'torrent'>('usenet')

  const api = useMemo(
    () => makeApi(apiBase, token, () => onUnauthorized?.()),
    [apiBase, token, onUnauthorized],
  )

  // The host may already know; otherwise read the realm roles out of the token
  // it handed us (they live in the access token, not the ID-token profile).
  // The config names the role that makes an admin, and arrives after the first
  // paint: until then, and while there is no token to read, the role is not
  // known, which is not the same as no admin.
  const role = useMemo(() => {
    if (typeof isAdmin === 'boolean') return isAdmin
    if (!config || !token) return undefined
    return realmRoles(token).includes(config.adminRole)
  }, [isAdmin, token, config])
  const admin = role === true

  // The setup views are an admin's. Someone else who arrives on one, from a
  // link or by typing its address, gets the first view, and the address
  // follows: its entry in the history is replaced, so "back" leaves the view
  // behind instead of landing here again. Not while the role is unknown: an
  // admin's own link to settings must hold until the config has arrived.
  const setup = SETUP.includes(view)
  useEffect(() => {
    if (role !== false || !setup) return
    window.history.replaceState(window.history.state, '', window.location.pathname + window.location.search + address(FIRST))
    setRoute({ view: FIRST })
  }, [role, setup])
  // Until then, and for someone who may not open it, a setup view is not drawn.
  const shown = setup && !admin ? null : view

  // The config names the admin role. Without it nobody is known to be an admin,
  // so it is asked for again every few seconds until it arrives (acquire may be
  // starting while the console opens).
  useEffect(() => {
    let live = true
    let retry: ReturnType<typeof setTimeout> | undefined
    const load = () => {
      api
        .config()
        .then((c) => {
          if (!live) return
          setConfig(c)
          setConfigFailed(false)
        })
        .catch(() => {
          if (!live) return
          setConfigFailed(true)
          retry = setTimeout(load, CONFIG_RETRY_MS)
        })
    }
    load()
    return () => {
      live = false
      if (retry) clearTimeout(retry)
    }
  }, [api])

  // where each list stands: nothing read yet, or the failure of the last read (the list on screen stays)
  const [wantedLoad, setWantedLoad] = useState<Load>(LOADING)
  const [downloadsLoad, setDownloadsLoad] = useState<Load>(LOADING)
  const loadLists = useCallback(async () => {
    const [w, d] = await Promise.allSettled([api.wanted(), api.downloads()])
    if (w.status === 'fulfilled') setWanted(w.value)
    if (d.status === 'fulfilled') setDownloads(d.value)
    setWantedLoad((prev) => afterRead(prev, w.status === 'fulfilled' ? null : failureOf(w.reason)))
    setDownloadsLoad((prev) => afterRead(prev, d.status === 'fulfilled' ? null : failureOf(d.reason)))
  }, [api])

  const loadSide = useCallback(async () => {
    // what only an admin may read is not asked of anyone else: that read is a rejection nobody reads
    const notAsked = () => Promise.reject(new Error())
    const [c, i, p] = await Promise.allSettled([
      api.clients(),
      admin ? api.sources() : notAsked(),
      admin ? api.searchSettings() : notAsked(),
    ])
    if (c.status === 'fulfilled') setClients(c.value)
    if (i.status === 'fulfilled') setSources(i.value.sources)
    if (p.status === 'fulfilled') setPreferProtocol(p.value.preferProtocol)
  }, [api, admin])

  useEffect(() => {
    if (!token) return
    void loadLists()
    void loadSide()
    // The live stream is the primary trigger; this only covers a dropped one.
    const t = setInterval(() => {
      void loadLists()
      void loadSide()
    }, FALLBACK_POLL_MS)
    return () => clearInterval(t)
  }, [token, loadLists, loadSide])

  const debouncedLists = useMemo(() => debounce(() => void loadLists(), 400), [loadLists])
  // Views that load their own rows (missing) refetch on the stream's pings too.
  const [tick, setTick] = useState(0)
  const debouncedTick = useMemo(() => debounce(() => setTick((n) => n + 1), 400), [])

  useEventStream(apiBase, token, {
    // Telemetry arrives every few seconds — apply it in place rather than
    // refetching the whole list for each tick.
    onDownload: (d) =>
      setDownloads((prev) => {
        const i = prev.findIndex(
          (x) => x.adapter === d.adapter && x.clientJobId === d.clientJobId,
        )
        if (i < 0) return [d, ...prev]
        const next = prev.slice()
        // the telemetry does not say which title a download is bound to; the list did
        next[i] = { ...d, titleId: d.titleId ?? prev[i].titleId }
        return next
      }),
    onChanged: () => {
      debouncedLists()
      debouncedTick()
    },
    onReconnect: () => {
      void loadLists()
      void loadSide()
    },
  })

  // the setup checklist: the banner over requests and search, and the mark on the setup views whose section is not ready
  // read when requests or search is entered, and again after a change in a setup view succeeded (`setupChanged`)
  const [setupChanged, setSetupChanged] = useState(0)
  const checklist = useSetup(api, admin, shown === 'requests' || shown === 'search', setupChanged)
  const needSetup = useMemo(() => viewsNeedingSetup(checklist), [checklist])
  const setupDone = useCallback(() => setSetupChanged((n) => n + 1), [])

  const active = underWayCount(downloads)

  // The navigation: the groups this person may open, each view with its icon,
  // its name and its address, and the two numbers someone acts on.
  const groups = useMemo(() => navGroups(admin, wanted, active, needSetup), [admin, wanted, active, needSetup])

  // The height the layout fills: see lib/fit.ts.
  const root = useRef<HTMLDivElement>(null)
  const probe = useRef<HTMLDivElement>(null)
  useWindowFit(root, probe)

  // The layout scrolls the content in a box of its own, which stays while the
  // views change: a view — a title's page too — opens at its top, not where
  // the last one was left; discover's list, back from a title's page, where it
  // was left; a title's page that was left goes there once its data arrived
  // (titleShown).
  const titleKey = route.title ? `${route.title.kind}/${route.title.id}` : route.trackedId ? encodeURIComponent(route.trackedId) : ''
  const at = shown ? shown + (titleKey ? '/' + titleKey : '') : ''
  const lastAt = useRef(at)
  viewRef.current = view
  useLayoutEffect(() => {
    const box = content.current?.parentElement
    // back from a title's page to the list it was opened from
    const backFromTitle = !at.includes('/') && at === listView.current && lastAt.current.startsWith(at + '/')
    lastAt.current = at
    if (!box) return
    box.scrollTop = backFromTitle && listTop.current != null ? listTop.current : 0
    if (!listView.current || !at.startsWith(listView.current)) listTop.current = null
  }, [at])

  return (
    <div className="acq" ref={root}>
      <div className="acq__probe" ref={probe} aria-hidden="true" />
      <div className="acq__frame">
        <AppLayout
          app="acquire"
          groups={groups}
          current={shown ? address(shown) : undefined}
          onNavigate={(event, href) => {
            // the hash is set here, not by the link: it holds whatever the page's base address is
            event.preventDefault()
            open(href.slice(2))
          }}
        >
          {/* No main landmark: the shell's page has one around the app. */}
          <TitleLinks.Provider value={openTracked}>
            <div className="acq__main" ref={content}>
              {/* Requests and search are where a missing setup step bites. */}
              {(shown === 'requests' || shown === 'search') && <SetupBanner setup={checklist} onNavigate={open} />}
              {shown === 'requests' && (
                <Requests
                  api={api}
                  rows={wanted}
                  load={wantedLoad}
                  downloads={downloads}
                  admin={admin}
                  roleKnown={role !== undefined || configFailed}
                  autoGrab={!!config?.autoGrab}
                  refresh={() => void loadLists()}
                />
              )}
              {shown === 'downloads' && (
                <Downloads
                  api={api}
                  rows={downloads}
                  load={downloadsLoad}
                  clients={clients}
                  admin={admin}
                  roleKnown={role !== undefined || configFailed}
                  refresh={() => void loadLists()}
                />
              )}
              {shown === 'missing' && <Missing api={api} admin={admin} tick={tick} />}
              {shown === 'library' && !route.trackedId && (
                <Library key={libraryKey} api={api} tick={tick} start={parseLibrary(window.location.hash)} onAddress={libraryAddressed} />
              )}
              {shown === 'library' && route.trackedId && (
                <Title
                  key={titleKey}
                  api={api}
                  trackedId={route.trackedId}
                  tick={tick}
                  query=""
                  from={route.from ?? null}
                  admin={admin}
                  onBack={back}
                  onOpen={openFromTitle}
                  onShown={titleShown}
                  onNavigate={open}
                  refresh={() => void loadLists()}
                />
              )}
              {/* its way to settings is an admin's, as the setup group is */}
              {shown === 'subtitles' && <Subtitles api={api} admin={admin} tick={tick} onNavigate={admin ? open : undefined} />}
              {shown === 'search' && (
                <Search
                  api={api}
                  sources={sources}
                  wanted={wanted}
                  admin={admin}
                  refresh={() => void loadLists()}
                />
              )}
              {shown === 'discover' && !route.title && (
                <Discover
                  api={api}
                  initialQuery={queryFromAddress()}
                  refresh={() => void loadLists()}
                  onOpen={openTitle}
                  onSearched={searched}
                />
              )}
              {shown === 'discover' && route.title && (
                <Title
                  key={titleKey}
                  api={api}
                  at={route.title}
                  tick={tick}
                  query={queryFromAddress()}
                  from={route.from ?? null}
                  admin={admin}
                  onBack={back}
                  onOpen={openFromTitle}
                  onShown={titleShown}
                  onNavigate={open}
                  refresh={() => void loadLists()}
                />
              )}
              {shown === 'indexers' && (
                <Indexers
                  api={api}
                  admin={admin}
                  preferProtocol={preferProtocol}
                  onChanged={() => {
                    void loadSide()
                    setupDone()
                  }}
                />
              )}
              {shown === 'clients' && <Clients api={api} admin={admin} onChanged={setupDone} />}
              {shown === 'settings' && <Settings api={api} admin={admin} onChanged={setupDone} docs={config} />}
              {/* A setup view waits for the role; when the config cannot be read, it says so instead of staying blank. */}
              {setup && role === undefined && configFailed && (
                <EmptyState
                  illustration="error"
                  title={words.navigation.unreachable.title}
                  description={words.navigation.unreachable.descriptionLine}
                  headingLevel={2}
                />
              )}
            </div>
          </TitleLinks.Provider>
        </AppLayout>
      </div>
      {/* Transient feedback after an action ("8 episodes queued"), for every view. */}
      <Toaster />
    </div>
  )
}
