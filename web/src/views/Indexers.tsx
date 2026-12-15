// Search sources: the newznab and torznab endpoints acquire searches, and the
// sites it searches by a site definition.
//
// acquire asks each source directly, with the source's own API key — or, for a
// site definition, the settings its definition asks for. Keys and secret
// settings are write-only here: the screen can say one is stored, never show
// it. Health comes from the searches themselves — a rejected key or a failed
// login disables a source, a rate limit, an outage or a bot challenge backs it
// off for a while; a definition the engine cannot run says why.
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import {
  ActionMenu,
  Badge,
  Banner,
  Button,
  Checkbox,
  DataTable,
  Facts,
  Field,
  Input,
  Modal,
  Select,
  StatusCell,
  Switch,
  Text,
  Textarea,
  defineStates,
  type DataTableColumn,
} from '@nalet/design-system'
import { FileCode, Plug, Plus } from 'lucide-react'
import {
  ApiError,
  type Api,
  type Caps,
  type CapsCategory,
  type DefinitionInput,
  type DefinitionSetting,
  type Source,
  type SourceInput,
  type SourceList,
} from '../lib/api'
import { ActionDialog } from '../components/ActionDialog'
import { DateOrEmpty, Empty } from '../components/Bits'
import { ago } from '../lib/format'
import { enabledFacts, keyStoredAt, protocolName, sourceFacts, sourceHealthFacts, sourceHealthOf, sourceTestFacts, type Fact } from '../lib/connections'
import { sourceHealthWords, words } from '../lib/words'
import { FailureBanner, Loading, LoadFailed, NothingYet } from '../components/States'
import { failureOf, type Failure } from '../lib/states'

const W = words.sources
const D = words.dialog

function errText(e: unknown) {
  return String((e as Error).message || e)
}

function time(iso: string | null) {
  return iso ? new Date(iso).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : ''
}

/** A source's health as the design system's Status shows it. */
export const SOURCE_HEALTH = defineStates<keyof typeof sourceHealthWords>({
  ok: { state: 'success', text: sourceHealthWords.ok },
  disabled: { state: 'neutral', text: sourceHealthWords.disabled },
  keyUnreadable: { state: 'warning', text: sourceHealthWords.keyUnreadable },
  backingOff: { state: 'warning', text: sourceHealthWords.backingOff },
  limitReached: { state: 'warning', text: sourceHealthWords.limitReached },
  failing: { state: 'warning', text: sourceHealthWords.failing },
  cannotRun: { state: 'warning', text: sourceHealthWords.cannotRun },
  loginFailed: { state: 'warning', text: sourceHealthWords.loginFailed },
  unknown: { state: 'warning', text: sourceHealthWords.unknown },
})

/** What a source's health says under its badge: why it cannot run, why its login failed, or its last error. */
function healthLine(s: Source): string {
  if (s.health.state === 'cannot-run' || s.health.state === 'login') return s.health.detail || s.health.lastError
  return s.health.lastError
}

/** How many of a definition source's secret settings are stored: "2 of 3 stored"; nothing where it needs none. */
export function secretsOf(s: Source): string {
  const secret = s.definition?.settings.filter((f) => f.secret) ?? []
  if (!secret.length) return ''
  return `${secret.filter((f) => f.set).length} of ${secret.length} stored`
}

/** The table widths (px) at and below which the low columns, and then the medium ones, move under the row. Measured in the harness: 684 px to show every column, 591 to show all but the low one. The component compares the width inside the table's border, 2 pixels under its box, so a box that shows a column is the need plus 2: each is the need less 1; swept box by box in the harness, with nothing wider than its box. A name keeps 7rem (4.5rem on a narrow table) and breaks where its cell ends past that. */
export const SOURCES_POPIN = { low: 683, medium: 590 } as const

type SourceActions = { busy: number; onToggle: (s: Source) => void; onTest: (s: Source) => void; onEdit: (s: Source) => void; onRemove: (s: Source) => void }

/** What an admin may do with a source, as the items of its menu: enable or disable (off where it cannot run), test, edit, remove. */
export function sourceActions(s: Source, a: Pick<SourceActions, 'onToggle' | 'onTest' | 'onEdit' | 'onRemove'>) {
  const A = W.actions
  return [
    { id: 'toggle', label: s.enabled ? A.disable : A.enable, disabled: s.health.state === 'cannot-run', onSelect: () => a.onToggle(s) },
    { id: 'test', label: A.test, onSelect: () => a.onTest(s) },
    { id: 'edit', label: A.edit, onSelect: () => a.onEdit(s) },
    { id: 'remove', label: A.remove, danger: true, onSelect: () => a.onRemove(s) },
  ]
}

/** The columns of the sources table: source, protocol, type, health, priority, credentials, and a menu of actions. */
export function sourceColumns(a: SourceActions): DataTableColumn<Source>[] {
  const C = W.columns
  return [
    { id: 'source', header: C.source, importance: 'high', sortable: false, cell: (s) => <span className="acq__mono">{s.name}</span> },
    { id: 'protocol', header: C.protocol, importance: 'medium', sortable: false, cell: (s) => <Badge tone={s.protocol === 'usenet' ? 'green' : 'blue'}>{protocolName(s.protocol)}</Badge> },
    { id: 'health', header: C.health, importance: 'high', sortable: false, cell: (s) => <StatusCell {...SOURCE_HEALTH[sourceHealthOf(s)]} /> },
    { id: 'type', header: C.type, importance: 'medium', sortable: false, cell: (s) => W.type[s.kind] },
    { id: 'priority', header: C.priority, align: 'right', importance: 'medium', sortable: false, cell: (s) => s.priority },
    {
      id: 'credentials',
      header: C.credentials,
      importance: 'low',
      sortable: false,
      cell: (s) =>
        s.kind === 'definition' ? (
          secretsOf(s) || <Empty read={W.noSecrets} />
        ) : s.apiKey.set ? (
          <Badge tone="green">{W.credentials.stored}</Badge>
        ) : (
          W.credentials.none
        ),
    },
    {
      id: 'actions',
      header: <span className="acq__sr">{C.actions}</span>,
      align: 'right',
      width: 44,
      sortable: false,
      cell: (s) => <ActionMenu label={`${C.actions} ${s.name}`} loading={a.busy === s.id} items={sourceActions(s, a)} />,
    },
  ]
}

export function Indexers({
  api,
  admin,
  preferProtocol,
  onChanged,
}: {
  api: Api
  admin: boolean
  preferProtocol: 'usenet' | 'torrent'
  onChanged: () => void
}) {
  const [list, setList] = useState<SourceList | null>(null)
  // the last read's failure (the list on screen stays), and the failure of a send
  const [loadFailure, setLoadFailure] = useState<Failure | null>(null)
  const [failure, setFailure] = useState<Failure | null>(null)
  const [note, setNote] = useState('')
  const [editing, setEditing] = useState<Source | 'new' | null>(null)
  const [adding, setAdding] = useState(false)
  // The source just added from a definition: its dialog turns it on when saved.
  const [added, setAdded] = useState(0)
  const [busy, setBusy] = useState(0)
  const [tests, setTests] = useState<Record<number, Fact[]>>({})

  const load = useCallback(async () => {
    try {
      setList(await api.sources())
      setLoadFailure(null)
    } catch (e) {
      setLoadFailure(failureOf(e))
    }
  }, [api])

  useEffect(() => {
    if (admin) void load()
  }, [admin, load])

  async function changed(msg = '') {
    setNote(msg)
    await load()
    onChanged()
  }

  async function toggle(s: Source) {
    setBusy(s.id)
    setNote('')
    setFailure(null)
    try {
      await api.updateSource(s.id, toInput(s, { enabled: !s.enabled }), s.revision)
      await changed()
    } catch (e) {
      setFailure(failureOf(e))
    } finally {
      setBusy(0)
    }
  }

  // the source whose removing is asked for
  const [removing, setRemoving] = useState<Source | null>(null)

  // remove a source; it throws where it failed
  async function remove(s: Source) {
    setBusy(s.id)
    try {
      await api.deleteSource(s.id, s.revision)
      await changed()
    } finally {
      setBusy(0)
    }
  }

  async function test(s: Source) {
    setTests((t) => ({ ...t, [s.id]: [{ id: 'result', name: W.test.result, value: words.clients.test.testing }] }))
    try {
      const r = await api.testStoredSource(s.id)
      setTests((t) => ({ ...t, [s.id]: sourceTestFacts(r) }))
      await load()
    } catch (e) {
      setTests((t) => ({ ...t, [s.id]: [{ id: 'error', name: W.test.error, value: errText(e) }] }))
    }
  }

  if (!admin) return <Text variant="muted">{W.onlyAdmin}</Text>
  if (loadFailure && !list) return <LoadFailed failure={loadFailure} onRetry={() => void load()} />
  if (!list) return <Loading />

  const columns = sourceColumns({
    busy,
    onToggle: (s) => void toggle(s),
    onTest: (s) => void test(s),
    onEdit: setEditing,
    onRemove: setRemoving,
  })
  const details = (s: Source): ReactNode => (
    <Facts
      items={[
        ...sourceFacts(s).map((f) => ({ id: f.id, name: f.name, value: f.value })),
        ...(keyStoredAt(s) ? [{ id: 'stored', name: W.columns.stored, value: <DateOrEmpty value={keyStoredAt(s)} read={W.noDate} /> }] : []),
        ...sourceHealthFacts(s, time).map((f) => ({ id: 'health-' + f.id, name: f.name, value: f.value })),
        ...(healthLine(s) ? [{ id: 'reason', name: W.facts.reason, value: healthLine(s) }] : []),
        ...(tests[s.id] ?? []).map((f) => ({ id: 'test-' + f.id, name: f.name, value: f.value })),
      ]}
    />
  )

  return (
    <>
      <div className="acq__settings-head" style={{ maxWidth: 'none', marginBottom: 'var(--s-3)' }}>
        <Facts
          columns={3}
          items={[
            { id: 'asked', name: W.asked.name, value: W.asked[preferProtocol] },
            ...enabledFacts(list.sources),
            { id: 'key', name: W.key, value: list.keyConfigured ? W.set : W.notSet },
          ]}
        />
        <div className="acq__actions">
          <Button variant="ghost" leading={<FileCode size={14} />} onClick={() => setAdding(true)}>
            add from a site definition
          </Button>
          <Button variant="primary" leading={<Plus size={14} />} onClick={() => setEditing('new')}>
            {W.add}
          </Button>
        </div>
      </div>
      <Text variant="muted" as="p">
        {W.intro}
      </Text>
      {failure && <FailureBanner failure={failure} onDismiss={() => setFailure(null)} />}
      {/* a refresh that failed over the list on screen: the list stays, the banner says why it may be old */}
      {loadFailure && <FailureBanner failure={loadFailure} onRetry={() => void load()} />}
      {note && <Text variant="muted">{note}</Text>}
      <DataTable<Source>
        aria-label={W.tableLabel}
        columns={columns}
        rows={list.sources}
        rowKey={(s) => String(s.id)}
        manualSort
        popinBelow={SOURCES_POPIN}
        rowDetails={details}
        hasRowDetails={() => true}
        dense
        className="acq-list acq-list--tight"
        empty={
          <NothingYet
            title={W.empty}
            action={
              <Button leading={<Plus size={14} />} onClick={() => setEditing('new')}>
                {W.add}
              </Button>
            }
          />
        }
      />
      {removing && (
        <ActionDialog
          title={D.removeSource.title}
          facts={[
            { id: 'source', name: D.names.source, value: removing.name },
            // what is deleted with it, and what is kept
            { id: 'key', name: D.names.key, value: D.removeSource.removed },
            { id: 'usage', name: D.names.usageCounters, value: D.removeSource.removed },
            { id: 'stays', name: D.names.stays, value: D.removeSource.stays },
          ]}
          verb={D.removeSource.verb}
          danger
          removes={{ table: W.tableLabel, opener: `${W.columns.actions} ${removing.name}` }}
          onClose={() => setRemoving(null)}
          onConfirm={() => remove(removing)}
        />
      )}
      {editing && (editing === 'new' || editing.kind !== 'definition') && (
        <SourceDialog
          api={api}
          source={editing === 'new' ? null : editing}
          onClose={() => setEditing(null)}
          onSaved={(msg) => {
            setEditing(null)
            void changed(msg)
          }}
        />
      )}
      {editing && editing !== 'new' && editing.kind === 'definition' && (
        <DefinitionDialog
          api={api}
          source={editing}
          added={editing.id === added}
          onClose={() => setEditing(null)}
          onSaved={(msg) => {
            setEditing(null)
            void changed(msg)
          }}
        />
      )}
      {adding && (
        <AddDefinitionDialog
          api={api}
          onClose={() => setAdding(false)}
          onAdded={(created) => {
            setAdding(false)
            void changed(`${created.name} added from its site definition — fill in its settings and test it.`)
            setAdded(created.id)
            setEditing(created)
          }}
        />
      )}
    </>
  )
}

/** toInput turns a stored source back into a write, without its key. */
function toInput(s: Source, patch: Partial<SourceInput>): SourceInput {
  return {
    name: s.name,
    protocol: s.protocol,
    baseUrl: s.baseUrl,
    apiPath: s.apiPath,
    categories: s.categories,
    priority: s.priority,
    enabled: s.enabled,
    queryLimitDay: s.queryLimitDay,
    grabLimitDay: s.grabLimitDay,
    ...patch,
  }
}

function parseIds(text: string): number[] {
  const out: number[] = []
  for (const part of text.split(/[\s,]+/)) {
    const n = Number(part)
    if (part && Number.isInteger(n) && !out.includes(n)) out.push(n)
  }
  return out
}

function parseLimit(text: string): number | null {
  const t = text.trim()
  return t === '' ? null : Number(t)
}

/** The caps categories in a newznab range (2000s movies, 5000s tv), flattened. */
function categoriesIn(caps: Caps | null | undefined, lo: number, hi: number): CapsCategory[] {
  const out: CapsCategory[] = []
  for (const c of caps?.categories ?? []) {
    if (c.id >= lo && c.id <= hi) out.push(c)
    for (const sub of c.subcats ?? []) if (sub.id >= lo && sub.id <= hi) out.push(sub)
  }
  return out
}

function CategoryField({
  label,
  text,
  onText,
  options,
  error,
}: {
  label: string
  text: string
  onText: (t: string) => void
  options: CapsCategory[]
  error?: string
}) {
  const ids = parseIds(text)
  function toggle(id: number, on: boolean) {
    const next = on ? [...ids, id] : ids.filter((x) => x !== id)
    onText(next.join(', '))
  }
  return (
    <Field
      label={label}
      error={error}
      hint={options.length ? 'from the source’s caps; empty searches every category' : 'category ids, comma separated; test to list the source’s own'}
    >
      <div className="acq__form">
        <Input value={text} onChange={(e) => onText(e.currentTarget.value)} />
        {options.length > 0 && (
          <div className="acq__scope-list" style={{ marginTop: 0 }}>
            {options.map((o) => (
              <Checkbox
                key={o.id}
                checked={ids.includes(o.id)}
                label={`${o.name} (${o.id})`}
                onChange={(e) => toggle(o.id, e.currentTarget.checked)}
              />
            ))}
          </div>
        )}
      </div>
    </Field>
  )
}

function SourceDialog({
  api,
  source,
  onClose,
  onSaved,
}: {
  api: Api
  source: Source | null
  onClose: () => void
  onSaved: (note: string) => void
}) {
  const creating = source === null
  const [name, setName] = useState(source?.name || '')
  const [protocol, setProtocol] = useState<string>(source?.protocol || 'usenet')
  const [baseUrl, setBaseUrl] = useState(source?.baseUrl || '')
  const [apiPath, setApiPath] = useState(source?.apiPath || '/api')
  // Never prefilled: a stored key is only ever replaced or removed.
  const [apiKey, setApiKey] = useState('')
  const [clearKey, setClearKey] = useState(false)
  const [movie, setMovie] = useState((source?.categories.movie ?? [2000]).join(', '))
  const [tv, setTv] = useState((source?.categories.tv ?? [5000]).join(', '))
  const [priority, setPriority] = useState(String(source?.priority ?? 0))
  const [queryLimit, setQueryLimit] = useState(source?.queryLimitDay != null ? String(source.queryLimitDay) : '')
  const [grabLimit, setGrabLimit] = useState(source?.grabLimitDay != null ? String(source.grabLimitDay) : '')
  const [enabled, setEnabled] = useState(source?.enabled ?? true)
  const [caps, setCaps] = useState<Caps | null>(source?.caps ?? null)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<Fact[]>([])

  const movieOptions = useMemo(() => categoriesIn(caps, 2000, 2999), [caps])
  const tvOptions = useMemo(() => categoriesIn(caps, 5000, 5999), [caps])

  function body(): SourceInput {
    const b: SourceInput = {
      name: name.trim(),
      protocol,
      baseUrl: baseUrl.trim(),
      apiPath: apiPath.trim() || '/api',
      categories: { movie: parseIds(movie), tv: parseIds(tv) },
      priority: Number(priority) || 0,
      enabled,
      queryLimitDay: parseLimit(queryLimit),
      grabLimitDay: parseLimit(grabLimit),
    }
    if (apiKey) b.apiKey = apiKey
    else if (clearKey) b.apiKey = { clear: true }
    return b
  }

  async function save() {
    setSaving(true)
    setError('')
    setFields({})
    try {
      const res = creating ? await api.createSource(body()) : await api.updateSource(source!.id, body(), source!.revision)
      setApiKey('')
      setClearKey(false)
      onSaved(
        res.capsError
          ? `${res.name} saved, but its caps could not be read: ${res.capsError}`
          : `${res.name} saved.`,
      )
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) {
        setFields(e.fields)
        setError('check the highlighted fields.')
      } else {
        setError(errText(e))
      }
    } finally {
      setSaving(false)
    }
  }

  async function test() {
    setTesting(true)
    setTestResult([])
    setFields({})
    try {
      // An edit without a new key is tested with the stored one.
      const r = await api.testSource({ ...body(), id: source?.id })
      if (r.caps) setCaps(r.caps)
      setTestResult(sourceTestFacts(r))
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) setFields(e.fields)
      setTestResult([{ id: 'error', name: W.test.error, value: errText(e) }])
    } finally {
      setTesting(false)
    }
  }

  const stored = !!source?.apiKey.set

  return (
    <Modal
      open
      onClose={onClose}
      width={680}
      title={creating ? 'add search source' : `edit ${source!.name}`}
      footer={
        <div className="acq__actions">
          {testResult.length > 0 && <Facts items={testResult} />}
          <Button variant="ghost" loading={testing} leading={<Plug size={14} />} onClick={() => void test()}>
            test
          </Button>
          <Button variant="ghost" onClick={onClose}>
            cancel
          </Button>
          <Button variant="primary" loading={saving} onClick={() => void save()}>
            save
          </Button>
        </div>
      }
    >
      <div className="acq__form">
        {error && <Text variant="muted">{error}</Text>}
        <div className="acq__settings-row">
          <Field label="name" error={fields.name}>
            <Input value={name} onChange={(e) => setName(e.currentTarget.value)} />
          </Field>
          <Field label="protocol" error={fields.protocol}>
            <Select
              value={protocol}
              onChange={(e) => setProtocol(e.currentTarget.value)}
              options={[
                { label: 'usenet (newznab)', value: 'usenet' },
                { label: 'torrent (torznab)', value: 'torrent' },
              ]}
            />
          </Field>
        </div>

        <div className="acq__settings-row">
          <Field label="address" error={fields.baseUrl} hint="the source’s base address, without the API path or key">
            <Input value={baseUrl} placeholder="https://" onChange={(e) => setBaseUrl(e.currentTarget.value)} />
          </Field>
          <Field label="api path" error={fields.apiPath} hint="/api for most sources">
            <Input value={apiPath} onChange={(e) => setApiPath(e.currentTarget.value)} />
          </Field>
        </div>

        <Field
          label="api key"
          error={fields.apiKey}
          hint={stored ? 'a key is stored — type to replace it' : 'stored encrypted; never shown again; empty for a public source'}
        >
          <Input
            type="password"
            autoComplete="new-password"
            value={apiKey}
            placeholder={stored ? '••••••••' : ''}
            trailing={stored && !apiKey && !clearKey ? <Badge tone="green">stored</Badge> : undefined}
            onChange={(e) => {
              setApiKey(e.currentTarget.value)
              if (e.currentTarget.value) setClearKey(false)
            }}
          />
        </Field>
        {stored && !apiKey && (
          <Checkbox checked={clearKey} onChange={(e) => setClearKey(e.currentTarget.checked)} label="remove the stored key" />
        )}

        {caps && (
          <Facts
            items={[
              { id: 'server', name: W.caps.server, value: caps.server.title || W.caps.read },
              ...(caps.tvSearch.available ? [{ id: 'tvSearch', name: W.caps.tvSearch, value: caps.tvSearch.params.join(', ') }] : []),
              ...(caps.movieSearch.available ? [{ id: 'movieSearch', name: W.caps.movieSearch, value: caps.movieSearch.params.join(', ') }] : []),
            ]}
          />
        )}
        <CategoryField label="movie categories" text={movie} onText={setMovie} options={movieOptions} error={fields.categories} />
        <CategoryField label="tv categories" text={tv} onText={setTv} options={tvOptions} />

        <div className="acq__settings-row">
          <Field label="priority" error={fields.priority} hint="lower is asked first">
            <Input type="number" value={priority} onChange={(e) => setPriority(e.currentTarget.value)} />
          </Field>
          <Field label="queries per day" error={fields.queryLimitDay} hint="empty for no limit">
            <Input type="number" value={queryLimit} onChange={(e) => setQueryLimit(e.currentTarget.value)} />
          </Field>
          <Field label="downloads per day" error={fields.grabLimitDay} hint="empty for no limit">
            <Input type="number" value={grabLimit} onChange={(e) => setGrabLimit(e.currentTarget.value)} />
          </Field>
        </div>
        <Switch checked={enabled} onChange={(e) => setEnabled(e.currentTarget.checked)} label="enabled" />
      </div>
    </Modal>
  )
}

/** A definition's info text as plain text: its markup dropped, never rendered. */
function plain(text: string | undefined): string {
  return (text ?? '')
    .replace(/<[^>]*>/g, '')
    .replace(/&nbsp;/g, ' ')
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&')
}

/** Add a source from a site definition: its YAML pasted, or picked from a file. */
function AddDefinitionDialog({
  api,
  onClose,
  onAdded,
}: {
  api: Api
  onClose: () => void
  onAdded: (created: Source) => void
}) {
  const [yaml, setYaml] = useState('')
  const [error, setError] = useState('')
  const [problems, setProblems] = useState<string[]>([])
  const [saving, setSaving] = useState(false)
  const file = useRef<HTMLInputElement>(null)

  async function pick(f: File | undefined) {
    if (!f) return
    if (f.size > 1 << 20) {
      setError('the file is larger than 1 MiB — that is no site definition.')
      return
    }
    setYaml(await f.text())
    setError('')
    setProblems([])
  }

  async function add() {
    setSaving(true)
    setError('')
    setProblems([])
    try {
      onAdded(await api.createDefinitionSource({ definition: yaml }))
    } catch (e) {
      if (e instanceof ApiError && e.status === 400) {
        setError('the site definition cannot be read:')
        setProblems(e.problems)
      } else if (e instanceof ApiError && e.status === 422) {
        setError(Object.values(e.fields).join('; ') || errText(e))
      } else {
        setError(errText(e))
      }
    } finally {
      setSaving(false)
    }
  }

  return (
    <Modal
      open
      onClose={onClose}
      width={760}
      title="add from a site definition"
      footer={
        <div className="acq__actions">
          <Button variant="ghost" onClick={onClose}>
            cancel
          </Button>
          <Button variant="primary" loading={saving} disabled={!yaml.trim()} onClick={() => void add()}>
            add
          </Button>
        </div>
      }
    >
      <div className="acq__form">
        <Text variant="muted" as="p">
          {W.addIntro}
        </Text>
        {error && (
          <Banner state="error">
            {error}
            {problems.length > 0 && (
              <ul className="acq__sub">
                {problems.map((p) => (
                  <li key={p}>{p}</li>
                ))}
              </ul>
            )}
          </Banner>
        )}
        <Field label="definition" hint="YAML, as the community's collection writes it">
          <Textarea
            rows={14}
            value={yaml}
            spellCheck={false}
            placeholder={'id: …\nname: …\nlinks:\n  - https://…'}
            onChange={(e) => setYaml(e.currentTarget.value)}
          />
        </Field>
        <div>
          <input
            ref={file}
            type="file"
            accept=".yml,.yaml,text/yaml,application/yaml"
            style={{ display: 'none' }}
            onChange={(e) => void pick(e.currentTarget.files?.[0])}
          />
          <Button variant="ghost" size="sm" leading={<FileCode size={14} />} onClick={() => file.current?.click()}>
            pick a .yml file
          </Button>
        </div>
      </div>
    </Modal>
  )
}

/** One setting of a definition's form, as the console edits it. */
function SettingField({
  f,
  value,
  clear,
  error,
  onValue,
  onClear,
}: {
  f: DefinitionSetting
  value: string | boolean | undefined
  clear: boolean
  error?: string
  onValue: (v: string | boolean) => void
  onClear: (c: boolean) => void
}) {
  const label = f.label || f.name
  if (f.type.startsWith('info')) {
    const text = plain(f.default)
    if (!text) return null
    return (
      <Text variant="muted" as="div">
        {label !== f.name ? `${label}: ` : ''}
        {text}
      </Text>
    )
  }
  if (f.type === 'checkbox') {
    return <Checkbox checked={value === true || value === 'true'} onChange={(e) => onValue(e.currentTarget.checked)} label={label} />
  }
  if (f.type === 'select') {
    return (
      <Field label={label} error={error}>
        <Select
          value={String(value ?? '')}
          onChange={(e) => onValue(e.currentTarget.value)}
          options={(f.options ?? []).map((o) => ({ label: o.label || o.value, value: o.value }))}
        />
      </Field>
    )
  }
  if (f.secret) {
    // Never prefilled: a stored secret is only ever replaced or removed.
    const typed = typeof value === 'string' ? value : ''
    return (
      <>
        <Field
          label={label}
          error={error}
          hint={f.set ? `stored${f.updatedAt ? ' ' + ago(f.updatedAt) : ''} — type to replace it` : 'stored encrypted; never shown again'}
        >
          <Input
            type="password"
            autoComplete="new-password"
            value={typed}
            placeholder={f.set ? '••••••••' : ''}
            trailing={f.set && !typed && !clear ? <Badge tone="green">stored</Badge> : undefined}
            onChange={(e) => {
              onValue(e.currentTarget.value)
              if (e.currentTarget.value) onClear(false)
            }}
          />
        </Field>
        {f.set && !typed && (
          <Checkbox checked={clear} onChange={(e) => onClear(e.currentTarget.checked)} label={`remove the stored ${label.toLowerCase()}`} />
        )}
      </>
    )
  }
  return (
    <Field label={label} error={error}>
      <Input value={String(value ?? '')} onChange={(e) => onValue(e.currentTarget.value)} />
    </Field>
  )
}

/** Edit a definition source: its link, its settings, what it searches; and test it. */
function DefinitionDialog({
  api,
  source,
  added = false,
  onClose,
  onSaved,
}: {
  api: Api
  source: Source
  /** Just added: stored off until its settings are in, it is on when they are saved. */
  added?: boolean
  onClose: () => void
  onSaved: (note: string) => void
}) {
  const def = source.definition
  const [name, setName] = useState(source.name)
  const [link, setLink] = useState(def?.link || source.baseUrl)
  const [values, setValues] = useState<Record<string, string | boolean>>(() => {
    const out: Record<string, string | boolean> = {}
    for (const f of def?.settings ?? []) {
      if (f.secret || f.type.startsWith('info')) continue
      out[f.name] = f.type === 'checkbox' ? /^true$/i.test(f.value ?? f.default ?? '') : (f.value ?? f.default ?? '')
    }
    return out
  })
  // Secrets typed (never prefilled), and the stored ones to remove.
  const [typed, setTyped] = useState<Record<string, string>>({})
  const [cleared, setCleared] = useState<Record<string, boolean>>({})
  const [replacing, setReplacing] = useState(false)
  const [yaml, setYaml] = useState('')
  const [movie, setMovie] = useState(source.categories.movie.join(', '))
  const [tv, setTv] = useState(source.categories.tv.join(', '))
  const [priority, setPriority] = useState(String(source.priority))
  const [queryLimit, setQueryLimit] = useState(source.queryLimitDay != null ? String(source.queryLimitDay) : '')
  const [grabLimit, setGrabLimit] = useState(source.grabLimitDay != null ? String(source.grabLimitDay) : '')
  const [enabled, setEnabled] = useState(source.enabled || added)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [problems, setProblems] = useState<string[]>([])
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<Fact[]>([])

  const movieOptions = useMemo(() => categoriesIn(source.caps, 2000, 2999), [source.caps])
  const tvOptions = useMemo(() => categoriesIn(source.caps, 5000, 5999), [source.caps])
  const cannotRun = def?.cannotRun

  function settings(): NonNullable<DefinitionInput['settings']> {
    const out: NonNullable<DefinitionInput['settings']> = {}
    for (const f of def?.settings ?? []) {
      if (f.type.startsWith('info')) continue
      if (f.secret) {
        if (typed[f.name]) out[f.name] = typed[f.name]
        else if (cleared[f.name]) out[f.name] = { clear: true }
        continue
      }
      if (f.name in values) out[f.name] = values[f.name]
    }
    return out
  }

  function body(): DefinitionInput {
    const b: DefinitionInput = {
      name: name.trim(),
      link,
      settings: settings(),
      categories: { movie: parseIds(movie), tv: parseIds(tv) },
      priority: Number(priority) || 0,
      enabled: cannotRun ? false : enabled,
      queryLimitDay: parseLimit(queryLimit),
      grabLimitDay: parseLimit(grabLimit),
    }
    if (replacing && yaml.trim()) b.definition = yaml
    return b
  }

  function failed(e: unknown, to: (msg: string) => void) {
    if (e instanceof ApiError && e.status === 422) {
      setFields(e.fields)
      to('check the highlighted fields.')
    } else if (e instanceof ApiError && e.status === 400) {
      setProblems(e.problems)
      to('the new definition cannot be read:')
    } else {
      to(errText(e))
    }
  }

  async function save() {
    setSaving(true)
    setError('')
    setFields({})
    setProblems([])
    try {
      const res = await api.updateDefinitionSource(source.id, body(), source.revision)
      onSaved(`${res.name} saved.`)
    } catch (e) {
      failed(e, setError)
    } finally {
      setSaving(false)
    }
  }

  async function test() {
    setTesting(true)
    setTestResult([])
    setFields({})
    setProblems([])
    try {
      // The secrets not typed are the stored ones, at the stored link and definition.
      setTestResult(sourceTestFacts(await api.testDefinitionSource({ ...body(), id: source.id })))
    } catch (e) {
      failed(e, (msg) => setTestResult([{ id: 'error', name: W.test.error, value: msg }]))
    } finally {
      setTesting(false)
    }
  }

  return (
    <Modal
      open
      onClose={onClose}
      width={720}
      title={`edit ${source.name}`}
      footer={
        <div className="acq__actions">
          {testResult.length > 0 && <Facts items={testResult} />}
          <Button variant="ghost" loading={testing} leading={<Plug size={14} />} onClick={() => void test()}>
            test
          </Button>
          <Button variant="ghost" onClick={onClose}>
            cancel
          </Button>
          <Button variant="primary" loading={saving} onClick={() => void save()}>
            save
          </Button>
        </div>
      }
    >
      <div className="acq__form">
        {cannotRun && (
          <Banner state="warning" details={def?.reasons?.join('\n')}>
            {`cannot run here: ${cannotRun}. the source stays off; a newer version of the definition may run.`}
          </Banner>
        )}
        {(error || problems.length > 0) && (
          <Banner state="error">
            {error}
            {problems.length > 0 && (
              <ul className="acq__sub">
                {problems.map((p) => (
                  <li key={p}>{p}</li>
                ))}
              </ul>
            )}
          </Banner>
        )}
        {def && (
          <Facts
            columns={2}
            items={[
              { id: 'name', name: W.definition.name, value: def.name },
              { id: 'id', name: W.definition.id, value: def.id },
              { id: 'type', name: W.definition.type, value: def.type || 'site' },
              { id: 'login', name: W.definition.login, value: def.login },
              ...(def.description ? [{ id: 'description', name: W.definition.description, value: def.description }] : []),
            ]}
          />
        )}
        <div className="acq__settings-row">
          <Field label="name" error={fields.name}>
            <Input value={name} onChange={(e) => setName(e.currentTarget.value)} />
          </Field>
          <Field label="link" error={fields.link} hint="the site's address to use, of the ones the definition names">
            <Select
              value={link}
              onChange={(e) => setLink(e.currentTarget.value)}
              options={(def?.links?.length ? def.links : [link]).map((l) => ({ label: l, value: l }))}
            />
          </Field>
        </div>

        {(def?.settings ?? []).map((f) => (
          <SettingField
            key={f.name}
            f={f}
            value={f.secret ? typed[f.name] : values[f.name]}
            clear={!!cleared[f.name]}
            error={fields['settings.' + f.name]}
            onValue={(v) => (f.secret ? setTyped((t) => ({ ...t, [f.name]: String(v) })) : setValues((x) => ({ ...x, [f.name]: v })))}
            onClear={(c) => setCleared((x) => ({ ...x, [f.name]: c }))}
          />
        ))}

        <CategoryField label="movie categories" text={movie} onText={setMovie} options={movieOptions} error={fields.categories} />
        <CategoryField label="tv categories" text={tv} onText={setTv} options={tvOptions} />

        <div className="acq__settings-row">
          <Field label="priority" error={fields.priority} hint="lower is asked first">
            <Input type="number" value={priority} onChange={(e) => setPriority(e.currentTarget.value)} />
          </Field>
          <Field label="queries per day" error={fields.queryLimitDay} hint="empty for no limit">
            <Input type="number" value={queryLimit} onChange={(e) => setQueryLimit(e.currentTarget.value)} />
          </Field>
          <Field label="downloads per day" error={fields.grabLimitDay} hint="empty for no limit">
            <Input type="number" value={grabLimit} onChange={(e) => setGrabLimit(e.currentTarget.value)} />
          </Field>
        </div>
        <Switch
          checked={enabled && !cannotRun}
          disabled={!!cannotRun}
          onChange={(e) => setEnabled(e.currentTarget.checked)}
          label={fields.enabled ? `enabled — ${fields.enabled}` : 'enabled'}
        />
        <Checkbox checked={replacing} onChange={(e) => setReplacing(e.currentTarget.checked)} label="replace the definition with a newer version" />
        {replacing && (
          <Field label="new definition" hint={W.hints.newDefinition}>
            <Textarea rows={10} value={yaml} spellCheck={false} onChange={(e) => setYaml(e.currentTarget.value)} />
          </Field>
        )}
      </div>
    </Modal>
  )
}
