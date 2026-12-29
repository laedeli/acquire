# The acquire service

`acquire` (Go, module `github.com/laedeli/acquire`) is the addon's brain and face.
It records requests and follows the series and movies they ask for, reads
TMDB again for what is still running, watches the sources' newest releases,
drives grabs, reacts to download and pipeline events,
downloads subtitles from OpenSubtitles.com in the configured languages, and serves its console: a federated module the portal hosts. acquire has **no page
of its own** — the portal is the shell, and the console opens in place there,
at `/portal/app/acquire`, on the portal's sign-in. The service serves the
console's bundle under `/embed/` and its API under `/api/`, and sends a browser
that asks it for a page to the portal (see [the console](#the-console) and
[Deploying the addon](./deploying.md#where-the-console-is)).

## Request lifecycle

A request is a **WantedItem**. A request for a series or a movie with a TMDB
id **follows** its title ([below](#a-request-that-follows-its-title)); one
without — a title typed by hand, a release grabbed from the search view that
no request covers — is a request of its own, and its `status` walks a small
state machine:

```mermaid
stateDiagram-v2
    [*] --> pending: POST /api/wanted
    pending --> downloading: grab / find & grab
    downloading --> packaging: download completed → ingested
    packaging --> fulfilled: pipeline packaged
    pending --> failed
    downloading --> failed
    packaging --> failed
    failed --> downloading: re-grab
    fulfilled --> [*]
```

- **pending** — the request exists, and waits for an admin to grab it.
- **downloading** — a source was handed to a download client. The detail line
  records how, e.g. `grabbed NZB from <source> via nzbget` or `grabbed via qbittorrent`.
- **packaging** — the download finished; acquire resolved the video file and
  ingested it (`ingested; pipeline running`) — copied into the library's
  arrivals first when the download lies outside them (`downloaded; copying into
  the library` meanwhile, still *downloading*).
- **fulfilled** — the pipeline packaged the item; it now plays in chino. A
  request whose movie the library holds already — the catalog answers `409`
  naming the item, and acquire sees that the item
  [plays another file](#a-409-and-the-files-it-is-about) — is fulfilled by that
  item.
- **failed** — any of: grab error, no releases (naming the sources that did not
  answer), download failed, no video file in the completed download, or ingest
  error. The detail line carries the reason. `pending` and `failed` requests are
  re-grabbable. A grab that is merely **refused** — no download client for the
  protocol, not enough free space, too many downloads at once, a source out of
  downloads for the day — leaves the request as it was; one that waits for room
  on the downloads volume says so in its detail line.

A request's movie is handed over with its TMDB identity (`identity`), and by
title alone, as before, when the catalog does not take ingest by identity or
refuses the identity.

### A request that follows its title

A request for a **series** (`mediaType` `series`, or TMDB's `tv`) or a
**movie** with a `tmdbId`, once approved ([approval](#approval)), makes
acquire follow the title: it tracks it as it tracks an imported title — the
title with the TVDB and IMDb ids TMDB's external ids name and, as aliases, its
original title and its titles in English-speaking countries and in the
countries it comes from, its seasons, and its
[targets](#episodes-and-movies-acquire-tracks), derived from TMDB as the
inventory derivation derives them: one per episode of a series (specials left
out), monitored, or the one of the movie. TMDB is read for it at once, in a
worker of its own ([TMDB, read again](#tmdb-read-again)), and the catalog is
then asked what the library holds of it. Without `TMDB_API_KEY` nothing of it
can be read, and the request says so; when TMDB does not answer, it is read
again every 15 minutes until it is; a title TMDB does not know is read again a
week on, and its request says on which day.

- **A series request** is never grabbed as a whole and never fails: it stays
  open — **following** — while the series runs, and says how far acquire is
  with it (`13 episodes: 6 in the library, 2 on the way, 1 missing, 4 not
  aired yet; next S01E10 on 2026-10-30`). Its episodes are grabbed as targets:
  on their own with [`search.autoGrabNew`](#what-is-grabbed-on-its-own), or
  from the missing view. It is **fulfilled** once TMDB says the series has
  ended and the library holds every monitored episode.
- **A movie request** is its movie's target, wanted from the start and
  searched from its release on, as TMDB's release dates say: its first
  release to watch at home — digital, physical or TV, in any country —, the
  [air delay](#what-is-grabbed-on-its-own) after that day. When TMDB dates
  none of those, it is searched from 90 days after its first limited or wide
  release in cinemas (a festival's premiere only when TMDB dates nothing
  else) — a guess, so nothing grabs it on its own until TMDB dates a release
  to watch at home: an admin grabs it, and TMDB is read for it daily
  meanwhile. Until it is searched it is **waiting** (`comes out digitally on
  2026-11-25; searched from 2026-11-26 06:00 UTC on`); while TMDB dates
  nothing at all it is read daily for a date. Then it reads as its target is:
  **pending** while it is searched for, **downloading**, **packaging** once
  the library holds it, **fulfilled** once it plays, **failed** when its last
  grab failed — it is wanted again after a wait ([when a grab
  fails](#when-a-grab-fails)). **find & grab**, **releases** and **magnet**
  grab the movie's target, so a request, the sweep and the sources' newest
  releases never grab it twice.

#### Approval

A request from someone who is not an admin **awaits** an admin's approval,
unless `requests.autoApprove` is on (it is off by default), and changes
nothing until then. A title acquire tracks already stays as it is — its
monitoring, its seasons, its episodes, what the sweep does with it. One it
does not track is made, monitored and followed by nobody: TMDB is read only
for what it says of it — its ids, its names, its countries, how many seasons
it lists, a movie's release dates —, no episode is made, and nothing of it is
searched, missing or grabbed, from the missing view neither. The request says
so. An admin approves or declines it in the requests view
(`POST /api/wanted/{id}/approve`, `/decline`); approved, it is followed and
its episodes are made. A decision is taken on the request as the admin saw
it — awaiting, or what the call names (`{"from": "declined"}` approves a
declined one, `{"from": "approved"}` declines an approved one) —, in one
write: of two admins approving and declining it at once, one decision is
taken, and the other answers `409`, saying what the request is now and by
whom. A find & grab of a movie request, a release an admin
picks for one or a link handed to it approves it too; a series request is
grabbed episode by episode, and nothing on its row approves it. An admin's own
request is approved at once, and an admin asking for a title that awaits
approval approves its request. A request `requests.autoApprove` approves is
approved by `autoApprove`, not by whoever asked. A **declined** request stays,
saying so, and a user asking for its title again gets it back; its title's
follow, if it was approved before, ends. Turning `requests.autoApprove` on
approves the requests made from then on, not the ones waiting.

#### Approved by a rule

An admin may set **rules** in the request settings (`rules` on
`/api/settings/requests`, and the form under requests in the console's
settings) that approve requests without waiting for an admin. A rule says
whose requests it approves — the people it names, by the subject of their
token, chosen from those who asked for a request before
(`GET /api/settings/requests/people`), or everybody: anyone the portal gives
a pass with the role of a user, in the apps and in the console —, for what —
movies, series or both —, and its limits. A rule a `PUT` names is taken as
sent: a field it leaves out is that field's zero (switched off, no limit), not
the value a stored rule had.

- **`perWeek`** (1 to 100, required): how many requests one person may have
  approved by a rule in the last seven days for this rule to approve
  another. It counts the person's approvals by **every** rule — two rules do
  not add up to twice the limit — and every approval made, whatever became
  of the request since: taken back, declined or removed, it still counts.
- **`maxSeasons`** (0: any): how many seasons, specials not counted, a series
  it approves may have, as TMDB lists them when it is asked for. Where TMDB
  can't say, the request waits.
- **`maxSizeGb`** and **`maxResolution`** (0 and `""`: any): the largest
  release, and the highest picture quality (`2160p`, `1080p`, `720p`,
  `480p`), an automatic grab — the sweep's or the sources' newest
  releases' — takes for it. A release whose size or picture quality is not
  known is over a limit set for it. A grab an admin asks for takes any. A
  size above 0 must be at least 0.001 GB (1 MB): a smaller one is refused,
  as it would be no limit at all.

No rule — the default, and what an upgrade leaves — approves nothing. A
request is made as before, and then, where it awaits an admin and was made or
asked for again by someone who is not an admin with their own token, the
rules are asked in their order: the first rule switched on that speaks for
the person and the kind of title, and whose limits the request is within,
approves it, and its title is followed as an admin's approval follows it.
The request is made, and then approved, in two writes: between them it waits,
as without a rule. A follow that fails after the approval puts the request
back to waiting for an admin, saying why, so none reads approved while
nothing of it is looked for. The approval is one write: one person's approvals are made one at a time, so two
requests at once cannot both pass a weekly limit only one fits under; it is
made under the rules as they were read — a rule switched off, changed, or a
person taken off it meanwhile, and the rules are read again —; and only of a
request that still awaits. What is over a limit waits for an admin, as any
request does, and says why (`wait`, a code with its values, [below](#why-a-request-waits-and-why-a-read-failed); the request's detail says it too). A
request an admin makes, or hands over on someone's behalf (`requestedFor`), is
an admin's, never a rule's, and counts against no one's week.

A request a rule approved says so: `decidedBy` is `rule:` and the rule's id,
`ruleName` its name as it was then, its detail begins "approved by a rule:"
and the name (the console shows the name as the request's fact **approved by**, *a rule* where it has none), the history has an entry "approved by a rule", and in the apps
its fact *approved by* names the rule, the request reading *searching*.
It holds what the rule approved: a series that grows past the rule's seasons,
and a request whose automatic grab finds only releases over the rule's size
or picture quality, await an admin again, saying why (and an entry "waits for
an admin" in the history), its title followed no more until an admin approves
it; from then on nothing more of it is grabbed on its own, in the same pass
too: each automatic grab reads its title again first. An admin's approval is
never taken back so. An admin may decline a
request a rule approved, which stops it, as any decline does.

`requests.autoApprove` stays as it was, and decides first: while it is on,
every request made in the console is approved at once, with no limit, and
the rules decide only for the requests made in the apps.

A title acquire tracks already is not made twice: an approved request follows
it, and it is monitored while the follow lasts, with its seasons to come. Its
episodes from before — the import's — stay the old backlog ([what is grabbed
on its own](#what-is-grabbed-on-its-own)). Asking for a title again answers
the request there is (`200`, not `201`): one request follows a title, per
TMDB id and kind of title (a series asked for as `tv` is a series) — two
people asking at once get the one request, and an admin among them approves
it —; a request from before follows existed
(a series request that failed, as they did) follows its title once it is asked
for again. Removing the last approved request that follows a title — or
declining it — ends the follow, and the title is as it was before the follow
began: a title the request created is no longer monitored, so nothing of it is
hunted any more; one an admin had stopped monitoring, or whose new seasons an
admin did not monitor, is so again; and the seasons and episodes the follow
monitored that would not have been monitored without it — a season TMDB
announced meanwhile, its episodes — are not monitored any more. Followed
again, they are monitored again, and the title is followed from its first
request on, so what that follow added is still what was requested.

### A person limited to some libraries

A person's token may carry `libraries`, the ids of the catalog's libraries the
person sees, and `max_rating`, an age they are capped at. A token without a
claim limits nothing; a claim that is not what the realm puts there lets
nothing through (no library, a cap of 0). Neither limits an admin. acquire
reads the library with its service account, which sees all of it, so whatever
it answers such a person is held to the limit, and which titles they may be
told of is the catalog's to say (`GET /api/v1/visible`, and `libraries` and
`max_rating` on a search).

To them, a title the library holds and they may not be told of **reads like
one it does not hold**: on the requests, the title pages, the library,
missing, calendar and history lists and their counts, the downloads and their
live events, the subtitles and the status route. A title nobody asked for is
not listed at all; one a request was made for reads as one just asked for,
whatever acquire knew of it before — an earlier follow, or an import —, and has
no episodes until TMDB has been read for it since its approval. What TMDB or the
catalog said of it before it was asked for counts as not read. An import keeps
no release dates of a movie: the ones TMDB's last read gave are read for it. A
series whose approval was taken back keeps its episodes, followed by nobody, as
one that is not held does.

Of the history, a limited person reads the entries of titles they may be told
of; an entry that stands for no tracked title is left out. Of the downloads
that stand for no tracked title they read those of their own requests, and not
of one whose title they may not be told of: that request reads as waiting, on
the requests and on the status route.

Their request for such a title is taken like any other and **awaits an
admin**: neither `requests.autoApprove` nor a rule approves it, then or later,
so nothing is fetched a second time without one. So does a request made while
the catalog could not say whether it holds the title. The admin reads, on the
request, that the library holds it (`wait.code` `heldHidden`) and in which
library (`wait.library`): the name is asked of katalog-manager
(`KATALOG_MANAGER_URL`, GraphQL `item.inLibrary`) with the admin's own token,
which therefore reaches katalog-manager. It is asked for waiting requests
alone, 50 items at a time, and kept for five minutes.

**The two can differ in one thing: who approves.** A request for a title
nobody holds is approved by `requests.autoApprove` or a rule where one speaks
for the person; one for a title held in another library always waits. Where
requests are approved automatically, a limited person can tell from that wait.

The catalog says that it held an answer to a person's libraries with the
header `X-Katalog-Held-To: libraries`. Behind a catalog that does not (one from
before the libraries), or one that does not answer, a limited person is told
nothing of what the library holds. For a person with an age cap and no list of
libraries, what a title search finds is asked about again
(`GET /api/v1/visible`). What the catalog said a limit shows is kept for ten
seconds, for everyone with that limit; what decides whether a request waits is
asked as it is made.

A stream of live events (`GET /api/events`) keeps the limit it started with and
ends when its token expires, an admin's aside: the client connects again.

A title the library holds as an item without an identity says so on the series
and missing lists; which item, and its name, are an admin's alone to read.

**The "ready" notice** is posted while nobody is calling, so acquire keeps what
a person's calls last said of their limit, a limit or none
(`acquire_settings`, `limit:<subject>`). Keeping it holds a call up by 1.5
seconds at the most and never fails it. A person with no limit is told the
title; a limited one only of a title they may be told of. Of a person whose
limit is not known, the notice is posted and **names no title**: "A title you
asked for is ready", opening nothing.

| Said by | Is | Kept |
|---|---|---|
| a person's own token, at the console | `libraries` and `max_rating`; without them no limit | until something newer is said |
| the pass of an app's call, `limited` `true` | the limits beside it | **24 hours**, then not known |
| the pass of an app's call, `limited` `false` | no limit | **24 hours**, then not known |
| a pass without `limited`: an older portal's, a picture's | nothing: it is never read as no limit | — |

- **What a pass said runs out**, since the calls of an account limited later no
  longer reach acquire from the apps. Each call that says it again starts the
  24 hours anew, also after a token said the same.
- **A pass gone wrong is the strictest.** `libraries` and `max_rating` are read
  as in a token. A `limited` that is neither `true` nor `false`, or `true` with
  no limit beside it, is no library and an age of 0; a limit beside `false`
  holds. A limit a pass names is kept for an admin too.
- **The newest wins**, by the issue time (`iat`) of the token that said it. The
  time of the sign-in (`auth_time`) does not order them: a renewed token keeps
  it, and a changed limit comes with a renewed token.
- **A pass is newer than what it says.** Its `iat` is when it was made, from a
  token up to two hours older. Where that leaves open which of two is newer,
  the stricter holds: the libraries both name, and the lower age. So a limit
  that is lifted holds for the notices until the person's next own token, or a
  pass made two hours after the limit was last said. With passes alone, a limit
  changed twice in a short time, such as one widened and widened again, can take
  up to four hours to follow the second change.
- **A token dated ahead** by more than five seconds, or without an `iat`, counts
  as said at some time in the last two hours, as a pass does.
- **A kept limit without a time** is not known, and anything said takes its
  place.
- **Going back to an older release:** it does not know `until`, so what a pass
  said would hold for good. Once it runs, delete those rows; each person's next
  call at the console keeps their limit anew:

  ```sql
  DELETE FROM acquire_settings WHERE key LIKE 'limit:%' AND value->>'until' IS NOT NULL;
  ```

- **A sign-in service whose clock was wrong** while an earlier build ran, which
  kept a token's date as it was: a limit dated ahead holds until its date.
  Delete those rows:

  ```sql
  DELETE FROM acquire_settings WHERE key LIKE 'limit:%' AND (value->>'issued')::bigint > extract(epoch FROM now()) + 60;
  ```

What a person's own token said has no end: somebody limited later, whose last
call was at the console, keeps "no limit" until their next call there.

**Not held to a limit:** the apps' routes (`/api/apps/…`). What a pass says is
kept for the notices alone; portal-api answers an account with a limit none of
acquire's contributions.

### Who asked for a request

A request keeps who asked for it: `requested_by`, the subject of the token
that made it, and, by name, `requested_by_name` — the name the token carried
then: its `name` claim, else `preferred_username`, else `email`, trimmed, its
whitespace run together, its other control characters and its invisible
format characters (the marks that turn text right to left, zero-width spaces
and joiners) left out, 128 characters at the most; a name of nothing visible
is none. The `name` claim comes first, and it is the identity provider's
display name, which a person may be able to change in their own account: it
says who a request was made by as the account named itself then, not more.
A request an admin's grab from the search view makes keeps the admin's
name. A request made without a token (auth off for development) and every
request from before this was kept name nobody.

An admin script that hands requests over from another request app makes them
with an admin's token, on behalf of the people who asked there: it names the
person, and where the request came from, in `requestedFor` —
`{"name": "…", "via": "…"}` on `POST /api/wanted`, cleaned as a token's name
is, `via` 64 characters at the most —, kept as the request's name and
`requested_via`; the subject stays the admin's. Such a request is an admin's
request in every other way: it is approved at once, as any admin's is
([approval](#approval)), and handing over a title that already has a request
awaiting approval approves that request. `requestedFor` is an admin's alone:
anyone else's is ignored, not refused, and an admin's that names nobody
answers `400`. Asking again for a title that has a request answers the
request there is, as before, and leaves `requested_by` and its name as they
were; the person who asked again is one more of its askers (below).
`PUT /api/wanted/{id}/requester` with the same body sets or corrects it on a
request that is there — an admin's, `400` for no name, `404` for no such
request; without `via` it names none. The log says which admin changed which
request, never the name.

The requests, what a request answers and a title's page carry them as
`requestedByName` and `requestedVia`, for an admin alone — on every request.
Nobody else sees them, not even on a request of their own: an admin may have
named another person on it, the one it was handed over for. acquire leaves
them out of what it answers anyone else. The console shows them to an admin:
**requested by** the name, when, and **via** where it came from.

The two account ids of a request follow the same line. `requestedBy`, the
account id of who asked, goes to a caller who is not an admin on their own
requests alone (it is their own id) and is left out of every other. `decidedBy`
goes to them only where a rule decided (`rule:` and the rule's id); an admin's
account id is left out. An admin gets both on every request. The requests and
what a request answers say so; a title's page sends `mine` and no account id,
and `decidedBy` by the same rule.

One request is made per title, so a request also keeps **everyone who asked
for it** (`wanted_askers`): the first, as it is made, and each person who
asks for the title after, once, by the subject of their token, the name it
carried then and when they asked. The apps list a person's own requests by it,
and tell each of them when the title comes into the library
([in the apps](#in-the-apps)). A request an admin hands over on someone's
behalf has no asker: whom it was asked for is a name, not a person of the
platform. A request from before this was kept (`askers_kept` false) keeps its
first asker in `requested_by` alone, which stands for them where it was not
handed over; nothing is backfilled.

## Episodes and movies acquire tracks

The titles acquire tracks — the series and movies a request follows
([above](#a-request-that-follows-its-title)), and those imported from an
earlier automation service (`POST /api/import/intent`), their episodes derived
from TMDB (`POST /api/import/inventory`) — have **targets**: one per episode,
one per movie (a movie imported as released, a requested one from the
start). A target is what acquire hunts; the library's own word on what it
holds comes from the catalog ([what the library holds](#what-the-library-holds)).
TMDB is read again for what runs, so the episodes it announces later become
targets too ([TMDB, read again](#tmdb-read-again)).

### A grab bound to targets

A **target grab** is one release handed to a download client for every
target it covers. What it covers is read from the release's name: one episode
(`S04E07`, `S04.E07`, `S04-E07`, `S04 EP07`, `4x07`, `Season 4 Episode 7`),
episodes of one season (`S04E07E08`, `S04E07-E08`, `S04E07-08`, `4x07x08` —
a run; `S01E01E03` holds episodes 1 and 3 only, which is no run), or whole
seasons, a **season pack** (`S01`, `S01-S03`, `S01.S02.S03`, `Season 2`) — of
a pack, the aired episodes of its seasons. A name of a daily show (a date) says
nothing. Of what it covers, the grab takes the targets that are wanted or
failed; held ones, and ones another grab is under way for, are left to that.

It is **reserved** first — one conditional update per target, so of two grabs
racing for a target exactly one takes it — then handed over through the same
hand-over a request's grab uses (the release file fetched by acquire, the
grab's id `tg_…` given to the gateway as the wanted item id), then bound to the
client's job. Once the add is sent, it and what records it run to their end
even if whoever asked goes away. A hand-over that does not happen fails no
target:

- **the source or the gateway cannot be had for now** — out of reach, failing
  (5xx), busy (429), timing out, refusing the key, an error page where the
  release file should be: the reservation goes, the targets stay wanted and
  are due again on a later sweep (half an hour), and a sweep stops its run
  when it is the gateway;
- **the release cannot be had** — its file gone from the source (404, 410),
  larger than acquire fetches, a link the endpoint policy refuses, or the
  client rejecting it: it is blocked for the targets, and the next release is
  taken;
- **the add's answer was lost** — sent, but the connection dropped or the
  answer could not be read, so the gateway may have it: nothing is undone. The
  reservation stays, saying so, the sweep leaves the targets alone, and the
  download's first event binds the grab — or, when none comes, the stale-grab
  sweep gives it up ([when a grab fails](#when-a-grab-fails)).

Grabs come from seven places:

- the **backlog sweep**, as the search and grab policy allows
  ([the sweep](#the-backlog-sweep), [what is grabbed on its
  own](#what-is-grabbed-on-its-own));
- the **sources' newest releases**, as the policy allows
  ([the newest releases](#the-sources-newest-releases));
- a **request that follows its movie**: its **find & grab**, **releases** and
  **magnet** grab the movie's target ([above](#a-request-that-follows-its-title));
- the console's **missing** view: **grab now** in a row's action menu, **grab
  all** on a season's group, or **grab N selected** for the rows ticked — a
  search and grab of the best release an automatic grab may take,
  queued and done one at a time by acquire's grab worker. While as many
  downloads are in flight as the policy allows, a queued grab waits, unsearched,
  and says so; a grab refused for another reason (no client for the protocol,
  no room) is taken off the queue saying why;
- **pick a release** in a row's action menu: the target's typed search, each
  release saying what it holds; the one picked is grabbed for every wanted
  target it covers;
- the **search** view: a release whose name holds episodes of a tracked series
  is grabbed for that series' targets. One of a series acquire does not track,
  or of several, is refused rather than filed as a movie request — and so is
  one that names a tracked series (and its year, when it names one) but no
  episode;
- a **pick with replace**, through the API: a release picked for a target the
  library holds already, which replaces the file it holds and keeps the title
  ([replacing a held title's file](#replacing-a-held-titles-file)).

An automatic grab — the sweep's, a newest release's, and the missing view's
**grab** — takes a release only when it holds the episode alone, or one run of
at most ten episodes in a row, every one of them missing: tracked, aired,
monitored, wanted or failed, not reserved by another grab, not left for
someone to look at. Anything more — a longer range (`S01E01-E12`), episodes that are not one
run, a season pack, several seasons — spends disk and bandwidth on what may
not be missing, or cannot go over as one file. It is grabbed when someone picks
it.

### A target's states

```mermaid
stateDiagram-v2
    [*] --> wanted
    wanted --> grabbed: grab handed to a client
    failed --> grabbed: grabbed again from the missing view
    failed --> wanted: its wait ran out (grab-recovery), up to five times
    grabbed --> downloaded: download completed
    grabbed --> failed: download failed
    grabbed --> wanted: download cancelled, or nothing heard of it for two days
    downloaded --> held: handed over (or the library holds it already)
    downloaded --> waiting: the catalog does not take it by identity yet
    waiting --> held: handed over on a later try
    downloaded --> failed: no file for it, or the catalog refused it
    downloaded --> wanted: a season pack without its file, or a file the catalog held already
    held --> wanted: the library lost it
    wanted --> held: the library holds it (reconcile, events)
```

- **wanted** — not held, nothing under way. Aired (a requested movie: out),
  monitored and of holdings acquire knows, it is **missing**.
- **grabbed** — a release that covers it is with a download client; the detail
  line says which (`grabbed NZB S04E07 from <source> via nzbget`).
- **downloaded** — the download finished; acquire is copying it into the
  arrivals, or handing it over.
- **waiting** — the catalog does not take episodes by identity yet: the copy
  stays, the client keeps the download, and the hand-over is tried again.
- **held** — the library holds it: the item, the item whose file it is held
  through when another episode's file covers it, and whether it plays. A
  held target whose file is being replaced stays held all the while; its
  detail line says how the replacement goes
  ([replacing a held title's file](#replacing-a-held-titles-file)).
- **failed** — its release failed it: the download failed, the download holds
  no file for it, or the catalog refused the file. The detail line says which.
  The release is blocked for it, so the next grab picks another, and it is
  wanted again after a wait ([when a grab fails](#when-a-grab-fails)). A
  failed target is still missing and can be grabbed again from the missing
  view at any time; the sweep leaves it until its wait ran out.

### When a grab fails

Only its release fails a target. Such a target is **wanted again** after six
hours, twelve after a second failure, then a day and two days, the releases
that failed it blocked for it (for two weeks): the next grab takes another.
After the fifth failure in a row it stays failed, and its detail says so
(`failed 5 times, not tried again on its own: …`), for someone to look at; a
grab from the missing view still takes it, and holding it ends the count.

Nothing else fails a target. A grab that cannot happen leaves it wanted
([a grab bound to targets](#a-grab-bound-to-targets)). **Cancelling** a target
grab's download in the downloads view gives the grab up at once: its targets
are wanted again with the release blocked for them, and a hand-over still
waiting for the catalog stops. Its copy stays in the arrivals: a scan may have
made a title of it meanwhile. A grab in flight that
**nothing is heard of for two days** — no event of its download, no import
working on it — and that the gateway does not know, by the grab's id or by its
client job, is given up and its targets are wanted again: a hand-over that died
before its job was bound, a job its client lost. Before it is given up, its
client is asked through the gateway what its job is: one that completed is
imported instead. A gateway that cannot be asked gives nothing up.

**A download that ended unseen** — its event lost, or sent while acquire was
away — is settled all the same. The grab recovery asks the client what became
of every grab that is downloaded without an import of its own, or that was
handed over and gave no word for a quarter of an hour while the gateway no
longer tracks its job, and settles one that ended as its event would have:
one that completed is imported from the files the client reports, one that
failed fails by its release, which is blocked for its targets — at most 25 a
run, with one line in the log. A job the client does not know is left to the
stale-grab sweep, which asks too, at most 25 a run, and keeps a grab whose
client works on its job still, its row refreshed; a client that does not
answer is not asked again in the run. A grab given up ends its download row,
and a row still running for a grab that ended does not count against the
downloads at once.

**A job named otherwise.** A target grab's NZB is handed over under its
release's name, and NZBGet names the job after its NZB. What NZBGet says of a
job is taken for a grab's only when the job carries a name acquire could have
handed the grab's NZB over under — its release's, or, for one handed over
before acquire named NZBs so and that the source named nothing, the episode's
(`Show Name S01E03`) —, compared in lower case, letters and digits only, and
cut at 200 bytes as an NZB's name is. A grab with no release, a link handed
over by hand, is not checked, nor is another client's job: only NZBGet gives a
job id again, and a qBittorrent job's id is a tag made for its one add. A job
named otherwise is another download under the id — one whose add's answer was
lost, or one added by hand —, and the grab's own download is gone: nothing of
the other is imported for it, the grab is given up, and its targets are
wanted again, nothing blocked, saying the client holds another download under
that job id.

**A job id given again.** A client may give a new download the job id of one
it forgot: NZBGet numbers its downloads from 1 again when it restarts with an
empty history, which releasing every imported download leaves it. A job id
names the newest grab handed to it, on that client. A new download on an id
takes over the old one's row in the downloads view, counts against the
downloads at once until a row of its own shows, and its import takes over the
old one's once that is done; one still running is not replaced, and the new
download waits, downloaded and saying so, until the grab recovery queues its
import. An older grab's late events on the id move nothing, and the job the id
names now — its files too — is never taken for the older grab's.

The download's events move only targets that are still the grab's and in the
state the event expects: a completed event moves grabbed targets to downloaded,
a failed one fails grabbed targets. One for a grab that is done or given up —
a repeat, a late event — moves nothing, so a failed target stays failed for its
recovery.

The `grab-recovery` schedule, hourly, does all three: it makes the failed
targets whose wait ran out wanted again, imports what finished unseen, and
gives up the stale grabs. What finished unseen is looked for once two minutes
after acquire starts, too.

### From download to catalog

A target grab's finished download goes to the import worker, which takes it
like a request's: copied into the arrivals when it lies outside them, at
`<arrivals>/acquire/<grab>/<client>-<job>/`, handed over in place otherwise.
Then, file by file:

1. **Which file is which episode.** The download's videos — samples and the
   folders of extras left out — are read by their names: a file goes for the
   episodes its name holds (`Show.S04E07.mkv`, `Show.S04E07E08.mkv`), and a file
   named after nothing in a folder named after its episode for that episode. Of
   two files for one episode the larger is taken. A download whose only file
   names no episode is the release itself, and goes for what the release's
   name holds. A file that holds no target of the grab — an episode held
   already, or not wanted — is left out, and the grab's detail line names it
   with why; so is a file whose name lists episodes that are not one run
   (`S01E01E03`), which one file cannot go over for. A target no file holds
   fails by its release — except of a season pack, which only lets it go: it
   is wanted again, the pack blocked for it, nothing failed. When files of
   such a pack's download name no episode, one of them may be it: the client
   keeps the download. Files that share a name, in folders of their own, are
   copied into a folder each, the same one at every try. While a folder of the
   download can't be read, an episode may lie in it: none is said to be missing
   and no file goes over, and the import is tried again. A folder of samples or
   extras (`Sample`, `Extras`, `Featurettes`, `Trailers`, `Bonus`, …) holds
   nothing up: it is left out unread too. A folder whose name starts with a dot,
   `@eaDir` and `#recycle` are read like any other, so they do. A file recorded
   as refused is never recorded as missing later.
2. **By identity.** Each file goes to `POST /api/ingest` as an episode of its
   series, named by every identity acquire holds of it — TMDB first, then TVDB
   and IMDb, since the catalog tries them in that order and the first that
   finds a series decides — with its season, its episode and, for a file of
   several, `episodeEnd`:

   ```json
   {"path": "/…/arrivals/acquire/tg_…/nzbget-42/Show.S04E07E08.mkv", "type": "episode",
    "title": "Show", "year": 2019, "series": {"tmdb": "97546", "tvdb": "362753"},
    "seasonNumber": 4, "episodeNumber": 7, "episodeEnd": 8}
   ```

   A movie target goes with its own identity (`identity: {tmdb, imdb}`), and by
   title alone when the catalog refuses it. An id that is not in its source's
   form is left out. A file of more than ten episodes in a row — only ever a
   pick — is not handed over, since the catalog takes at most ten in one file:
   its episodes fail by their release, saying so.
3. **The answer.** The first episode of a file is held by the item the catalog
   answers. The episodes the file covers after it are held through that item's
   file until the holdings name each one's own item: the answer's `covered`
   leaves out an episode the library held already, so it names no episode in
   order, and a reconcile of the series is asked for. The holder's packaged
   event — the only one a file of several gets — makes them all playable, and
   the holder's removal takes them all. A reconcile in the half hour after a
   hand-over does not want its episodes again for not being listed:
   katalog-api may not list them yet.
4. **Held already.** A `409` naming an item says the file was not taken in:
   the library holds what it is already — once acquire has seen that the item
   [plays another file](#a-409-and-the-files-it-is-about); until then it is a
   refusal, with the catalog's reason. The episode it names — the file's
   first, by which the catalog refuses a file of several — or the movie is held
   by that item, with nothing recorded of the quality of a file acquire did not
   bring, and a reconcile of the series checks it. Every other episode of that
   file is not in the library by it: it is wanted again, with the release
   blocked for it, so the same release is not grabbed for it once more. The
   download may be the only place that has it: its file is recorded as refused,
   and the client keeps the download, at every later try too.
5. **A catalog without the contract.** The catalog from before ingest by
   identity answers an episode with `400` asking for its parent's catalog id;
   that, or a `422`, leaves the targets **waiting**. The copy stays, the
   download is not released in its client, and the hand-over is tried again
   half an hour after the first refusal and up to six hours apart. Any other
   refusal — a path outside the arrivals, an id in the wrong form — fails the
   targets by their release, with the catalog's reason.
6. **Taken in, in part.** A `200` is taken in, `created: false` too: the title
   was there, made by a scan that found the file first. What the catalog did
   not take over of the title (`notTakenOver`) is shown at it as the *reason
   text*, to an admin.

The import moves only targets that are still the grab's and in flight: one a
reconcile held meanwhile stays held.

#### A 409 and the files it is about

The item a `409` names may be the title of the very file handed over: a scan
found it first and made a title of its name. Its copy is the file the library
plays then. So no file goes for an answer alone. acquire asks katalog-api what
the item is played from (`GET /api/v1/items/{id}/playback`: its original, or
the package of an item whose original is retired) and compares that file with
the copy and with every file of the download. Once that shows another file, it
asks a second time, directly before the copy is deleted: only the same answer
counts.

| What acquire sees | *library file* | The copy | The target | The download |
|---|---|---|---|---|
| another file that is there and can be read; of a package, media beside its record | — | deleted | held by the item | released |
| the copy or a file of the download: the same path, letter case aside, or a link to it | same file | stays | failed: file refused | kept |
| a file that is not there, is empty or can't be read, lies under a folder only the catalog sees, or is named by a relative path; a package of its record alone | not checked | stays | failed: file refused | kept |
| a file of the same size, its first and last MiB the same: a copy of it, or the file itself, as storage may be mounted twice and a network share need not keep its files' numbers | same file | stays | failed: file refused | kept |
| a download with a folder that can't be read, or a link to one outside it | not checked | stays | failed: file refused | kept |
| nothing: katalog-api does not answer, not for this item, or not the same twice | not checked | stays | failed: file refused | kept |

*Library file* is shown at the title beside the reason. A request that follows
no title goes the same way, and says the same.

Nothing is copied over another file either: where one lies in a copy's place,
the target fails (*file name taken*), and both files stay. Only two files that
were compared and differ count as that. A place that can't be looked at says
nothing of what lies there: the copy is tried again. No rights, a name too long
for the arrivals and a file where a folder should be count a try, and stop the
import at the 24th; an I/O error or a mount that is away counts none.

A copy that was damaged after it was made is another file as well, and stays.
To have it made again, an admin

1. sees that the library plays no title from it: a scan may have made one of it;
2. deletes it, with the subtitles beside it, from
   `<arrivals>/acquire/<grab>/<client>-<job>/`;
3. starts the import again at the download.

Every other refusal, and a grab given up while its hand-over waited, names no
item, so its copy stays in the arrivals too. A copy in the replace folder, which
no scan reads, is deleted as [replacing](#replacing-a-held-titles-file) says.

The download is **released** in its client — for the clients the deployment
runs, as a request's is — only when every target the grab still holds is held,
its file handed over and taken or held already, and nothing of it went over in
place: a file handed over where it lies (no `ACQUIRE_ARRIVALS_ROOT`, or a
download inside the arrivals) is the library's own, and its client keeps it.
Otherwise — a file refused, a target without a file, a file of several the
catalog held only the first episode of, a pack without a file for an episode
and with files that name none — the grab fails saying why, each target says
so, and the client keeps the download for someone to look at.

### What the library holds

acquire learns what the library holds from katalog-api's **holdings by
identity** (`GET /api/v1/holdings`, ADR-0012 of the platform), and never keeps
a copy of the catalog:

- **The reconcile.** For every tracked series and movie, acquire asks what the
  library holds of it — by its TMDB id, then its TVDB id, then its IMDb id, one
  per request — and makes its targets match: an episode the answer lists is
  held (with its item, the item whose file covers it, and whether it plays), a
  held one it does not list is wanted again. A series the catalog holds twice
  is answered as one, with the episodes of every copy: an episode both hold is
  held by the copy that plays, else one with a file of its own. A `404` for a
  title is "nothing of it is held" — unless the catalog holds a title of its
  name (and year, when both have one) **without any identity**, which no
  lookup by identity can find: then its holdings are unknown, saying so, until
  that item carries an identity. That is read from the listing, once per
  reconcile, when a lookup first finds nothing. A probe of the listing first
  tells a catalog that has no holdings endpoint (`404`, `405` or `501` there,
  or something that is not a page) from one that holds nothing: against the
  former, every title's holdings become unknown. A read side that is down, or
  refuses acquire's service account, keeps what was known and says why on
  each title.
- **When.** On the `holdings-reconcile` schedule (every six hours, the first
  run right after the first start), after titles are imported or their
  episodes derived, after a follow or a read of TMDB added targets, after a
  hand-over the catalog answered "held already" or
  that held a file of several, and on **ask the catalog now** in the missing
  view (`POST /api/holdings/reconcile`). The reconcile runs in a worker of its
  own; the event that asks for it waits for nothing.
- **Between runs, the catalog's events.** `catalog.item.discovered` and
  `catalog.item.packaged` hold the target their identities name — an episode
  by its series' identities (`seriesExternalIds`) and numbers, a movie by its
  own (`externalIds`) — and `packaged` makes what the item holds playable,
  together with the episodes held through its file; it also asks the holdings
  to confirm the series, which covers a file of several acquire did not grab.
  `catalog.item.removed` makes what the item held wanted again: hunted again
  while the target and its title are monitored, not otherwise. An event
  without identities is matched by the item id acquire recorded.
- **Holdings unknown.** Until a title's holdings are known — never reconciled,
  or the catalog cannot answer — its targets are **holdings unknown**: not
  missing, not swept, and never grabbed automatically, because nothing says
  they are not on disk. The missing view says how many titles that leaves out
  and why. So is a target a follow or a read
  of TMDB added since its title's holdings were last learned, until the
  reconcile that addition asks for: the library may hold that episode
  already. The library view marks a title *unknown* while its holdings are
  not known, while one of its aired, monitored episodes is of unknown
  holdings, and while it waits for an admin's approval; its status speaks of
  monitored episodes only, so an aired episode nobody monitors leaves a title
  *complete*.

A holding acquire tracks no target for is ignored: the library holds things
nobody monitors, and they must not become things acquire hunts. A movie the
library holds gets its one target.

### Replacing a held title's file

A title the library holds may be given another file — a better copy of the
same work, or one to replace a file the library cannot keep as it is — and
stay the title it is: its id, and with it its metadata, artwork, subtitles,
everyone's progress and ratings. An admin searches the target
(`GET /api/targets/{id}/search`) and sends the release back with
`"replace": true`:

```
POST /api/targets/movie:990002:movie/pick
{"replace": true, "title": "Example.Film.1999.1080p.BluRay.x265-GROUP", "release": "<the search result's release>", …}
```

The grab is the target's own, as any pick: the same routing to a client by
protocol, the same storage guard — which counts the release twice on the
media storage, its copy and the package the catalog encodes of it, as the old
original stays until the new version is verified — and the same cap on
downloads at once. What
it replaces is the file of the item the target is held as, which the grab
names (`replacesItemId`). The target is not moved: it stays **held**, and the
library plays the file it has until the catalog has the new one; its detail
line says how the replacement goes (`held as item …; its file is being
replaced: grabbed NZB … via nzbget`), and `GET /api/targets/{id}` lists its
grabs with their states and details. One replacement of a file runs at a time.
A movie's file is replaced, or an episode's that is its own and holds it
alone: a season pack, a file of several episodes, and an episode held through
another one's file are refused. So is a target that is not held — a plain pick
grabs that one — and a replacement where acquire has no replace folder (see
below; one that is no absolute path is none), each with a `409` saying why.

The finished download does not go to the ingest, which would answer that the
library holds the title already. The import worker copies its video into the
catalog's **replace folder** — `ACQUIRE_REPLACE_ROOT`, the library's
`.work/replace` — at `<replace>/acquire/<grab>/<file name>`, through a
temporary dot name renamed into place once it is whole, and hands it to
katalog-manager's `replaceSource` for the item: the old file to go, the title
encoded again from the new one, only while the title is idle (`deleteOldFile`,
`reencode` and `ifIdle`, all true), and the grab's id as the replace's `key`.
The catalog takes the file from there into the arrivals, `<arrivals>/<file
name>`, under the lock its scan takes on that name and never over a file
there, together with giving the title the file. It deletes no file then: the
old original is kept where it lies, superseded, until the title's version
made of the new file has been complete for the catalog's
`library.superseded.delay` (a week by default) and verifies, and only while
what deleting the old file gives up against it lies within the catalog's
`library.superseded.accept` — else it waits for an admin of the catalog to
decide; its retire job then moves it into the library's trash, for the
trash's grace. A release that turns out wrong can be taken back until then.

**Why there.** The arrivals are the folder the catalog's scan walks: a video
it finds there that is no title's file becomes a title of its own. A copy into
the arrivals, as a grab of a missing title makes, could be taken in by a scan
before the replace — a second title, and a replace refused because its file is
that title's. The replace folder lies outside the arrivals, so no scan sees
the copy while it waits; the catalog moves it into the arrivals together with
giving the title the file, so from the moment it lies there it is the title's
file, which is where a scan takes it for that title's. A download a client
keeps inside the arrivals is no file to replace another with, and is refused.
Subtitle files beside the download's video are not carried over: the title
keeps the subtitles it has, and acquire's subtitles look for its languages
again once the new file is packaged.

What it comes to, said on the grab and on the target:

- **Replaced**: the target is held by the same item, with the new file's
  release, quality and score; the grab is imported; the copy's folder is gone;
  and the download is released in its client as an imported one is. The
  target and the grab say the old file is kept until the new version is
  verified, then retired through the library's trash; the grab's file holds
  the catalog's own words (`GET /api/targets/{id}`). An answer of the catalog
  for another item than the one asked, or of a file that is not on disk, is
  kept for someone to look at: the grab fails saying so, and nothing is
  released.
- **Refused** — no such title (`NOT_FOUND`: its holdings are asked again),
  an episode with no file of its own (`SOURCE_COVERED`), an episode whose
  file covers other episodes too (`SOURCE_COVERS`), a file in the way
  (`SOURCE_CONFLICT`), a file the catalog does not take
  (`SOURCE_REFUSED`) —: the catalog changes nothing when it refuses, so the
  title keeps its old file. The grab fails (`not replaced: the catalog refused
  it (…)`), the target says so and that the library keeps the file it has,
  the copy is deleted from the replace folder, and the client keeps the
  download. The same holds for a download without a file for the target, a
  release that failed to download (blocked for the target), a download given
  up or cancelled, and a target the library no longer holds as that item when
  the download is done.
- **Waiting** — the catalog is busy (`SOURCE_BUSY`: a step of the title that
  reads its original runs or waits for its worker, its original is being
  retired, or what the catalog needs could not be read now), acquire's
  service account may not replace files (`FORBIDDEN`: the catalog does not
  name its client yet), a catalog that does not know `replaceSource` as
  acquire asks it —: the copy stays in the replace folder, where no scan sees
  it, the target says what it waits for, and the replace is asked again half
  an hour later, up to six hours apart. The catalog out of reach is asked
  again a minute later, up to an hour apart. A replacement still waiting
  three days after its download finished ends: the grab fails saying how long
  and why, its copy is deleted, and the client keeps the download for its own
  cleanup.
- **Its answer lost**: asked again with the same key, wherever the copy lies
  now, the catalog answers what it did and changes nothing (`repeated`):
  nothing is replaced twice. Before acquire copies the file again for an
  attempt whose copy it handed over before, and before it says the file was
  not replaced once the client no longer has the download, it asks the
  catalog with the key what it did (`replaceSourceDone`, which changes
  nothing): a replace the catalog says it did ends the grab replaced, nothing
  copied again. A copy handed over again is deleted when the catalog answers
  that an earlier one did it. A repeated answer says what became of the file
  since (`fileState`): one the catalog has superseded or retired since is no
  disagreement with the disk.
- **Replacing no longer set up** — `ACQUIRE_REPLACE_ROOT` unset by a restart,
  or no absolute path, the arrivals or the catalog not configured —: a grab
  picked before ends at its next turn, its copy deleted, the client keeping
  the download.

The catalog's side: `replaceSource` needs the library's v2 layout (its
`.work/replace`), and has to let acquire's service account call it — its
setting `library.replace.clients` names the account's client
(`oidc.serviceClientId`), an addon it does not name being refused — with
`deleteOldFile`, `ifIdle` and `key`, answer `oldFileSuperseded`, `repeated`
and `fileState`, and know `replaceSourceDone`; a catalog that does not leaves
the replacement waiting, saying so.
It logs every replace when it begins and when it ends, with who asked it, so
acquire's can be read back there. The chart mounts the replace folder with
`replace.enabled` ([deploying](./deploying.md#values)).

### The backlog sweep

On its schedules (`backlog-sweep` every 30 minutes, `retry-failed` every 15
for targets whose searches keep finding nothing), the sweep takes ten targets:
wanted, aired and past the [air delay](#what-is-grabbed-on-its-own),
monitored with their title, listed by TMDB, of holdings acquire knows, not
reserved by a grab under way, not of a title held for an admin's approval,
due — the ones never searched first, then the ones searched longest ago; with
`search.autoGrabNew` on, the new things ([what is grabbed on its
own](#what-is-grabbed-on-its-own)) before all others — what aired recently,
then what a request asked for —, so they do not wait their turn behind the
old backlog. Before any of them, each run — `backlog-sweep`'s and
`retry-failed`'s — takes the targets a source's newest releases named before
their window opened, once it has, one at a time ([before the window
opens](#the-sources-newest-releases)). It searches each with its typed search
and records the outcome on the target:

| Outcome | Next search |
|---|---|
| **found** — releases an automatic grab may take | in twelve hours (on the next sweep when a grab was refused) |
| **none** — nothing, or nothing acceptable | 30 minutes after the first miss, doubling, up to a day |
| **error** — the search itself failed | the same backoff |
| **seen** — no search: a source's newest releases named a release of it before its window opened | once the window opens, before any other ([before the window opens](#the-sources-newest-releases)) |

So every searched target moves to the back, and the sweep works through the
whole backlog. A release published before its target aired is taken for a
fake and skipped, saying so — never blocked ([a release published too
early](#a-release-published-too-early)). A release whose name says it is a
trailer, a teaser, a featurette, extras, a bonus, a making-of, behind the
scenes, a sample, an interview or a promo after the year, or after the
episodes it holds — past the episode's own title, which may hold one of those
words —, is rejected.

The sweep **grabs only what the search and grab policy lets it**: with
`search.autoGrab` everything it finds, with `search.autoGrabNew` the new
things alone ([what is grabbed on its own](#what-is-grabbed-on-its-own)). Both
are off by default: then it only searches, and missing episodes are grabbed
from the missing view. It grabs the best release an automatic grab may take of
each target it may grab and found releases for — never one whose holdings are
unknown, and only while a download slot is free (the downloads in flight the
gateway reports, the grabs handed over it has not reported yet, and the grabs
being handed over, against the downloads at once of the search and grab
settings — counted and taken in one step, so the sweep, the sources' newest
releases and the grab queue cannot all take the last slot). A release of
several episodes is taken only when every one of them is missing, of
holdings acquire knows, and one the policy lets grab on its own. The first grab refused
for room, a slot or a client stops grabbing for the rest of that run; the
gateway not taking adds — out of reach, failing, its answer lost — stops the
run: the rest would be searched, spending the sources' allowance, for grabs
that cannot be handed over.

acquire reacts to these consumed events:

- `download.client.started` / `.progress` → record live telemetry (state, bytes,
  speed, ETA, seeders/health) and stream it to the console.
- `download.client.completed` → resolve the video file → `POST /api/ingest` →
  `packaging`, or, for a download outside the arrivals, queue its copy (below).
  A target grab's download is always queued for the import worker
  ([from download to catalog](#from-download-to-catalog)). Idempotent: a
  repeat (e.g. after a gateway restart) is ignored once the request or the
  grab has moved past the download, and queues nothing twice; one for a grab
  that failed or was given up moves nothing.
- `download.client.failed` → `failed` (with the client's error); a target
  grab's targets that are still grabbed fail by their release: blocked for
  them, wanted again after a wait ([when a grab fails](#when-a-grab-fails)).
- `catalog.item.packaged` → look up the request by item id → `fulfilled`; the
  targets the item holds are held and playable
  ([what the library holds](#what-the-library-holds)); and the item is a new
  arrival for [subtitles](#subtitles), searched first.
- `catalog.item.discovered` / `.removed` → the targets the item holds are held,
  or wanted again. These two are read in a consumer group of their own, the
  main group's id followed by `-catalog`: a group whose topics include one that
  does not exist is assigned nothing at all, so a catalog topic missing on an
  instance stops only these.

**Resolving the video file** from a completed download: acquire walks the download
folder as it sees it and picks the **largest** file with a video extension
(`.mkv .mp4 .m4v .avi .mov .ts .webm`). While a folder of it can't be read the
largest is not known, and nothing goes over; a folder of samples or extras is
left out unread where another video was found. A file inside the library's
arrivals it ingests *in place*. With `ACQUIRE_ARRIVALS_ROOT` set, a file outside them — the
download clients the chart runs work on a volume of their own — is **copied in
first**: a worker takes one import at a time, copies the video and the
subtitle files the catalog pairs with it into
`<arrivals>/acquire/<request>/<client>-<job>/` (one sequential pass per file
into a temporary dot name, synced, checked by size and a SHA-256 of both ends,
renamed into place), and hands the copy over through the same
`POST /api/ingest`. A failed copy or hand-over leaves the download where it is
and is tried again, by the rule a release keeps. What won't get better by
trying again — a file gone or not to be read, a folder of the download without
the rights to read it, a copy's place in the arrivals without the rights to look
at it, with a name too long or under a file, a copy that differs from the
download, the catalog failing in itself (a 5xx but 502, 503 and 504) — is
tried again a minute after the first failure, the gap doubling to an hour
from the 7th try on, and stops at the 24th try: the import's record, the history, the request and the
download's row in the console's downloads say why, and the row offers an
admin *start again* (`POST /api/downloads/{adapter}/{id}/import`), which makes
it due now with its tries counted from none. A target grab that ended by a
refusal goes on with it, from the download its client still has: the catalog
is asked again for its targets that failed and that no other grab took since.
A grab that [replaces](#replacing-a-held-titles-file) a file stays ended. The storage not answering or full
(an I/O error, a lost mount, no room, a time-out), a copy's place in the
arrivals that can't be looked at for any other reason, the catalog not answering
(out of reach, 502, 503, 504, 429, a time-out), `ACQUIRE_ARRIVALS_ROOT` not
set and the download client gone from the settings count no try: tried again
for as long as it takes, a quarter of the import's age apart (six hours at the
most). A file not there counts a try only where the folder the client's
downloads lie in as acquire sees them — the client's local path, or the top
folder of the file's path where it names none — is there and holds something;
that folder missing or empty, as a mount point with nothing mounted on it
reads, counts none. So does a download reported as a folder found holding no
video while that folder is not there: it is tried again rather than failed as
holding no video.
For the clients the deployment runs, acquire then releases the download in
the client, through the client's own API — an NZB right after its verified
copy, a torrent once qBittorrent stopped it at its seeding goal, removed with
its data. acquire never moves or deletes a client's files itself. The client
for torrents signs acquire in as its version answers: before 5.2.0 with 200
and a word, from 5.2.0 on with 204 and no body; a wrong user name or password
(200 "Fails." before, 401 since) and a banned address (403) are said as
refusals. A release the client keeps refusing — its sign-in, or another
answer of 4xx — is asked for 24 times, a minute apart at first, then up to an
hour, and then given up on: the download's row in the console's downloads
says *not released* and why, as do the import's record and the history, and
the download is the admin's to remove in its client by hand. A client that
can't be reached, or answers 5xx, counts no try: it is asked again for as
long as it takes, a quarter of the import's age apart (six hours at the
most). A torrent still
fetching its metadata an hour after it started reads *stuck* in the
console's downloads, with what to do: cancel it and grab another release.

### Several storages

A catalog that keeps titles on several storages says where each new file goes.
Before a finished download is copied, acquire asks it (`takePlace`, at
`/query`): a `movie` or an `episode` for `new`, or the held item for `replace`,
and the file's size. The answer is a folder, and the copy is written and handed
over there. A replacement's copy goes to that storage's `.work/replace`. A
catalog without `takePlace`, or with one storage, changes nothing: the arrivals
and the replace folder are the ones the settings name.

acquire writes to a further storage only where `ACQUIRE_STORAGE_ROOTS` names
its top (`/var/lib/katalog-volumes/<name>`, a comma list; empty by default),
into its `.work/incoming` and `.work/replace`. The place is kept with the
import: a copy cut short is made again there, and the place is renewed.

| the request says | when | then |
|---|---|---|
| `downloaded; waiting: no-room` | the catalog has no room for it, or the storage has less free than the file is large | asked again later |
| `downloaded; waiting: no-room` | the storage filled up, or its quota did, while the file was copied | copied again in four hours |
| `downloaded; waiting: storage-away` | the storage is away, its mount is empty or bears another storage's mark, it stopped answering, or the setting does not name it | asked again later |
| `downloaded; waiting: catalog` | further storages are named and the catalog could not be asked | asked again later |

A wait counts no try; where no time is named, the gap grows to fifteen minutes
at the most. A target grab's line says the same. What a replacement waits for a
storage does not count towards the three days it may wait for the catalog.

A further storage may be a network share that answers nothing while its server
is off. So an import for it runs beside the others, one at a time per storage;
each look at it ends after a time limit; a copy that stops says
`storage-away` after two minutes and ends when the storage is back. Imports for
the first storage go on meanwhile. acquire writes there only after it read the
storage's mark, `.storage.json`, which names the storage as its folder does,
and found the folder. It removes nothing there unless it read the mark right
before; a removal it cannot do stays owed, and is done once the storage is
back.

While a storage's server is off, an acquire pod that restarts does not start:
its volume cannot be mounted. Until the server is back, take the storage out of
what the chart mounts ([further storages](deploying.md#further-storages)); its
files wait.

A hand-over or a replace the catalog refuses because the title is kept on
another storage is copied into the folder the catalog names, once. The copy
made first stays until the catalog took the file in from there (a
replacement: until the new copy is verified), and is then removed. Refused
there again, it is a refusal as any other; a replacement whose download is
gone from its client keeps its copy and waits.

### Files by name

A catalog that names files by storage and path (`volume:/path`, such as
`media:/.work/incoming/Film.mkv`) need not mount the storages where acquire
does. With a table of volumes acquire asks it for names: it takes the folder
`takePlace` answers by its name (`folderName`), gives `POST /api/ingest` and
`replaceSource` a name, and turns what the catalog names — the folder of a
place, the file a replacement became, the file a held title plays — into its
own paths. It opens a title's file at its own place, after the check of the
names rule (`internal/names`): no link that leads out of the volumes, and on a
further storage the mark read first.

The table is `MEDIA_VOLUMES`
(`media=/var/lib/katalog,fast=/var/lib/katalog-volumes/fast`), which the chart
sets from what it mounts. The arrivals and the replace folder lie on `media`,
and each of `ACQUIRE_STORAGE_ROOTS` is the volume of its name, or acquire does
not start. Unset, the table is read from those settings: `media` is the top of
`ACQUIRE_ARRIVALS_ROOT` where that ends in `.work/incoming`, and each storage
root a volume by its last part; where that makes no table, full paths are given,
as before.

| the catalog | what acquire gives it |
|---|---|
| takes names | names |
| is older, or was rolled back | full paths; the requests of before, and one more before each `takePlace`, ingest and `replaceSource`: the question whether it takes names |
| cannot be asked whether it takes names | nothing: asked again at the next step, and no try of the import is counted |

acquire asks that question before each of those three, whatever the catalog. Its
reads of `playback` and `replaceSourceDone` carry the header that asks for
names, which an older catalog ignores.

A name of a volume acquire has no place for says nothing about its file:
nothing is removed, released or failed for good because of it. A folder on such
a volume waits as `storage-away`; a replacement verified on such a file leaves
the download in its client.

What acquire keeps with an import are its own paths, so an import under way
goes on after an update or a rollback of either side. With storages mounted at
other places than the catalog's, an older catalog is given paths it does not
know and refuses them; the download stays.

### TMDB, read again

The episodes acquire hunts are TMDB's. The import's derivation read them once;
the `inventory-refresh` schedule (every six hours) reads them again, so what
TMDB announces later becomes a target too — and a follow is read at once, in
the same worker. A read of a series takes its answer (its status, its TVDB
and IMDb ids where acquire has none, its original name and its titles in
English-speaking countries and in the countries it comes from as aliases, the
countries it comes from, its genres and kind of show, its seasons with their
episode counts) and the episodes of the seasons that can have changed: every
season on a series' first read; after that a season acquire does not know
yet, one whose episode count changed, the last one, one with an episode that
aired in the last 60 days, airs in the next 14 or has no air date yet, and
one with an episode the last read did not list. Then:

- a new episode becomes a target, wanted — monitored as its season is; a new
  season is monitored when its title monitors new seasons, which a followed
  title always does;
- an episode's air date and title follow TMDB's; nothing anyone decided is
  touched — monitoring and state stay as they are —, but an episode the
  library holds that TMDB numbers anew (its TMDB id under other numbers) is
  held at its new number, by the same file, never wanted again; the number it
  left is another episode now, held by nothing. The catalog goes on naming
  the file by its old number (`held_as`), and a reconcile reads that as the
  episode at its new one. Two episodes TMDB swaps swap their holdings. A
  holding moves only where nothing is lost: not onto a number a grab under
  way holds, nor onto one that holds another file — then it stays held where
  it is, saying why, and a later read moves it once it can; the library's
  file is held at one number, never at none;
- an episode TMDB no longer lists (in a season read, or of a season it no
  longer lists) is marked gone, and grabbed by nobody; its season is read
  again on the next run, and it is removed once a read a day or more later
  agrees — an answer that lists a season short may be TMDB's fault —, unless
  it holds anything: the library's file, a grab under way, what its grabs
  did; listed again, it is back. An answer that lists no season at all marks
  nothing;
- with [exact air times](#exact-air-times) on, the series' air times are
  read at the schedule source — at once when the read added an episode or
  moved one, which is held until they are;
- the catalog is asked what the library holds of what was added
  ([what the library holds](#what-the-library-holds)).

A request awaiting an admin's approval reads only the series' answer — no
season, no episode — of a title nobody monitors ([approval](#approval)).

**What is read when.** A series that runs — TMDB says it returns, is in
production or is planned; before TMDB was read for it, the import says it
continues; or an episode aired in the last 60 days or airs in the next 14 —
is read on every run. One that has ended is read at most weekly. A requested
movie that waits for its release is read daily, for the date TMDB names, and
so is one whose window is 90 days after cinemas, until TMDB dates a release
to watch at home; one that is out is not read again. The followed titles
never read come first, then the series with an episode aired in the last 14
days or airing in the next 7 — what an automatic grab takes soonest, whose
origin country an episode dated to the day alone is told by —, then the ones
that run, the ones read longest ago first. A title TMDB does not know, or
answers nothing readable for, is read
again a week on — a series, a movie, a request awaiting approval alike — and
not before.

**Paced.** The whole library is thousands of calls to read, so a run starts
no title once it has spent 300 calls; what is still due is read on the next
runs. A third of a run's calls is kept for the series that ended or were
never read, so a library of running series does not keep them waiting. TMDB
not answering — out of reach, failing, limiting, refusing the key — ends the
run and fails nothing: the titles stay due, a request whose title could not
be read says why, and a request whose title was not read yet is read again
every 15 minutes.

### Exact air times

TMDB dates an episode by its day, not its hour. With `search.airTimes`
`tvmaze` (the default), acquire reads from TVmaze's public schedule — no key,
no account — how a series airs and when each episode airs. It looks a series
up once, by its TVDB id or, without one, its IMDb id, and keeps TVmaze's id of
the show on the title; then it reads the show's record with its episodes in
one call (`/shows/{id}?embed=episodes`): whether it is **broadcast**, on a
network, or **streamed**, on a web channel, that one's country and zone, the
show's usual hour (its schedule), and, of each episode, its name, the moment
it airs and how long it runs — the episode's runtime, else the show's. A show
whose name is neither the series' nor one of its aliases — compared as
release names are, without a qualifier in brackets (`(US)`, `(2005)`) or a
leading "the" — is another show behind the same id: none of its air times is
taken, those taken from it before go, the series is told by its air dates,
the title says why, and it is looked up again a week on. Another show behind
the same id under the same name, airing the same day, is not told apart: its
air times are taken for the series'. Only those ids leave acquire: nothing of
its users, its requests or its library.

**What each episode is told by.** TVmaze's episode of a target is the one
taken for it on the read before (`schedule_episode_id`), while TVmaze lists it
— the same episode, whatever its numbers there now —, else the one of the
same season and number; TMDB's id of the target changing — another episode at
its numbers — forgets it. When the two date it:

- within a day of each other: TVmaze's moment (`air_stamp`) and runtime
  (`air_runtime`), when TVmaze gives the hour; of a streamed episode TVmaze
  dates to the day alone, the later of the two days — TVmaze's a day after
  TMDB's (`schedule_day`) —;
- TVmaze more than a day **later**: TMDB has not caught up with a move — the
  episode is told by TVmaze's day (`schedule_day`) and hour, for what is
  refused as published too early and for when an automatic grab opens it;
- TVmaze more than a day **earlier**: the later of the two, TMDB's day. A
  mismatch only ever delays;
- more than a day apart, and not clearly the same episode — another id at its
  numbers than the one taken before, or a name of TVmaze's neither TMDB's nor
  a placeholder (`Episode 5`, `TBA`) —: the episode is **held**
  (`schedule_hold`): no automatic grab takes it until the two agree, its target
  and its request say so.

An episode TMDB dates in the last 30 days or to come that TVmaze dates
**nowhere** is held too, until TVmaze dates it — TMDB's day may be the one it
was moved from: TVmaze lists it with no date (postponed, perhaps), lists it no
more after it did (pulled), or never listed it — whether or not it lists later
episodes of its season. An episode that aired more than 30 days ago is not
held: of the old backlog, TMDB's day tells.

Of a **broadcast** — or a series TVmaze names neither network nor service of
— that TVmaze gives no hour for — it dates the episode to the day alone, or,
of the old backlog, does not list it —, the hour is **estimated**
(`air_stamp_estimated`): the hour most of its season's episodes air at, else
the show's schedule, in its network's zone, on the day the episode is told
by; with the broadcast rule then. Without one, an episode aired in the last 30
days or to come is held until it has an air time. A **streamed** episode
without an hour — TVmaze lists it on its day, its `airtime` empty, whatever
its `airstamp` — is told by its day: of a service of the United States, by
the hours such services put an episode out at on it ([a release published
too early](#a-release-published-too-early)).

**When they are read.** A series' air times are read right after a read of
it at TMDB — at once for a follow, and whenever the read adds an episode or
moves one —, and every scheduled `inventory-refresh` then reads the air times
still due of every series an automatic grab may take, whether or not TMDB was
read for it that run: never read — or read by the rules of an earlier version
of acquire (`schedule_version`) — first, of them the ones with an episode aired
in the last 14 days or airing in the next 7; then the ones that run, again on
every run, any other monthly; a show TVmaze does not know is looked up again a
week on. A run makes at most 2,000 calls to TVmaze, spaced under its limit of
20 every 10 seconds — the first run after air times are on reads every series
that runs, about 15 minutes for 800 of them —, and a `429` is waited out. A
run also starts two minutes after acquire starts, whenever the schedule comes
round next. TVmaze not answering — out of reach, failing (5xx), limiting
(`429`), refusing (any other 4xx but `404`), or answering what cannot be read
(not JSON, or the record of another show) — fails nothing: the air times it
gave stay, a series not read yet stays unread (`schedule_down`), and the run
goes on to the next series; it asks TVmaze no more only after it failed for
three series in a row — one show TVmaze fails for does not keep the others
from being read. A series TVmaze failed for comes after the ones not tried
yet, on the next run. Every 15 minutes the series not read because TVmaze did
not answer are tried again, and the series with an episode held after TMDB
moved it. TMDB moving an episode's day drops an air time more than a day
before its new day, and holds the episode until TVmaze is read again — at
once, after that read of TMDB; when TVmaze does not answer then, within 15
minutes of its answering again.
With `search.airTimes` `off`, TVmaze is never asked, nothing is held, and every
episode is told by its air date alone.

**Until they are read**, nothing of a series is grabbed on its own — the
sweep does not search it, no feed is read for it —: the day alone cannot tell
an evening's fake from the real release. Its request says so, and why TVmaze
has not given them. Settings → search and grab says how far the air times of
the series that run are — read, not known to TVmaze (told by their air date),
not read yet or read by an earlier version of the rules —, how many episodes
of any series are held (after TMDB moved them, too), and for how many series
that ended TVmaze did not answer; it warns when more than a third of the
series that run are not known to TVmaze (their ids may be missing or wrong;
the refresh logs it too). Switching grabbing on its own on while a series
that runs is not read yet asks an admin to confirm it (`PUT
/api/settings/search` answers `409` with `confirm: airTimes` until it is sent
again with `?confirm=airTimes`). A series
whose releases name no season and episode, which no automatic grab takes,
waits for nothing.

#### A release published too early

A release named for an episode before the episode aired is most often a
fake. An automatic grab — the sweep's, the sources' newest releases' — takes
none published before:

- of a broadcast whose air time is known, or estimated from its usual hour:
  the end of the broadcast — the moment it airs and its runtime, an hour when
  TVmaze gives none, at most four hours. A fake posted shortly before or
  during the broadcast is often the only release there is an hour after a
  one-hour show ended;
- of a streamed episode whose air time is known: 30 minutes before it
  streams;
- of a streamed episode dated to the day alone, of a service of the United
  States — or, of a service TVmaze names no country for, of a series from
  there —: 21:00 in New York the evening before its day, the earliest such a
  service puts an episode out as a rule (some then, most at midnight on the
  Pacific coast, 03:00 in New York, on the day). A release from 03:00 on is
  taken before one from the evening before, however better that one scores —
  a fake there is from the evening too —; the evening's alone is taken still.
  Of a service of any other country, as of any other episode:
- of any other episode: midnight of the day it is told by — TMDB's, or
  TVmaze's when later — where its series comes from: the zone
  of the first country of TMDB's `origin_country` that acquire knows (for a
  country of several zones, its first, where most of its broadcasts are
  scheduled: the United States New York, Canada Toronto, Mexico Mexico City,
  Brazil São Paulo, Australia Sydney, Russia Moscow, Indonesia Jakarta) —
  before TMDB was read for the series, the country of its network or service
  at TVmaze —, else UTC; where the clocks jump past midnight, the day begins
  when they jump. A broadcast in Tokyo at 02:00 on the day TMDB dates is out
  before that day begins in UTC, and is no fake;
- of a requested movie out to watch at home: midnight of the day it came
  out, where it came out (TMDB's country of that release).

Of a release of several episodes, the last of them to air tells. Such a
release is skipped with its reason — `published before the episode aired
(published 2026-10-24 01:20 UTC; S01E01 aired 2026-10-24 01:00 UTC, a
broadcast until 02:00 UTC): most likely a fake` —, never blocked: the day it
is told by may be a guess. A grab now in the missing view says so instead of
"no releases", the feeds note it on the episode, and a person may still pick
the release in the picker. A broadcast whose air time is known or estimated
is grabbed `search.airDelayAfterAirstampMinutes` (`60`) after it ended, and
searched by the sweep from then on; a streamed episode whose air time is
known as long after it streams; a streamed episode dated to the day alone,
of a service of the United States — or, of a service TVmaze names no country
for, of a series from there —, as long after 03:00 in New York on its day,
when most such services have put it out: a release of it from 21:00 the
evening before on is no fake, but one from before 03:00 is less sure, and
the wait gives the surer ones the time to turn up. One dated 30 October is
grabbed from 08:00 UTC that day, not from 06:00 UTC on the 31st; a release
the sources' newest releases list before then is grabbed then ([before the
window opens](#the-sources-newest-releases)). Any other — a broadcast without
an hour, a streamed episode of a service of any other country, every episode
with `search.airTimes` `off` — `search.airDelayHours` (`30`) after 00:00 UTC
of the day it is told by; a requested movie as long after the day it comes
out.

### The sources' newest releases

The sweep searches the backlog ten targets at a time, so a release that turns
up in between waits for its target's turn. The `rss-sync` schedule (every
fifteen minutes) reads each enabled source's newest releases instead — its
RSS feed — and matches them to what is wanted:

- **What is read.** `t=tvsearch` with the source's TV categories (5000 when it
  names none) and `t=movie` with its movie categories (2000), without a query,
  a hundred releases at a time, every attribute asked for (`extended=1`: a
  newznab source names a release's identities and categories only then); a
  source whose caps offer neither is read with `t=search` over the categories
  it needs. Only what can be grabbed now is read for: no TV feed while no
  episode can be grabbed on its own, no movie feed while no movie can, and
  nothing at all while the policy grabs nothing on its own, or nothing could
  be grabbed — every download slot taken, no room for a download, the
  gateway out of reach: every read spends a query of the source's daily
  allowance. A source that has used its release downloads for today is not
  read — what it lists could not be fetched —, none while every source has.
  The feeds spend at most 70 % of a source's daily query limit, and leave the
  rest to the sweep and to people's searches.
- **Each release once.** A cursor per source and feed — the releases looked
  at, by their guid, the last thousand acquire saw, by its own clock — makes
  a release looked at once, however the source dates it: a source whose clock
  runs ahead, or that dates one release a year ahead, is not read again on
  every run; a release it indexes late, dated before what was looked at, is
  read once it is listed; and a source whose newest page reaches back weeks
  does not have its older releases read again. A feed that moved further than a page since its last read is read
  back a page at a time (`offset`) until the releases read before, up to
  three pages; what is older is left to the sweep. A feed never read is read
  once, its newest page.
- **The match.** A release is matched to a series only when the feed files
  it as TV (a 5000 category, or the TV feed), to a movie only as a movie (a
  2000 category, or the movie feed). A series' release is matched by the
  words before the episodes its name holds: the series' title or an alias,
  exactly — or with the series' year after it, or a country (`US`, `UK`,
  `AU`, `CA`, `NZ`) when TMDB says the series comes from there, or the feed's
  TVDB or TMDB id names it —, the way scene names write them
  (`Example.Saga.Seven.Harbours` for `Example Saga: Seven Harbours`). A
  movie's release by its title or an alias and its year; a year off by one
  only when the feed's IMDb id says it is the movie. After the year, or the
  episodes it holds, a release names tags only — resolution, source,
  service, codec, HDR, audio, language, an edition named as one
  (`Special.Edition`, `Directors.Cut`; `Special` alone is no tag), a release
  group; the episode's title may come first, even one that holds an extra's
  word —: a trailer, a teaser, a featurette, extras, a bonus, a making-of,
  behind the scenes, a sample, an interview, a promo, or a longer title that
  starts with the name, matches nothing. A
  name several tracked titles share matches none. When the feed carries
  identities (`tvdbid`, `tmdbid`, and of a movie `imdbid` or `imdb` — of an
  episode a feed may carry the episode's own), one that names another title
  than the match rejects it. An anime numbered by an absolute episode number,
  and a daily show named by its air date, name no season and episode: no
  release of theirs is grabbed on their own ([what is grabbed on its
  own](#what-is-grabbed-on-its-own)).
- **The grab.** Of the episodes a release holds, the first that can be
  grabbed now is what it is for: wanted, aired and past the air delay,
  monitored, listed by TMDB, of holdings acquire knows, not reserved — and
  one the policy lets grab on its own. A release published before its
  episode aired, or its movie came out to watch at home, is taken for a fake
  and skipped, noted on the target, never blocked ([a release published too
  early](#a-release-published-too-early)). Then it is grabbed as the sweep
  grabs: the
  releases found for a target ranked by its title's quality profile, the
  ones blocked for it left out, only what an automatic grab may take (one
  episode, or one short run of missing ones the policy takes every one of;
  never a season pack), within the storage floor and the downloads at once,
  through the same [grab bound to targets](#a-grab-bound-to-targets) (its
  `via` is `rss`). A release that cannot be grabbed now — no slot, no room —
  leaves its target due on the next sweep.
- **Before the window opens.** A release that turns up while its episode or
  movie waits for its window — the air delay, or the wait after it airs — is
  not grabbed then, and the feeds look at it once. It makes its target due
  once the window opens, if an automatic grab would take it then: one the
  profile accepts, not blocked for the target, no extra, not published
  before the target aired (of which the target says so, as of one open now),
  one episode or one short run. The target says so — its search outcome
  `seen`, the release, and when the window opens —, a due time its last
  search set later is brought forward to then, and its misses before are
  kept. Once the window is open, the next run of `rss-sync` — before it reads
  the feeds —, `backlog-sweep` or `retry-failed`, whichever comes first,
  searches the target before any other, with its typed search, and grabs as
  the sweep grabs: the release seen before is among what it finds, and the
  best of what is out then is taken (its `via` is `rss` from `rss-sync`'s
  run, `sweep` from the others). A run takes them one at a time, each
  claimed for ten minutes right before its search, so no other run — on any
  replica — searches it meanwhile; a search cut short leaves it due again
  once the claim is over, and a run that stops early leaves the rest
  unclaimed, due to the next. The sweep's slices and the retries take such a
  target no other way. A run takes at most ten of them, and `rss-sync` spends
  at most five minutes of its run on them, so the feeds are read whatever
  they take; the search is the sweep's, and counts against a source's whole
  daily limit, as the sweep's do. Once grabbing stopped among them — no slot,
  no room —, or every download slot is taken, a run claims no more of them:
  they keep their mark for the next, and `rss-sync` reads no feed that run.
- **A source that fails** or limits backs off as it does for any search
  ([its health](./indexers-and-nzb.md#health-backoff-and-allowances)) and fails
  nothing: the other sources are read, and its cursor stays where it was.

### What is grabbed on its own

Two switches of the search and grab settings say what the sweep and the
sources' newest releases grab on their own; both are off by default, and then
nothing is grabbed on its own — the sweep searches, and grabs are asked for in
the missing view or a request's row.

| Setting | Grabs on its own |
|---|---|
| `autoGrabNew` (`false`) | the **new things**: an episode that aired in the last `newWithinDays` days (`14`), of any tracked series; and what an approved request asked for — an episode a follow or a read of TMDB added after its series was first requested: every episode of a series a request made, its back catalogue too, and of a series acquire tracked before, the episodes TMDB lists after it was requested —, and a requested movie once it is out to watch at home |
| `autoGrab` (`false`) | **everything missing**: the old backlog too — the import's episodes and movies, however long ago they aired |
| `airTimes` (`tvmaze`) | not a switch of what: where the moment an episode airs comes from — TVmaze's public schedule, or `off`, the air date alone ([exact air times](#exact-air-times)) |
| `airDelayAfterAirstampMinutes` (`60`, 0 to 1440) | how long an automatic grab waits after a broadcast ends, or after an episode streams, when its air time is known — and after 03:00 in New York on its day, of an episode a service of the United States streams that TVmaze dates to the day alone: when most such services have put it out ([a release published too early](#a-release-published-too-early)) |
| `airDelayHours` (`30`, 0 to 168) | how long an automatic grab waits after an air date — 00:00 UTC of the day TMDB dates — of an episode whose air time is not known — but, with TVmaze's air times, one a service of the United States streams (above) —, and after the day a requested movie comes out to watch at home. TMDB dates the day, not the hour: the window opens a day before an evening broadcast in the Americas reaches UTC. `0` grabs from the air date on |

`autoGrab` keeps its meaning; with it on, `autoGrabNew` changes nothing. With
`autoGrabNew` alone, the old backlog — what the import brought, and the
episodes of a tracked series from before it was requested — is searched and
waits for the missing view. What the library held once is not one of the new
things any more: a deletion, or a reconcile that missed it, does not have it
grabbed again on its own. Either way an automatic grab takes only what it may
([a grab bound to targets](#a-grab-bound-to-targets)), within the storage floor
and the downloads at once, and never:

- what is not monitored, or of a title whose holdings are unknown;
- what a request awaiting an admin's approval asks for ([approval](#approval));
- anything of a series whose air times TVmaze has not given yet, with exact
  air times on ([exact air times](#exact-air-times)) — switching either
  switch on while a series that runs is not read yet asks an admin to
  confirm it —, and an episode held for TVmaze: dated days apart by TMDB and
  TVmaze and not clearly the same episode, or a broadcast without an hour to
  tell it by;
- a requested movie TMDB dates in cinemas only: before a release to watch at
  home, a release is most often a recording made in a cinema — it is
  searched, and an admin grabs it;
- a series whose releases name no season and episode acquire can tell: one
  the import says is anime or daily, one TMDB files as animation from Japan
  (numbered by an absolute episode number) or as a talk or news show (named
  by its date), one with a season of more than 100 episodes. It is searched,
  its request says so, and its episodes are grabbed from the missing view.

## Schedules

acquire's recurring work fires on the platform's event streaming (the clock
writes `acquire.schedule.due`, the consumer acts on it); without brokers
nothing runs on a schedule. Each is registered on start; a row an operator
changed — its interval, or switched off — is left as it is.

| Schedule | Every | Does |
|---|---|---|
| `backlog-sweep` | 30 minutes | searches ten due targets ([the sweep](#the-backlog-sweep)) — first those the newest releases named before their window opened, then the new things with `autoGrabNew` — and grabs what the policy allows |
| `retry-failed` | 15 minutes | the same — first, as `backlog-sweep` does, those the newest releases named before their window opened — for targets whose searches found nothing or failed, once their backoff ran out |
| `rss-sync` | 15 minutes | first searches, as the sweep does, the targets the newest releases named before their window opened, once it has — at most ten, in at most five minutes —, then reads every source's newest releases, matches them to what is wanted and grabs what the policy allows ([the newest releases](#the-sources-newest-releases)) — nothing while nothing could be grabbed; in a worker of its own |
| `inventory-refresh` | 6 hours | reads TMDB for what runs, what ended (weekly) and the requested movies that wait (daily), at most 300 calls a run, a third kept for the series that ended or were never read ([TMDB, read again](#tmdb-read-again)), and then, outside that budget, the air times still due of every series an automatic grab may take at TVmaze, at most 2,000 calls a run ([exact air times](#exact-air-times)); in a worker of its own, which also reads every follow at once, every 15 minutes a request whose title TMDB could not be read for yet and a series whose air times TVmaze did not give, and makes a run two minutes after acquire starts |
| `holdings-reconcile` | 6 hours | asks the catalog what the library holds ([what the library holds](#what-the-library-holds)); in a worker of its own |
| `grab-recovery` | 1 hour | makes failed targets wanted again once their wait ran out, imports the grabs whose download finished unseen, and gives up stale grabs ([when a grab fails](#when-a-grab-fails)) |
| `subtitles-sweep` | 15 minutes | a pass of the [subtitles](#subtitles) worker |
| `outbox-audit` | 6 hours | logs how many events wait in the outbox |

## Subtitles

acquire downloads subtitles from **OpenSubtitles.com** in the configured
languages, for the movies and episodes the library holds that lack one. It
downloads the best match of each language, up to a daily limit, and adds it
to the title through the catalog's subtitle API (katalog-manager
`POST /api/library/items/{id}/subtitles`, origin `provider`). Every player
lists and plays an added subtitle as any other: the catalog writes it beside
the title's package, and nothing is encoded or packaged again. A title no
source has a subtitle for stays under *not found*; nothing else makes
subtitles today.

- **The languages** are, by default, the platform's — the catalog names them
  (`GET /api/library/subtitles/languages`: its `subtitles.languages`, else
  the packager's language whitelist, the languages its players show) — or,
  set for acquire alone, `subtitles.languages`.
- **What a title has** is the catalog's word: its full subtitles, the ones
  that came with the file and those added separately (a forced one doesn't
  count). For Chinese, the language's script decides: Chinese of no script
  (`zh`) counts a subtitle in either script, marked "in Traditional
  characters" for a Traditional one; Chinese of a script (`zh-Hans`,
  `zh-Hant`, or a region such as `zh-CN`, `zh-TW`) counts one in that script,
  or one whose script isn't marked, and not one in the other script, which
  nothing turns into it. A title with only that other one stays open for the
  language, and its row says so ("nothing found · has one in Traditional
  characters · again in 14 days").
- **Without an account and an API key** (`subtitles.opensubtitles.*`), or with
  `subtitles.enabled` false, nothing is searched for; the console and the
  setup checklist say what is missing.
- **A language that is no longer configured** is searched for no more. A
  subtitle acquire added in it stays, and you can remove it in the console.

### What acquire looks at first

acquire makes a pass every fifteen minutes (`subtitles-sweep`), after a
packaged title, when you ask in the console, and at least every half hour:

1. **New arrivals first.** A `catalog.item.packaged` event makes its movie or
   episode a new arrival — named from acquire's targets, else from the
   catalog — whose languages are searched at once. A title packaged again
   (another file, perhaps) is checked again, though it had every language: a
   language its new file lost is searched anew, by the new file's
   fingerprint, and a match found for the file before is dropped.
2. **Then what was asked for**: titles acquire grabbed, or someone requested.
   acquire can't see what is watched; what was asked for is the closest it
   knows.
3. **Then the rest of the library**, the newest first: the movies and
   episodes acquire tracks that the library holds and plays, five hundred a
   pass (an episode another's file covers has its holder's).

A pass first downloads the queued matches, up to the daily limit, then
searches twenty titles, one search each for every language they lack, and
downloads each match at once while the limit lasts. **A search costs no
download**, so acquire searches ahead of the limit; the matches it finds
wait, queued, for a later day's downloads. Before a download acquire asks
the catalog about the title again: nothing is downloaded for a title that
has the language by now, or can't take a subtitle right now, and nothing
while the catalog doesn't answer.

### Finding the match

A title is searched by its IMDb and TMDB ids — a movie's own, an episode's
series' with its season and episode — and by its file's fingerprint: the
catalog reads 128 KiB of the original and answers its size and the 64-bit
sums of its first and last 64 KiB
(`GET /api/library/items/{id}/subtitles?fingerprint=true`), which is how
OpenSubtitles.com matches a subtitle to a file. acquire reads no file of the
library itself. Once the original was deleted after packaging there is no
fingerprint, and the ids and names decide. Of what the search finds, for each
language:

1. **made for this file** — its fingerprint matched — first;
2. **made for this release** — its release name has what tells the file's
   release from another (the release acquire grabbed it from, and what the
   catalog's source record says its name claimed: disc or web, its height);
3. then the **downloads** and the **rating**; one without hearing-impaired
   cues before one with.

Never downloaded automatically, but shown in the console with why: a
**machine- or AI-translated** subtitle (unless `machine translations` is on
in settings), one of the **foreign parts only**, one **in several files**,
and one made for **another title** — a fingerprint can be another film's
when a subtitle was uploaded under the wrong one. One made for **another
episode** is left out of an episode's results altogether, as one in another
language is: the source says which episode it belongs to, and so does its
release's name (S04E07, a run like S04E07E08, 4x07, a season's S04). For
**Chinese** of no script, Simplified (`zh-cn`) is taken before Traditional
(`zh-tw`), whatever the downloads say; Traditional only when there is no
Simplified one, added as `zh-Hant` and shown "in Traditional characters".
Chinese of a script is searched in that script alone (`zh-Hans`: `zh-cn`;
`zh-Hant`: `zh-tw`), and a version in the other script is never offered for
it.

The file is downloaded as SubRip and sent to the catalog as UTF-8: one in an
older encoding is read in the one its language was most often written in
(GB18030 or Big5 for Chinese, Windows-1250 to 1256 by language, else
Windows-1252). The catalog keeps it as WebVTT. A language counts as **had**
only once the catalog lists the subtitle acquire added — never on a download
alone.

### The daily limit, and what waits

`subtitles.dailyBudget` (by default 18) is how many files acquire downloads automatically
a UTC day; a free account allows 20, and the rest of the account's downloads
are for versions you pick in the console. The account's own count is the
limit for everyone — the account may be shared with other tools — so acquire
keeps to what it says it has left (OpenSubtitles.com answers every download
with the day's remaining ones, and acquire asks the account when the day's
count isn't known yet): automatic downloads stop at the daily limit or at the
account's count, whichever comes first, and a version you pick draws on the
account alone, whatever the automatic downloads used, refused only when the
account has none left. A limit of `0` downloads nothing automatically; you
can still pick. The console shows one number, the downloads the account has
left today — what a version you pick takes from. The API is asked one
request at a time, a second apart, and a `429` is waited out as its
`Retry-After` says.

- **Nothing found** — or only what is never downloaded automatically — is
  searched again after a week, two, then four.
- **A failed download or add** needs attention, its line saying what went
  wrong in plain words and what comes next ("file unreadable · tries
  another version in 5h"), the source's or the catalog's own words in its
  details. A file the source refuses, one that can't be read or used, and one
  whose text the catalog refuses are never downloaded again for that title:
  after six hours the next search takes the next version, or, when the last
  search found no other usable one, the line says so ("no other version
  yet") and a new one is searched for after a week, as for nothing found.
  What fails otherwise — a link that doesn't work, a subtitle the catalog
  took and doesn't list — is tried again with the same version after six
  hours. After five failures in a row it waits for you. A catalog or source
  that doesn't answer fails nothing: the match waits, and the pass downloads
  nothing more.
- **A match the daily limit doesn't reach** waits, queued; the console says
  in about how many days its turn comes.
- **A subtitle you remove** is removed from the catalog, its file is never
  downloaded again for that title, and acquire searches for another after a
  day.

With **downloading** off in settings, acquire still searches, and downloads
only what you find (from the daily limit) or pick; the rest of what it finds
waits for you under *waiting*.

### A title matched anew

A title you match to another film, series or episode in the catalog keeps its
item, and the ids it is searched by change. acquire reads them with everything
else it asks the catalog about a title — before a search, a download or a
pick, in the one answer of `GET /api/library/items/{id}/subtitles`:
`externalIds` for a movie; `seriesExternalIds`, `seasonNumber` and
`episodeNumber` for an episode. A catalog whose answer has no ids changes
nothing here, and neither does the answer for an episode that another
episode's file covers, which has that one's ids. An answer that has a TVDB id
alone changes nothing either: acquire keeps the IMDb and TMDB ids it has and
searches by them.

Where the old ids and the new both have a TMDB id, it alone says which film or
series it is: the same TMDB id with another IMDb id is the same film, and the
new IMDb id is searched by from then on. Where one side has no TMDB id, the
IMDb ids say. The title is matched anew when that id is another one now, or an
episode's season or number is. An id filled in for the first time is no
change; nor is one that is gone, which is no longer searched by, though
another one in its place is a change. Then:

- what was found for the old ids and not fetched is dropped;
- a subtitle acquire added **by itself** by the old ids is removed from the
  catalog. Unlike one you remove, its file is not ruled out: matched back, the
  title can have it again. One you picked, one matched by the file's own
  fingerprint, one that came with the file and one made otherwise (AI) stay;
- a removal that fails is tried again after about 15 minutes, then after an
  hour, six hours, and then once a day;
- a subtitle acquire added before it recorded the ids it was found by stays,
  and the title shows **source of subtitle: unknown**;
- every language the title lacks is searched at once, a "nothing found" of the
  old ids forgotten — with **downloading** off too, which still only holds the
  downloads back.

The title's page and its subtitle rows show **matched anew** with the day.

A title that takes a subtitle is read about once a week, also with nothing
left to search or download. A pass takes 20 titles: those with something to
search first, then the removals due, then these, so with much to do they come
later. A weekly reading that fails is tried again after the waits of a
removal, behind those not tried yet.

A list of versions says which ids it was searched by, and a pick sends them
back. When the title is matched to another film since, the pick is refused —
`409` with the code `matched-anew` — and the console offers **search again**.

### In the console

The **subtitles** view is a worklist that opens on what needs you. One status
per title and language, in words — *has subtitles* ("came with the file",
"added by acquire · matches this file", "added by acquire · in Traditional
characters"), *on its way* (in today's downloads, or asked for), *waiting*
(not searched yet, or a match waiting for a later day: "found · waits for
the daily download limit (about 22 days)"), *not found* ("nothing found ·
again in 22 days"), *needs attention* ("refused by catalog · tries
another version in 5h") — with tabs that count each, a language facet and a
search. Under each status a line says why, in plain words, and what happens
next. The source, the release, how it fits, the file's name and the source's
or the catalog's own words are a row's **details**: shown on a row that needs
attention, in the row's menu on the others. A subtitle made by AI reads
"German · AI" — information, not a warning. The header's line of data says
each configured language's coverage and the downloads the account has left
today (for example "English 94% · German 40% · Chinese 13% · 9 downloads left
today"), which it leaves out while the day's count isn't known; the
automatic downloads a day and the automatic downloads used today are two facts
of the header, named as settings names them; the account's count and where the
languages are set are under its **details**. Every name, number and setting
in the view is read from the configuration and the account when it is shown —
the source's name too, which the API gives.
With nothing set up and nothing done, the view says so once, in its empty
state, with **open settings** for an admin.

Rows are grouped by series and season, movies in a group of their own. Each
row has one action menu — **pick a version**, **preview**, **details**,
**remove** (an admin has all four) — an admin has **find all** per group,
and **find German for 12 selected** for the rows ticked, which queues them
first; a match that only waits for a later day's downloads is not among
them, as finding it again would change nothing. **Pick a version** shows the
versions OpenSubtitles.com has for the title in that language — for an
episode, that episode's alone — in the order the automatic choice ranks
them, each its release's name, how it fits ("matches this file", "matches
this release", "may be out of sync"), its downloads, its rating and whether
it is a machine translation (AI), for the hearing impaired or Traditional;
how the search was made is under its **details**. **Use this one** downloads
it at once, from the account's own downloads, whatever the automatic
downloads used ("Using one takes 1 of the 9 downloads left today"), and
takes the place of the one acquire added in that language before, which is
removed, its file never downloaded again for the title. The languages, the
account, the daily limit, **downloading** and **machine translations** are
in **settings**.

### Its API

| Method | Path | Who | Purpose |
|---|---|---|---|
| `GET` | `/api/subtitles/overview?language=` | any signed-in | whether it runs and why not, the languages with their coverage, the day's downloads, the settings, the tabs' counts |
| `GET` | `/api/subtitles?tab=&language=&q=&limit=` | any signed-in | a tab's titles and languages (`attention`, `notfound`, `waiting`, `way`, `has`), each with its status and its facts apart: `trouble` (a term of a fixed list: `nothing found`, `machine translations only`, `nothing usable`, `search failed`, `result unreadable`, `refused by source`, `file unusable`, `link failed`, `file unreadable`, `refused by catalog`, `not in catalog`, `failed`; a row stored before the terms is sent as its term), `retry` (`same`, `another`, `none`), `failures`, `source` (`acquire`, `file`, `separately`, `ai`), `otherScript` (`hans`, `hant`), `queue` (`today`, `daily limit`, `downloads off`, `not attachable`) with `queueWaitDays`, `matchedAnew` (the day) and `subtitleSourceUnknown`; `detail`, the same in one line, goes with the next minor version of the API |
| `GET` | `/api/subtitles/{itemId}/{language}/search` | **admin** | a search for one title and language: every version found, ranked, saying how it fits and why one is never downloaded automatically, and `ids`, what the title was searched by (`{imdb, tmdb, season, episode}`, a series' ids for an episode) |
| `POST` | `/api/subtitles/{itemId}/{language}/pick` | **admin** | download one of them and add it, at once (sends back the version, with the list's `ids`; `409` `{code: "matched-anew", message}` when the title is [matched](#a-title-matched-anew) to another film since; without `ids` nothing is compared) |
| `DELETE` | `/api/subtitles/{itemId}/{language}` | **admin** | remove the subtitle acquire added |
| `GET` | `/api/subtitles/{itemId}/{language}/preview` | any signed-in | the first cues of the subtitle acquire added |
| `POST` | `/api/subtitles/find` | **admin** | queue searches for `{"keys": [{"itemId", "language"}, …]}`, first, at most 500; `202 {queued, skipped}` |
| `GET` · `PUT` | `/api/settings/subtitles` | **admin** | `auto` (downloading on its own, `true`) and `allowMachineTranslated` (`false`); a `PUT` sends its revision in `If-Match` |

## HTTP API

Router: `go-chi`. Auth is an OIDC bearer verifier (issuer-only; roles from the
JWT `realm_access.roles`). If `OIDC_ISSUER` is unset, auth is disabled for local
dev (every caller is treated as admin).

| Method | Path | Who | Purpose |
|---|---|---|---|
| `GET` | `/healthz` | public | liveness |
| `GET` | `/readyz` | public | DB ping (503 when down) |
| `GET` | `/api/config` | public | what the console reads: the admin role and the `autoGrab` flag — whether **find & grab** has a source and a client to work with, not the sweep's `search.autoGrab` |
| `GET` | `/api/events` | any signed-in¹ | live stream: change pings + download telemetry |
| `GET` | `/api/wanted` | any signed-in | list requests; one that follows its title reads as what acquire does with it now, with `titleId`, `approval` (`awaiting`, `approved`, `declined`), `progress` (a series' episodes held, on the way, missing, not aired yet, the next to air with `next.searchedFrom` where an automatic grab would take it, when its air times were read, and why a read failed: `readError` and `airTimesError`, each a code with its values, with `inventoryRetryAt` and `readDated`; a movie's target), `autoGrab` (whether what it waits for is grabbed on its own) and, of a series, `autoGrabAired` (whether the episodes that aired before it was asked for are too), `decidedBy` (a rule's id for a caller who is not an admin; an admin's account id only for an admin), `ruleName` and `wait` (who decided it, the rule that approved it, why it waits for an admin: a code with its values), `requestedBy` (the asker's account id: an admin's on every request, anyone else's on their own alone), and, as typed values for the console's details, `exactAirTimes` (a series: whether exact air times are read and used), `searchedFrom` (a movie: the moment it is searched from) and `searchAhead` (a movie: whether that moment was still ahead when the list was read); `requestedByName` and `requestedVia` for an admin alone ([who asked](#who-asked-for-a-request)) |
| `POST` | `/api/wanted` | **user** or admin | create a request `{tmdbId, mediaType, title, year, posterUrl}`, `201`; a series (`series`, `tv`) or a movie with a `tmdbId` follows its title, approved at once for an admin, or with `requests.autoApprove`, else awaiting approval; asking for one again — or at once from elsewhere — answers the request there is, `200` (an admin's asking approves one that awaits approval), who asked for it left as it was. It keeps the token's name; an admin handing it over on someone's behalf sends `requestedFor: {name, via}` (`400` without a name), which is ignored for anyone else ([who asked](#who-asked-for-a-request)); a body of more than 64 KiB answers `413` |
| `PUT` | `/api/wanted/{id}/requester` | **admin** | set or correct who asked for a request `{name, via}`, the subject staying: `400` for no name, `404` for no such request; answers the request |
| `POST` | `/api/wanted/{id}/approve` · `/decline` | **admin** | approve a request that follows its title (what it follows is grabbed on its own as the policy allows; one declined before is followed again), or decline it (its follow ends), as it was when the admin decided: `{"from": "awaiting"}` — the default —, `declined` or `approved`; `409` for one that follows nothing, and for one decided otherwise meanwhile, saying what it is now |
| `GET` | `/api/discover?q=` | any signed-in | TMDB search, flags in-library hits |
| `GET` | `/api/discover/movie/{tmdbId}` · `/api/discover/tv/{tmdbId}` | any signed-in | a title's page: TMDB's details of a movie or a series (one call each, kept six hours) — `title`, `originalTitle`, `year`, `overview`, `tagline`, `genres`, `runtime`, `releaseDate` or `firstAirDate`/`lastAirDate`, `status`, `certification`, `posterUrl`, `backdropUrl`, `voteAverage`, `cast` (ten: `name`, `character`, `profileUrl`), `directors` or `creators`, `networks`, `seasonCount`, `episodeCount`, `trailerKey`, `recommendations` and `similar` (TMDB's, in the same call: twenty each at the most — `tmdbId`, `mediaType`, `title`, `year`, `posterUrl`, `""` for none —, an empty list for none), and a series' `seasons` (`number`, `name`, `episodeCount`, `airDate`, `posterUrl`, `special`, `acquire`: its targets — `episodes`, `held`, `playable`, `onTheWay`, `missing`, `failed`, `unaired` — or `null`, and `status`: its one status by the library's rule, told of the season; none for the specials and for a series acquire does not track) — with `inLibrary`/`libraryState` as a discovery hit carries them, `canRequest` (the user role or an admin, and a title the library does not hold), `request` (the request there is: `id`, `status`, `detail`, `approval`, `requestedAt`, `mine`, and `requestedByName`, `requestedVia` as `GET /api/wanted` has them; `null` for none) and `acquire` (`tracked`; of a tracked title `status` — its one status, from the same rule as its row's `status` in `GET /api/titles`, so the page and the list say the same —, `monitored`, `followed`, `holdingsKnown`, `heldForApproval`, the totals of its targets, `next` — the earliest episode that does not count as aired yet: `season`, `episode`, `title`, `airDate` (when it airs: its exact air time where the schedule gave one, else the air day at midnight UTC, the library's `nextAirAt`), and `searchedFrom` (when an automatic grab may take that episode, by the rule the sweep opens it by; absent where none would: automatic grabs are off for the title or it awaits approval, nothing of it is taken on its own, or the episode is held for the schedule or waits for its series' air times to be read) — and a movie's `movie` target); `404` for a title TMDB does not know, `502` when TMDB fails, `503` without a TMDB key — see [the console](#the-console) |
| `GET` | `/api/status?tmdbId=` | any signed-in | the newest request for a TMDB id `{status, state, detail, approval, id}`: `status` in the five words of a request before it could follow a title — `pending` (waiting, awaiting approval, following a series with nothing on the way), `downloading` (a series with episodes on the way too), `packaging`, `fulfilled`, `failed` (declined too) — for a client that knows those alone; `state` as it reads now (`following`, `waiting`, `awaiting`, `declined` …). No client of the platform reads it at present |
| `POST` | `/api/wanted/{id}/grab` | **admin** | hand a magnet/URL to a client (a request that follows its movie: as a grab of the movie's target) |
| `POST` | `/api/wanted/{id}/autograb` | **admin** | search the sources + grab the best release (a request that follows its movie: its target's typed search and grab; a series request: refused, its episodes are grabbed one by one) |
| `GET` | `/api/wanted/{id}/releases` | **admin** | the ranked releases for a request `{candidates, incomplete, incompleteBy}`, as the manual search (a followed movie: its target's typed search) |
| `POST` | `/api/wanted/{id}/pick` | **admin** | grab one of them (sends back its `release` reference); a movie request awaiting approval is approved by it |
| `GET` | `/api/search?q=&indexers=` | **admin** | manual search across the sources `{candidates, incomplete, incompleteBy}`: `incomplete` names the sources that did not answer, `incompleteBy` is `{name, code}` for each, in the same order, `code` one of `backingOff`, `queryLimit`, `cannotRun`, `settingsUnreadable`, `timedOut`, `signInRefused`, `rateLimited`, `unreachable`, `failed` (a name and a code, no sentence) |
| `POST` | `/api/search/grab` | **admin** | grab a manual search result |
| `DELETE` | `/api/wanted/{id}` | **admin** | remove a request; the last one that follows a title ends its follow |
| `GET` | `/api/downloads` | any signed-in | live + recently finished downloads; one bound to a target grab names its tracked title (`titleId`), which opens its page |
| `GET` | `/api/clients` | any signed-in | per-client health + aggregate speed |
| `POST` | `/api/downloads/{adapter}/{id}/{action}` | **admin** | `pause` \| `resume` \| `cancel` (a target grab's download: the grab is given up at once, its targets wanted again) \| `import`: start its stopped import again (`404` without an import, `409` for one not stopped) |
| `GET` | `/api/setup` | **admin** | the setup checklist: sources, clients, grab policy |
| `GET` | `/api/health/system` | public | diagnostic checks (database, outbox, storage, sources, clients, clock); always 200 |
| `GET` | `/.well-known/zaentrum-capability.json` · `/.well-known/zaentrum-capability-v2.json` | public | the descriptor of version 1, and of version 2 with what acquire adds to the apps ([in the apps](#in-the-apps)) |
| `GET` | `/api/apps/find?q=` · `/api/apps/library/{kind}/{tmdb}` · `/api/apps/discover/{list}` · `/api/apps/requests` · `/api/apps/titles/{kind}/{tmdb}` · `/api/apps/pictures/{name}` | **a pass** | the reads behind the apps' contributions, for the person the pass names; a kind is `movie` or `series` (`404` otherwise), a TMDB id a whole number written plainly (`400` otherwise) |
| `POST` | `/api/apps/requests` | **a pass** | the apps' action **request** `{kind, tmdb}`: `201` new, `200` asked before, `409` for a title the library holds or one declined, `400` for any other body |
| `GET` | `/embed/…` | public | the console's bundle: `assets/remoteEntry.js`, its chunks and `assets/console.css` |
| `GET` | `/` and any other page | public | `302` to acquire's app in the portal (see [the console](#the-console)) |

¹ The stream carries download telemetry (progress, speed, ETA), so it is
authenticated. Clients read it with **fetch-streaming** rather than
`EventSource`, which cannot send an `Authorization` header. It emits `changed`
(refetch the lists) and `download` (one telemetry row, applied in place).

### The backlog and its grabs

| Method | Path | Who | Purpose |
|---|---|---|---|
| `GET` | `/api/missing?limit=` | any signed-in | the backlog: aired, monitored targets the library does not hold, listed by TMDB, of holdings acquire knows, each with its state, detail and last search, and, of an episode that is wanted and counts as aired but is not open to an automatic grab yet (its air delay is not over), `searchedFrom`: when it is, by the rule the sweep opens a target by (absent once that moment has passed, and where no automatic grab would take the episode: automatic grabs off or the title awaits approval, nothing of it is taken on its own, or the episode is held for the schedule or waits for its series' air times) — read for the rows that can still be inside the delay in two queries, however many the list has `{missing, holdings: {known, unknown, reason, lastAt}, autoGrab, autoGrabNew, newWithinDays, airDelayHours, airTimes, airDelayAfterAirstampMinutes}` — the last six what is grabbed on its own, and when |
| `GET` | `/api/series` | any signed-in | every tracked series with episodes, held, missing, on their way, unaired, whether its holdings are known, and whether a request follows it (`followed`) |
| `GET` | `/api/titles` | any signed-in | every tracked title, movies and series, in one list ordered by sort title `{titles}`; a row each: `titleId`, `kind` (`series`, `movie`), `tmdbId`, `tvdbId`, `title`, `year`, `runs` (`running`, `ended`; `""` for a movie, or where the title's status says neither), `monitored`, `followed`, `episodes` (1 for a movie), `held`, `missing` (aired, not held, wanted or failed), `onTheWay` (a grab under way), `upcoming` (monitored, not held, listed, not aired), `failed` (the part of `missing` whose last grab failed), `holdingsKnown`, `holdingsAt`, `nextAirAt` (the earliest air moment of what is upcoming, or `null`), `seasonsMissing` (the numbers of the seasons with something missing), `status` — the first that holds of `notMonitored`, `notRead` (no targets yet), `unknown` (holdings not known, an aired monitored episode added since they were read, or the title waits for an admin's approval), `packaging` (a movie held that the library does not play yet), `failed`, `missing`, `onTheWay`, `upcoming`, else `complete`. `missing` and `onTheWay` of a title are its rows in `/api/missing` |
| `GET` | `/api/titles/{id}` | any signed-in | a tracked title's page, by its `titleId` (`series:<TMDB id>`, `movie:<TMDB id>`, or the id of a title without a TMDB id): `{title, seasons, targets, request, page, pageState}`. `title` is the title's row of `/api/titles`. `seasons` (a series; `[]` for a movie) are the newest first, the specials last: `season`, `name` (TMDB's), `special`, `read` (`false` for a season TMDB lists and acquire has not read: its counts are 0 and its status `notRead`), `airDate` (TMDB's, else its first episode's), `episodes`, `held`, `missing`, `onTheWay`, `upcoming`, `failed` and `status` (a title's, told of the season: a season none of whose targets is monitored is `notMonitored`). `targets` are a movie's one target or a series' episodes by season and episode — those TMDB lists and the held ones it no longer does, as `episodes` counts them —: `id`, `season`, `episode`, `title` (TMDB's episode title), `airDate`, `searchedFrom` (of a `missing` episode only: when an automatic grab may take it, as `/api/missing` has it; absent where none would or once that moment has passed; the title is read once for it, and a title that cannot be read leaves it out of the page), `status` — one of `held`, `missing`, `onTheWay`, `failed`, `upcoming`, `notMonitored`, and `unknown` for an aired, monitored target that is not held and not missing because its title's holdings are unknown or it waits for an admin's approval; of the statuses `held` is counted in `held`, `missing` and `failed` in `missing` (`failed` in `failed` too), `onTheWay` in `onTheWay` and `upcoming` in `upcoming`, and `notMonitored` and `unknown` in none of the counts, so the counts of a title or a season need not add up to its `episodes` —, `monitored`, `progress` (whole per cent of the download under way, 100 once it finished and its file waits; `null` for none), `lastSearchAt`, `result` (`found`, `none`, `error`; `""` for a target never searched or whose release was only seen in a list), `releases` (how many the search found, `null` where it did not say), `bestRelease`, `detail` (the server's reason for its state), `heldPlayable`, `matchedAnew` (the day its title was last [matched anew](#a-title-matched-anew) in the catalog; absent where it was not) with `subtitleSourceUnknown`, and, for an admin alone, `grabs` (its newest three: `id`, `state`, `detail`, `releaseTitle`, `via`, `replaces`, `createdAt`). `request` is the request there is, as on discover's page (who asked for it, `requestedByName` and `requestedVia`, for an admin alone). `page` is discover's page of the title, TMDB's details kept six hours (`GET /api/discover/...`); `null` where `pageState` says why: `none` (no TMDB id), `off` (no TMDB key), `unknown` (TMDB does not know it), `unreachable` (TMDB did not answer); `""` when it is there. A series' `seasons` list acquire's own seasons alone while `page` is `null`. The id is unescaped once, as `GET /api/targets/{id}` and its sub-routes read theirs: `series%3A1` is `series:1`, `series%253A1` is the id `series%3A1`; an id that cannot be one (an invalid escape, a NUL or other control character, bytes that are not UTF-8, empty, or over 256 bytes) is a `404` on both. `404` for a title acquire does not track; a title that cannot be read answers a fixed sentence, never the database's own words |
| `GET` | `/api/counts` | any signed-in | the headline numbers, with the titles and targets of unknown holdings |
| `GET` | `/api/targets/{id}/search` | **admin** | a target's typed search `{candidates, incomplete, incompleteBy}`, each candidate saying what it holds (`covers`, `pack`); `incomplete` and `incompleteBy` are the manual search's: the sources that cannot be asked, and the sources whose last ask in the search did not answer, by name, each with a `code` of the same nine. With sources in scope but none to ask the answer is an empty list naming them |
| `POST` | `/api/targets/{id}/pick` | **admin** | grab one of them, bound to every wanted target it covers (sends back its `release` reference); with `"replace": true`, the release replaces the file the library holds of a held target ([replacing a held title's file](#replacing-a-held-titles-file)), `409` saying why when it cannot |
| `GET` | `/api/targets/{id}` | **admin** | a target `{target, grabs}`: its state and detail, and its newest grabs (ten), each with its state, detail, `via`, the item whose file it replaces (`replacesItemId`) and what became of its file (`files`) |
| `POST` | `/api/targets/grab` | **admin** | queue a search and grab for each of `{"targetIds": […]}`, at most 200; `202 {queued, skipped, skippedBy}`: `skipped` counts the distinct ids not queued and `skippedBy` says why, always with its four counts, which sum to `skipped` — `inLibrary` (the target is held), `onTheWay` (grabbed, downloaded or waiting), `awaiting` (its title waits for an admin's approval), `notFound` (no target of that id, or one whose title is gone); where two apply, the first of `notFound`, the state, `awaiting` counts |
| `POST` | `/api/holdings/reconcile` | **admin** | ask the catalog now what the library holds; `202` |

The big list reads (`GET /api/wanted`, `/api/series`, `/api/titles`,
`/api/missing`, `/api/calendar`, `/api/history`) are sent gzip-compressed to a
client that sends `Accept-Encoding: gzip`, and carry a weak `ETag` over the
body, `Cache-Control: private, no-cache` and `Vary: Authorization,
Accept-Encoding`. A read whose `If-None-Match` names the tag answers `304` with
no body. The query still runs on every read; what is saved is the bytes on the
wire. Nothing else is compressed: not the event stream, not the settings and
configuration reads (they can hold keys), not the small reads.

### Configuration API

Search sources, download clients and the search and grab policy are acquire's
own data, edited by admins only:

| Method | Path | Purpose |
|---|---|---|
| `GET` · `POST` | `/api/indexers` | list · add search sources |
| `POST` | `/api/indexers/definitions` | add a source from a site definition ([site definitions](./indexers-and-nzb.md#site-definitions)) |
| `GET` · `PUT` · `DELETE` | `/api/indexers/{id}` | read · replace · remove a source |
| `POST` | `/api/indexers/test` · `/api/indexers/{id}/test` | try an unsaved · a saved source |
| `GET` · `POST` | `/api/download-clients` | list (with live gateway state) · add download clients |
| `PUT` · `DELETE` | `/api/download-clients/{id}` | replace · remove a client (`409` while downloads are in flight, and for a managed client) |
| `GET` | `/api/download-clients/types` | the client types the gateway runs |
| `POST` | `/api/download-clients/test` | reach a client through the gateway without saving it |
| `GET` · `PUT` | `/api/settings/search` | the search and grab policy: `preferProtocol`, `storageFloorGb`, `maxConcurrentGrabs`, `autoGrab` (everything missing is grabbed on its own; `false` by default), `autoGrabNew` (the new things are; `false`), `newWithinDays` (how recently an episode aired to be new; `14`, 1 to 365), `airDelayHours` (how long an automatic grab waits after an air date when the air time is not known — but of an episode a service of the United States streams, dated to the day alone, which opens `airDelayAfterAirstampMinutes` after 03:00 in New York on its day; `30`, 0 to 168), `airTimes` (where exact air times come from: `tvmaze`, the default, or `off`) and `airDelayAfterAirstampMinutes` (how long it waits after a broadcast ends or an episode streams; `60`, 0 to 1440) — see [what is grabbed on its own](#what-is-grabbed-on-its-own) —, and, read only, `airTimesStatus` `{on, running, read, unknown, pending, earlier, lastError, failingEnded, held, heldMoved, warning}`: how far TVmaze's air times are of the series that run, how many episodes of any series are held (after TMDB moved them, too), for how many series that ended TVmaze did not answer, and a warning when more than a third of the series that run are not known to TVmaze. A `PUT` is read over the policy stored: a field it does not name keeps its value; one switching `autoGrab` or `autoGrabNew` on while a series that runs is not read yet answers `409` `{message, confirm: "airTimes", airTimesStatus}`, until it is sent again with `?confirm=airTimes` |
| `GET` · `PUT` | `/api/settings/requests` | how requests are taken: `autoApprove` (a request made in the console by someone who is not an admin is approved at once, by `autoApprove`; `false` by default — it awaits an admin's approval, and changes nothing until then) — see [approval](#approval) —, and `rules`, each `{id, name, enabled, who: "everybody"\|"people", people: [subjects], kinds: ["movie", "series"], perWeek, maxSeasons, maxSizeGb, maxResolution}` — see [approved by a rule](#approved-by-a-rule); a new rule is sent without an id and given one; a `PUT` that names no `rules` keeps them; a rule that breaks a bound answers `422`, its fields named `rules[i].field` |
| `GET` | `/api/settings/requests/people` | the people who asked for a request with their own token, `[{sub, name}]`, whom a rule can name |

Writes send the revision they were based on in `If-Match` and get `409` when it
is stale; invalid content gets `422 {"fieldErrors":[…]}`. A **managed** client
(`"managed": true`) is one the deployment runs and declares in
`ACQUIRE_MANAGED_CLIENTS`; acquire writes it at start from that declaration, and
the API refuses to replace or remove it (`409`), though it can be tested. Secrets — source API
keys, client passwords and tokens — are write-only: omit to keep, a string to
replace, `{"clear":true}` to remove; reads say only whether one is set. Every
write is recorded in `settings_audit` without its values. See
[Search sources & NZB-first](./indexers-and-nzb.md) and
[Download gateway & clients](./download-gateway.md).

### Why a request waits, and why a read failed

Three causes are sent as a code of a fixed list, with the values the code shows
beside it, never as the text acquire stores for them. The code is stored by
whoever writes the cause (`wanted_items.wait_code`, `titles.inventory_code`,
`titles.schedule_code`, each with a `jsonb` column of the values), and the
sentence stored beside it stays what the built `detail` of a request, and the
status route, say. A cause stored before the codes (code `''`, text not empty)
is read by the text's fixed parts, one classifier for each place, and a text no
rule knows is `other` with the text as its value. Where the stored text and the
stored code disagree the text is the truth (an older version of the service may
run beside this one and write the text alone): no text is no cause, whatever
the code column holds, and a text the place's classifier reads as another
known code reads as that code. The text of another system in a data column is
clipped as the text column is. The console says each code as a term of its own
lists and each value as a fact of its own.

What is sent of another system's own error text is the typed field only:
`readError.text` and `airTimesError.text` go to an admin alone. This does not
change the built sentence `detail` of a request, which still carries the stored
text for everyone who may see the request (issue #120).

**`wait`** on a request awaiting an admin's approval where a rule could not
approve it (and on a title's page's `request`):

| `code` | values |
|---|---|
| `seasonsUnknown` | none |
| `seasonsOverRule` | `seasons`, `seasonsAllowed` |
| `weeklyLimit` | `weeklyLimit` |
| `startFailed` | none |
| `releasesOverRule` | `sizeAllowedMb`, `qualityAllowed`, each where the rule sets one |
| `heldHidden` | `itemId`, and `library` where it could be read; to an admin only ([limited people](#a-person-limited-to-some-libraries)) |
| `other` | `text`, the stored text as it is |

**`progress.readError`** is why the last read of the title's data failed; the
other system's own error text (`text`) is sent to an admin only, everyone else
gets the code alone in this field:

| `code` | `text` | a next read |
|---|---|---|
| `notConfigured` | none | none |
| `noAnswer` | the other system's text | none: tried again on the clock |
| `unknownTitle` | none | dated |
| `unreadable` | the other system's text | dated |
| `saveFailed` | acquire's own error text | dated |
| `other` | the stored text | dated |

`progress.inventoryRetryAt` is sent only beside a code whose next read is
dated, and `progress.readDated` says, as a boolean, whether a next read is
dated at all: it is what decides whether a failed read of a title that has
episodes shows, so the console compares no date.

**`progress.airTimesError`** is why the last read of a series' air times
failed: `noLookupId`, `unknownSeries`, `seriesGone`, `noAnswer` and
`unreadable` (each of the last two with the other system's `text`, an admin's
alone), `otherSeries` (with `matchedSeries`, the other series' name as it is)
and `other` (with `text`).

The fields `waitReason`, `progress.inventoryError` and `progress.scheduleError`
are no longer sent: nothing in this repository but the console read them.

### Why a target is as it is

`acquisition_targets.detail` is the sentence acquire writes at each step of a
grab. Beside it the row holds a code and the values of the sentence
(`detail_code`, and `detail_data` as `jsonb`; migration `046`, two columns added
`IF NOT EXISTS` with an empty default, so a boot on a database that has them,
or an older service writing the text alone, changes nothing). Whoever writes
the text writes the code in the same statement: a writer of the text that is
out of the list writes the empty code. For a grab that was not made, the code
and the values come from the code that makes the reason, which gives them with
the sentence, and from the sentence where it gives none. A grab waiting in the
queue, a search that failed or found nothing to take, and a release handed over
give their code and values the same way, from the code that makes the sentence.
The stored text is the truth: the
answers carry what the sentence says, values included, and a text no rule
knows has no code. The stored code and data are used for an answer when they
fit the sentence now stored, under the rules of the reader now in force; in
every other case the sentence is read, and the answer is the same either way.
A third column, `detail_proof` (migration `047`), says which: a fingerprint of
the rules' version, the stored code and the sentence, written in the same
statement as the text by every statement that sets it. A statement that gives a
sentence stores the proof of the code it stores beside it. A statement that
stores a fixed sentence with the empty code (a holding cleared, the library's
own words, a hold of the air times) stores the proof of the empty code and that
sentence; where the rules read that sentence as a cause, it stores no proof, so
that the sentence is read. A sentence cleared stores the proof of the empty
code and the empty sentence. The statement that builds the text in SQL (a
target recovered after a failure) stores no proof, and the sentence is read; so
does a sentence whose other-system text the data would clip. A text written
alone, as an older version of the service writes it, no longer fits its proof,
and so does a row written before the proof, one stored under other rules, or
data that is not an object: their sentences are read until their next write. A
change of what the rules give for a sentence changes the rules' version, which
makes what older rules stored unused.

The answers carry a typed member **`cause`** (`code`, and the values of the
code, each beside its name; a number is sent as the number, `0` included).
It is on these routes: `GET /api/missing` (each row), `GET /api/titles/{id}`
(each target, and `request.progress.movie`), `GET /api/wanted` and the answer of
`POST /api/wanted` (`progress.movie`; of a request that follows no title,
`cause` at the request itself), `GET /api/discover/...` (`request`, the same
two), `GET /api/status`, and `GET /api/targets/{id}` (admins only). The other
system's own error text is the value `text`, sent to an admin alone and clipped
as the stored text is.

An admin reads `detail` as it is stored. Anyone else reads it in plain words,
from one function (`store.PlainLine`): a file refused is `file refused`, a name
taken `file name taken`, a title in the library `in the library`, and a line
about a grab, a download or a hand-over ends where another system's own words
begin. So no such line names an item of the catalog, a path or the arrivals. It
holds for every answer with a line of a target, a request, a download or a
history entry: `/api/wanted`, `/api/status`, `/api/missing`,
`/api/titles/{id}`, `/api/discover/...`, `/api/downloads`, `/api/history` and
`/api/events`. What a target's last search said (`searchDetail`) is read the same
way: of a search that failed, only that it did. Two texts are shown to everyone as
they are: an error a download client gave of its own download, with no sentence
of acquire around it, and, in a request's `detail`, why TMDB or the schedule
source could not be read (issue #120).

| `code` | values |
|---|---|
| `queued` | none |
| `waitingForSlot` | `downloads`, `downloadLimit` |
| `slotsUnknown` | `text` |
| `grabbed` | `client`, `source` (the release's name is not in the sentence) |
| `answerLost` | `text` |
| `searchFailed` | `text` |
| `nothingUsable` | none (the search is done and no release found is usable: none was found, or those found were refused) |
| `releasesTooEarly` | `releasesFound`, `tooEarly` (at least one release found was published before the air date, and none is usable) |
| `startedAgain` | none |
| `importWaits` | `client` |
| `handingOver`, `copying` | none |
| `recordsUnreadable`, `copyFailed`, `handOverFailed`, `catalogNotReady` | `text` |
| `folderMissing` | none |
| `copyStopped`, `handOverStopped` | `tries`, `text` |
| `fileRefused` | `file`, `libraryFile` (what acquire saw of the file the library plays, where the catalog holds the title already: `notChecked`, `same`), `text` |
| `fileNameTaken` | `file` (another file lies in the arrivals where it goes) |
| `tooManyEpisodes` | `episodesCovered`, `episodesAllowed` |
| `noMatchingFile`, `noVideoFile`, `downloadCancelled`, `downloadLost` | none |
| `downloadFailed` | `text` |
| `packaging` | `text` (what the catalog did not take over of the title, where it says so) |
| `inLibrary` | none |
| `notInPack` | `release` |
| `fileNotTakenIn` | `file`, `text` |
| `linkRefused` | `text` |
| `linkInvalid` | none |
| `sourceRefusedFile` | `httpStatus` |
| `fileTooLarge` | `sizeLimit` |
| `awaitsApproval`, `notMonitored`, `overRuleLimit`, `noTarget`, `sourceRemoved` | none |
| `namesNoEpisode`, `wrongEpisode`, `noTrackedEpisode` | `release` |
| `volumeUnreadable` | `volume` (only where the sentence names the downloads volume), `text` |
| `noRoom` | `volume` (the same), `needed`, `free` |
| `belowReserve` | `volume` (the same), `free`, `reserve` |
| `noClient` | `protocol` (one a download client handles) or `client`, where the sentence names one |
| `sourceLimitReached` | `source`, `limit` |
| `timedOut`, `gatewayBusy`, `gatewayNotConfigured` | none |
| `fetchFailed`, `sourceCannotRun`, `releaseUnreadable`, `gatewayUnreachable` | `text` |
| `sourceBackingOff` | `until` (the time of day as the sentence says it, `14:30 UTC`) |
| `notReleaseFile` | `protocol` (`usenet` for an NZB, `torrent` for a .torrent file) |
| `clientRefusedRelease`, `gatewayFailing`, `gatewayRefused` | `httpStatus` (the gateway's answer to the add), `text` (a client the gateway does not know is `gatewayRefused` with `text` alone) |
| `grabFailed` | `text` |

A cause that a failure count wraps (the target failed again, or was left for a
person after five failures) keeps the cause's own code and adds `failures`.

A grab that was not made writes one of three sentences around its reason:
`not grabbed for now: <reason>; searched again later` (the source or the gateway
could not be had), `not grabbed: <reason>; that release is blocked for it` (the
release cannot be had) and `not grabbed: <reason>`. The cause is the reason's
own code and values; the sentence around it adds at most the value **`outcome`**:
`searchedLater` for the first, `releaseBlocked` for the second, absent for the
third. The console shows it as the fact `grab`, with the status `searched again
later` or `release blocked`. A sentence the writer cut to 300 bytes has lost
its tail: its outcome is only read where its beginning tells it (the first
sentence), and a value the cut removed is left out; a cut inside the tail, even
right after its `;`, reads as the sentence with its tail. A reason that says a
state the codes above have already takes that code (`waitingForSlot`,
`slotsUnknown`). `volume` is `downloads`, sent only where the sentence says
`the downloads volume` in its own words; the storage guard's sentences do not
say which path they measured, so they carry no `volume`. `needed`, `free`,
`reserve` and `sizeLimit` are sizes written as the sentence has them, and
`httpStatus` and `limit` are numbers. A reason no rule above knows (a text of
the download client, say) is `grabFailed` with the reason as its `text`. The text
of another system, and a text of acquire's own that can hold an address or a path
(a refused link, a volume that cannot be read), is the value `text`, for an admin
alone.

acquire's own words about a release that could not be had are read as the state
they say, each code of the thing whose state it is. The source's:
`fetching the release: <text>` is `fetchFailed` with the text; the two states
acquire says there itself, `the source is backing off until <time>` and `cannot
run here: <text>`, are `sourceBackingOff` and `sourceCannotRun`. The release
file's: `reading the release: <text>` is `releaseUnreadable`, and `the release
link did not return an NZB` (or `a .torrent file`) is `notReleaseFile` with the
`protocol`. The gateway's answer to an add is sorted as the add's error sorts it:
`gateway add <status>: <body>` is `clientRefusedRelease` where the download client
refused the release itself (a 502 whose body says `rejected`), `gatewayFailing`
where the same add may be taken later (a 5xx, 408 or 429), else `gatewayRefused`;
a client the gateway does not know is `gatewayRefused` as well. `the download
gateway is busy with other large adds` is `gatewayBusy`, `the download gateway
cannot be reached` is `gatewayUnreachable`, and `download gateway not configured`
is `gatewayNotConfigured`. A context that is done, cancelled or out of time, as
the whole reason, is `timedOut`, as a search's source that ran out of time is.
The console says each with the word the lists give the state: `timed out` is the
search's entry; of the sources' and the gateway's lists, the thing's word and then
the entry: `source backing off`, `source cannot run`, `gateway unreachable`,
`gateway not configured` and `gateway refused`; `fetch failed`, `release
unreadable`, `file invalid`, `client refused release`, `gateway failing` and
`gateway busy` are the list's own. A reading is as strict as the sentence is: a
text of a source, a gateway or a client that only begins like one of these words
stays `grabFailed`; a release's name or a source's name that begins with them is
read by the rule of its own sentence first (a source's name before the words
`fetching the release`, `reading the release` or the gateway's, in its daily
limit's sentence). A 502 the writer's cut shortened before the word that sorts
it is read only where the sentence's beginning (`not grabbed for now`) says it
passes, else it stays `grabFailed`.

Sentences with no code, which the console shows as before, include (examples,
not a complete list): the replacement lines of a held item, the sentences of a
follow, of a schedule hold and of the library's own words (`in the library`, `no
longer in the library; …`, `TMDB moved its air date: …`), the texts of an
episode numbered anew, of a title that left the library and of releases seen in a
source's list before the air date, the older `grab failed: …`, and the request's
own built sentence. A sentence no rule knows has no code. The console shows a
known code as its term and each value as a fact of its own; a code it does not
know, or no code, as the sentence; a term the row's status or grab column says
already is not said twice.

### Roles

| Role (default) | Env | Can |
|---|---|---|
| `zaentrum-user` | `ACQUIRE_USER_ROLE` | request titles — awaiting an admin's approval unless `requests.autoApprove` |
| `zaentrum-admin` | `ACQUIRE_ADMIN_ROLE` | request (approved at once, and on someone's behalf) **+** approve, decline, grab, auto-grab, remove, search, configure, see and set who asked for a request |

These are the console's roles, read from the person's token. The apps' routes
take portal-api's pass instead, whose role is the platform's: there anyone
but an admin asks for an admin's approval ([in the apps](#in-the-apps)).

## The console

A Vite/React/TypeScript app on the nalet design system, built into the binary
with `go:embed` (source in `web/`, one container — no nginx sidecar). It is a
**federated module** and nothing else. The portal shell loads
`/embed/assets/remoteEntry.js` through its app proxy
(`/api/portal/apps/acquire/`), renders the exposed `Console` inside its own
React tree (React and react-dom are shared; no iframe) and links
`assets/console.css`. The shell signs the user in and hands the console the
API base and the user's access token; a `401` goes back to the shell, which
signs the user in again. acquire has no sign-in, no OIDC client and no page of
its own. **Realm roles come from the ACCESS token** — the ID-token profile
carries none, so reading it makes every user look like a non-admin.

Each view has a hash route inside the app's route —
`/portal/app/acquire#/requests`, `#/downloads` and so on — and a title's
page in discover one of its own, `#/discover/movie/<tmdb id>`. The portal's home
page has one tile for the app, which opens the console on its first view,
**requests**; an address that names no view opens it too.

The views are listed down the side, in the design system's side navigation
and app layout, in three groups: **work** — requests, downloads, missing,
library, subtitles —, **find** — search, discover — and **setup** — search
sources, clients, settings. Setup is an admin's: for anyone else the group is
left out, and a setup address opens the first view in its place. Requests and
downloads carry a number: how many requests there are, and how many downloads
are downloading or queued. The frame follows the room the console has, not
the window: with less than 840 pixels to itself the list shrinks to its
icons, each with its name under the pointer and on keyboard focus, and with
less than 600 the views open as a menu from the app's name, in a button
across the top of the console.

The list stays in place while the view scrolls beside it. That takes a
height, and the portal's page gives an app none, so the console takes the
height the window has left under what stands above it — never less than
20rem, below which the page scrolls. A host that gives the console a height
is filled instead. The console draws no frame of its own: a portal that gives
an app in the app layout the whole area under its top bar has it reach the
window's edges.

A browser that asks acquire itself for a page — `/`, or any other path the
standalone console of earlier versions answered — gets a `302` to
`ACQUIRE_PLATFORM_URL` followed by `/portal/app/acquire`. A search (`?q=`) is
carried and nothing else of the query, so a stale sign-in callback never
reaches the portal; the browser keeps the place in the console (`#/downloads`).
Without `ACQUIRE_PLATFORM_URL` the redirect goes to the portal's root,
`/portal/`, on the host the browser asked. Unknown `/api/` paths, missing files
of the bundle and other methods are a `404`, never a redirect or a page.

**How the console says things.** Every screen names an attribute and then gives
its value or its status: one fact per column or place, a status a short term
from a fixed list (the words are in `web/src/lib/words.ts`, with a test that
fails on a sentence where a label belongs, on a middle dot and on a text too
long), a count of zero shown as `0`, and one mark for "no value" that is read as
what it stands for. Dates have one form (`1 Sep 2024`). What a short term cannot
say is here, and the settings' section headings link to their part of this page.

The views, in the navigation's groups.

**work**:

- **requests** — a table: **title**, **year**, **requested**, **requested by**
  (an admin's), **status**, **grab**, **from**, **progress**, and an action
  menu. **Status** is one of *following*, *waiting*, *pending*, *downloading*,
  *packaging*, *fulfilled*, *failed*, *awaiting* and *declined*. A request that
  follows a series is *following*; its **progress** is the share of its episodes
  the library holds, and the row's details say how many are held, on the way,
  missing and not aired yet, how many grabs failed, and the next episode with
  the day it airs (`next.airDate`, drawn as a day) and, right after it,
  **searched from** with date and time where the server sent
  `next.searchedFrom` (absent where no automatic grab would take the episode:
  the console draws what it is sent and works none out). A requested movie is
  *waiting* until it comes out and is searched from, then reads as its target
  is. A request that awaits an admin's approval is *awaiting*: of a title
  acquire tracks, that changes nothing; of one it does not, nothing of it is
  searched or grabbed until then. A declined one is *declined*. **Grabbed**
  says who grabs it, *on its own* or *by an admin* (on its row or in the missing
  view), and **from** says whether that is *new episodes* or *every episode*.
  Where grabbing on its own is held back, the row's details say why: switched
  off in settings, a movie in cinemas only, or an anime or a daily show whose
  releases are not numbered. Of a request that follows a title the details say
  what the server knows as facts, each from a typed field or a stored text
  as it is (a movie's **note** or **reason** is that text, not a term):
  **approved by**, **wait reason** (*seasons unknown*, *too many seasons*,
  *weekly limit reached*, *start failed*, *releases over limit*, *other*; the
  code the server sends) with the values it shows (**seasons allowed**,
  **weekly limit**, **size allowed** (the rule's number of MB, as the settings
  take it: *4,000 MB*), **quality allowed**, **wait reason text**) and
  **until approved** (*not searched*, *tracked as before*), **seasons** (said
  once, and directly before **seasons allowed** where the wait reason is *too
  many seasons*, the row's own fact moved there or the wait's number), **title data** (*reading*, *read failed*) with **read error**
  (*not configured*, *no answer*, *title unknown*, *unreadable*, *save failed*,
  *other*), **read error text** (an admin's alone) and **read again** (only
  where the server sent a date), **runs**, **holdings asked**, **air times**
  (*not read*) with **air times error** (*no lookup id*, *series unknown*,
  *series gone*, *no answer*, *unreadable*, *other series*, *other*),
  **matched series** and **air times error text** (an admin's alone), **held
  for air time**, **cinema release**, **home release**, **release kind** (*digital*,
  *disc*, *tv*), **searched from** and **last search** (*found*, *nothing
  found*, *failed*, *seen in list*, *not searched*); a movie on the way shows
  its own stored text as **note**, a failed one as **reason** where the row
  failed too, else as **note**. A series' counts are shown once it has
  episodes. How often a title is read again where no day is known is not a
  fact: a title TMDB does not know is read again weekly, a series that runs on
  every refresh, a movie without a release date daily, and every 15 minutes
  while its first read fails. The text of a request that follows no title stands as
  **note**, or as **reason** where it failed. The
  details also hold, for an admin, **via** where a request handed over on
  someone's behalf came from ([who asked](#who-asked-for-a-request)). Admin actions per row:
  **approve** and **decline** (a request awaiting approval; **approve** a
  declined one), **find & grab** (automatic pick), **releases** (interactive
  search — see below), **magnet** (paste a magnet/`.torrent` URL) — none for
  a series request, whose episodes are grabbed one by one — and **remove**.
- **downloads** — every client job, one fact per column: **title**, **client**,
  **status** (*queued*, *downloading*, *completed*, *imported*, *failed*,
  *unknown*), **progress**, **speed**, **time left**, **finished**; its size, the
  people it comes from and a failure's reason are in the row's details. Admins
  pause, resume, cancel, or start again one whose import stopped, from the
  row's menu. Over the list, a table of the clients says each one's speed, free
  disk and active news servers, each with a dash where the client gives no
  value; an error a client reports is in its row's details. **finished** is a
  date with its time of day.
- **missing** — the backlog as a worklist. Tabs with counts filter it:
  *missing* (all of it), *on the way* (queued, grabbed, downloaded, waiting
  for the catalog), *needs attention* (the last grab failed, with the reason),
  *not yet aired*, and — while the catalog cannot say what the library holds of
  some titles — *can't be checked*, which lists those titles. Rows are grouped
  by series and season (movies in a group of their own), searchable by title
  or `S04E07`, filterable by kind and air date, and shown a hundred at a time.
  A series' heading and a movie's row lead to the title's page; **back** from
  it (its own link or the browser's button) returns the view with the tab,
  search, facets and sort it had, the rows it showed and its place (kept in the
  history entry; a link opens it fresh, a reload keeps it as the entry kept it,
  and the rows it showed are drawn at once, not grown to a page at a time).
  Each row says its **status** in words — missing, on the way, needs attention —
  and why: not searched yet, found a release, nothing found and when it is
  looked at again, search failed, seen in a source's newest releases — searched
  first once its wait is over, the release and when on hover —, no id a source
  accepts. An aired episode whose search has not opened yet says
  **searched from** (date and time) first in its details, where the server sent
  `searchedFrom`. One banner
  says how many titles' holdings are unknown and why, in words, with **show
  them** and **ask the catalog again**; the catalog's own sentence and the item
  id are under its **details**. The header says what is grabbed on its own:
  everything missing, the new things (with the days that make an episode
  new), or nothing, and how long after it airs or its air date — of a
  streamed episode dated to the day alone, after the hour most services of
  its country put one out. Admin actions: one action menu per row (**pick a release** — the
  target's typed search, a season pack among them — and **grab now**), **grab
  all** per group, and **grab N selected** for the rows ticked, sent as a
  title's page sends a grab (in calls of 200): more than one target asks for the
  same yes as the title's page, with the count, before anything is sent. A grab
  that sent everything and skipped nothing says one toast (*8 episodes queued*);
  otherwise the banner of a title's page (below): *queued*, *skipped* and *not
  sent*, then one fact for each reason a target was left out, with the term *in
  library*, *on the way*, *awaiting*, *not found* or *other*; a call that failed
  is that banner too, with what it said under its details. There is no second
  toast. After a grab the selection is what it was, less the targets that were
  sent: a grab of one row or one group takes none of the other ticked rows out.
- **library** — every tracked title, movies and series, as a worklist, at
  `#/library`; `#/series` opens it on its series tab. Tabs with their totals:
  *all*, *series*, *movies*. A search by title, year or TMDB id; facets
  **status**, **runs** (running, ended) and **request** (followed, not
  followed); a sort by title (the default), year, missing (the most first) or
  next air date. The tab, the search, the facets and the sort are in the
  address (`#/library?tab=series&status=missing&sort=missing`), so a filtered
  list can be linked and comes back on a reload. One fact per column:
  **title**, **year**, **kind**, **episodes**, **held**, **missing**, **on the
  way**, **upcoming**, **seasons missing** (their numbers: `2, 3`), **next air
  date** and **status**, one of *not monitored*, *not read*, *unknown*,
  *packaging*, *failed*, *missing*, *on the way*, *upcoming* and *complete* — the first
  that holds, as the server says it. Nothing in a cell — a zero, no year, no
  season missing, no next air date — is the table's empty mark, read as what
  it stands for. The title, and a press on its row, lead to the title's own
  page (below), whether or not it has a TMDB id; **back** — the page's own link
  and the browser's button — returns to the list as it was left: its tab,
  search, facets and sort are in the address, and the number of rows shown, how
  far it was scrolled and the row opened (brought into view) are in the history
  entry, which a link does not carry and a reload does; the rows come back in
  one step, as many as were shown. Where the opened title has left the list
  meanwhile, the list anchors on a neighbouring row instead: the history entry
  also keeps the rows next to the opened one (the one after, the one before and,
  where those are of the same title, the nearest of another title on each side),
  and the first of them still in the list is put where it was. On a narrow screen
  the status stays beside the title and the other columns move under it. The
  list is read in one call and shown a hundred rows at a time.

  **A tracked title's page** is at `#/library/<title id>`
  (`#/library/series%3A1022`); `#/discover/<kind>/<TMDB id>` of a title acquire
  tracks shows the same page, and a title discover shows that acquire does not
  track keeps discover's page as it was. One call reads it
  (`GET /api/titles/{id}`), and its address leads there from a library row, a
  series group's heading and a movie's row in **missing**, a request's title in
  **requests**, a download's title in **downloads** (where its grab is bound to
  a target) and a discover card of a tracked title. The page opens with
  discover's own head (backdrop, poster, tagline, overview) where TMDB has the
  title, a plain title where it has none, and then the **facts**, one name and
  one value each, in this order: **status**, **kind**, **year**, **runs**,
  **monitored**, **requested by** (admins only), **holdings asked** (a
  date, or *unknown*), **episodes**, **held**, **missing**, **on the way**,
  **upcoming**, **failed**, **next air date**. A zero is shown as `0`; a fact
  that has no value is the table's empty mark, read as what it stands for.
  A series then has a **seasons** table, the newest first and the specials
  last, one fact per column: **season** (the number), **name** (the metadata
  source's, left empty where it is only "Season N"), **aired**, **episodes**,
  **held**, **missing**, **on the way**, **upcoming**, **status**, one of *not
  monitored*, *not read*, *unknown*, *failed*, *missing*, *on the way*,
  *upcoming*, *complete*; a season none of whose targets is monitored is *not
  monitored*, one with some monitored reads by those. A season TMDB lists and
  acquire has not read is *not read*, with counts of `0` and nothing to open. A season opens to its
  **episodes** table: **no.**, **title**, **aired**, **status**, **progress**
  (the download's, in per cent), **last search** (a date), **result** (*found*,
  *nothing found*, *failed*) and **releases** (how many the search found); the
  status is one of *held*, *missing*, *on the way*, *failed*, *upcoming*,
  *not monitored* (and *unknown* for an aired, monitored episode whose title's
  holdings are unknown or that waits for approval). Seasons with something to
  look at (*unknown*, *failed*, *missing*, *on the way*, *upcoming*) are open
  when the page opens; the specials, seasons that are complete, seasons not
  monitored and seasons not read are closed. A movie shows its one target in the
  same table. An episode that counts as aired and whose search has not opened
  yet says **searched from** (date and time) first in its row's details, where
  the server sent `searchedFrom`; the console works none out. Free text is only
  in a row's **details**: the server's reason, the
  best release's name and, for an admin, the newest grabs of the target.
  Admin actions are the ones **missing** has: per row **pick a release** and
  **grab now**; **grab all missing** for a season (its menu) and for the title,
  and **grab N selected** for the rows ticked, each of more than one target
  confirmed with the count; and, new for a held episode or movie, **replace
  the file** (`POST /api/targets/{id}/pick` with `replace: true`). A grab of
  more than 200 targets is sent in calls of 200. A grab that sent everything and
  skipped nothing says one fact in a toast (*8 queued*); otherwise a banner,
  titled *grab partly queued* (*grab not queued* where nothing went), gives the
  counts *queued*, *skipped* and *not sent* (a zero shown as `0`), then one
  fact for each reason a target was left out whose count is above zero, in this
  order: *in library* (`inLibrary`), *on the way* (`onTheWay`), *awaiting*
  (`awaiting`), *not found* (`notFound`), and *other* for a reason the console
  does not know (the counts are summed over the calls; where some answers say
  why and others do not, the rest is *other*, so the reasons sum to *skipped*;
  an answer without `skippedBy` at all gives no such fact) and, in its details,
  what a failed call said.
  The banner stays until it is dismissed or the next grab starts. After a grab
  the page reads the title again and the selection is what it was, less the
  targets that were sent, so a repeat sends only those not sent. A target
  whose title is gone is *not found*. The head has no request badge: **request** is offered only
  where a request is possible (none exists, the account may ask and the library
  does not hold the title, and the title is not complete), and who asked is the
  **requested by** fact. Others see the same page with no actions and no
  requester. The page's tables never scroll sideways: below
  730 px of table the low columns (aired, episodes, held, upcoming; of the
  episodes aired, last search, releases) move under the row's number, below
  570 (episodes) and 480 (seasons) the medium ones too.
- **subtitles** — subtitles from OpenSubtitles.com in the configured
  languages, a worklist that opens on what needs you: tabs with counts (*needs attention*, *not
  found*, *waiting*, *on the way*, *with subtitles*), a language facet, rows grouped
  by series and season, **pick a version**, **preview**, **details** and
  **remove** per row, and **find German for N selected** (see
  [subtitles](#in-the-console)).

**find**:

- **search** — free-text search across the sources, scoped to some of them if
  wanted, with every release scored and grabbable. A source that did not answer
  is one fact: its name, as the server gives it, and the term of why — *backing
  off*, *limit reached*, *cannot run*, *key unreadable*, *timed out*,
  *login failed*, *rate limited*, *unreachable* or *failed* (a code the
  console does not know reads *failed*) —, in a group labelled *no answer*. The
  release picker draws the same facts, for a request's releases and for a
  target's typed search alike; a source that failed in one stage of the typed
  search and answered in a later one is not named. From a server that sends no reason the
  console draws one fact, *no answer from*, with the names joined.
- **discover** — TMDB search + request; in-library titles are marked. The
  search is in the view's address (`#/discover?q=…`). A card opens the
  title's own page — the whole card is its link; its **request** button
  requests without opening it — at `#/discover/movie/<tmdb id>` or
  `#/discover/tv/<tmdb id>`, carrying the search it came from; discover stays
  current in the navigation, and **back** returns to the results as they were
  (their search, their place; the last search's results are kept while the
  console is open, so TMDB is not asked again). The page shows, from TMDB, the
  backdrop dimmed across the top with the poster over it (above the title in
  a narrow column), the title and year, the facts, one name and one value
  each — a movie's **runtime**; a series' **first aired** and **last aired**
  (each a day), **seasons**, **episodes** and **episode length** —, **genres**,
  **rating** and **status**, and the certification of the language's country as
  a badge, the tagline and overview, the
  seasons, the cast (ten, a row that scrolls sideways), the titles TMDB
  recommends with it and the ones it finds alike (**recommended** and
  **similar**, twenty each at the most, rows that scroll sideways too; a row
  with none is left out), who directed or created it, and a trailer that
  opens YouTube in a new tab. A recommended or similar title opens its own
  page, carrying the same search, and that page's **back** goes to the page
  it was opened from, saying its name — page by page back to the results,
  where **back** says the search (or discover). Each page records where it
  was opened from in its entry of the browser's history, so the browser's
  back and forward, and a reload, keep it; a page opened from a link or in a
  new tab goes back to the results. A page opened from another starts at its
  top; one gone back to comes back where it was left, once its details are
  read again. **in acquire**
  says, from acquire's own records, what it holds or wants of the title: one
  status, the library's own, told by the server (`acquire.status` of the
  answer, from the one rule the library list uses, `LibraryStatus`: the first
  that holds of *not monitored*, *not read* (no targets), *unknown* (the
  holdings are not known, an aired, monitored episode was added since they
  were read, or the title is held for an admin's approval), *packaging* (a
  movie held that the library does not play yet), *failed*, *missing*, *on the
  way*, *upcoming*; else *complete*, so a title reads the same in the list
  and here; the console works nothing out, and an answer without a status
  shows the empty mark); and, for a title it does not track, *in library* where the
  library holds one of the name (the word of the request button), else *not
  tracked*; or *can't be read*. Beside it stand the facts, a name and a value
  each: of a series how many of its episodes are **held**, **on the way**,
  **missing** (as the missing view says it), **upcoming** and **failed**, a
  zero shown as `0` (its **episodes** stand in the head's facts); the **next
  episode** and its **next air date** (the day it airs), then **searched from**
  (date and time) where the server sent `next.searchedFrom`; of a movie not out, its **home
  release** (a day, or *no date*); and, where the status is *unknown*, its
  causes: **holdings asked** (*unknown*) while the catalog has not said what
  the library holds, and **approval** (*awaiting*) for a title held for an
  admin's approval. A fact the status says is not said again (no fact says
  *not monitored*). Nothing is a sentence: a fact the records cannot prove is
  left out. When acquire's
  own records cannot be read the box says *can't be read*, and the server's
  text stands under **details** as the fact **reason**; the server's own text
  about the request (its note, or its reason where it failed) stands under
  **details** too, next to the button that opens the requests. The **seasons**
  of a series are one table, a row a season (the specials say *specials*):
  **season**, **name** (only where a season has a name of its own; the column
  is left out when none has), **aired** (the year) and **episodes**; for a title
  acquire tracks also **held**, **on the way**, **missing**, **upcoming** and
  **failed** (right-aligned counts, a zero shown as `0`), the **status** — the
  server's, the same rule told of the season (`status` of the season: *not
  monitored* for a season none of whose targets is monitored, *not read* for a
  season acquire has no episodes of), *not tracked* for the specials, which
  carry none — and, in a
  row whose episodes are not all held, the **progress** bar. For a title
  acquire does not track the counts, the status and the bar are left out.
  Specials are listed only once some of them aired, and only as TMDB's:
  acquire does not track them. The table has no poster
  per season; on a narrow screen its lower columns move under the row. The request action is the card's — the same
  call, the user role or an admin, and *in library* for a title the catalog
  holds —, and once a request exists its status (the requests list's) stands
  once on the page, in the button's place, with the facts **requested** (a day
  and time) and, for an admin, **requested by** and **via** ([who
  asked](#who-asked-for-a-request)). TMDB is asked once per title in six
  hours, whoever opens it, its recommended and similar titles in the same
  call; acquire's state is read on every visit. TMDB's notice stands under
  the results and on every page.

**setup**, for admins:

- **search sources** — add, edit, test, enable and remove newznab/torznab
  sources, and sources from a site definition (pasted or picked as a `.yml`
  file, their settings drawn from it); their caps, today's usage against their
  limits, and their health — of a site definition also whether it cannot run
  here, and why, or why its login failed.
- **clients** — the download clients: add, edit, test, enable and remove, with
  the gateway's live state and whether it runs the stored revision. The ones
  the addon runs itself carry a **managed** badge and can only be tested.
- **settings** — four sections, each a label and a control (on or off, or one
  of two values), a hint of a few words, and one sentence that leads to the
  part of this page that explains it. The rule that turns a request down is
  one form: a name, whether it is active, whether it applies to named people
  or every user, the kinds it covers, requests per person in 7 days, the most
  seasons, the largest release in GB and the highest quality; a value over a
  limit is said once. The sections:
  search and grab (protocol preference, free-space floor,
  downloads at once, and what is grabbed on its own: **new episodes and
  requests**, with the days that make an episode new and the wait after the
  air date, **everything missing**, **exact air times** — TVmaze's schedule,
  or off, with how far its air times are of the series that run — and the
  wait after a broadcast ends or an episode streams — see [what is grabbed on
  its own](#what-is-grabbed-on-its-own); switching grabbing on its own on
  while a series that runs has no air times yet asks to confirm it),
  requests (whether a request from
  someone who is not an admin is approved at once), subtitles (their
  languages and source, the day's downloads, whether they are downloaded on
  their own and whether a machine translation may be taken) and the quality
  profile.

On **requests** and **search**, admins see what setup still needs, with a link
to the view that fixes it. The notice is a status (`setup incomplete` or `setup
degraded`) and one fact per open part, in the order the checklist lists them:
the part's name and its own state (never the whole status's), `missing` for a part that is not set up and
`degraded` for one that works in part. Parts are never joined into one value;
the checklist's own text for each part is under details.

To look at the console on made-up data — for design work and screenshots —
`npm run harness` in `web/` serves two pages at `http://127.0.0.1:5199/`.
Neither is part of the console's build.

`/shell.html` is the whole console in a page that stands in for the portal
shell's: a top bar that sticks, a padded column of 1200 pixels at the most
and a plain section around the console, none of them with a height. Every
view opens on invented data, answered where the console fetches it. A grab
and a find are queued in that data and saved settings answer what was sent;
any other write is accepted and changes nothing, and the live stream stays
silent. A view opens by its address (`/shell.html#/missing`); the library
on 2,500 invented titles of every status (`#/library`, with its tab, facets
and sort in the address; `?library=statuses` three series and three movies
of each status, `empty` none, `error` a failed read); discover's
results by their search (`#/discover?q=quiet`), each card opening an invented
title's page — `#/discover/movie/1020` a movie, `#/discover/tv/1022` a series
acquire follows, handed over for someone by an admin script (its tracked
page too, `#/library/series%3A1022`; `series%3A2001` a complete series,
`series%3A2002` one with specials and a season not read, `movie%3A2003` a movie,
`series%3Alocal-7` a title without a TMDB id, `series%3A2005` a season of 100
episodes; `?tracked=off` shows a discover page as it was before the tracked
page),
`#/discover/tv/1021` one the library holds, `404` and `502` for the errors —,
with pictures drawn in the page; each page recommends the search's other
titles of its kind and finds the others alike, opening their pages. The
invented requests name who asked for them, some handed over from another
request app. `?admin=0` is someone who is
not an admin; `?config=slow` hands the console its role two seconds late and
`?config=fail` never; `?subtitles=off` (or `calm`, `unset`, `error`) gives
the subtitles view another of the libraries below; `?host=height` and
`?host=area` are a shell that gives the console a height of its own, or
everything under its top bar.

`/` is one view alone, as wide as it is beside the list of views: the missing
view on an invented backlog of 2,500 rows across 120 series
(`?scenario=backlog`, `empty`, `unknown` or `error`; `&admin=0` for a
non-admin), and the subtitles view with `?view=subtitles` on an invented
library of 48 series and 60 movies in three languages (`&scenario=library`,
`calm` — nothing needs attention —, `off` — no account —, `unset` — the
library's rows, and no API key — or `error`;
`&tab=notfound&language=de&q=harbour` to open on a tab, a language and a
search; `&picker=1` to open **pick a version** on the first row), and the
settings view with `?view=settings` on the same library; `&zh=hans` makes the
languages English, German and Chinese (Simplified).

The **release picker** (`releases`) runs the same search auto-grab uses but
shows the ranked candidates — protocol, source, size, seeders and *why* each was
ranked where it was — so an admin can override the automatic choice.

A web release whose name says Dolby Vision (`DV`, `DoVi`) and names no HDR10
base layer beside it (`HDR`, `HDR10`, `HDR10+`) ranks 300 lower, with the
reason "Dolby Vision without HDR10 (may not convert)": such a file is most
often Dolby Vision profile 5, which plays only on a Dolby Vision display and
which the platform's transcoder refuses to convert without a tone-mapping
encode, so it would never play. It is demoted, never rejected — a name says
too little, and where nothing else is found it is still taken — and Blu-ray
and remux sources are left alone (a UHD Blu-ray's Dolby Vision is profile 7,
with its HDR10 base). The quality profile's `allowDolbyVisionOnly: true` ranks
such releases like any other.
- **Live progress** — each downloading request shows a progress bar with speed,
  ETA and the client's own state; a **downloads** table lists every job with
  per-client health chips and pause/resume/cancel.
- **Live updates** — the console reads `/api/events` with fetch-streaming, applying
  `download` rows in place and refetching on a `changed` ping (30s fallback poll).

### The quality profile

The profile decides which release wins when a title has several: the releases
found for a target are ranked by its title's profile, and the ones it rejects are
left out. The settings view edits it as one form:

- **prefer protocol** — which kind of source wins when both are available: usenet
  first, torrent first, or no preference;
- **resolutions** — the first listed wins; one that is not ticked is never
  preferred;
- **preferred codecs** — a comma list (`x265, hevc`);
- **reject terms** — a release with one of these in its name is never grabbed;
- **min size** and **max size** (MB) — a release smaller than the first is
  treated as junk, one larger than the second is kept out;
- **min seeders** — torrents only;
- **prefer HDR and Dolby Vision** — ranks releases that name them higher.

## In the apps

acquire adds to the apps people watch in — chino on the web, the phones and
the TV — through the platform's [chapter 19](https://github.com/zaentrum/zaentrum/blob/main/spec/chino/addons.md):
a descriptor of version 2 at `/.well-known/zaentrum-capability-v2.json`, the
descriptor of version 1 with an `extends.chino` section of schema 1. It is
data: each contribution names a slot, the read at acquire behind it and how
an app draws the answer. portal-api holds it to schema 1's rules at install,
an admin approves what it adds, and portal-api makes every read and the
action for the person who asks. The descriptor of version 1 stays at its own
path, as it was, for a platform that knows no other; both declare the same
commands, checks and console.

| Key | Slot | Template | Read | What it shows |
|---|---|---|---|---|
| `find` | `search.group` | `cards` | `GET /api/apps/find?q=` | **not in the library**: the titles TMDB finds for the words typed, from the second character, each with its state; what the library holds is left out |
| `this-title` | `title.section` | `facts` | `GET /api/apps/library/{kind}/{tmdb}` | **this title**, on a library title's page, only while there is a request for the title: the request's facts (status, episodes, held, time left, reason, asked by); a title nobody asked for has no section |
| `similar` | `title.section` | `cards` | the same read | **similar, not in the library**: what TMDB recommends with the title, and finds alike |
| `discover` | `page`, icon `globe` | `rows` | `GET /api/apps/discover/trending` · `/new` · `/soon` | **discover**: trending this week, new releases (movies in cinemas now) and coming soon (movies out from today on) |
| `requests` | `page`, icon `list-video` | `list` | `GET /api/apps/requests` | **requests**, in the avatar's menu: the person's own requests, newest first, each with its state and when they asked; an admin's are everyone's, with who asked |
| `title` | `detail` | `detail` | `GET /api/apps/titles/{kind}/{tmdb}` | one title: its facts (kind, year, length, genres), what TMDB says of it, its state, its progress, the titles alike, and the actions **request** and **withdraw** |

The action **request** is `POST /api/apps/requests` `{"kind": "movie" or
"series", "tmdb": …}`: it asks for the title for the person, as the console's
request does — what it is called is TMDB's, never the call's —, and the app
says *Requested* (a toast with no title in it; the toast of **withdraw** is
*Withdrawn*; a page of discover with nothing to show declares no line, so
the apps show their own *nothing here yet*). It is offered for a title the library does not
hold that the person did not ask for yet, and not for one an admin declined;
an admin is offered it on a request awaiting approval, or declined, and
asking approves it. Asking for a title someone asked for already makes the
person one more of its askers — an admin who approves a request by asking for
it too: they are told when it is ready, and named among who asked. A title
the library holds, or one declined, is refused `409`, which the app shows as
the addon's refusal. A request acquire's database does not keep is a `500`
that says so.

**Withdraw.** A person who asked for a title not in the library is offered
**withdraw** on its page, asked first: the apps' dialog is titled and confirmed with *withdraw*, and
its line is *request: *, then the title (*request: Wing It!*); the
console takes it as
`POST /api/wanted/{id}/withdraw`, for the caller's own ask. It takes back
that person's ask alone: they are no longer among its askers, their requests
page no longer lists it, and they are not told when it is ready. The request
stays while anyone else still asks for it, and an admin sees who still does;
once nobody does and nothing was grabbed for it — no grab of its own, no
grab of its title since it was made, not fulfilled, and not declined — it
ends, as an admin's removal ends it, and its follow with it. A declined
request stays declined when its last asker leaves it: asking again is no
way past an admin's word. One who did not ask is
refused `409`, a title nobody asks for `404`. The log says that an ask was
taken back, never by whom.

A request from the apps by anyone but an admin **awaits an admin's
approval**, whatever `requests.autoApprove` says; an admin's is approved at
once, as in the console. `ACQUIRE_USER_ROLE` and `ACQUIRE_ADMIN_ROLE`
(`oidc.userRole`, `oidc.adminRole`) are the console's alone: a call from the
apps carries portal-api's pass, not the person's token, so acquire can't see
the person's realm roles. The pass says `admin` for a person who holds the
platform's admin role and `user` for anyone else portal-api lets see the
contributions; where the console's roles are narrower than the platform's,
the apps don't follow them, so their requests wait for an admin.

**Held series.** A series the library holds any episode of reads as *in
library*: search and the titles alike leave it out, its page offers no
**request**, and asking for it is refused `409`. The next season of a series
the library partly holds can't be asked for in the apps yet; the console
asks for it.

A title reads in one of seven **states**, one word each, the same on a
card's badge, in a page's and a row's status and in the fact *status*
(12 characters at the most, as the console says them):

| State | Word | Badge | Status |
|---|---|---|---|
| waiting for an admin's approval | *requested* | blue | neutral |
| approved, nothing found yet | *searching* | blue | information |
| its movie grabbed, downloading, or a series with episodes on the way | *on the way* | blue | information |
| downloaded and handed to the library, not yet playable | *preparing* | blue | information |
| held | *in library* | green | success |
| its movie's download failed | *failed* | amber | error |
| declined | *declined* | amber | warning |

**A title's facts.** The section of a library title is the request there is
for it, and only while there is one: no request, no section. The apps draw
a section's facts as a name over a value, in this order (six, as many as a
place takes, 19.3.5), each left out where it has no value or the state is
not one it belongs to:

| Fact | Value | When |
|---|---|---|
| *status* | one word of the state list: *requested*, *searching*, *on the way*, *preparing*, *in library*, *failed*, *declined* | always |
| *episodes* | the episodes of a series asked for (*8*) | a series, while *searching*, *on the way* or *preparing*; a movie has none |
| *held* | how many of them the library holds (*3*) | the same |
| *time left* | *4 min*, *2 h*, *3 days* | *on the way*, where every download reports one and runs |
| *reason* | *retrying* or *not retried* | *failed*, where acquire knows |
| *asked by* | the names, as many as fit (*Ada Example, Vic Example*) | every state, for an admin alone |

The page of a title the library does not hold draws its facts as bare
values in one line, names hidden, so it gives the four that explain
themselves: *kind* (*movie* or *series*), *year*, *length* (*104 min*,
*3 seasons*) and *genres*. Its status is the chip under the title, and how
far it is the progress under that. The apps draw what a library title is
themselves, so the section says none of it.

The answers carry more, which the declaration does not show:
`downloaded` (*62 %*), `amount` (*1.4 of 2.2 GB*), `speed` (*12 MB/s*),
`lastReport` (the time of a report older than two minutes, which gives no
speed and no time left) and `more` (how many more asked, for an admin
alone) as fields of a title's own answer, `askedAt` and `approvedBy` (the
rule's name, or *a rule*). The progress's `lastReport` and the requests
row's `more` are declared, below. A fact without a
value is left out; a count of 0 is a value and reads *0*. Where the page
draws a progress, the facts that repeat its numbers (episodes, held,
downloaded, amount, speed, time left, last report) are left out. The reason
is one of two words, and where acquire does not know whether a failed
request is tried again (a series, a movie with no target) it has none; the
progress's words after a failed request are the same two. No value holds a
middle dot: one in a name, a rule's name or a genre reads as a dash. What a
client does not report is left out, never worked out: the client for
torrents reports the size, the speed and the time left; the client for
usenet the size and the speed, and the gateway works the time left out from
what remains while the speed is above nothing; the client for direct links
the size and the speed, no time left; one adapter reports nothing yet.

**A requests row** says the title, its line (*2010 · movie*), its state, when
it was asked for and, for an admin alone, a note of who asked: the names
alone (*Ada Example, Vic Example*), within 80 characters, and no count in it.
How many more asked is the row's own field `more` (a number, 0 where nobody
else asked; for an admin alone); where nobody is named the note is left out
and `more` is the count. The declaration names it (`more` on the row): a
portal that knows the path passes it on with an admin's row, and an answer
to anyone else holds no `more`, so there is nothing to pass on. A person who asked for nothing reads
the app's own *nothing here yet*: the page declares no line of its own.

**A progress** (19.C21). A request on its way, or failed, also gives its
numbers, which the apps draw as a progress bar with a value line they write
themselves: on its row of the requests page and under its page's status
(`progress` on the list's row and on the page, each value a path into the
answer's `progress`: `{step, share?, done?, total?, episodes?, of?, failed?,
speed?, left?, words?, lastReport?}`). Only what acquire knows is given, every other number left
out, never guessed: of a movie the bytes done and in all and the share done
where every download reports its size, the bytes a second, and the seconds
left where every download runs and reports them — none while one still sits
in a queue —; of a series the episodes the library holds of those asked for,
never more than those, and the share they make, and the speed and time
left of its downloads under way. The step is `coming` (the bar's state
*active*); `waiting` where the download sits in a client's queue, stalls, or
its reports stopped, with acquire's words why and no speed or time left; and
`failed` with the words acquire has for it. A request preparing, held,
waiting for approval or declined gives none, nor one of which nothing is
reported yet. The words after the numbers are one term of a fixed list:
*queued*, *stalled*, *no report*, *retrying*, *not retried* and *some
failed*. A count and a time stand in fields of their own: `failed` (of a
series whose episodes acquire has read, how many of them failed, 0 where
none; left out for a movie and for a series whose episodes were never read)
and `lastReport` (the time of the client's last report, with *no report*).
The declaration names both on every progress it declares (`progress.failed`
and `progress.lastReport`, on the requests' row and on a title's page), and
the row's `more` (above). A portal that has a place for them
(zaentrum-portal#73) passes them on to the apps; an older portal ignores the
three paths as fields it doesn't know and installs acquire as before. The
portal passes `failed` and `lastReport` on only beside a progress that says
something else (a share, a size, episodes, a speed, a time left or words),
and acquire gives one only for a request on its way or failed, so:

| A request | `failed` | `lastReport` |
|---|---|---|
| a series on the way, some episodes failed | passed on, beside the episodes and the words *some failed* | only while a client's report is older than two minutes, beside *no report* |
| a series on the way, none failed | `0`, beside the episodes, the share or the downloads' numbers; none where the progress says nothing | as above |
| a series with nothing on the way (reads *searching*) | none: it has no progress | none |
| a movie on the way | none: a movie has no count | while a report is older than two minutes, beside *no report* |
| a movie that failed | none | none: its progress is the words *retrying* or *not retried* alone |
| preparing, in library, waiting for approval, declined | none: no progress | none |
| a series whose episodes were never read | none: left out, not 0 | as for a movie |

A card or a row of a title the library
holds opens the app's own title page, by the catalog's id of it; any other
opens acquire's page of the title. acquire knows the catalog's ids from its
list of what the library holds (`katalog-api` holdings, read at the start and
every ten minutes, and kept up to date by the catalog's events), and from the
titles it tracks.

**Who it is for.** Only portal-api calls these routes, for one person, with
the **pass** it signs for the call (19.C5): an ES256 token whose `aud` is
`acquire`, checked against the keys portal-api publishes at
`/api/portal/pass/keys` (`PORTAL_API_URL`) and, where `ACQUIRE_PLATFORM_URL`
is set, whose `iss` is the platform's. The chart derives that address as the
operator derives the one it gives portal-api: `https` where the issuer is
`https` or the platform's OpenShift Routes terminate TLS
(`routing.provisionRoutes`, [deploying](./deploying.md#identity)), else
`http`; `platformUrl` sets it where that is wrong. A pass names the person's
subject,
their role, `user` or `admin`, and what they are limited to
([kept for the notices](#a-person-limited-to-some-libraries)); acquire takes nothing else on these routes —
not a person's token, which the console's routes take — and refuses anything
else `401`, with one fixed sentence. Who asked for a request, by name, goes
to an admin alone, as in the console: a pass names nobody, so the name is the
one acquire last saw that person's token carry, and otherwise a count (*1
person*, *3 people*).

**Words.** What a title is called in the apps, and in the "ready" notice,
is TMDB's name of it — never the words a request was made with, which are
its writer's, while the apps show the title to everyone who asked and to the
admins. A request that names a TMDB id keeps TMDB's name, year and poster of
the title, read as it is made, from the console too (five seconds at the
most); asking again for a request that follows its title answers it as it
is kept, without reading TMDB. Only where TMDB can't say then — off, failing, slower, not knowing
the id, or naming it with nothing to show — are the caller's words kept,
as theirs (`title_source`). Such a request is called by TMDB's name once
TMDB gives one (read through acquire's cache of TMDB's details, three
seconds at the most on the requests page); until then its row shows the
words to their writer alone, and anyone else — one who asked after, an
admin — reads *A title you asked for* or *A title someone asked for*, with
no year and no poster. A request from before acquire kept where its words
came from shows them to its writer (`requested_by`) and to the admins.

The console follows the same rule: its list of requests (`GET /api/wanted`)
and what asking again answers (`POST /api/wanted`) show such a request's
words, year and poster to its writer and to the admins; anyone else reads
TMDB's name of the title once TMDB gives one (three seconds at the most),
else *A title you asked for* or *A title someone asked for*, with no year
and no poster. A title such a request makes acquire track is called *A
title someone asked for* until TMDB is read for it, so the series, missing
and calendar views never show the words either; a title made so before is
renamed at start, by TMDB's name where TMDB names it and by those words
otherwise (TMDB failing leaves it for the next hour). A client job grabbed
for a request is named by the release, else by TMDB's name, else by the
request's id; a download named by a person's words, as a job grabbed before
was, reads *A title someone asked for* in the event stream, and in
`GET /api/downloads` to anyone but its writer and the admins. A movie such a
request fetches goes to the catalog with the release's own name and year as
the hint for the title's — read from the name of the file it brought, the
file's name itself where that names no title —, never the words the request
was made with, which the library item would carry until the catalog finds
the title's real name; a request that keeps TMDB's name gives TMDB's.

Every text an answer or a notice gives is plain text: whitespace run
together, control characters and the bidirectional formatting characters
left out, and cut with "…" to the field's limit in schema 1 — a card's or a
row's title 80 characters, a line 40, a fact 80, on a title's page the title
120, a fact 40 and the text 600, a notice's title 80. A search looks for its
first 200 characters.

**Pictures.** The answers name posters as paths under `/api/apps/pictures/`;
portal-api seals each and fetches it with a pass. acquire reads the poster
from TMDB at a discovery hit's size, by its file name alone, and passes it on
only as a JPEG, PNG or WebP of 2 MiB at the most, kept a day.

**Error bodies.** Where the data source is meant, an answer under
`/api/apps/` says one of five fixed terms and never names it: *data source did
not answer* (`502`), *data source is off* (`503`), *data source does not know
the title* and *data source gives the title no name* (`404`), and *not a title*
(`400`, for an id or a body that names no title). The status says the rest;
what the source answered is logged, never answered. The console's own
answers are as they were.

**The "ready" notice.** When the catalog packages what a request asks for —
a movie, or a series' first episode —, acquire tells each person who asked
for it, once: a notice from acquire's service account to
`POST /api/portal/notices` (19.C6), *{title} is ready* with *It is in the
library now.* (of a series, *Its episodes are coming into the library
now.*). It names the library
title (`itemId`) where the catalog's id of it is known — always for a movie —,
and otherwise opens acquire's page of the title (`open`: `title` with its kind
and TMDB id); a series waits up to fifteen minutes for its id. A declined
request tells nobody, and neither does one an admin handed over on someone's
behalf. What a notice may name follows what is kept of the person's limit
([a person limited to some libraries](#a-person-limited-to-some-libraries)):
of a person whose limit is not known, it names no title and opens nothing. The
notices are queued in `request_notices` a minute after the event
and posted from there. A notice is called by the name its request kept from
TMDB; of a request that kept its writer's words, by TMDB's name read as it is
posted. Where TMDB has none (off, not knowing the id, a name with nothing to
show), the writer is told with their words and anyone else with *A title you
asked for*. Where TMDB fails or is slow, the notice waits for it — no try
counted — for seven days after it was made at the most, and is posted so
then. A pass reads TMDB once for a title (three seconds at the most): where
that read fails, the title's other notices in the pass wait without reading
it again.

Posting is at least once: a post whose answer is lost on the way (acquire
stopped, the call timed out) is posted again. A replica claims a batch for
five minutes under a claim of its own, holds each notice again just before it
posts it, and records what became of it only while its claim still holds the
notice: a replica whose lease ran out, and another claimed the batch since,
posts and records nothing. A notice is made, and its age read, by the clock of the replica that
makes it, never the database's. The leases are read on each replica's clock, so
one replica at a time posts a notice while their clocks agree within the
lease. portal-api's `429` is tried again when its `Retry-After` says, an hour
at the most (a wait that is no whole number of seconds is none), and is no
try; any other failure is tried up to eight times with a growing pause and
given up on then; a refusal (`400`, `409`) is logged with portal-api's reason
and not tried again — but a `400` for a notice that opens acquire's page
(`open`) is what a portal-api from before 19.C6 answers: the notice is posted
once more naming nothing to open, and the log says so once.

The notices are posted with a client of their own where
`ACQUIRE_NOTICE_CLIENT_ID` is set — one that holds the platform's
`zaentrum-addon` realm role and nothing else —, else with the service
account, which then needs that role; either must name acquire
([deploying](./deploying.md#identity)). Until they do, portal-api refuses
acquire's token (`401`, `403`), or the token endpoint the client: no try of a
notice is used up, and it waits as long as it is old — a minute at the
least, an hour at the most — and is posted once the realm is fixed. What
waits for TMDB or for the realm, and what portal-api keeps asking to wait,
is given up on seven days after it was made, and the log says so.

## Storage

acquire owns a small Postgres schema (applied on boot, idempotent):

**`wanted_items`** — `id`, `tmdb_id`, `media_type` (`movie`/`series`), `title`,
`year`, `poster_url`, `requested_by` (Keycloak sub), `requested_at`, `status`,
`detail` (last status message), `item_id` (catalog id once created), `updated_at`,
and `title_id`, the title the request follows (`''` for one that follows none) —
one per TMDB id and kind of title (`wanted_follow_uq`); `requested_by_name` and
`requested_via`, who asked for it by name and where one an admin handed over
came from (NULL for none, [who asked](#who-asked-for-a-request)); and
`askers_kept`, true for a request whose askers are kept in `wanted_askers`;
and `title_source`, where its `title`, `year` and `poster_url` came from:
`tmdb`, TMDB's as the request was made, `writer`, the words it was made with
where TMDB couldn't say, `''` for a request from before
([in the apps](#in-the-apps)); and, of a request a rule approved
([approved by a rule](#approved-by-a-rule)), `rule_name` and the limits it
approved it under (`rule_max_seasons`, `rule_max_size_mb`,
`rule_max_resolution`; `0` and `''` for none), and `wait_reason`, why a
request awaiting approval waits where a rule could not approve it.

**`rule_approvals`** — every approval a rule made: `wanted_id`, `sub` (whom
it was made for), `rule_id`, `rule_name` and `at`; what a rule's weekly limit
counts. No foreign key: a request taken back, declined or removed still
counts.

**`wanted_askers`** — everyone who asked for a request: `wanted_id`, `sub`,
`name` (NULL for none) and `asked_at`; PK `(wanted_id, sub)`.

**`request_notices`** — the "ready" notices ([in the apps](#in-the-apps)):
one per request and person who asked, with the title it names (`kind`,
`tmdb_id`, the request's `title` and `title_source` as the notice was made,
the catalog's `item` where known), `created_at`, `next_try_at`, `tries`, the
`claim` of the replica that holds it, and `posted_at`, or `gave_up_at` and
`error`; PK `(wanted_id, sub)`.

**`grabs`** — `wanted_id` (FK, cascade), `adapter` (the client id),
`client_job_id`, `source` (the link with its credentials removed), plus the
release that won (`release_title`, `indexer`, `indexer_id`, `release_guid`,
`protocol`, `size_bytes`, `seeders`, `reason`) and the full link sealed in
`source_ct`; PK `(wanted_id, adapter, client_job_id)`. Terminal events
normally map back via the `wanted_item_id` the gateway echoes; this table and
`target_grabs` are the fallback when a restarted gateway no longer knows it —
the newest grab handed to the client job is the one.

**`indexers`** and **`indexer_usage`** — the search sources (API key sealed,
cached caps, health; of a source from a site definition its kind, the
definition, its settings and its secret settings each sealed) and what each
spent per UTC day. **`rss_cursors`** — what
was looked at of each source's newest releases, per feed (`tv`, `movie`,
`search`): the releases looked at, by an id of each, with when acquire first
saw each, by its own clock (the last thousand it saw), when the feed was read
and what that read did.

**`imports`** — the finished downloads acquire copies into the arrivals and then
releases in their clients — every target grab's download, copied or not: the
files as the client reported them, the state (`pending`, `imported`, `done`,
`failed`), attempts, the last detail, the copy handed over and when to look
again. A target grab's download waiting for the catalog stays `pending`; one
the library did not get all of is `failed`, kept in its client. A finished
import gives way to a new download's on the same job id; one still running is
not replaced.

**`download_clients`** — the download clients (secret sealed), with a generation
from one sequence that is the revision pushed to the gateway, and whether the
deployment manages the client (`managed`).

**`acquire_settings`** and **`settings_audit`** — the search and grab policy,
how requests are taken (`requests`), the subtitle settings, what is kept of a
person's limit (`limit:<subject>`), and who changed
which configuration when (never the values).

**`titles`**, **`seasons`**, **`title_aliases`** and **`acquisition_targets`**
— the WANT model: what acquire tracks, by TMDB id with the TVDB and IMDb ids
searches need, and one target per episode or movie with its state and detail,
its last search (`search_outcome`, `search_detail`, `last_search_at`, and
`search_backoff_until` as its next due time), the grab that covers it
(`grab_id`) and the one it is reserved for while that grab's release is handed
over (`reserved_by`), how often its release failed it and when it is wanted
again (`grab_failures`, `retry_at`), when acquire last handed a file for it
over that the catalog took (`handed_over_at`), a grab asked for in the console
(`grab_requested_at`), and what the library holds of it (`held_item_id`,
`held_via` for an episode held through another's file, `held_playable`, the
release and its score), when a follow or a read of TMDB added it
(`added_at`, NULL for the import's), TMDB's name of the episode
(`episode_title`), and of a requested movie whether it waits for a release
date (`release_pending`) and what its window is (`release_kind`: `digital`,
`physical`, `tv`, `theatrical`), whether the library held it once
(`ever_held`), TMDB's id of the episode (`tmdb_episode_id`) and when a read of
TMDB first did not list it (`tmdb_gone_at`), the moment it airs as the
schedule source says it (`air_stamp`, `air_stamp_estimated` when estimated
from the usual hour of the series' broadcasts) and how long it runs
(`air_runtime`), the source's episode taken for it (`schedule_episode_id`),
its date at the source when more than a day after TMDB's (`schedule_day`),
why no automatic grab takes it until TMDB and the source agree
(`schedule_hold`), where a requested movie's release to
watch at home comes out (`release_country`), whether its monitoring is a
follow's (`follow_monitored`, also of `seasons`), and the number the catalog
knows a file held at a new number by (`held_as`). A title's `holdings_at` is when
its holdings were last learned — as of when the catalog was asked —, NULL
while they are unknown, with `holdings_error` saying why; `followed_at` when a
request first followed it and `unfollowed_at` when its last request went
(`origin` `request` for one a request created), `pre_monitored` and
`pre_monitor_new` what its monitoring was before the follow, `tmdb_status`
TMDB's word on it, `origin_country` the countries it comes from, `genres` and
`tmdb_type` TMDB's genres and kind of show of a series, `tmdb_seasons` how
many seasons TMDB lists of it, `inventory_at` and `inventory_error` when TMDB
was last read for it and why that failed (with `inventory_code` and
`inventory_data`: the cause as a code and its values), `inventory_retry_at`
when one TMDB did not know is read again, and `schedule_id`, `schedule_at` and
`schedule_error` its show id at the schedule source, when its air times were
read and why that failed (with `schedule_code` and `schedule_data`), `schedule_kind` whether it is broadcast or streamed,
`schedule_country` the country of its network or service,
`schedule_version` the version of the rules its air times were read by and
`schedule_down` whether TVmaze's last answer for it was none. A request's `approval` (`awaiting`, `approved`, `declined`),
`decided_by` and `decided_at` are an admin's word on it.

**`target_grabs`** — one row per release handed over for targets: the title,
the targets it was bound to, the client job, its state (`pending`, `grabbed`,
`downloaded`, `imported`, `failed`) and detail, what it covers, where it came
from (`via`: sweep, rss, missing, pick, search, request, replace) and the release that won, with its
link redacted (`source`) and the full one sealed (`source_ct`), and of a grab
that replaces a held title's file the item whose file it replaces
(`replaces_item_id`).
**`grab_targets`** records each target's file of a finished grab: the path
handed over, the episode run it covers, the item the catalog answered, and
what became of it (`imported`, `held` by an item of the library's own,
`waiting`, `missing`, `failed`) — of a replacement, its copy in the replace
folder while it waits for the catalog, then the file the catalog took.

**`subtitle_titles`**, **`subtitle_wants`** and **`subtitle_downloads`** —
[subtitles](#subtitles): each catalog item acquire looks subtitles for (the
item whose file it is), with the identities and release name it is searched
by, its priority (a new arrival, asked for, the library), when it was
packaged, and what the catalog last said of it (the version a subtitle is
attached to, or why there is none, and its original's fingerprint); one want
per title and language, its state (`has`, `wanted`, `found`, `notfound`,
`failed`), its line, its best match while it waits, when it is searched
again, the subtitle acquire added (its catalog id, the file and release it
was made of, how it fits, the first cues) and the files you removed; and
every download asked of OpenSubtitles.com, which the daily limit is counted
from. The settings the console edits are `acquire_settings`'
`subtitles`.

**`downloads`** — one row per client job (`adapter` + `client_job_id`): state,
the client's native state, bytes, speed, ETA, seeders/health, timestamps. This is
a *projection* of the clients' state, so `wanted_id` is a soft reference — a
download whose request was deleted simply loses the link. Terminal rows keep the
telemetry the progress stream accumulated, and are never resurrected by a late
progress message. An event that names another grab than an ended row's is a
new download the client gave that job id: it replaces the row.

## Configuration

| Env | Default | Purpose |
|---|---|---|
| `ADDR` | `:8080` | listen address |
| `OIDC_ISSUER` | — | realm issuer (blank ⇒ auth disabled, dev only) |
| `ACQUIRE_ADMIN_ROLE` | `zaentrum-admin` | admin role, in the console |
| `ACQUIRE_USER_ROLE` | `zaentrum-user` | request role, in the console |
| `ACQUIRE_PLATFORM_URL` | unset | the platform's address, scheme and host (`https://zaentrum.example.org`; a bare host means https): a browser that asks acquire for a page is sent to `/portal/app/acquire` there; unset sends it to `/portal/` on the host it asked. Set, a pass of the apps must name it as its issuer |
| `PG_URL` (`DATABASE_URL`) | — | Postgres URL |
| `DOWNLOAD_GATEWAY_URL` | — | the gateway base URL |
| `KATALOG_URL` | — | catalog read API: what the library holds (holdings by identity), and the in-library check |
| `KATALOG_MANAGER_URL` | — | ingest target |
| `OIDC_TOKEN_URL` | — | token endpoint for the service account |
| `ACQUIRE_SVC_CLIENT_ID` / `ACQUIRE_SVC_CLIENT_SECRET` | — | client-credentials for gateway + ingest calls |
| `PORTAL_API_URL` | `http://portal-api` | the platform's portal-api: the keys of the pass the apps' calls carry, and where the "ready" notices are posted ([in the apps](#in-the-apps)) |
| `ACQUIRE_NOTICE_CLIENT_ID` / `ACQUIRE_NOTICE_CLIENT_SECRET` | the service client | client-credentials the "ready" notices are posted with: recommended, a client of their own that holds the `zaentrum-addon` role alone |
| `TMDB_API_KEY` | — | discovery, and what a request follows: a series' episodes and a movie's release dates, read again on the clock (optional; without it neither) |
| `ACQUIRE_CONFIG_KEY` | — | base64 32-byte key sealing stored credentials; without it none can be stored |
| `ACQUIRE_CONFIG_KEY_PREVIOUS` | — | the key before a rotation, still used to open values |
| `ACQUIRE_ENDPOINT_DENY` | — | comma list of hostnames / domain suffixes configuration may never point at |
| `ACQUIRE_ENDPOINT_ALLOW_INTERNAL` | `false` | allow cluster services in other namespaces |
| `POD_NAMESPACE` | service account namespace | acquire's own namespace, for the rule above |
| `ACQUIRE_PREFER` | `usenet` | seeds the protocol preference on first boot |
| `ACQUIRE_STORAGE_FLOOR_GB` | `500` | seeds the free-space floor on first boot |
| `ACQUIRE_MAX_CONCURRENT_GRABS` | `3` | seeds the downloads-at-once cap on first boot |
| `KAFKA_BROKERS` | — | bootstrap (blank ⇒ consumer off, service stays up) |
| `KAFKA_CERT_DIR` | `/etc/kafka-cert` | mTLS cert dir (`user.crt`/`user.key`/`ca.crt`); set to an empty value for a plaintext broker |
| `KAFKA_TOPIC_PREFIX` | `zaentrum-beta.` | tenant prefix |
| `KAFKA_GROUP_ID` | `acquire` | consumer group |
| `ACQUIRE_INBOX_ROOT` | `/var/lib/katalog/packages/_inbox` | staging folder on the media storage |
| `ACQUIRE_DOWNLOADS_ROOT` | `/var/lib/katalog/packages/_downloads` | where downloads are visible to acquire when a client names no folder of its own |
| `ACQUIRE_ARRIVALS_ROOT` | unset | the library's arrivals as acquire and the catalog see it, writable: finished downloads outside it are copied in before the hand-over; unset hands every download over in place |
| `ACQUIRE_REPLACE_ROOT` | unset | the catalog's folder of the files handed to its `replaceSource` (the library's `.work/replace`), as acquire and the catalog see it, an absolute path, writable: where a grab that replaces a held title's file waits for the catalog ([replacing a held title's file](#replacing-a-held-titles-file)); unset, or no absolute path, replaces no title's file. Needs `ACQUIRE_ARRIVALS_ROOT` |
| `ACQUIRE_STORAGE_ROOTS` | unset | the tops of the library's further storages acquire may write to, a comma list, as acquire and the catalog see them (`/var/lib/katalog-volumes/<name>`), each with its `.work/incoming` — and `.work/replace` where titles' files are replaced — writable ([several storages](#several-storages)). Needs `ACQUIRE_ARRIVALS_ROOT` |
| `MEDIA_VOLUMES` | unset | where each storage of the library is mounted here, by its volume (`media=/var/lib/katalog,fast=/var/lib/katalog-volumes/fast`), for a catalog that names files `volume:/path` ([files by name](#files-by-name)); set, it has to hold the arrivals and the replace folder on `media` and each of `ACQUIRE_STORAGE_ROOTS`, or acquire does not start |
| `ACQUIRE_DOWNLOADS_RESERVE` | `0` | bytes kept free on the volume the managed clients work on: a release for one of them waits until that volume holds twice its size for an NZB, its size for a torrent, plus this |
| `ACQUIRE_MANAGED_CLIENTS` | unset | the download clients the deployment runs: a JSON list in the shape the console writes a client in (`id`, `type`, `baseUrl`, `auth`, `username`, `secret`, `protocols`, `category`, `remotePath`, `localPath`), stored as managed clients at start; set but empty declares none |
| `ACQUIRE_SUBTITLES` | `true` | `false` turns [subtitles](#subtitles) off |
| `ACQUIRE_SUBTITLE_LANGUAGES` | unset | the subtitle languages acquire searches for, a comma list of tags (`en,de,zh-Hans`); unset takes the platform's |
| `ACQUIRE_SUBTITLE_DAILY_BUDGET` | `18` | the automatic downloads a UTC day; `0` downloads only the versions you pick |
| `OPENSUBTITLES_USERNAME`, `OPENSUBTITLES_PASSWORD`, `OPENSUBTITLES_API_KEY` | unset | the OpenSubtitles.com account and its API consumer's key; without all three, subtitles are off |
| `ACQUIRE_VERSION` | `dev` | acquire's version, as its User-Agent names it to OpenSubtitles.com (for example `acquire v0.5.1`) |
| `ACQUIRE_DOCS_URL` | `https://github.com/laedeli/acquire` | the repository whose docs the console's section headings lead to, as `<address>/blob/<commit>/docs/acquire.md#<section>`; an `https://` or `http://` address, without a query; empty, malformed or any other scheme takes the default |

The console's docs links lead to the docs of the version that runs. The image
build gives the server the commit it was built from: the Dockerfile's build
argument `COMMIT` (the image workflow sets it to the commit's full hash) goes
into the linker flags as `internal/config.Commit`. `GET /api/config` sends the
address and the commit as `docsUrl` and `commit`. A server built without the
argument (`go run`, `go build`, the test harness) sends no commit, and the links
lead to the default branch (`main`).

Search sources and download clients are not environment settings: they are
added in the console. `INDEXER_URL` / `INDEXER_API_KEY` are no longer read. The
exception is the download clients the deployment runs itself: the addon chart
declares them in `ACQUIRE_MANAGED_CLIENTS`, from its Secret, and at start, before
its first push to the gateway, acquire creates them, brings them in line with
the declaration, takes over a client of the same id and type once no download
is in flight on it, and removes — or, while downloads are in flight, disables —
the managed clients no longer declared. Unset leaves the stored clients alone.

acquire calls the gateway, katalog-manager (ingest, and the subtitle API of
[subtitles](#subtitles), which its addon role may call) and katalog-api's
holdings with a **service-account** token (client-credentials), refreshed
shortly before expiry, so those calls are authenticated independently of any
user. katalog-api takes it when it carries the audience katalog-api accepts.
portal-api takes it for the "ready" notices when it carries the
`zaentrum-addon` role and names acquire ([in the apps](#in-the-apps)).

## Next

- [Download gateway & clients](./download-gateway.md) — where the bytes come from.
- [Search sources & NZB-first](./indexers-and-nzb.md) — where acquire searches and how `find & grab` chooses.
