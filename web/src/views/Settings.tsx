// Settings: how acquire searches and grabs, how requests are approved, the subtitles (their languages, their source and
// whether they come on their own) and the quality profile that decides which release wins.
//
// A setting is a name and its control: an option that waits for the save is a checkbox whose label is the setting's
// name; a hint is one short line that says what the value means. What a section does as a whole is one sentence under
// its heading, which leads to its part of the docs. Each section is a form with its footer at its end (components/
// SettingsForm.tsx). Words are in lib/words.ts.
import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { Badge, Button, Checkbox, Facts, Field, Input, Select, Text, TextLink } from '@nalet/design-system'
import {
  ApiError,
  type Api,
  type QualityProfile,
  type RequestPerson,
  type RequestRule,
  type RequestSettings,
  type SearchSettings,
  type SubtitleOverview,
  type SubtitleSettings,
} from '../lib/api'
import { ActionDialog } from '../components/ActionDialog'
import { SettingsForm, differs, savedToast } from '../components/SettingsForm'
import { FailureBanner, Loading, LoadFailed, NothingYet } from '../components/States'
import { failureOf, type Failure } from '../lib/states'
import { airTimesFacts, docsLink, languageFacts, subtitleSourceFacts, type DocsSource } from '../lib/settings'
import { words } from '../lib/words'

const W = words.settings

/** Where the docs are and which commit runs, as the server says (`/api/config`); the headings' links are built from it. */
const DocsContext = createContext<DocsSource | null>(null)

/**
 * A section's head: its name, which leads to its part of the docs, the one sentence that says what the section does as
 * a whole. Saving is the footer's of the form under it.
 */
function SectionHead({ title, intro, docs }: { title: ReactNode; intro?: string; docs: string }) {
  const href = docsLink(docs, useContext(DocsContext))
  return (
    <div className="acq__settings-head">
      <div>
        <span className="acq__mono">
          {href ? (
            <TextLink href={href} target="_blank" rel="noreferrer">
              {title}
            </TextLink>
          ) : (
            title
          )}
        </span>
        {intro && (
          <Text variant="muted" as="div">
            {intro}
          </Text>
        )}
      </div>
    </div>
  )
}

/** A section whose first read failed: its heading stays, the failed state stands under it. */
function SectionFailed({ title, docs, failure, onRetry }: { title: ReactNode; docs: string; failure: Failure; onRetry: () => void }) {
  return (
    <div className="acq__settings">
      <SectionHead title={title} docs={docs} />
      <LoadFailed failure={failure} onRetry={onRetry} />
    </div>
  )
}

const RESOLUTIONS = ['2160p', '1080p', '720p', '480p']

export function Settings({ api, admin, onChanged, docs }: { api: Api; admin: boolean; onChanged?: () => void; docs?: DocsSource | null }) {
  return (
    <DocsContext.Provider value={docs ?? null}>
      <div className="acq__settings-stack">
        {admin && <SearchAndGrab api={api} onChanged={onChanged} />}
        {admin && <Requests api={api} />}
        {admin && <Subtitles api={api} />}
        <QualityProfileSettings api={api} admin={admin} />
      </div>
    </DocsContext.Provider>
  )
}

/**
 * The search and grab policy. It used to be deployment environment only; the
 * environment now just seeds it. Two switches say what is grabbed on its own:
 * the new things (what aired in the last days, what was requested), and
 * everything missing. Switching either on while series that run have no air
 * times from TVmaze yet asks the admin to confirm it first.
 */
function SearchAndGrab({ api, onChanged }: { api: Api; onChanged?: () => void }) {
  const [draft, setDraft] = useState<SearchSettings | null>(null)
  // the values as the server has them: the form is clean when the draft equals them
  const [stored, setStored] = useState<SearchSettings | null>(null)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState<Failure | null>(null)
  const [saving, setSaving] = useState(false)
  // the save the server asks a second yes for: its reason, its token, and the settings that were sent
  const [asking, setAsking] = useState<{ reason: string; token: string; draft: SearchSettings } | null>(null)
  const confirmed = useRef(false)
  const opener = useRef<HTMLElement | null>(null)

  const load = useCallback(() => {
    setError(null)
    api
      .searchSettings()
      .then((s) => {
        setDraft(s)
        setStored(s)
      })
      .catch((e) => setError(failureOf(e)))
  }, [api])
  useEffect(load, [load])

  if (error && !draft) return <SectionFailed title={W.searchAndGrab.title} docs={W.searchAndGrab.docs} failure={error} onRetry={load} />
  if (!draft) return <Loading />

  function done(s: SearchSettings) {
    setDraft(s)
    setStored(s)
    savedToast()
    // the grab policy is a setup part: its mark is read again
    onChanged?.()
  }

  function cancel() {
    setDraft(stored)
    setFields({})
    setError(null)
  }

  async function save() {
    if (!draft) return
    // the save button is off while it saves, which drops the focus: the dialog gives it back to this button
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    setSaving(true)
    setError(null)
    setFields({})
    try {
      done(await api.saveSearchSettings(draft, ''))
    } catch (e) {
      // A refusal an admin may confirm: its reason is shown in a dialog, and on a yes the save goes again with its token.
      if (e instanceof ApiError && e.status === 409 && e.confirm) {
        confirmed.current = false
        setAsking({ reason: e.message, token: e.confirm, draft })
      } else {
        if (e instanceof ApiError && e.status === 422) setFields(e.fields)
        setError(failureOf(e))
      }
    } finally {
      setSaving(false)
    }
  }

  const A = W.searchAndGrab
  const airTimes = draft.airTimes === 'tvmaze' ? airTimesFacts(draft.airTimesStatus) : []

  return (
    <SettingsForm dirty={differs(draft, stored)} saving={saving} onSave={() => void save()} onCancel={cancel}>
      <SectionHead title={A.title} intro={A.intro} docs={A.docs} />
      {error && <FailureBanner failure={error} onDismiss={() => setError(null)} />}
      <div className="acq__settings-row">
        <Field label={A.searchFirst.label} error={fields.preferProtocol} hint={A.searchFirst.hint}>
          <Select
            value={draft.preferProtocol}
            onChange={(e) =>
              setDraft({ ...draft, preferProtocol: e.currentTarget.value as SearchSettings['preferProtocol'] })
            }
            options={[
              { label: A.searchFirst.usenet, value: 'usenet' },
              { label: A.searchFirst.torrent, value: 'torrent' },
            ]}
          />
        </Field>
        <Field label={A.floor.label} error={fields.storageFloorGb} hint={A.floor.hint}>
          <Input
            type="number"
            value={String(draft.storageFloorGb)}
            onChange={(e) => setDraft({ ...draft, storageFloorGb: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field label={A.concurrent.label} error={fields.maxConcurrentGrabs} hint={A.concurrent.hint}>
          <Input
            type="number"
            value={String(draft.maxConcurrentGrabs)}
            onChange={(e) => setDraft({ ...draft, maxConcurrentGrabs: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
      </div>
      <div className="acq__settings-row">
        <Field error={fields.autoGrabNew} hint={A.grabNew.hint}>
          <Checkbox
            checked={draft.autoGrabNew}
            onChange={(e) => setDraft({ ...draft, autoGrabNew: e.currentTarget.checked })}
            label={A.grabNew.label}
          />
        </Field>
        <Field label={A.newWithin.label} error={fields.newWithinDays} hint={A.newWithin.hint}>
          <Input
            type="number"
            value={String(draft.newWithinDays)}
            onChange={(e) => setDraft({ ...draft, newWithinDays: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field label={A.delayDate.label} error={fields.airDelayHours} hint={A.delayDate.hint}>
          <Input
            type="number"
            value={String(draft.airDelayHours)}
            onChange={(e) => setDraft({ ...draft, airDelayHours: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
      </div>
      <div className="acq__settings-row">
        <Field label={A.airTimes.label} error={fields.airTimes} hint={A.airTimes.hint}>
          <Select
            value={draft.airTimes}
            onChange={(e) => setDraft({ ...draft, airTimes: e.currentTarget.value as SearchSettings['airTimes'] })}
            options={[
              { label: A.airTimes.tvmaze, value: 'tvmaze' },
              { label: A.airTimes.off, value: 'off' },
            ]}
          />
        </Field>
        <Field label={A.delayStamp.label} error={fields.airDelayAfterAirstampMinutes} hint={A.delayStamp.hint}>
          <Input
            type="number"
            value={String(draft.airDelayAfterAirstampMinutes)}
            onChange={(e) => setDraft({ ...draft, airDelayAfterAirstampMinutes: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
      </div>
      {airTimes.length > 0 && <Facts aria-label={W.airTimes.label} items={airTimes} columns={3} />}
      {draft.airTimes === 'tvmaze' && draft.airTimesStatus?.on && draft.airTimesStatus.warning && (
        <Text variant="muted" as="div">
          {draft.airTimesStatus.warning}
        </Text>
      )}
      <Field error={fields.autoGrab} hint={A.everything.hint}>
        <Checkbox
          checked={draft.autoGrab}
          onChange={(e) => setDraft({ ...draft, autoGrab: e.currentTarget.checked })}
          label={A.everything.label}
        />
      </Field>
      {asking && (
        <ActionDialog
          title={words.dialog.saveSettings.title}
          facts={[{ id: 'confirmation', name: words.dialog.names.confirmation, value: words.dialog.saveSettings.needed }]}
          details={asking.reason}
          verb={words.dialog.saveSettings.verb}
          onClose={() => {
            // left without the second yes, the save did not happen: the reason stands over the form, as it did
            if (!confirmed.current) setError({ cause: 'failed', detail: asking.reason })
            setAsking(null)
            requestAnimationFrame(() => opener.current?.focus())
          }}
          onConfirm={async () => {
            try {
              const s = await api.saveSearchSettings(asking.draft, asking.token)
              confirmed.current = true
              done(s)
            } catch (e) {
              // errors per field: the dialog is left, the form marks every field the answer names and shows the failure, as the first save does
              if (e instanceof ApiError && e.status === 422) {
                setFields(e.fields)
                setError(failureOf(e))
                confirmed.current = true
                return
              }
              throw e
            }
          }}
        />
      )}
    </SettingsForm>
  )
}

/**
 * How requests are taken: approved at once whoever makes them in the
 * console, by rules within their limits, or — the default — awaiting an
 * admin's approval when someone who is not an admin makes one.
 */
function Requests({ api }: { api: Api }) {
  const [draft, setDraft] = useState<RequestSettings | null>(null)
  const [stored, setStored] = useState<RequestSettings | null>(null)
  const [people, setPeople] = useState<RequestPerson[]>([])
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState<Failure | null>(null)
  const [saving, setSaving] = useState(false)

  const load = useCallback(() => {
    setError(null)
    api
      .requestSettings()
      .then((s) => {
        setDraft(s)
        setStored(s)
      })
      .catch((e) => setError(failureOf(e)))
    api
      .requestPeople()
      .then(setPeople)
      .catch(() => undefined)
  }, [api])
  useEffect(load, [load])

  if (error && !draft) return <SectionFailed title={W.requests.title} docs={W.requests.docs} failure={error} onRetry={load} />
  if (!draft) return <Loading />

  async function save() {
    if (!draft) return
    setSaving(true)
    setError(null)
    setFields({})
    try {
      const s = await api.saveRequestSettings(draft)
      setDraft(s)
      setStored(s)
      savedToast()
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) setFields(e.fields)
      setError(failureOf(e))
    } finally {
      setSaving(false)
    }
  }

  function cancel() {
    setDraft(stored)
    setFields({})
    setError(null)
  }

  const setRule = (i: number, patch: Partial<RequestRule>) =>
    setDraft({ ...draft, rules: draft.rules.map((r, j) => (j === i ? { ...r, ...patch } : r)) })
  const addRule = () => setDraft({ ...draft, rules: [...draft.rules, newRule()] })
  const removeRule = (i: number) => setDraft({ ...draft, rules: draft.rules.filter((_, j) => j !== i) })

  const Q = W.requests
  return (
    <SettingsForm dirty={differs(draft, stored)} saving={saving} onSave={() => void save()} onCancel={cancel}>
      <SectionHead title={Q.title} intro={Q.intro} docs={Q.docs} />
      {error && <FailureBanner failure={error} onDismiss={() => setError(null)} />}
      <Field label={Q.approval.label} hint={Q.approval.hint}>
        <Checkbox
          checked={draft.autoApprove}
          onChange={(e) => setDraft({ ...draft, autoApprove: e.currentTarget.checked })}
          label={Q.approval.at}
        />
      </Field>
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
      <Text variant="muted" as="div">
        {Q.overLimit}
      </Text>
      <div>
        <Button variant="default" onClick={addRule}>
          {Q.rule.add}
        </Button>
      </div>
    </SettingsForm>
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
  const R = W.requests.rule
  return (
    <div className="acq__settings">
      <div className="acq__settings-row">
        <Field label={R.name.label} error={fields.name} hint={R.name.hint}>
          <Input value={rule.name} onChange={(e) => onChange({ name: e.currentTarget.value })} />
        </Field>
        <Field error={fields.enabled}>
          <Checkbox checked={rule.enabled} onChange={(e) => onChange({ enabled: e.currentTarget.checked })} label={R.active.label} />
        </Field>
      </div>
      <div className="acq__settings-row">
        <Field label={R.appliesTo.label} error={fields.who} hint={R.appliesTo.hint}>
          <Select
            value={rule.who}
            onChange={(e) => onChange({ who: e.currentTarget.value as RequestRule['who'] })}
            options={[
              { label: R.appliesTo.people, value: 'people' },
              { label: R.appliesTo.everybody, value: 'everybody' },
            ]}
          />
        </Field>
        <Field label={R.kinds.label} error={fields.kinds}>
          <div className="acq__reslist">
            <Checkbox checked={rule.kinds.includes('movie')} onChange={() => toggleKind('movie')} label={R.kinds.movies} />
            <Checkbox checked={rule.kinds.includes('series')} onChange={() => toggleKind('series')} label={R.kinds.series} />
          </div>
        </Field>
      </div>
      {rule.who === 'people' && (
        <Field label={R.people.label} error={fields.people} hint={R.people.hint}>
          <div className="acq__reslist">
            {listed.length === 0 && <Text variant="muted">{R.people.none}</Text>}
            {listed.map((p) => (
              <Checkbox key={p.sub} checked={named.has(p.sub)} onChange={() => togglePerson(p.sub)} label={p.name || p.sub} />
            ))}
          </div>
        </Field>
      )}
      <div className="acq__settings-row">
        <Field label={R.perPerson.label} error={fields.perWeek} hint={R.perPerson.hint}>
          <Input
            type="number"
            value={String(rule.perWeek)}
            onChange={(e) => onChange({ perWeek: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field label={R.maxSeasons.label} error={fields.maxSeasons} hint={R.maxSeasons.hint}>
          <Input
            type="number"
            value={String(rule.maxSeasons)}
            onChange={(e) => onChange({ maxSeasons: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
      </div>
      <div className="acq__settings-row">
        <Field label={R.maxSize.label} error={fields.maxSizeGb} hint={R.maxSize.hint}>
          <Input
            type="number"
            value={String(rule.maxSizeGb)}
            onChange={(e) => onChange({ maxSizeGb: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field label={R.maxQuality.label} error={fields.maxResolution} hint={R.maxQuality.hint}>
          <Select
            value={rule.maxResolution}
            onChange={(e) => onChange({ maxResolution: e.currentTarget.value as RequestRule['maxResolution'] })}
            options={[{ label: R.maxQuality.any, value: '' }, ...RESOLUTIONS.map((r) => ({ label: r, value: r }))]}
          />
        </Field>
      </div>
      <div>
        <Button variant="ghost" onClick={onRemove}>
          {R.remove}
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
  const [stored, setStored] = useState<SubtitleSettings | null>(null)
  const [overview, setOverview] = useState<SubtitleOverview | null>(null)
  const [error, setError] = useState<Failure | null>(null)
  const [saving, setSaving] = useState(false)

  const load = useCallback(() => {
    setError(null)
    api
      .subtitleSettings()
      .then((s) => {
        setDraft(s)
        setStored(s)
      })
      .catch((e) => setError(failureOf(e)))
    api
      .subtitleOverview()
      .then(setOverview)
      .catch(() => undefined)
  }, [api])
  useEffect(load, [load])

  if (error && !draft) return <SectionFailed title={W.subtitles.title} docs={W.subtitles.docs} failure={error} onRetry={load} />
  if (!draft) return <Loading />

  async function save() {
    if (!draft) return
    setSaving(true)
    setError(null)
    try {
      const s = await api.saveSubtitleSettings(draft)
      setDraft(s)
      setStored(s)
      savedToast()
    } catch (e) {
      setError(failureOf(e))
    } finally {
      setSaving(false)
    }
  }

  function cancel() {
    setDraft(stored)
    setError(null)
  }

  const o = overview
  const Sx = W.subtitles
  const facts = [...languageFacts(o), ...subtitleSourceFacts(o)]

  return (
    <SettingsForm dirty={differs(draft, stored)} saving={saving} onSave={() => void save()} onCancel={cancel}>
      <SectionHead title={Sx.title} intro={Sx.intro} docs={Sx.docs} />
      {error && <FailureBanner failure={error} onDismiss={() => setError(null)} />}
      {facts.length > 0 && <Facts aria-label={Sx.title} items={facts} columns={1} />}
      <Field hint={Sx.downloading.hint}>
        <Checkbox
          checked={draft.auto}
          onChange={(e) => setDraft({ ...draft, auto: e.currentTarget.checked })}
          label={Sx.downloading.label}
        />
      </Field>
      <Field hint={Sx.machine.hint}>
        <Checkbox
          checked={draft.allowMachineTranslated}
          onChange={(e) => setDraft({ ...draft, allowMachineTranslated: e.currentTarget.checked })}
          label={Sx.machine.label}
        />
      </Field>
    </SettingsForm>
  )
}

function QualityProfileSettings({ api, admin }: { api: Api; admin: boolean }) {
  const [profiles, setProfiles] = useState<QualityProfile[]>([])
  const [draft, setDraft] = useState<QualityProfile | null>(null)
  const [stored, setStored] = useState<QualityProfile | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<Failure | null>(null)
  // the profiles have been read: before that there is nothing to say of their absence
  const [read, setRead] = useState(false)

  const load = useCallback(() => {
    setError(null)
    api
      .profiles()
      .then((ps) => {
        setProfiles(ps)
        const first = ps.find((p) => p.isDefault) || ps[0] || null
        setDraft(first)
        setStored(first)
        setRead(true)
      })
      .catch((e) => setError(failureOf(e)))
  }, [api])
  useEffect(load, [load])

  if (error && !read) return <SectionFailed title={W.profile.profiles} docs={W.profile.docs} failure={error} onRetry={load} />
  if (!read) return <Loading />
  if (!draft) return <NothingYet title={W.profile.none} />

  const cfg = draft.config
  const set = (patch: Partial<QualityProfile['config']>) =>
    setDraft({ ...draft, config: { ...cfg, ...patch } })

  async function save() {
    if (!draft) return
    setSaving(true)
    setError(null)
    try {
      await api.saveProfile(draft)
      setStored(draft)
      savedToast()
    } catch (e) {
      setError(failureOf(e))
    } finally {
      setSaving(false)
    }
  }

  function cancel() {
    setDraft(stored)
    setError(null)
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

  const body = (
    <>
      <SectionHead title={draft.name} docs={W.profile.docs} />
      {error && <FailureBanner failure={error} onDismiss={() => setError(null)} />}
      <Facts
        aria-label={draft.name}
        items={[
          { id: 'profiles', name: W.profile.profiles, value: String(profiles.length) },
          { id: 'default', name: W.profile.default, value: draft.isDefault ? W.yes : W.no },
        ]}
        columns={3}
      />
      {/* someone who may not save sees the values and cannot change them: no footer, the fields stand read-only */}
      <fieldset className="acq__fieldset" disabled={!admin}>
      <Field label={W.profile.preferProtocol.label} hint={W.profile.preferProtocol.hint}>
        <Select
          value={cfg.preferProtocol}
          onChange={(e) => set({ preferProtocol: e.currentTarget.value })}
          options={[
            { label: W.profile.preferProtocol.usenet, value: 'usenet' },
            { label: W.profile.preferProtocol.torrent, value: 'torrent' },
            { label: W.profile.preferProtocol.any, value: 'any' },
          ]}
        />
      </Field>

      <Field label={W.profile.resolutions.label} hint={W.profile.resolutions.hint}>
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

      <Field label={W.profile.codecs.label} hint={W.profile.codecs.hint}>
        <Input
          value={cfg.preferredCodecs.join(', ')}
          onChange={(e) => set({ preferredCodecs: splitList(e.currentTarget.value) })}
        />
      </Field>

      <Field label={W.profile.reject.label} hint={W.profile.reject.hint}>
        <Input
          value={cfg.rejectTerms.join(', ')}
          onChange={(e) => set({ rejectTerms: splitList(e.currentTarget.value) })}
        />
      </Field>

      <div className="acq__settings-row">
        <Field label={W.profile.minSize.label} hint={W.profile.minSize.hint}>
          <Input
            type="number"
            value={String(cfg.minSizeMb)}
            onChange={(e) => set({ minSizeMb: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field label={W.profile.maxSize.label} hint={W.profile.maxSize.hint}>
          <Input
            type="number"
            value={String(cfg.maxSizeMb)}
            onChange={(e) => set({ maxSizeMb: Number(e.currentTarget.value) || 0 })}
          />
        </Field>
        <Field label={W.profile.minSeeders.label} hint={W.profile.minSeeders.hint}>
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
        label={W.profile.hdr}
      />
      </fieldset>
    </>
  )

  return admin ? (
    <SettingsForm dirty={differs(draft, stored)} saving={saving} onSave={() => void save()} onCancel={cancel}>
      {body}
    </SettingsForm>
  ) : (
    <div className="acq__settings">{body}</div>
  )
}

function splitList(v: string): string[] {
  return v
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean)
}
