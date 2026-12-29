// The console harness, whole: the console as the portal shell mounts it, in a
// page that stands in for the shell's (shell.html), on made-up data answered at
// the fetch level (stub.ts). For the frame — the navigation, the addresses, the
// height — where main.tsx renders one view. `npm run harness` serves it.
//   /shell.html#/missing          a view by its address
//   /shell.html#/discover?q=quiet discover's results, each card opening its title's page
//   /shell.html#/discover/tv/1022 a title's page: a series acquire follows (movie/1020 a movie; 404 and 502 the errors)
//   /shell.html?admin=0           someone who is not an admin
//   /shell.html?config=slow       the role arrives two seconds late (config=fail: never)
//   /shell.html?subtitles=off     the subtitles view on another library of mock.ts (library|calm|off|unset|error)
//   /shell.html#/library?tab=series&status=missing   the library view, its tab, facets and sort in the address
//   /shell.html?library=statuses  the library view with six titles of every status (empty: none; error: it can't be read)
//   /shell.html?tracked=off       a tracked title's address finds no title (a discover page as it was before the tracked page)
//   /shell.html#/library/series%3A1022  a tracked title's page (series:2001 complete, series:2002 specials and a season not read,
//                                 movie:2003 a movie, series:local-7 no TMDB id, series:2005 a season of 100 episodes)
//   /shell.html?causes=off        the rows of why a target is as it is (causes.ts) without their code, as before: the picture to compare
//   /shell.html?targetsearch=empty  a target's typed search finds nothing and names two sources that did not answer (older=1: no sources named)
//   /shell.html?grabfail=2       the second call of a grab fails (a title of 450 targets: series:2006)
//   /shell.html?releases=wide     the search view's and the release dialog's lists with two rows more, of the widest values a release can show
//   /shell.html?candidates=wide   the subtitle picker's list (a row's "pick a version") with three rows more, of the widest values a version can show
//   /shell.html?pick=anew        a pick from that list is refused: the title is matched anew
//   /shell.html?setup=needs    search sources and clients not set up (setup=mixed: sources not set up, clients degraded; setup=ready: nothing open; default: the search and grab part degraded)
//   /shell.html?delay=700        every write waits 700 ms; &writes=fail: every write answers 500; &writes=confirm: the search settings ask a second yes (409)
//   /shell.html?writes=confirm422  the second yes answers 422 with two field errors; ?removes=1  a removed row stays gone
//   /shell.html?leaves=1          the missing view's reads leave out the rows of a title whose page was opened (it has left the list when you come back)
//   /shell.html?fail=wanted,downloads  those reads answer 502 (failfrom=2: only from the second ask on, a refresh that fails after a good read)
//   /shell.html?hold=wanted       that read never answers (the loading state); ?empty=wanted,download-clients  those lists answer with nothing in them
//   /shell.html                 the area as the portal gives an app with the app layout: everything under the top bar, edge to edge
//   /shell.html?host=column     the column of 1200 px the portal gives an app WITHOUT the app layout
//   /shell.html?host=height     a shell that gives the app a height (host=area: the default area in a window of its own height)
import { StrictMode, useEffect, useReducer } from 'react'
import { createRoot } from 'react-dom/client'
import { Console } from '../src/Console'
import { stubFetch, stubToken, type StubOptions } from './stub'

const params = new URLSearchParams(window.location.search)
const host = params.get('host')
const base = '/stub/'
const token = stubToken(params.get('admin') !== '0')

stubFetch(base, {
  config: (params.get('config') ?? undefined) as StubOptions['config'],
  subtitles: (params.get('subtitles') ?? undefined) as StubOptions['subtitles'],
  admin: params.get('admin') !== '0',
  library: (params.get('library') ?? undefined) as StubOptions['library'],
  tracked: params.get('tracked') === 'off' ? 'off' : undefined,
  pageState: (params.get('pagestate') ?? undefined) as StubOptions['pageState'],
  causes: params.get('causes') === 'off' ? 'off' : undefined,
  noFailed: params.get('nofailed') === '1',
  grabFail: Number(params.get('grabfail')) || undefined,
  older: params.get('older') === '1',
  targetSearch: params.get('targetsearch') === 'empty' ? 'empty' : undefined,
  releases: params.get('releases') === 'wide' ? 'wide' : undefined,
  candidates: params.get('candidates') === 'wide' ? 'wide' : undefined,
  pick: params.get('pick') === 'anew' ? 'anew' : undefined,
  setup: (params.get('setup') ?? undefined) as StubOptions['setup'],
  delay: Number(params.get('delay')) || undefined,
  writes: (params.get('writes') ?? undefined) as StubOptions['writes'],
  removes: params.get('removes') === '1',
  leaves: params.get('leaves') === '1',
  fail: params.get('fail')?.split(',').filter(Boolean),
  failFrom: Number(params.get('failfrom')) || undefined,
  hold: params.get('hold')?.split(',').filter(Boolean),
  empty: params.get('empty')?.split(',').filter(Boolean),
})

function Shell() {
  // The shell's router renders the app's route again whenever the address
  // changes, the hash included, and hands the console a new onUnauthorized
  // each time: the stand-in does the same.
  const [, again] = useReducer((n: number) => n + 1, 0)
  useEffect(() => {
    window.addEventListener('popstate', again)
    return () => window.removeEventListener('popstate', again)
  }, [])
  return (
    <div className={host === 'height' || host === 'area' ? `sh sh--${host}` : 'sh'}>
      <header className="sh__bar">
        <span>portal</span>
        <span>the shell's top bar</span>
      </header>
      <main className="sh__main">
        {/* the portal's AppHost (src/apps/AppHost.tsx): a section.apphost around the app; without the class (?host=column) the
            shell's rule for an app with the app layout does not match, and the app is in the column */}
        <section className={host === 'column' ? 'sh__app' : 'apphost'}>
          <Console apiBase={base} token={token} onUnauthorized={() => undefined} />
        </section>
      </main>
    </div>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <Shell />
  </StrictMode>,
)
