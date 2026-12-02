// Search sources: the newznab and torznab endpoints acquire searches, and the
// sites it searches by a site definition.
//
// acquire asks each source directly, with the source's own API key — or, for a
// site definition, the settings its definition asks for. Keys and secret
// settings are write-only here: the screen can say one is stored, never show
// it. Health comes from the searches themselves — a rejected key or a failed
// login disables a source, a rate limit, an outage or a bot challenge backs it
// off for a while; a definition the engine cannot run says why.
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Badge,
  Banner,
  Button,
  Checkbox,
  Field,
  Input,
  Modal,
  Select,
  Switch,
  Table,
  Text,
  Textarea,
  type TableColumn,
} from '@nalet/design-system'
import { FileCode, Pencil, Plug, Plus, Trash2 } from 'lucide-react'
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
  type SourceTestResult,
} from '../lib/api'
import { ago } from '../lib/format'

function errText(e: unknown) {
  return String((e as Error).message || e)
}

function time(iso: string | null) {
  return iso ? new Date(iso).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : ''
}

function HealthBadge({ s }: { s: Source }) {
  const h = s.health
  switch (h.state) {
    case 'disabled':
      return <Badge tone="neutral">disabled</Badge>
    case 'key':
      return (
        <Badge tone="amber" dot>
          key unreadable
        </Badge>
      )
    case 'backoff':
      return (
        <Badge tone="amber" dot>
          backing off until {time(h.backoffUntil)}
        </Badge>
      )
    case 'limit':
      return (
        <Badge tone="amber" dot>
          daily limit reached
        </Badge>
      )
    case 'failing':
      return (
        <Badge tone="amber" dot>
          {h.failures} failed
        </Badge>
      )
    case 'cannot-run':
      return (
        <Badge tone="amber" dot>
          cannot run here
        </Badge>
      )
    case 'login':
      return (
        <Badge tone="amber" dot>
          logging in failed
        </Badge>
      )
  }
  return (
    <Badge tone="green" dot>
      ok
    </Badge>
  )
}

function testLine(r: SourceTestResult): string {
  if (r.message) {
    // A definition source's test says what happened in a sentence.
    const first = r.titles?.length ? ` · ${r.titles.slice(0, 3).join(' · ')}` : ''
    return (r.ok ? '' : 'failed · ') + r.message + first
  }
  if (r.ok) return `answers · ${r.items} release${r.items === 1 ? '' : 's'} in a sample search`
  return `failed · ${r.error || r.capsError || 'unknown'}`
}

/** What a source's health says under its badge: why it cannot run, why its login failed, or its last error. */
function healthLine(s: Source): string {
  if (s.health.state === 'cannot-run' || s.health.state === 'login') return s.health.detail || s.health.lastError
  return s.health.lastError
}

/** How many of a definition source's secret settings are stored. */
function secretsLine(s: Source): string {
  const secret = s.definition?.settings.filter((f) => f.secret) ?? []
  if (!secret.length) return 'none needed'
  const set = secret.filter((f) => f.set).length
  return `${set} of ${secret.length} stored`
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
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const [editing, setEditing] = useState<Source | 'new' | null>(null)
  const [adding, setAdding] = useState(false)
  // The source just added from a definition: its dialog turns it on when saved.
  const [added, setAdded] = useState(0)
  const [busy, setBusy] = useState(0)
  const [tests, setTests] = useState<Record<number, string>>({})

  const load = useCallback(async () => {
    try {
      setList(await api.sources())
      setError('')
    } catch (e) {
      setError(errText(e))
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
    try {
      await api.updateSource(s.id, toInput(s, { enabled: !s.enabled }), s.revision)
      await changed()
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy(0)
    }
  }

  async function remove(s: Source) {
    if (!window.confirm(`Remove the search source ${s.name}? Grabs made from it keep their history.`)) return
    setBusy(s.id)
    try {
      await api.deleteSource(s.id, s.revision)
      await changed()
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy(0)
    }
  }

  async function test(s: Source) {
    setTests((t) => ({ ...t, [s.id]: 'testing…' }))
    try {
      const r = await api.testStoredSource(s.id)
      setTests((t) => ({ ...t, [s.id]: testLine(r) }))
      await load()
    } catch (e) {
      setTests((t) => ({ ...t, [s.id]: errText(e) }))
    }
  }

  if (!admin) return <Text variant="muted">search sources are managed by an admin.</Text>
  if (error && !list) return <Text variant="muted">{error}</Text>
  if (!list) return <Text variant="muted">loading…</Text>

  const columns: TableColumn<Source>[] = [
    {
      key: 'name',
      header: 'source',
      render: (s) => (
        <div>
          <span className="acq__mono">{s.name}</span>{' '}
          <Badge tone={s.protocol === 'usenet' ? 'green' : 'blue'}>{s.protocol === 'usenet' ? 'NZB' : 'torrent'}</Badge>{' '}
          {s.kind === 'definition' && <Badge tone="neutral">site definition</Badge>}
          <div className="acq__sub">
            {s.baseUrl.replace(/\/+$/, '')}
            {s.apiPath}
          </div>
          {s.kind === 'definition' && s.definition ? (
            <div className="acq__sub">
              {s.definition.id} · {s.definition.type || 'site'} · login {s.definition.login}
            </div>
          ) : (
            s.caps?.server.title && <div className="acq__sub">{s.caps.server.title}</div>
          )}
        </div>
      ),
    },
    {
      key: 'categories',
      header: 'categories',
      render: (s) => (
        <div className="acq__sub">
          movies {s.categories.movie.join(', ') || 'all'}
          <br />
          tv {s.categories.tv.join(', ') || 'all'}
        </div>
      ),
    },
    {
      key: 'usage',
      header: 'today',
      render: (s) => (
        <div className="acq__sub">
          {s.usage.queries}
          {s.queryLimitDay ? ` / ${s.queryLimitDay}` : ''} queries
          <br />
          {s.usage.grabs}
          {s.grabLimitDay ? ` / ${s.grabLimitDay}` : ''} downloads
        </div>
      ),
    },
    { key: 'priority', header: 'priority', align: 'right', render: (s) => <span className="acq__sub">{s.priority}</span> },
    {
      key: 'apiKey',
      header: 'credentials',
      render: (s) =>
        s.kind === 'definition' ? (
          <span className="acq__sub">secret settings {secretsLine(s)}</span>
        ) : s.apiKey.set ? (
          <Badge tone="green">stored{s.apiKey.updatedAt ? ` · ${ago(s.apiKey.updatedAt)}` : ''}</Badge>
        ) : (
          <Text variant="muted">none</Text>
        ),
    },
    {
      key: 'health',
      header: 'health',
      render: (s) => (
        <div>
          <HealthBadge s={s} />
          {/* Errors are plain text from the API; React escapes them. */}
          {healthLine(s) && <div className="acq__sub">{healthLine(s)}</div>}
          {tests[s.id] && <div className="acq__sub">{tests[s.id]}</div>}
        </div>
      ),
    },
    {
      key: 'updatedAt',
      header: '',
      align: 'right',
      render: (s) => (
        <div className="acq__actions">
          <Switch
            size="sm"
            checked={s.enabled}
            disabled={busy === s.id || s.health.state === 'cannot-run'}
            onChange={() => void toggle(s)}
            aria-label={s.enabled ? `disable ${s.name}` : `enable ${s.name}`}
          />
          <Button size="sm" variant="ghost" leading={<Plug size={14} />} onClick={() => void test(s)}>
            test
          </Button>
          <Button size="sm" variant="ghost" leading={<Pencil size={14} />} onClick={() => setEditing(s)}>
            edit
          </Button>
          <Button
            size="sm"
            variant="ghost"
            loading={busy === s.id}
            leading={<Trash2 size={14} />}
            onClick={() => void remove(s)}
          >
            remove
          </Button>
        </div>
      ),
    },
  ]

  const enabled = list.sources.filter((s) => s.enabled)
  const usenet = enabled.filter((s) => s.protocol === 'usenet').length
  const torrent = enabled.filter((s) => s.protocol === 'torrent').length

  return (
    <>
      <div className="acq__settings-head" style={{ maxWidth: 'none', marginBottom: 'var(--s-3)' }}>
        <div className="acq__chips" style={{ marginBottom: 0 }}>
          <Badge tone={enabled.length ? 'green' : 'amber'} dot>
            {usenet} usenet · {torrent} torrent enabled
          </Badge>
          {!list.keyConfigured && (
            <Badge tone="amber" dot>
              ACQUIRE_CONFIG_KEY is not set — API keys cannot be stored
            </Badge>
          )}
        </div>
        <div className="acq__actions">
          <Button variant="ghost" leading={<FileCode size={14} />} onClick={() => setAdding(true)}>
            add from a site definition
          </Button>
          <Button variant="primary" leading={<Plus size={14} />} onClick={() => setEditing('new')}>
            add source
          </Button>
        </div>
      </div>
      <Text variant="muted" as="p">
        {preferProtocol === 'usenet'
          ? 'auto-grab asks the usenet sources first, and the torrent sources only when they offer nothing usable.'
          : 'auto-grab asks the torrent sources first, and the usenet sources only when they offer nothing usable.'}{' '}
        within a protocol, lower priority is asked first. keys are used by acquire only — download clients receive
        the release file, never a source link. a site definition describes a site that has no such API; acquire runs
        it itself, but never solves a captcha or passes a bot challenge.
      </Text>
      {error && <Text variant="muted">{error}</Text>}
      {note && <Text variant="muted">{note}</Text>}
      <Table
        columns={columns}
        rows={list.sources}
        rowKey={(s) => String(s.id)}
        empty={<Text variant="muted">no search source yet — add one so there is something to search.</Text>}
      />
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
  const [testResult, setTestResult] = useState('')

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
    setTestResult('')
    setFields({})
    try {
      // An edit without a new key is tested with the stored one.
      const r = await api.testSource({ ...body(), id: source?.id })
      if (r.caps) setCaps(r.caps)
      setTestResult(testLine(r))
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) setFields(e.fields)
      setTestResult(errText(e))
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
          {testResult && <Text variant="muted">{testResult}</Text>}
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
          <Text variant="muted" as="div">
            {caps.server.title || 'caps read'}
            {caps.tvSearch.available ? ` · tv search: ${caps.tvSearch.params.join(', ')}` : ''}
            {caps.movieSearch.available ? ` · movie search: ${caps.movieSearch.params.join(', ')}` : ''}
          </Text>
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
        setError(Object.values(e.fields).join(' · ') || errText(e))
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
          a site definition is the YAML file the community maintains for each site in this format. paste one, or pick
          its .yml file. acquire stores it with the source and asks for its settings next — a login's username and
          password, a cookie or a key among them. a definition that needs a captcha, a browser to pass a bot
          challenge, or something the engine does not know is added, but stays off and says why.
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
  const [testResult, setTestResult] = useState('')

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
    setTestResult('')
    setFields({})
    setProblems([])
    try {
      // The secrets not typed are the stored ones, at the stored link and definition.
      setTestResult(testLine(await api.testDefinitionSource({ ...body(), id: source.id })))
    } catch (e) {
      failed(e, setTestResult)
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
          {testResult && <Text variant="muted">{testResult}</Text>}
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
          <Text variant="muted" as="p">
            {def.name} · {def.id} · {def.type || 'site'} · login {def.login}
            {def.description ? ` · ${def.description}` : ''}
          </Text>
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
          <Field label="new definition" hint="with a new definition, the stored secret settings are typed again">
            <Textarea rows={10} value={yaml} spellCheck={false} onChange={(e) => setYaml(e.currentTarget.value)} />
          </Field>
        )}
      </div>
    </Modal>
  )
}
