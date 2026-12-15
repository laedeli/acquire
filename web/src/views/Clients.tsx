// Clients: the download programs acquire hands releases to.
//
// Most run outside the addon; acquire only stores where they are and how to
// reach them, and pushes that to the gateway on every change. The ones the
// addon runs itself are managed: its deployment configures them, so this
// screen shows them and can test them, but does not edit or remove them.
// Credentials are write-only here: the screen can say a secret is stored,
// never show it.
import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import {
  ActionMenu,
  Badge,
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
  defineStates,
  type DataTableColumn,
} from '@nalet/design-system'
import { Plus, Plug } from 'lucide-react'
import {
  ApiError,
  type Api,
  type ClientInput,
  type ClientList,
  type ClientType,
  type DownloadClient,
} from '../lib/api'
import { ActionDialog } from '../components/ActionDialog'
import { DateOrEmpty } from '../components/Bits'
import {
  clientFacts,
  clientStateOf,
  clientTestFacts,
  gatewayFacts,
  gatewayStatusOf,
  protocolName,
  type Fact,
} from '../lib/connections'
import { clientStateWords, gatewayStatusWords, words } from '../lib/words'
import { FailureBanner, Loading, LoadFailed, NothingYet } from '../components/States'
import { failureOf, type Failure } from '../lib/states'

const W = words.clients
const D = words.dialog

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

/** The table widths (px) at and below which the low columns, and then the medium ones, move under the row. Measured in the harness: 573 px to show every column, 480 to show all but the low one. The component compares the width inside the table's border, 2 pixels under its box, so a box that shows a column is the need plus 2: each is the need less 1; swept box by box in the harness, with nothing wider than its box. A name keeps 7rem (4.5rem on a narrow table) and breaks where its cell ends past that. */
export const CLIENTS_POPIN = { low: 572, medium: 479 } as const

type ClientActions = { busy: string; onToggle: (c: DownloadClient) => void; onTest: (c: DownloadClient) => void; onEdit: (c: DownloadClient) => void; onRemove: (c: DownloadClient) => void }

/** What an admin may do with a client, as the items of its menu: a managed one can be tested and nothing else. */
export function clientActions(c: DownloadClient, a: Pick<ClientActions, 'onToggle' | 'onTest' | 'onEdit' | 'onRemove'>) {
  const A = W.actions
  const test = { id: 'test', label: A.test, onSelect: () => a.onTest(c) }
  if (c.managed) return [test]
  return [
    { id: 'toggle', label: c.enabled ? A.disable : A.enable, onSelect: () => a.onToggle(c) },
    test,
    { id: 'edit', label: A.edit, onSelect: () => a.onEdit(c) },
    { id: 'remove', label: A.remove, danger: true, onSelect: () => a.onRemove(c) },
  ]
}

/** The columns of the clients table: client, type, state, handles, credentials, and a menu of actions. */
export function clientColumns(a: ClientActions): DataTableColumn<DownloadClient>[] {
  const C = W.columns
  return [
    {
      id: 'client',
      header: C.client,
      importance: 'high',
      sortable: false,
      cell: (c) => (
        <span className="acq__mono">
          {c.id}
          {c.managed && (
            <>
              {' '}
              <Badge tone="blue">{W.managed}</Badge>
            </>
          )}
        </span>
      ),
    },
    { id: 'type', header: C.type, importance: 'medium', sortable: false, cell: (c) => c.type },
    { id: 'state', header: C.state, importance: 'high', sortable: false, cell: (c) => <StatusCell {...CLIENT_STATES[clientStateOf(c)]} /> },
    {
      id: 'handles',
      header: C.handles,
      importance: 'medium',
      sortable: false,
      cell: (c) => (
        <span className="acq__actions" style={{ justifyContent: 'flex-start' }}>
          {c.protocols.map((p) => (
            <Badge key={p} tone={p === 'usenet' ? 'green' : 'blue'}>
              {protocolName(p)}
            </Badge>
          ))}
        </span>
      ),
    },
    {
      id: 'credentials',
      header: C.credentials,
      importance: 'low',
      sortable: false,
      cell: (c) =>
        c.auth === 'none' ? (
          W.credentials.none
        ) : c.secret.set ? (
          <Badge tone="green">{W.credentials.stored}</Badge>
        ) : (
          <Badge tone="amber">{W.credentials.missing}</Badge>
        ),
    },
    {
      id: 'actions',
      header: <span className="acq__sr">{C.actions}</span>,
      align: 'right',
      width: 44,
      sortable: false,
      cell: (c) => <ActionMenu label={`${C.actions} ${c.id}`} loading={a.busy === c.id} items={clientActions(c, a)} />,
    },
  ]
}

export function Clients({ api, admin, onChanged }: { api: Api; admin: boolean; onChanged?: () => void }) {
  const [list, setList] = useState<ClientList | null>(null)
  const [types, setTypes] = useState<ClientType[]>([])
  // the last read's failure (the list on screen stays), and the failure of a send
  const [loadFailure, setLoadFailure] = useState<Failure | null>(null)
  const [failure, setFailure] = useState<Failure | null>(null)
  const [note, setNote] = useState('')
  const [editing, setEditing] = useState<DownloadClient | 'new' | null>(null)
  const [busy, setBusy] = useState('')
  const [tests, setTests] = useState<Record<string, Fact[]>>({})

  const load = useCallback(async () => {
    try {
      const [l, t] = await Promise.all([api.downloadClients(), api.clientTypes()])
      setList(l)
      setTypes(t)
      setLoadFailure(null)
    } catch (e) {
      setLoadFailure(failureOf(e))
    }
  }, [api])

  useEffect(() => {
    void load()
  }, [load])

  async function toggle(c: DownloadClient) {
    setBusy(c.id)
    setNote('')
    setFailure(null)
    try {
      const res = await api.updateClient(c.id, toInput(c, { enabled: !c.enabled }), c.revision)
      if (!res.sync.applied) setNote(`saved, but the gateway has not applied it: ${res.sync.error || 'unknown'}`)
      await load()
      onChanged?.()
    } catch (e) {
      setFailure(failureOf(e))
    } finally {
      setBusy('')
    }
  }

  // the client whose removing is asked for
  const [removing, setRemoving] = useState<DownloadClient | null>(null)

  // remove a client; it throws where it failed
  async function remove(c: DownloadClient) {
    setBusy(c.id)
    setNote('')
    try {
      await api.deleteClient(c.id, c.revision)
      await load()
      onChanged?.()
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
  if (loadFailure && !list) return <LoadFailed failure={loadFailure} onRetry={() => void load()} />
  if (!list) return <Loading />

  const columns = clientColumns({
    busy,
    onToggle: (c) => void toggle(c),
    onTest: (c) => void test(c),
    onEdit: setEditing,
    onRemove: setRemoving,
  })
  const details = (c: DownloadClient): ReactNode => (
    <Facts
      items={[
        ...clientFacts(c).map((f) => ({ id: f.id, name: f.name, value: f.value })),
        { id: 'stored', name: W.columns.stored, value: <DateOrEmpty value={c.auth !== 'none' && c.secret.set ? c.secret.updatedAt : null} read={W.noSecret} /> },
        ...(tests[c.id] ?? []).map((f) => ({ id: 'test-' + f.id, name: f.name, value: f.value })),
      ]}
    />
  )

  return (
    <>
      <div className="acq__settings-head" style={{ maxWidth: 'none', marginBottom: 'var(--s-3)' }}>
        <Gateway list={list} />
        <Button variant="primary" leading={<Plus size={14} />} onClick={() => setEditing('new')}>
          {W.add}
        </Button>
      </div>
      <Text variant="muted" as="p">
        {W.intro}
      </Text>
      {failure && <FailureBanner failure={failure} onDismiss={() => setFailure(null)} />}
      {/* a refresh that failed over the list on screen: the list stays, the banner says why it may be old */}
      {loadFailure && <FailureBanner failure={loadFailure} onRetry={() => void load()} />}
      {note && <Text variant="muted">{note}</Text>}
      <DataTable<DownloadClient>
        aria-label={W.tableLabel}
        columns={columns}
        rows={list.clients}
        rowKey={(c) => c.id}
        manualSort
        popinBelow={CLIENTS_POPIN}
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
          title={D.removeClient.title}
          facts={[
            { id: 'client', name: D.names.client, value: removing.id },
            { id: 'goes', name: D.names.goes, value: D.removeClient.goes },
            { id: 'stays', name: D.names.stays, value: D.removeClient.stays },
          ]}
          verb={D.removeClient.verb}
          danger
          removes={{ table: W.tableLabel, opener: `${W.columns.actions} ${removing.id}` }}
          onClose={() => setRemoving(null)}
          onConfirm={() => remove(removing)}
        />
      )}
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
            onChanged?.()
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
