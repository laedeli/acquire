// Settings: how acquire searches and grabs, the quality profile that decides
// which release wins, and the subtitles: their languages, their source and
// whether they come on their own.
//
// Everything in the profile feeds the scorer, and the scores it produces are
// what the search and picker views show — so a change is visible immediately
// in the "why" line next to each release.
import { useEffect, useState } from 'react'
import { Badge, Button, Checkbox, Divider, Field, Input, Select, Switch, Text } from '@nalet/design-system'
import { Save } from 'lucide-react'
import {
  ApiError,
  type AirTimesStatus,
  type Api,
  type QualityProfile,
  type RequestPerson,
  type RequestRule,
  type RequestSettings,
  type SearchSettings,
  type SubtitleOverview,
  type SubtitleSettings,
} from '../lib/api'

const RESOLUTIONS = ['2160p', '1080p', '720p', '480p']

export function Settings({ api, admin }: { api: Api; admin: boolean }) {
  return (
    <div className="acq__settings-stack">
      {admin && <SearchAndGrab api={api} />}
      {admin && <Requests api={api} />}
      {admin && <Subtitles api={api} />}
      <QualityProfileSettings api={api} admin={admin} />
    </div>
  )
}

/**
 * The search and grab policy. It used to be deployment environment only; the
 * environment now just seeds it. Two switches say what is grabbed on its own:
 * the new things (what aired in the last days, what was requested), and
 * everything missing. Switching either on while series that run have no air
 * times from TVmaze yet asks the admin to confirm it first.
 */
function SearchAndGrab({ api }: { api: Api }) {
  const [draft, setDraft] = useState<SearchSettings | null>(null)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    api
      .searchSettings()
      .then(setDraft)
      .catch((e) => setError(String(e.message || e)))
  }, [api])

  if (error && !draft) return <Text variant="muted">{error}</Text>
  if (!draft) return null

  async function save() {
    if (!draft) return
    setSaving(true)
    setError('')
    setFields({})
    let confirm = ''
    try {
      for (;;) {
        try {
          setDraft(await api.saveSearchSettings(draft, confirm))
          break
        } catch (e) {
          // A refusal an admin may confirm: it says why; on a yes it goes again.
          if (e instanceof ApiError && e.status === 409 && e.confirm && !confirm && window.confirm(e.message)) {
            confirm = e.confirm
            continue
          }
          throw e
        }
      }
      setSaved(true)
      setTimeout(() => setSaved(false), 2500)
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) setFields(e.fields)
      setError(String((e as Error).message || e))
    } finally {
      setSaving(false)
    }
  }

  const airTimes = draft.airTimes === 'tvmaze' ? airTimesLine(draft.airTimesStatus) : ''

  return (
    <div className="acq__settings">
      <div className="acq__settings-head">
        <div>
          <span className="acq__mono">search and grab</span>
          <Text variant="muted" as="div">
            which protocol is searched first, when acquire refuses to start a download, and what is
            grabbed on its own.
          </Text>
        </div>
        <Button variant="primary" loading={saving} leading={<Save size={14} />} onClick={() => void save()}>
          {saved ? 'saved' : 'save'}
        </Button>
      </div>
      {error && <Text variant="muted">{error}</Text>}
      <div className="acq__settings-row">
        <Field label="search first" error={fields.preferProtocol} hint="the other protocol is searched only when this finds nothing">
          <Select
            value={draft.preferProtocol}
            onChange={(e) =>
              setDraft({ ...draft, preferProtocol: e.currentTarget.value as SearchSettings['preferProtocol'] })
            }
            options={[
              { label: 'usenet (NZB first)', value: 'usenet' },
              { label: 'torrent first', value: 'torrent' },
            ]}
          />
        </Field>
        <Field label="free space floor (GB)" error={fields.storageFloorGb} hint="grabs are refused below this">
          <Input
            type="number"
            value={String(draft.storageFloorGb)}
            onChange={(e) => setDraft({ ...draft, storageFloorGb: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field label="downloads at once" error={fields.maxConcurrentGrabs} hint="in flight across all clients">
          <Input
            type="number"
            value={String(draft.maxConcurrentGrabs)}
            onChange={(e) => setDraft({ ...draft, maxConcurrentGrabs: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
      </div>
      <div className="acq__settings-row">
        <Field
          label="new episodes and requests"
          error={fields.autoGrabNew}
          hint={`on: an episode that aired in the last ${newDays(draft)} days, every episode of a series a request made — of one acquire tracked before, the episodes TMDB lists after the request —, and a requested movie once it is out to watch at home are grabbed as soon as a release turns up after the wait below — in a source's newest releases, or when the backlog sweep finds one. Never on their own: what a request awaiting an admin's approval asks for, a movie TMDB dates in cinemas only, a series whose releases name no season and episode (an anime, a daily show), a series whose air times TVmaze has not given yet. off: they wait in the missing view like the rest.`}
        >
          <Switch
            checked={draft.autoGrabNew}
            onChange={(e) => setDraft({ ...draft, autoGrabNew: e.currentTarget.checked })}
            label={draft.autoGrabNew ? 'grabbed on their own' : 'grabbed from the missing view'}
          />
        </Field>
        <Field label="new means aired in the last (days)" error={fields.newWithinDays} hint="how recently an episode aired to count as new">
          <Input
            type="number"
            value={String(draft.newWithinDays)}
            onChange={(e) => setDraft({ ...draft, newWithinDays: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field
          label="wait after the air date (hours)"
          error={fields.airDelayHours}
          hint="TMDB dates the day an episode airs, not the hour: for an episode whose air time is not known, an automatic grab waits this long after 00:00 UTC of that day — but, with TVmaze's air times, for one a service of the United States streams, which waits the time after it airs from 03:00 in New York on its day, when most such services have put it out — and after the day a requested movie comes out to watch at home. A release published before the day began where the series comes from — of a series streamed from the United States, before 21:00 in New York the evening before — is taken for a fake and skipped; a person may still pick it. 0: from the air date on."
        >
          <Input
            type="number"
            value={String(draft.airDelayHours)}
            onChange={(e) => setDraft({ ...draft, airDelayHours: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
      </div>
      <div className="acq__settings-row">
        <Field
          label="exact air times"
          error={fields.airTimes}
          hint="TVmaze: acquire reads from TVmaze's public schedule how a series airs — broadcast on a network, or streamed — and when each episode airs and how long it runs, asking by the series' TVDB or IMDb id and nothing else; an automatic grab then takes nothing of a broadcast published before it ended — of one TVmaze gives no hour for, by its usual hour —, nothing of a streamed episode published more than 30 minutes before it streams, and nothing of a series before its air times are read. An episode TVmaze dates later than TMDB is told by TVmaze's date; one the two date apart and cannot tell the same is held until they agree. Off: an episode is told by its air date alone."
        >
          <Select
            value={draft.airTimes}
            onChange={(e) => setDraft({ ...draft, airTimes: e.currentTarget.value as SearchSettings['airTimes'] })}
            options={[
              { label: "TVmaze's schedule", value: 'tvmaze' },
              { label: 'off: the air date alone', value: 'off' },
            ]}
          />
        </Field>
        <Field
          label="wait after it airs (minutes)"
          error={fields.airDelayAfterAirstampMinutes}
          hint="how long an automatic grab waits after an episode's broadcast ends, or after it streams, when its air time is known — and, of one a service of the United States streams that TVmaze dates to the day alone, after 03:00 in New York on its day, when most such services have put it out. 0: from then on."
        >
          <Input
            type="number"
            value={String(draft.airDelayAfterAirstampMinutes)}
            onChange={(e) => setDraft({ ...draft, airDelayAfterAirstampMinutes: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
      </div>
      {airTimes && (
        <Text variant="muted" as="div">
          {airTimes}
        </Text>
      )}
      {draft.airTimes === 'tvmaze' && draft.airTimesStatus?.on && draft.airTimesStatus.warning && (
        <Text variant="muted" as="div">
          {draft.airTimesStatus.warning}
        </Text>
      )}
      <Field
        label="everything missing"
        error={fields.autoGrab}
        hint="on: the backlog sweep and the sources' newest releases grab the best release of whatever is missing, the older backlog too, within the floor and the downloads at once above — never a season pack for one episode, a title whose holdings the catalog has not told, a movie in cinemas only, or an anime or a daily show. off: the sweep only searches, and the rest of the backlog is grabbed from the missing view."
      >
        <Switch
          checked={draft.autoGrab}
          onChange={(e) => setDraft({ ...draft, autoGrab: e.currentTarget.checked })}
          label={draft.autoGrab ? 'grabbed on its own' : 'only searched'}
        />
      </Field>
      <Divider />
    </div>
  )
}

/**
 * How requests are taken: approved at once whoever makes them in the
 * console, by rules within their limits, or — the default — awaiting an
 * admin's approval when someone who is not an admin makes one.
 */
function Requests({ api }: { api: Api }) {
  const [draft, setDraft] = useState<RequestSettings | null>(null)
  const [people, setPeople] = useState<RequestPerson[]>([])
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    api
      .requestSettings()
      .then(setDraft)
      .catch((e) => setError(String(e.message || e)))
    api
      .requestPeople()
      .then(setPeople)
      .catch(() => undefined)
  }, [api])

  if (error && !draft) return <Text variant="muted">{error}</Text>
  if (!draft) return null

  async function save() {
    if (!draft) return
    setSaving(true)
    setError('')
    setFields({})
    try {
      setDraft(await api.saveRequestSettings(draft))
      setSaved(true)
      setTimeout(() => setSaved(false), 2500)
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) setFields(e.fields)
      setError(String((e as Error).message || e))
    } finally {
      setSaving(false)
    }
  }

  const setRule = (i: number, patch: Partial<RequestRule>) =>
    setDraft({ ...draft, rules: draft.rules.map((r, j) => (j === i ? { ...r, ...patch } : r)) })
  const addRule = () => setDraft({ ...draft, rules: [...draft.rules, newRule()] })
  const removeRule = (i: number) => setDraft({ ...draft, rules: draft.rules.filter((_, j) => j !== i) })

  return (
    <div className="acq__settings">
      <div className="acq__settings-head">
        <div>
          <span className="acq__mono">requests</span>
          <Text variant="muted" as="div">
            whether a request from someone who is not an admin is approved at once, by a rule, or by an admin.
          </Text>
        </div>
        <Button variant="primary" loading={saving} leading={<Save size={14} />} onClick={() => void save()}>
          {saved ? 'saved' : 'save'}
        </Button>
      </div>
      {error && <Text variant="muted">{error}</Text>}
      <Field
        label="approve requests"
        hint="on: anyone's request made in the console is approved at once, with no limit, and what it asks for is grabbed as the search and grab settings say. off: a request from someone who is not an admin awaits an admin's approval in the requests view, unless a rule below approves it, and changes nothing until then — a title acquire tracks goes on as before, one it does not is only read from TMDB, nothing of it searched or grabbed. An admin's own request is always approved at once; turning this on does not approve the requests already waiting."
      >
        <Switch
          checked={draft.autoApprove}
          onChange={(e) => setDraft({ ...draft, autoApprove: e.currentTarget.checked })}
          label={draft.autoApprove ? 'approved at once' : 'an admin approves each'}
        />
      </Field>
      <Text variant="muted" as="div">
        rules approve a request within their limits; what is over a limit waits for an admin and says why. While
        approve requests is on, it decides for every request made in the console, and the rules decide only for the
        requests made in the apps. An admin can still decline a request a rule approved.
      </Text>
      {draft.rules.map((rule, i) => (
        <RuleForm
          key={rule.id || 'new-' + i}
          rule={rule}
          people={people}
          fields={fieldsOf(fields, i)}
          onChange={(patch) => setRule(i, patch)}
          onRemove={() => removeRule(i)}
        />
      ))}
      <div>
        <Button variant="default" onClick={addRule}>
          add a rule
        </Button>
      </div>
      <Divider />
    </div>
  )
}

function newRule(): RequestRule {
  return {
    id: '',
    name: '',
    enabled: true,
    who: 'people',
    people: [],
    kinds: ['movie'],
    perWeek: 3,
    maxSeasons: 0,
    maxSizeGb: 0,
    maxResolution: '',
  }
}

/** The faults of the rule at i, by its field's name. */
function fieldsOf(fields: Record<string, string>, i: number): Record<string, string> {
  const out: Record<string, string> = {}
  const prefix = `rules[${i}].`
  for (const [k, v] of Object.entries(fields)) if (k.startsWith(prefix)) out[k.slice(prefix.length)] = v
  return out
}

/** One rule: whose requests it approves, for what, and its limits. */
function RuleForm({
  rule,
  people,
  fields,
  onChange,
  onRemove,
}: {
  rule: RequestRule
  people: RequestPerson[]
  fields: Record<string, string>
  onChange: (patch: Partial<RequestRule>) => void
  onRemove: () => void
}) {
  const named = new Set(rule.people)
  // Someone the rule names whom acquire no longer lists is still shown, by subject.
  const listed = [...people, ...rule.people.filter((p) => !people.some((q) => q.sub === p)).map((sub) => ({ sub, name: '' }))]
  const toggleKind = (k: 'movie' | 'series') =>
    onChange({ kinds: rule.kinds.includes(k) ? rule.kinds.filter((x) => x !== k) : [...rule.kinds, k] })
  const togglePerson = (sub: string) =>
    onChange({ people: named.has(sub) ? rule.people.filter((p) => p !== sub) : [...rule.people, sub] })
  return (
    <div className="acq__settings">
      <div className="acq__settings-row">
        <Field label="rule" error={fields.name} hint="its name, shown on each request it approves">
          <Input value={rule.name} onChange={(e) => onChange({ name: e.currentTarget.value })} />
        </Field>
        <Field label="on" error={fields.enabled}>
          <Switch
            checked={rule.enabled}
            onChange={(e) => onChange({ enabled: e.currentTarget.checked })}
            label={rule.enabled ? 'approves' : 'approves nothing'}
          />
        </Field>
      </div>
      <div className="acq__settings-row">
        <Field
          label="whose requests"
          error={fields.who}
          hint="everybody: anyone the portal gives a pass with the role of a user, in the apps and in the console"
        >
          <Select
            value={rule.who}
            onChange={(e) => onChange({ who: e.currentTarget.value as RequestRule['who'] })}
            options={[
              { label: 'the people named', value: 'people' },
              { label: 'everybody with the role of a user', value: 'everybody' },
            ]}
          />
        </Field>
        <Field label="for" error={fields.kinds}>
          <div className="acq__reslist">
            <Checkbox checked={rule.kinds.includes('movie')} onChange={() => toggleKind('movie')} label="movies" />
            <Checkbox checked={rule.kinds.includes('series')} onChange={() => toggleKind('series')} label="series" />
          </div>
        </Field>
      </div>
      {rule.who === 'people' && (
        <Field label="people" error={fields.people} hint="the people who asked for a request before">
          <div className="acq__reslist">
            {listed.length === 0 && <Text variant="muted">nobody asked for a request yet</Text>}
            {listed.map((p) => (
              <Checkbox key={p.sub} checked={named.has(p.sub)} onChange={() => togglePerson(p.sub)} label={p.name || p.sub} />
            ))}
          </div>
        </Field>
      )}
      <div className="acq__settings-row">
        <Field
          label="a week, for one person"
          error={fields.perWeek}
          hint="how many requests one person may have approved by a rule in seven days, counted over every rule"
        >
          <Input
            type="number"
            value={String(rule.perWeek)}
            onChange={(e) => onChange({ perWeek: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field label="seasons of a series" error={fields.maxSeasons} hint="at the most; 0 for any">
          <Input
            type="number"
            value={String(rule.maxSeasons)}
            onChange={(e) => onChange({ maxSeasons: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
      </div>
      <div className="acq__settings-row">
        <Field
          label="size of a release, GB"
          error={fields.maxSizeGb}
          hint="at the most, for a grab on its own; 0 for any. Where only larger releases are found, the request waits for an admin."
        >
          <Input
            type="number"
            value={String(rule.maxSizeGb)}
            onChange={(e) => onChange({ maxSizeGb: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field
          label="picture quality"
          error={fields.maxResolution}
          hint="at the most, for a grab on its own. Where only releases above it are found, the request waits for an admin."
        >
          <Select
            value={rule.maxResolution}
            onChange={(e) => onChange({ maxResolution: e.currentTarget.value as RequestRule['maxResolution'] })}
            options={[{ label: 'any', value: '' }, ...RESOLUTIONS.map((r) => ({ label: r, value: r }))]}
          />
        </Field>
      </div>
      <div>
        <Button variant="ghost" onClick={onRemove}>
          remove this rule
        </Button>
      </div>
    </div>
  )
}

/**
 * The subtitles: the languages every title is to have (the platform's, or the
 * deployment's), the source and its account, the day's downloads, and what
 * the console sets — whether they come on their own, and whether a
 * machine-translated one may be taken. The account and the budget are the
 * deployment's (the addon's values), shown, not edited.
 */
function Subtitles({ api }: { api: Api }) {
  const [draft, setDraft] = useState<SubtitleSettings | null>(null)
  const [overview, setOverview] = useState<SubtitleOverview | null>(null)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    api
      .subtitleSettings()
      .then(setDraft)
      .catch((e) => setError(String(e.message || e)))
    api
      .subtitleOverview()
      .then(setOverview)
      .catch(() => undefined)
  }, [api])

  if (error && !draft) return <Text variant="muted">{error}</Text>
  if (!draft) return null

  async function save() {
    if (!draft) return
    setSaving(true)
    setError('')
    try {
      setDraft(await api.saveSubtitleSettings(draft))
      setSaved(true)
      setTimeout(() => setSaved(false), 2500)
    } catch (e) {
      setError(String((e as Error).message || e))
    } finally {
      setSaving(false)
    }
  }

  const o = overview
  // the source field: the source's name as the data gives it, then how it stands
  const state = !o
    ? ''
    : !o.enabled
      ? 'switched off (subtitles.enabled)'
      : !o.configured
        ? `not set up: missing subtitles.opensubtitles.${(o.missing ?? []).join(', ')}`
        : o.problem
          ? `not working: ${o.problem}`
          : o.budget.account?.known
            ? `signed in · ${o.budget.account.allowed} downloads a day, ${o.budget.account.remaining} left today`
            : 'set up'
  const account = o ? `${o.source || 'the subtitle source'} · ${state}` : ''

  return (
    <div className="acq__settings">
      <div className="acq__settings-head">
        <div>
          <span className="acq__mono">subtitles</span>
          <Text variant="muted" as="div">
            new arrivals first, then the rest of the library, up to the daily limit.
          </Text>
        </div>
        <Button variant="primary" loading={saving} leading={<Save size={14} />} onClick={() => void save()}>
          {saved ? 'saved' : 'save'}
        </Button>
      </div>
      {error && <Text variant="muted">{error}</Text>}
      <div className="acq__settings-row">
        <Field
          label="languages"
          hint={
            o?.from?.setting
              ? o.from.scope === 'deployment'
                ? `set for acquire (${o.from.setting})`
                : `set for the whole platform (${o.from.setting})`
              : undefined
          }
        >
          <Text as="div">{o?.languages.length ? o.languages.map((l) => l.name).join(', ') : '—'}</Text>
        </Field>
        <Field label="source" hint="set in subtitles.opensubtitles.*">
          <Text as="div">{account || '—'}</Text>
        </Field>
        <Field
          label="automatic downloads a day"
          hint="the daily limit for automatic downloads (subtitles.dailyBudget); the rest of the account's downloads are for versions you pick"
        >
          <Text as="div">{o ? `${o.budget.daily} · ${o.budget.used} used today` : '—'}</Text>
        </Field>
      </div>
      <Field
        label="downloading"
        hint="on: the best match in each language is downloaded, up to the daily limit. off: titles are still searched, and only what you find or pick is downloaded."
      >
        <Switch
          checked={draft.auto}
          onChange={(e) => setDraft({ ...draft, auto: e.currentTarget.checked })}
          label={draft.auto ? 'downloads on its own' : 'downloads only what you ask for'}
        />
      </Field>
      <Field
        label="machine translations"
        hint="subtitles a source marks as machine- or AI-translated. off: never downloaded automatically, but you can still pick one."
      >
        <Switch
          checked={draft.allowMachineTranslated}
          onChange={(e) => setDraft({ ...draft, allowMachineTranslated: e.currentTarget.checked })}
          label={draft.allowMachineTranslated ? 'downloaded like any other' : 'never downloaded automatically'}
        />
      </Field>
      <Divider />
    </div>
  )
}

function QualityProfileSettings({ api, admin }: { api: Api; admin: boolean }) {
  const [profiles, setProfiles] = useState<QualityProfile[]>([])
  const [draft, setDraft] = useState<QualityProfile | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    api
      .profiles()
      .then((ps) => {
        setProfiles(ps)
        setDraft(ps.find((p) => p.isDefault) || ps[0] || null)
      })
      .catch((e) => setError(String(e.message || e)))
  }, [api])

  if (error) return <Text variant="muted">{error}</Text>
  if (!draft) return <Text variant="muted">no quality profile configured.</Text>

  const cfg = draft.config
  const set = (patch: Partial<QualityProfile['config']>) =>
    setDraft({ ...draft, config: { ...cfg, ...patch } })

  async function save() {
    if (!draft) return
    setSaving(true)
    setError('')
    try {
      await api.saveProfile(draft)
      setSaved(true)
      setTimeout(() => setSaved(false), 2500)
    } catch (e) {
      setError(String((e as Error).message || e))
    } finally {
      setSaving(false)
    }
  }

  // Resolutions are an ORDERED preference, so moving one changes which wins.
  function moveResolution(r: string, dir: -1 | 1) {
    const list = [...cfg.resolutions]
    const i = list.indexOf(r)
    if (i < 0) return
    const j = i + dir
    if (j < 0 || j >= list.length) return
    ;[list[i], list[j]] = [list[j], list[i]]
    set({ resolutions: list })
  }

  function toggleResolution(r: string) {
    const list = cfg.resolutions.includes(r)
      ? cfg.resolutions.filter((x) => x !== r)
      : [...cfg.resolutions, r]
    set({ resolutions: list })
  }

  return (
    <div className="acq__settings">
      <div className="acq__settings-head">
        <div>
          <span className="acq__mono">{draft.name}</span>{' '}
          {draft.isDefault && <Badge tone="green">default</Badge>}
          <Text variant="muted" as="div">
            {profiles.length} profile{profiles.length === 1 ? '' : 's'} · this one decides what
            auto-grab picks.
          </Text>
        </div>
        {admin && (
          <Button variant="primary" loading={saving} leading={<Save size={14} />} onClick={() => void save()}>
            {saved ? 'saved' : 'save'}
          </Button>
        )}
      </div>

      <Field label="prefer protocol" hint="which kind of source wins when both are available">
        <Select
          value={cfg.preferProtocol}
          onChange={(e) => set({ preferProtocol: e.currentTarget.value })}
          options={[
            { label: 'usenet (NZB first)', value: 'usenet' },
            { label: 'torrent first', value: 'torrent' },
            { label: 'no preference', value: 'any' },
          ]}
        />
      </Field>

      <Field
        label="resolutions"
        hint="ordered: the first one listed wins. unticked resolutions are allowed but never preferred."
      >
        <div className="acq__reslist">
          {RESOLUTIONS.map((r) => {
            const on = cfg.resolutions.includes(r)
            const rank = cfg.resolutions.indexOf(r)
            return (
              <div className="acq__resrow" key={r}>
                <Checkbox checked={on} onChange={() => toggleResolution(r)} label={r} />
                {on && (
                  <>
                    <Badge tone={rank === 0 ? 'green' : 'neutral'}>#{rank + 1}</Badge>
                    <Button size="sm" variant="ghost" onClick={() => moveResolution(r, -1)}>
                      ↑
                    </Button>
                    <Button size="sm" variant="ghost" onClick={() => moveResolution(r, 1)}>
                      ↓
                    </Button>
                  </>
                )}
              </div>
            )
          })}
        </div>
      </Field>

      <Field label="preferred codecs" hint="comma separated, e.g. x265, hevc">
        <Input
          value={cfg.preferredCodecs.join(', ')}
          onChange={(e) => set({ preferredCodecs: splitList(e.currentTarget.value) })}
        />
      </Field>

      <Field label="reject terms" hint="a release whose name contains one of these is never grabbed">
        <Input
          value={cfg.rejectTerms.join(', ')}
          onChange={(e) => set({ rejectTerms: splitList(e.currentTarget.value) })}
        />
      </Field>

      <div className="acq__settings-row">
        <Field label="min size (MB)" hint="anything smaller is treated as junk">
          <Input
            type="number"
            value={String(cfg.minSizeMb)}
            onChange={(e) => set({ minSizeMb: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field label="max size (MB)" hint="keeps 70 GB remuxes out">
          <Input
            type="number"
            value={String(cfg.maxSizeMb)}
            onChange={(e) => set({ maxSizeMb: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field label="min seeders" hint="torrents only">
          <Input
            type="number"
            value={String(cfg.minSeeders)}
            onChange={(e) => set({ minSeeders: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
      </div>

      <Checkbox
        checked={cfg.preferHdr}
        onChange={(e) => set({ preferHdr: e.currentTarget.checked })}
        label="prefer HDR / Dolby Vision when available"
      />
    </div>
  )
}

/**
 * How far TVmaze's air times are of the series that run, as the server counts
 * them: "TVmaze's air times: 790 of the 814 series that run read; 20 not known
 * to TVmaze …; 4 not read yet …". Nothing without a schedule source to ask.
 */
function airTimesLine(st: AirTimesStatus | undefined): string {
  if (!st || !st.on) return ''
  const parts: string[] = []
  if (st.running === 0) parts.push('no series that runs is tracked yet')
  else parts.push(`${st.read} of the ${st.running} series that run read`)
  if (st.unknown) parts.push(`${st.unknown} not known to TVmaze, told by their air date`)
  if (st.pending) {
    const earlier = st.earlier ?? 0
    const never = st.pending - earlier
    const what = [
      never ? `${never} not read yet` : '',
      earlier ? `${earlier} read by an earlier version of the rules, read again` : '',
    ]
      .filter(Boolean)
      .join(', ')
    parts.push(
      `${what} — nothing of them is grabbed on its own until they are, on the next refreshes` +
        (st.lastError ? ` (${st.lastError})` : ''),
    )
  }
  if (st.held) {
    const moved = st.heldMoved ? `, ${st.heldMoved} of them after TMDB moved ${st.heldMoved === 1 ? 'it' : 'them'}, until TVmaze is read again` : ''
    parts.push(
      `${st.held} ${st.held === 1 ? 'episode' : 'episodes'} held — not grabbed on ${st.held === 1 ? 'its' : 'their'} own until TVmaze dates ${st.held === 1 ? 'it' : 'them'} as TMDB does, or ${st.held === 1 ? 'it has' : 'they have'} an air time${moved}`,
    )
  }
  if (st.failingEnded) parts.push(`TVmaze did not answer for ${st.failingEnded} series that ended, when last asked`)
  return "TVmaze's air times: " + parts.join('; ')
}

/** How recently an episode aired to count as new, as the draft says or, while it says none, as the server does. */
function newDays(s: SearchSettings): number {
  return s.newWithinDays > 0 ? s.newWithinDays : 14
}

function splitList(v: string): string[] {
  return v
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean)
}
