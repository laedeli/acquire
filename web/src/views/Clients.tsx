// Clients: the download programs acquire hands releases to.
//
// Most run outside the addon; acquire only stores where they are and how to
// reach them, and pushes that to the gateway on every change. The ones the
// addon runs itself are managed: its deployment configures them, so this
// screen shows them and can test them, but does not edit or remove them.
// Credentials are write-only here: the screen can say a secret is stored,
// never show it.
import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  Badge,
  Button,
  Checkbox,
  Facts,
  Field,
  Input,
  Modal,
  Select,
  StatusCell,
  Switch,
  Table,
  Text,
  defineStates,
  type TableColumn,
} from '@nalet/design-system'
import { Pencil, Plus, Plug, Trash2 } from 'lucide-react'
import {
  ApiError,
  type Api,
  type ClientInput,
  type ClientList,
  type ClientType,
  type DownloadClient,
} from '../lib/api'
import { DateOrEmpty, Empty } from '../components/Bits'
import {
  clientReason,
  clientStateOf,
  clientTestFacts,
  gatewayFacts,
  gatewayStatusOf,
  protocolName,
  type Fact,
} from '../lib/connections'
import { clientStateWords, gatewayStatusWords, words } from '../lib/words'

const W = words.clients

function errText(e: unknown) {
  return String((e as Error).message || e)
}

const GATEWAY_STATES = defineStates<keyof typeof gatewayStatusWords>({
  notConfigured: { state: 'warning', text: gatewayStatusWords.notConfigured },
  notChecked: { state: 'neutral', text: gatewayStatusWords.notChecked },
  unreachable: { state: 'warning', text: gatewayStatusWords.unreachable },
  noConfigApi: { state: 'warning', text: gatewayStatusWords.noConfigApi },
  outOfSync: { state: 'warning', text: gatewayStatusWords.outOfSync },
  refused: { state: 'warning', text: gatewayStatusWords.refused },
  inSync: { state: 'success', text: gatewayStatusWords.inSync },
})

/** A client's state as the design system's Status shows it. */
export const CLIENT_STATES = defineStates<keyof typeof clientStateWords>({
  disabled: { state: 'neutral', text: clientStateWords.disabled },
  refused: { state: 'warning', text: clientStateWords.refused },
  noStatus: { state: 'neutral', text: clientStateWords.noStatus },
  reachable: { state: 'success', text: clientStateWords.reachable },
  unreachable: { state: 'warning', text: clientStateWords.unreachable },
})

/** The gateway's facts over the list: is it running what is stored here? */
function Gateway({ list }: { list: ClientList }) {
  const items = gatewayFacts(list).map((f) => ({
    id: f.id,
    name: f.name,
    value: f.id === 'gateway' ? <StatusCell {...GATEWAY_STATES[gatewayStatusOf(list.sync)]} /> : f.value,
  }))
  return <Facts aria-label={W.gateway.status} items={items} columns={3} />
}

function Live({ c }: { c: DownloadClient }) {
  const reason = clientReason(c)
  return (
    <div>
      <StatusCell {...CLIENT_STATES[clientStateOf(c)]} />
      {reason && <div className="acq__sub">{reason}</div>}
    </div>
  )
}

/** What a test came to, as facts. */
const TestFacts = ({ facts }: { facts: Fact[] }) => <Facts items={facts} />

export function Clients({ api, admin }: { api: Api; admin: boolean }) {
  const [list, setList] = useState<ClientList | null>(null)
  const [types, setTypes] = useState<ClientType[]>([])
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const [editing, setEditing] = useState<DownloadClient | 'new' | null>(null)
  const [busy, setBusy] = useState('')
  const [tests, setTests] = useState<Record<string, Fact[]>>({})

  const load = useCallback(async () => {
    try {
      const [l, t] = await Promise.all([api.downloadClients(), api.clientTypes()])
      setList(l)
      setTypes(t)
      setError('')
    } catch (e) {
      setError(errText(e))
    }
  }, [api])

  useEffect(() => {
    void load()
  }, [load])

  async function toggle(c: DownloadClient) {
    setBusy(c.id)
    setNote('')
    try {
      const res = await api.updateClient(c.id, toInput(c, { enabled: !c.enabled }), c.revision)
      if (!res.sync.applied) setNote(`saved, but the gateway has not applied it: ${res.sync.error || 'unknown'}`)
      await load()
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy('')
    }
  }

  async function remove(c: DownloadClient) {
    if (!window.confirm(`Remove the download client ${c.id}? Downloads it already finished are kept.`)) return
    setBusy(c.id)
    setNote('')
    try {
      await api.deleteClient(c.id, c.revision)
      await load()
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy('')
    }
  }

  async function test(c: DownloadClient) {
    setTests((t) => ({ ...t, [c.id]: [{ id: 'result', name: W.test.result, value: W.test.testing }] }))
    try {
      // No secret in the body: the stored one is used.
      const r = await api.testClient({ ...toInput(c, {}), id: c.id })
      setTests((t) => ({ ...t, [c.id]: clientTestFacts(r) }))
    } catch (e) {
      setTests((t) => ({ ...t, [c.id]: [{ id: 'error', name: W.test.error, value: errText(e) }] }))
    }
  }

  if (!admin) return <Text variant="muted">{W.onlyAdmin}</Text>
  if (error && !list) return <Text variant="muted">{error}</Text>
  if (!list) return <Text variant="muted">loading…</Text>

  const columns: TableColumn<DownloadClient>[] = [
    {
      key: 'id',
      header: W.columns.client,
      render: (c) => (
        <div>
          <span className="acq__mono">{c.id}</span>
          {c.managed && (
            <>
              {' '}
              <Badge tone="blue">{W.managed}</Badge>
            </>
          )}
        </div>
      ),
    },
    { key: 'type', header: W.columns.type, render: (c) => c.type },
    { key: 'baseUrl', header: W.columns.address, render: (c) => <span className="acq__sub">{c.baseUrl}</span> },
    {
      key: 'protocols',
      header: W.columns.handles,
      render: (c) => (
        <div className="acq__actions" style={{ justifyContent: 'flex-start' }}>
          {c.protocols.map((p) => (
            <Badge key={p} tone={p === 'usenet' ? 'green' : 'blue'}>
              {protocolName(p)}
            </Badge>
          ))}
        </div>
      ),
    },
    { key: 'remotePath', header: W.columns.saveFolder, render: (c) => (c.remotePath ? <span className="acq__sub">{c.remotePath}</span> : <Empty read={W.noFolder} />) },
    {
      key: 'localPath',
      header: W.columns.acquireFolder,
      render: (c) => (c.localPath ? <span className="acq__sub">{c.localPath}</span> : c.remotePath ? W.same : <Empty read={W.noFolder} />),
    },
    { key: 'priority', header: W.columns.priority, align: 'right', render: (c) => <span className="acq__sub">{c.priority}</span> },
    {
      key: 'secret',
      header: W.columns.credentials,
      render: (c) =>
        c.auth === 'none' ? (
          <Text variant="muted">{W.credentials.none}</Text>
        ) : c.secret.set ? (
          <Badge tone="green">{W.credentials.stored}</Badge>
        ) : (
          <Badge tone="amber">{W.credentials.missing}</Badge>
        ),
    },
    {
      key: 'createdAt',
      header: W.columns.stored,
      render: (c) => (c.auth !== 'none' && c.secret.set ? <DateOrEmpty value={c.secret.updatedAt} read={W.noDate} /> : <Empty read={W.noSecret} />),
    },
    {
      key: 'enabled',
      header: W.columns.state,
      render: (c) => (
        <div>
          <Live c={c} />
          {tests[c.id] && <TestFacts facts={tests[c.id]} />}
        </div>
      ),
    },
    {
      key: 'updatedAt',
      header: '',
      align: 'right',
      render: (c) =>
        c.managed ? (
          // Configured by the addon's deployment (its clients values): nothing
          // to change here.
          <div className="acq__actions">
            <Text variant="muted" as="span">
              {W.setByAddon}
            </Text>
            <Button size="sm" variant="ghost" leading={<Plug size={14} />} onClick={() => void test(c)}>
              test
            </Button>
          </div>
        ) : (
          <div className="acq__actions">
            <Switch
              size="sm"
              checked={c.enabled}
              disabled={busy === c.id}
              onChange={() => void toggle(c)}
              aria-label={c.enabled ? `disable ${c.id}` : `enable ${c.id}`}
            />
            <Button size="sm" variant="ghost" leading={<Plug size={14} />} onClick={() => void test(c)}>
              test
            </Button>
            <Button size="sm" variant="ghost" leading={<Pencil size={14} />} onClick={() => setEditing(c)}>
              edit
            </Button>
            <Button
              size="sm"
              variant="ghost"
              loading={busy === c.id}
              leading={<Trash2 size={14} />}
              onClick={() => void remove(c)}
            >
              remove
            </Button>
          </div>
        ),
    },
  ]

  return (
    <>
      <div className="acq__settings-head" style={{ maxWidth: 'none', marginBottom: 'var(--s-3)' }}>
        <Gateway list={list} />
        <Button variant="primary" leading={<Plus size={14} />} onClick={() => setEditing('new')}>
          add client
        </Button>
      </div>
      <Text variant="muted" as="p">
        {W.intro}
      </Text>
      {error && <Text variant="muted">{error}</Text>}
      {note && <Text variant="muted">{note}</Text>}
      <Table
        columns={columns}
        rows={list.clients}
        rowKey={(c) => c.id}
        empty={<Text variant="muted">{W.empty}</Text>}
      />
      {editing && (
        <ClientDialog
          api={api}
          types={types}
          client={editing === 'new' ? null : editing}
          existing={list.clients}
          onClose={() => setEditing(null)}
          onSaved={(msg) => {
            setEditing(null)
            setNote(msg)
            void load()
          }}
        />
      )}
    </>
  )
}

/** toInput turns a stored client back into a write, without its secret. */
function toInput(c: DownloadClient, patch: Partial<ClientInput>): ClientInput {
  return {
    baseUrl: c.baseUrl,
    auth: c.auth,
    username: c.username,
    protocols: c.protocols,
    category: c.category,
    remotePath: c.remotePath,
    localPath: c.localPath,
    priority: c.priority,
    enabled: c.enabled,
    ...patch,
  }
}

function defaultId(type: string, existing: DownloadClient[]): string {
  const taken = new Set(existing.map((c) => c.id))
  if (!taken.has(type)) return type
  for (let n = 2; ; n++) if (!taken.has(`${type}-${n}`)) return `${type}-${n}`
}

function ClientDialog({
  api,
  types,
  client,
  existing,
  onClose,
  onSaved,
}: {
  api: Api
  types: ClientType[]
  client: DownloadClient | null
  existing: DownloadClient[]
  onClose: () => void
  onSaved: (note: string) => void
}) {
  const creating = client === null
  const [type, setType] = useState(client?.type || types[0]?.type || '')
  const typeInfo = useMemo(() => types.find((t) => t.type === type), [types, type])
  const [id, setId] = useState(client?.id || '')
  const [baseUrl, setBaseUrl] = useState(client?.baseUrl || '')
  const [auth, setAuth] = useState<string>(client?.auth || typeInfo?.auth[0] || 'none')
  const [username, setUsername] = useState(client?.username || '')
  // Never prefilled: a stored secret is only ever replaced or removed.
  const [secret, setSecret] = useState('')
  const [clearSecret, setClearSecret] = useState(false)
  const [protocols, setProtocols] = useState<string[]>(client?.protocols || typeInfo?.protocols || [])
  const [category, setCategory] = useState(client?.category || 'acquire')
  const [remotePath, setRemotePath] = useState(client?.remotePath || '')
  const [localPath, setLocalPath] = useState(client?.localPath || '')
  const [priority, setPriority] = useState(String(client?.priority ?? 0))
  const [enabled, setEnabled] = useState(client?.enabled ?? true)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<Fact[]>([])

  // A new type brings its own auth modes and protocols.
  function chooseType(t: string) {
    setType(t)
    const info = types.find((x) => x.type === t)
    if (info) {
      setAuth(info.auth[0] || 'none')
      setProtocols(info.protocols)
    }
  }

  function body(): ClientInput {
    const b: ClientInput = {
      baseUrl: baseUrl.trim(),
      auth,
      username: auth === 'basic' ? username.trim() : '',
      protocols,
      category: category.trim(),
      remotePath: remotePath.trim(),
      localPath: localPath.trim(),
      priority: Number(priority) || 0,
      enabled,
    }
    if (creating) {
      b.type = type
      if (id.trim()) b.id = id.trim()
    }
    if (auth !== 'none') {
      if (secret) b.secret = secret
      else if (clearSecret) b.secret = { clear: true }
    }
    return b
  }

  async function save() {
    setSaving(true)
    setError('')
    setFields({})
    try {
      const res = creating
        ? await api.createClient(body())
        : await api.updateClient(client!.id, body(), client!.revision)
      setSecret('')
      setClearSecret(false)
      onSaved(
        res.sync.applied
          ? `${res.id} saved and live on the gateway.`
          : `${res.id} saved, but the gateway has not applied it yet: ${res.sync.error || 'unknown'}`,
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
      const r = await api.testClient({ ...body(), id: client?.id || id.trim() || undefined, type })
      setTestResult(clientTestFacts(r))
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) setFields(e.fields)
      setTestResult([{ id: 'error', name: W.test.error, value: errText(e) }])
    } finally {
      setTesting(false)
    }
  }

  const stored = !!client?.secret.set
  const suggested = creating && type ? defaultId(type, existing) : ''

  return (
    <Modal
      open
      onClose={onClose}
      width={640}
      title={creating ? 'add download client' : `edit ${client!.id}`}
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
          <Field label="type" error={fields.type}>
            <Select
              value={type}
              disabled={!creating}
              onChange={(e) => chooseType(e.currentTarget.value)}
              options={types.map((t) => ({ label: t.type, value: t.type }))}
            />
          </Field>
          <Field
            label="id"
            error={fields.id}
            hint={creating ? W.hints.id : W.hints.idSaved}
          >
            <Input
              value={creating ? id : client!.id}
              disabled={!creating}
              placeholder={suggested}
              onChange={(e) => setId(e.currentTarget.value)}
            />
          </Field>
        </div>

        <Field label="address" error={fields.baseUrl} hint={W.hints.address}>
          <Input value={baseUrl} onChange={(e) => setBaseUrl(e.currentTarget.value)} />
        </Field>

        <div className="acq__settings-row">
          <Field label="authentication" error={fields.auth}>
            <Select
              value={auth}
              onChange={(e) => setAuth(e.currentTarget.value)}
              options={(typeInfo?.auth.length ? typeInfo.auth : ['basic', 'token', 'none']).map((a) => ({
                label: a,
                value: a,
              }))}
            />
          </Field>
          {auth === 'basic' && (
            <Field label="username" error={fields.username}>
              <Input value={username} autoComplete="off" onChange={(e) => setUsername(e.currentTarget.value)} />
            </Field>
          )}
        </div>

        {auth !== 'none' && (
          <Field
            label={auth === 'token' ? 'token' : 'password'}
            error={fields.secret}
            hint={stored ? W.hints.secretStored : W.hints.secretNew}
          >
            <Input
              type="password"
              autoComplete="new-password"
              value={secret}
              placeholder={stored ? '••••••••' : ''}
              trailing={stored && !secret && !clearSecret ? <Badge tone="green">stored</Badge> : undefined}
              onChange={(e) => {
                setSecret(e.currentTarget.value)
                if (e.currentTarget.value) setClearSecret(false)
              }}
            />
          </Field>
        )}
        {auth !== 'none' && stored && !secret && (
          <Checkbox
            checked={clearSecret}
            onChange={(e) => setClearSecret(e.currentTarget.checked)}
            label="remove the stored secret"
          />
        )}

        <Field label="handles" error={fields.protocols}>
          <div className="acq__actions" style={{ justifyContent: 'flex-start' }}>
            {(typeInfo?.protocols || protocols).map((p) => (
              <Checkbox
                key={p}
                checked={protocols.includes(p)}
                label={p}
                onChange={(e) =>
                  setProtocols((prev) =>
                    e.currentTarget.checked ? [...prev, p] : prev.filter((x) => x !== p),
                  )
                }
              />
            ))}
          </div>
        </Field>

        <Field
          label={W.labels.saveFolder}
          error={fields.remotePath}
          hint={W.hints.saveFolder}
        >
          <Input value={remotePath} onChange={(e) => setRemotePath(e.currentTarget.value)} />
        </Field>
        <Field
          label={W.labels.acquireFolder}
          error={fields.localPath}
          hint={W.hints.acquireFolder}
        >
          <Input value={localPath} onChange={(e) => setLocalPath(e.currentTarget.value)} />
        </Field>

        <div className="acq__settings-row">
          <Field label="category" error={fields.category}>
            <Input value={category} onChange={(e) => setCategory(e.currentTarget.value)} />
          </Field>
          <Field label="priority" error={fields.priority} hint={W.hints.priority}>
            <Input type="number" value={priority} onChange={(e) => setPriority(e.currentTarget.value)} />
          </Field>
        </div>
        <Switch checked={enabled} onChange={(e) => setEnabled(e.currentTarget.checked)} label="enabled" />
      </div>
    </Modal>
  )
}
