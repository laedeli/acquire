# Search sources & NZB-first

Manual grabbing (paste a magnet or a link and hand it to a client) always
works. On top of that, acquire can **search your sources and grab the best
release by itself** — the “find & grab” button. This page explains where it
searches, how it spends a source's allowance, how the winning release is
chosen, and why a source's API key never leaves acquire.

acquire ships **no sources**. You add the newznab (usenet) and torznab
(torrent) endpoints you are entitled to use, with your own keys — and the
sites that offer no such API by their **site definition** (see
[Site definitions](#site-definitions)).

## Search sources

A search source is one endpoint acquire queries directly:

| Field | Meaning |
|---|---|
| name | unique; shown on every release it offers |
| protocol | `usenet` (a newznab API, answers with NZBs) or `torrent` (a torznab API) |
| address + API path | the request goes to `address + path` — `/api` for most sources |
| API key | write-only; stored encrypted, sent only by acquire |
| categories | the category ids a movie search and a TV search are scoped to |
| priority | lower is asked first within a protocol |
| queries per day / downloads per day | the source's daily allowance; empty is no limit |

Sources are added and edited in the console under **search sources**, or
through the admin API:

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/api/indexers` | every source with its caps, health and today's usage |
| `POST` | `/api/indexers` | add a source (its caps are read right away) |
| `PUT` | `/api/indexers/{id}` | replace a source's fields — send `If-Match: <revision>` |
| `DELETE` | `/api/indexers/{id}` | remove a source — send `If-Match: <revision>` |
| `POST` | `/api/indexers/test` | try a source that is not saved (or an edit of one that is) |
| `POST` | `/api/indexers/{id}/test` | try a saved source as stored |
| `GET` | `/api/indexers/{id}` | one source, as the list shows it |
| `POST` | `/api/indexers/definitions` | add a source from a site definition (see below) |

A stale `If-Match` gets `409`; invalid fields get
`422 {"fieldErrors":[{"entity","id","field","message"}]}`. The key follows the
write-only rule of every secret in acquire: omit it to keep the stored one,
send a string to replace it, send `{"clear":true}` to remove it. A read only
ever says `{"set":true,"updatedAt":…}`. Every write is recorded in the settings
audit — who, what, when, never the value.

Storing a key needs `ACQUIRE_CONFIG_KEY` (see [Deploying](./deploying.md)).
Without it a key write is refused with `409` and setup says why; a public
source without a key can still be added.

The address is checked when it is saved and again whenever acquire connects:
only `http` and `https`, no credentials or query in the address, never a
link-local or cloud metadata address, nothing `ACQUIRE_ENDPOINT_DENY` names,
and no cluster service in another namespace — written out or as a short name
the cluster's DNS search list completes — unless
`ACQUIRE_ENDPOINT_ALLOW_INTERNAL=true`.

## Site definitions

Many torrent sites have no newznab or torznab API: they have web pages, a
login form and a JSON API of their own. A **site definition** describes one
such site in YAML — its addresses (`links`), the settings an account needs
(`settings`: a username and password, a cookie, an API key, a few choices),
how a session is opened (`login`), which requests a search sends and how the
rows of the answer are read (`search`), and how a release file is fetched when
its link is not the file itself (`download`). The format is the one of the
**community-maintained definitions for this format**: one `.yml` file per
site, kept up to date as sites change. acquire ships none; take the current
file of each site you have an account with (or that is public) from that
collection. acquire runs a definition itself — no other program is involved —
and treats it as data: a definition never runs code, it only tells acquire's
own engine which requests to send and what to read.

### Adding one

In the console, **search sources → add from a site definition**: paste the
YAML or pick the `.yml` file. A definition that cannot be read at all (not
YAML, or without an id, a link, a search path, a rows selector, a title or a
way to the file) is refused with every reason at once. Otherwise the source is
added — named and linked as the definition says, **off** while a definition
that logs in has none of its settings yet — and its settings open: choose the
link to use (one of the definition's `links`), fill in the form the
definition's `settings` draw (text, password, checkbox, select; the `info`
ones are text to read), **test**, and save. The test logs in when the
definition has a login and runs one search without keywords; it answers in a
sentence — logged in or not, how many releases the site listed, the first
titles.

The same through the admin API:

| Method | Path | Body |
|---|---|---|
| `POST` | `/api/indexers/definitions` | the YAML itself (any content type but JSON), or JSON: `{"definition": "<yaml>", "name", "link", "settings": {"username": "…", "password": "…", "freeleech": true}, "categories", "priority", "enabled", "queryLimitDay", "grabLimitDay"}` |
| `GET` | `/api/indexers/{id}` | — : the source with `kind: "definition"` and `definition`: its id, name, links, the link used, how it logs in, the settings form (each setting's name, label, type, options, its value unless secret, `set` and `updatedAt` for a secret) and `cannotRun` when the engine does not run it |
| `PUT` | `/api/indexers/{id}` | the same fields; `definition` to replace the definition with a newer version |
| `POST` | `/api/indexers/{id}/test` · `/api/indexers/test` | a stored source as it is · a definition with the settings sent |
| `DELETE` | `/api/indexers/{id}` | — |

A definition that cannot be read answers `400 {"error": "…", "problems": ["…"]}`;
the other fields are checked as every source's are (`422 fieldErrors`, where a
setting's field is `settings.<name>`). A setting omitted from a write keeps its
value; `{"clear": true}` removes a secret, or puts another setting back to its
default.

### What the engine runs

| Part of the format | Supported |
|---|---|
| `links`, `requestDelay`, `encoding`, `followredirect`, `type`, `language` | yes — one of the links is chosen; the encoding is used to read answers and write requests |
| `caps.categorymappings`, `caps.categories`, `caps.modes` | yes — site categories map to the standard ones (a search scoped to TV asks every site category filed under TV), and the modes are the source's caps: a definition whose `tv-search` takes `season` and `ep`, or `tvdbid`, and whose `movie-search` takes `imdbid`, is asked the typed searches first, as a newznab source with such caps is |
| `settings`: `text`, `password`, `checkbox`, `select`, `info`, `info_cookie`, `info_category_8000` | yes |
| `login.method`: `form`, `post`, `get`, `cookie` | yes — with `inputs`, `selectorinputs`, `getselectorinputs`, `submitpath`, `cookies`, `headers`, `error` selectors and the `test` page |
| `search.paths`: `method`, `inputs` (`$raw`, `inheritinputs`), `categories`, `queryseparator`, `followredirect`, `response.type` `html` · `json` · `xml`, `noResultsMessage` | yes |
| `search`: `inputs`, `headers`, `keywordsfilters`, `preprocessingfilters`, `error`, `allowEmptyInputs` | yes |
| `rows`: `selector`, `after`, `dateheaders`, `count`, `filters` (`andmatch`), and for JSON `attribute`, `multiple`, `missingAttributeEqualsNoResults` | yes |
| selectors: CSS (`:contains`, `:has`, `:not`, `:nth-child` …, `:root`, `:scope`) for pages and XML; paths (`a.b`, `a[0]`, `$`, `..` for the parent row, `:has`, `:not`, `:contains`) for JSON; `attribute`, `remove`, `case`, `optional`, `default`, `text` templates | yes |
| fields: `title`, `details`, `download`, `magnet`, `infohash`, `size`, `files`, `seeders`, `leechers`, `grabs`, `date` (`publishdate`), `category`, `categorydesc` (with `\|append` and `\|noappend`), `imdb`/`imdbid`, `tvdbid`, `tmdbid`, `description`, `poster`, `downloadvolumefactor`, `uploadvolumefactor`, `minimumratio`, `minimumseedtime`; any `_name` or `<field>_suffix` as a variable | yes — read in order, each one a variable (`.Result.<name>`) for the ones after it |
| filters: `replace`, `re_replace`, `regexp`, `split`, `trim`, `append`, `prepend`, `tolower`, `toupper`, `urlencode`, `urldecode`, `htmlencode`, `htmldecode`, `querystring`, `dateparse`/`timeparse`, `timeago`/`reltime`, `fuzzytime`, `diacritics`, `validfilename`, `jsonjoinarray`, `validate`; `hexdump` and `strdump` do nothing | yes |
| templates: Go's `text/template` with `.Config.<setting>` (and `.Config.sitelink`), `.Keywords`, `.Query.Keywords` · `Q` · `Type` · `Season` · `Ep` · `IMDBID` · `IMDBIDShort` · `TVDBID` · `Limit` · `Offset`, `.Categories`, `.Today.Year`, `.True`, `.False`, `.Result.<field>`, `.DownloadUri.*`, and `re_replace`, `join`, `and`, `or`, `eq`, `ne`, `if`, `range` | yes |
| `download`: `selectors`, `before` (`path`, `pathselector`, `method`, `inputs`), `infohash` (a magnet from a page's hash and title), `method`, `headers` | yes |
| regular expressions | in the format's own syntax (look-arounds, back references, named groups, `\p{IsCyrillic}`), each match limited to one second and all of a search's together to three |
| dates | in the format's date format (`yyyy-MM-dd HH:mm zzz`): a zone offset with its colon, without it or as a bare hour (`+08:00`, `+0800`, `+08`) for `z`, `zz` and `zzz` alike, the designator in either case, a two-digit year one from 1950 to 2049; a value the format does not read goes on as it was, for the date field to read as any date; a JSON time is read as the format's own reader printed it (`MM/dd/yyyy HH:mm:ss`, UTC) |

A search sends the definition's requests through the source's session and
asks a later page only where a template reads `.Query.Offset`. Results go
through the same identity check and ranking as every other source's. A field
that cannot be read — its selector matches nothing, an attribute or a JSON
path is not there, a filter fails — is empty, `optional` or not, and a filter
leaves an empty value empty (`append` and `prepend` add their text). A row
stands by what a release cannot do without: one without a title, or without a
file, magnet or info hash, is no release, and a search whose rows all lack one
says which. The
format describes torrent sites: a definition source is a **torrent** source; a
file that turns out to be an NZB goes to a usenet client.

### What it does not do

acquire does not solve a **captcha**, does not pass a **bot challenge**
(Cloudflare and the like) that needs a browser, runs no browser, and does not
imitate a browser's user agent beyond the headers a definition sets itself. A
definition that needs one of these — a `login.captcha`, the format's
bot-challenge setting type (the site sits behind such a challenge), its
user-agent setting type (the site ties its session to a browser's user agent)
— or that uses a part of the format the engine does not know (a key, a setting
type, a login method such as `oneurl`, a filter, a field that is not
optional, a template, expression, date format or selector that does not
compile, a template that ranges over anything but a list) is **added, but kept
off** and listed as **cannot run here** with the reason; turning it on is
refused with that reason. Nothing is ever asked of such a site. A newer
version of the definition, or of acquire, may run it.

When a site answers a request with a bot challenge, or with a waiting or
maintenance page, the source **backs off** as for an outage, and its last error
says so. A definition's `certificates` are not honoured: a site's TLS
certificate is checked as every other address's is.

### What a site can make acquire reach

A definition's requests go where the site's answers say as much as where the
definition says — a row's link, a redirect, a form's action — so they are held
to more than an address an admin types: they reach **public addresses
alone**. Never a loopback, private, unique local, shared (`100.64.0.0/10`),
link-local, multicast or reserved address, nor an IPv6 address that reaches
IPv4 networks acquire cannot see (NAT64 for local use, `64:ff9b:1::/48`;
Teredo, `2001::/32`), nor a name without a dot or one only a cluster or a local
network answers (`.svc`, `.cluster.local`, `.local`, `.internal`, the cluster's
own domain). An IPv6 address that carries an IPv4 one (NAT64, `64:ff9b::/96`;
6to4, `2002::/16`; IPv4-compatible, `::a.b.c.d`) is judged by that IPv4 address,
so on a network with IPv6 only a site with an IPv4 address alone is reached. A
name is checked again on the address it resolves to when the connection is made,
and the connection goes to that very address. `ACQUIRE_ENDPOINT_DENY` applies on top. A row that links inside
is not fetched: its grab fails as a bad release, and the source stays on. A
source's link must be public when it is saved.

What the site is asked with goes to **the site alone**: the chosen link's host
(on its port) and its subdomains, and the hosts written out as the absolute
address of a request the definition builds — a search path, the login's path,
submit path or test page, the request before a file. A host the definition
merely mentions (a legacy link, another of its links, an info text, a
description, a filter's argument) or a template builds is not the site, and
neither is a host an answer chooses — a redirect, a row's link, a form's
action. Such a host gets none of the definition's headers (an API key among
them), no address that carries a secret setting, and no form: a redirect there
goes without the headers, and one whose address carries a secret, or that
would send a form again (a 307 or 308 of a POST), is refused; a release file
there is fetched without the headers, and refused when its link carries a
secret; a login form whose action is elsewhere, a `download.method: post` or a
`before` POST elsewhere is not sent. A request built from a secret setting — a
template that reads one (or the settings whole), or a field built from such a
template, however it changes the value — is refused to any host but the site's,
besides any address or body that holds the value as it is or escaped. No
redirect carries the `Referer` Go would set (the address before it, a key in
its query as often as not); the definition's own `Referer`, when its headers
set one, goes to the site alone.

### Bounds

One site's answer cannot hold a search: an answer is read up to **2 MiB** and
**1000 rows**; a search's expressions get three seconds together, each match
one; a template writes at most 64 KiB, and `printf` takes no width past four
digits; a definition source's search answers by its deadline whatever the
site's answer still costs — a site that overruns is reported as one that did
not answer in time, its rows dropped, so it holds no request slot past its
share; a fault while running a definition is that source's error, never the
process's.

### Health

Only a login the site **refuses explicitly** is about the settings — a
**strike**: the definition's error selector matched the answer to a login
request that was sent, and what it says does not read as a rate limit or
maintenance (*too many*, *try again*, *later*, *maintenance*, *rate limit*,
*temporarily*, *quota*, *wait*, and their forms in the languages the
definitions' sites write); or the login's test page, asked right after a login
that led where the definition expects (the site's top, the login or the test
page), shows no session. A strike backs the source off with *logging in failed
(1 in a row; …)* and what the site said. Three strikes in a row turn it
**off** — asking again and again only gets an account locked — once an hour or
more lies between the first and the third, with *logging in failed 3 times in
a row since …* and the settings to check. Fix them and turn it on again. A
login that works starts the count again.

Nothing else in a login is a strike: a 401 or 403 anywhere in it, an error
that reads as a rate limit or maintenance, a test page that sends to another
page, a login that led to a page the definition does not name (a notice) and
whose test then finds no session, a missing cookie, a login page without its
form — each backs the source off, however often. While a source backs off it
is not asked, and not logged in to for a release file either: such a grab
fails as *the source is backing off until …*, which counts nothing against the
source.

Nothing else turns a source off either. A release file the site refuses
(401, 403), does not have (404) or answers with a page where the file should
be is **that release's**: it is rejected and the next one taken, the source
left on (a body
that is a `.torrent`, an NZB or a magnet is taken as such first; a file
answered with the login page logs in again once). A search the site refuses
(401, 403), a login page without its form, a waiting or maintenance page, a
search page that shows no session right after a login that succeeded, a rate
limit, an outage or a bot challenge **back the source off** (5 minutes,
doubling, at most 6 hours). A search that comes back as the site's login page
logs in again, once, and searches again. A request given up on while it waited
its turn never reached the site and is not held against it. One site failing
never fails a search across sources: the others answer, and the search names
the ones that did not.

### What is stored, and the secrets

The definition is stored as it was supplied, with the source; its settings
beside it. A **secret** setting is every password field and every text field
but the few plainly no credential (a username, an email, a sort order, a
category, an address, an uploader, a language) — a name that does not say is
taken for a secret. Each is sealed on its own with `ACQUIRE_CONFIG_KEY` (bound
to the source and the setting's name), never returned (a read says
`{"set": true, "updatedAt": …}`), and never logged. It is kept across an edit
only while the source keeps the link and the definition it was saved with;
changing either needs the secret typed again (or cleared), so a changed
definition or link can never send a stored password somewhere new.

A definition source's **download link is never shown**: a search result, a
grab and its history show the release's page (when the definition reads one)
or nothing, and a release's guid is that page or a hash of its link, never the
link. Whether the source cannot be read at that moment or is gone, nothing of
the link is shown or stored. The release keeps that a definition offered it,
and it is fetched by its definition alone, under the rule for what a site can
make acquire reach: once its source is removed, or is no longer a definition,
its grab is refused (*its search source was removed or changed*), never
fetched as a plain link. Every link that is shown or stored is cut of the credentials any link
carries — query parameters named like a key (`apikey`, `api_key`, `r`,
`passkey`, `token`, `authkey`, `torrent_pass`, `pk`, `key`, `rsskey`, `secret`,
`auth`, `sid`), a magnet's trackers — and of the source's secret settings,
read from the source as it is stored. A secret shorter than four characters
is not cut out of what is shown (it would cut common text); errors and the
source's last error carry none of the others. The session — the cookies of a
login, kept as a browser keeps them (a site cannot set one for its whole public
suffix; one copied from a browser goes over https alone) — lives in acquire's
memory only, until the source is changed or acquire restarts.

### Request pacing

Every request to a site waits its turn: at least **one second** after the one
before to the same host — across every source that asks it — or the
definition's `requestDelay` when that is longer. The bounds of every source
hold too: at most four requests to sources at once across acquire, a search's
deadline, and the source's daily allowance — a search counts **one query**
whatever number of requests its definition sends, a release file one
download. A request that gives up while it waits its turn leaves no turn
behind for a later one to wait for.

### Rolling back

A version of acquire before site definitions does not know a source's kind,
and would ask a definition source as if it were a newznab API. Before rolling
acquire back to such a version, **disable every source from a site
definition**.

## Caps

`t=caps` is the source's own description of what it answers: its page size,
which of `search`, `tv-search` and `movie-search` it offers with which
parameters, and its category tree. acquire reads caps when a source is saved,
when it is tested, and once a day. The console uses the category tree so the
movie and TV categories can be ticked rather than typed.

Caps are a **hint**, not a contract — some sources advertise `tvdbid` and
return nothing for every id query. They decide where to ask first; a broader
query always stands behind them.

## Health, backoff and allowances

Every request's outcome is recorded against the source:

| Outcome | What happens |
|---|---|
| success | the failure count, backoff and last error are cleared |
| the key is rejected — HTTP `401`/`403`, or newznab error `100`–`102` | the source is **disabled** with the reason; asking again only risks a ban. Fix the key and enable it again |
| rate limited (`429`, newznab `500`/`501`), a `5xx`, a timeout or a connection failure | the source **backs off**: 5 minutes, doubling per consecutive failure, at most 6 hours |
| anything else (a wrong path, something that is not a feed) | recorded as the last error |

Health is stored, so a restart does not forget that a source is rate-limiting
acquire. Disabling a source because its key was rejected counts as a
configuration change (it moves the revision and is audited); the rest does
not, so a search never invalidates an editor that is open.

Each query and each release file download is counted per source per UTC day.
The count and the limit are checked in one statement, so concurrent searches
cannot overspend. A source at its query limit is not asked; a release from a
source at its download limit is not fetched, and auto-grab moves on to the next
release.

The **fleet** — the sources a search asks — is every enabled source that is not
backing off, has allowance left, and whose key can be opened.

## Searching

At most **four** requests to sources run at once across all of acquire, so a
sweep, a manual search and a test together cannot hammer a source.

**Manual search** (the search view, and the release picker of a request) is free
text across the fleet, the preferred protocol's sources first. It answers
within **50 seconds**, giving each source at most 20, with whatever arrived:

```json
{ "candidates": [ … ], "incomplete": ["slow-source", "backing-off-source"] }
```

`incomplete` names every source in scope that did not answer in full — timed
out, failed, or could not be asked. Running out of the search's own 50 seconds
is not held against a source; only its own 20-second timeout is.

**Tracked targets** (the backlog) are searched with typed queries, escalating
from precise to broad and stopping at the first stage that finds something:

```mermaid
flowchart LR
    ID["by id<br/>tvsearch + tvdbid, or movie + imdbid<br/>(sources whose caps accept it)"] -->|nothing| CO["title + season/episode<br/>(sources that accept season and ep)"]
    CO -->|nothing| TX["free text<br/>(the whole fleet)"]
```

An empty typed stage is inconclusive, never proof of absence. Every result is
checked against the title (or a known alias) and the episode coordinates before
it is ranked — the free-text stage is where another show with a similar name
arrives.

**The newest releases** (`rss-sync`, every fifteen minutes) are read without a
query: `t=tvsearch` with the source's TV categories and `t=movie` with its
movie categories — 5000 and 2000 when it names none —, or `t=search` over them
for a source whose caps offer neither, a hundred at a time (the source's
maximum page size, when its caps name a smaller one), with `extended=1`: a
newznab source names a release's identities and categories only then. A
cursor per source and feed — the releases looked at, by their guid, the last
thousand acquire saw, by its own clock — makes each release looked at once,
however the source dates it; a feed that moved further than a page since its
last read is read back with `offset`, up to three pages. Each read is a query
against the source's daily allowance — the feeds spend at most 70 % of a
source's daily query limit, the rest is the sweep's and yours — and goes
through the same health rules: a source that fails or limits backs off, and
the others are read. Nothing is read while nothing is grabbed on its own or
nothing could be grabbed now (every download slot taken, no room, the gateway
out of reach), nor a feed of a kind nothing could be grabbed for now, nor a
source that has used its release downloads for today. A release read there is
matched by name — the title or an alias, the episodes it holds or a movie's
year, then tags only, an edition named as one — as the kind the feed files it
under, and the `tvdbid`, `tmdbid` and, of a movie,
`imdbid` (or `imdb`) attributes a feed carries reject a match they
contradict; what matches is ranked and grabbed as a typed search's result is
(see [the newest releases](./acquire.md#the-sources-newest-releases)).

## Choosing a release

Releases are scored by the **quality profile** (settings): resolution, source
(remux, Blu-ray, WEB-DL …), codec, size bounds per resolution, reject terms,
language count and seeders. The console shows the score and the reasons next
to every release, and what the profile rejects is shown greyed out.

**Auto-grab** is NZB-first by default. It searches the preferred protocol's
sources first and asks the others only when that finds nothing the profile
accepts — every query spends allowance. The preference is **search first** in
settings → search and grab; the environment variable `ACQUIRE_PREFER` only
seeds it on first boot.

## Keys never leave acquire

A usenet source's download link carries the source's API key. acquire keeps it
to itself:

- **Search results** handed to the console carry the link with its credentials
  (`apikey`, `r`, `passkey`, `token`) removed, plus an opaque **release
  reference** sealed with a key that exists only for the life of the process.
  A grab sends the reference back; acquire resolves the real link itself. A
  reference from before a restart, or older than a day, is refused — search
  again.
- **Release files** are fetched by acquire (an NZB up to 50 MiB, a `.torrent`
  up to 10 MiB) and handed to the download client as content, never as a link.
  A torrent with a magnet goes as the magnet, which carries no source key.
- **Grabs** record the redacted link, the source id and the release guid; the
  full link is kept only encrypted.
- **Errors** carry no request URL, and anything a source echoes back has the
  key cut out.

## Routing to a download client

A release goes to the enabled download client that handles its protocol,
lowest priority first (see [Download gateway & clients](./download-gateway.md)).
The client is chosen, and free space and the concurrency cap are checked,
**before** the release file is fetched, so a grab refused for want of a client
or disk does not spend the source's download allowance. When no client handles
the protocol the grab is refused with “no download client handles usenet — add
one under download clients”, and the request is left as it was.

The request's status then reads, e.g., `grabbed NZB from example via nzbget`.

## Setup and health

The **sources** section of `GET /api/setup` (and the setup checklist the
platform shows) is:

- `needs-setup` — no source exists, or none is enabled;
- `degraded` — a source's key cannot be opened (for example
  `ACQUIRE_CONFIG_KEY` changed without keeping the old key in
  `ACQUIRE_CONFIG_KEY_PREVIOUS`), or every enabled source is backing off or out
  of allowance;
- `ready` — otherwise, with the sources that are waiting named in the summary.

`/api/health/system` reports `sources` as failing when nothing can be asked
right now, and `/api/config` turns auto-grab on only when a source and a client
for its protocol both exist.

## Moving from an aggregator

Earlier versions searched through an external aggregator configured with
`INDEXER_URL` / `INDEXER_API_KEY` (or their older aggregator-specific
spellings). Those variables are no longer read; acquire logs one line at start
when one is still set. Add each source under **search sources** with its own
address and key, and remove the aggregator from the deployment.
