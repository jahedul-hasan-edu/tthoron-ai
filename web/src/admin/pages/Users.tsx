import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Breadcrumb, Empty, Button, Card, Col, Descriptions, Form, Input, InputNumber, Row, Segmented, Space, Tabs, Tag, Typography } from 'antd'
import { DeleteOutlined, EditOutlined, EyeOutlined, PlusOutlined } from '@ant-design/icons'
import { credits, taka } from '../../api'
import { apost, short, when, type Mutation } from '../api'
import { DataTable, type DCol } from '../DataTable'
import { FormModal, LoadFailed, Mono, PageHead, Stat, Status, useAdmin, useLoad, useReload, useReport } from '../ui'
import { SubsPanel } from './SubForms'
import { DeleteUser, DevicesPanel, RISKS, UserForm, type UserRow as U } from './UserForms'

export const PLAN_OPTS = [{ value: 'bronze', label: 'Bronze' }, { value: 'silver', label: 'Silver' }, { value: 'gold', label: 'Gold' }]
export const opts = (xs: string[]) => xs.map((x) => ({ value: x, label: x.replace(/_/g, ' ') }))
export const PAY_STATUS = opts(['created', 'pending', 'succeeded', 'failed', 'cancelled', 'expired', 'review', 'refunded', 'partially_refunded', 'disputed'])

export default function Users() {
  const nav = useNavigate()
  const { can } = useAdmin()
  const [reload, bump] = useReload()
  const [dlg, setDlg] = useState<null | { kind: 'new' } | { kind: 'edit' | 'delete'; u: U }>(null)
  const write = can('users:write')
  const cols: DCol<U>[] = [
    { key: 'display_name', title: 'User', kind: 'text', filter: false,
      render: (u) => <div><b>{u.display_name || 'Unnamed'}</b><div><Typography.Text type="secondary" style={{ fontSize: 12 }}>{u.email || u.phone}</Typography.Text></div></div> },
    { key: 'plan_id', title: 'Plan', kind: 'enum', options: PLAN_OPTS, render: (u) => <Tag style={{ textTransform: 'capitalize' }}>{u.plan_id}</Tag> },
    { key: 'status', title: 'Status', kind: 'enum', options: opts(['active', 'restricted', 'suspended', 'deleted']), render: (u) => <Status s={u.status} /> },
    { key: 'risk_tier', title: 'Risk', kind: 'enum', options: opts(RISKS), render: (u) => u.risk_tier },
    { key: 'balance_mc', title: 'Balance', kind: 'num', scale: 1000, unit: 'credits', align: 'right', render: (u) => credits(u.balance_mc) },
    { key: 'devices', title: 'Devices', kind: 'num', align: 'right',
      render: (u) => (u.devices ? <span>{u.active_devices}/{u.devices} active</span> : <Typography.Text type="secondary">—</Typography.Text>) },
    { key: 'primary_platform', title: 'Primary device', kind: 'enum', options: [{ value: 'android', label: 'Android' }, { value: 'ios', label: 'iOS' }],
      render: (u) => (u.primary_platform === 'ios' ? 'iOS' : u.primary_platform === 'android' ? 'Android' : '—') },
    { key: 'created_at', title: 'Joined', kind: 'time', render: (u) => when(u.created_at) },
  ]
  return (
    <>
      <PageHead title="Users" sub="Search finds exact matches only: email, phone (01… or +880…), or user / workspace ID. Contact details are masked." />
      <DataTable<U> path="/users" columns={cols} reload={reload} searchPlaceholder="Exact email, phone or ID"
        onRow={(u) => nav('/admin/users/' + u.id)}
        toolbar={write && <Button type="primary" icon={<PlusOutlined />} onClick={() => setDlg({ kind: 'new' })}>New user</Button>}
        actions={(u) => [
          { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => nav('/admin/users/' + u.id) },
          { key: 'edit', label: 'Edit', icon: <EditOutlined />, hidden: !write || u.status === 'deleted', onClick: () => setDlg({ kind: 'edit', u }) },
          { key: 'delete', label: 'Delete', icon: <DeleteOutlined />, danger: true, hidden: !write || u.status === 'deleted', onClick: () => setDlg({ kind: 'delete', u }) },
        ]} />
      {dlg?.kind === 'new' && <UserForm onClose={() => setDlg(null)} onDone={(id) => (id ? nav('/admin/users/' + id) : bump())} />}
      {dlg?.kind === 'edit' && <UserForm user={dlg.u} onClose={() => setDlg(null)} onDone={bump} />}
      {dlg?.kind === 'delete' && <DeleteUser user={dlg.u} onClose={() => setDlg(null)} onDone={bump} />}
    </>
  )
}

type Detail = {
  user: U
  stats: { conversations: number; generations_30d: number; credits_30d_mc: number; failed_30d: number }
  wallet?: { balance_mc: number; held_mc: number; available_mc: number; buckets: { source: string; remaining_mc: number; expires_at: string }[] }
  subscriptions?: { id: string; plan_id: string; status: string; current_period_end: string; cancel_at_period_end: boolean }[]
}
type Ledger = { id: string; kind: string; amount_mc: number; balance_after_mc: number; label: string; ref_type: string; actor_email: string | null; created_at: string }
type Grant = { id: string; source: string; amount_mc: number; remaining_mc: number; expires_at: string; ref_id: string; created_at: string }
type Session = { id: string; user_agent: string; ip: string; state: string; created_at: string; expires_at: string; revoked_at: string | null }
type Pay = { id: string; purpose: string; ref_id: string; amount_poisha: number; status: string; created_at: string }
type Dlg = null | 'suspend' | 'restore' | 'revoke' | 'risk' | 'adjust' | 'reveal' | 'edit' | 'delete'

const ledgerCols: DCol<Ledger>[] = [
  { key: 'created_at', title: 'When', kind: 'time', render: (r) => when(r.created_at) },
  { key: 'kind', title: 'Kind', kind: 'enum', options: opts(['grant', 'debit', 'refund', 'expire', 'adjust', 'reversal']), render: (r) => <Status s={r.kind} /> },
  { key: 'label', title: 'Description', kind: 'text', render: (r) => <span>{r.label}{r.actor_email && <Typography.Text type="secondary"> · by {r.actor_email}</Typography.Text>}</span> },
  { key: 'amount_mc', title: 'Amount', kind: 'num', scale: 1000, unit: 'credits', align: 'right',
    render: (r) => <Typography.Text type={r.amount_mc > 0 ? 'success' : undefined}>{r.amount_mc > 0 ? '+' : ''}{credits(r.amount_mc)}</Typography.Text> },
  { key: 'balance_after_mc', title: 'Balance', kind: 'num', scale: 1000, unit: 'credits', align: 'right', render: (r) => credits(r.balance_after_mc) },
]
const grantCols: DCol<Grant>[] = [
  { key: 'source', title: 'Source', kind: 'enum', options: opts(['daily', 'plan', 'promo', 'topup', 'adjust']), render: (r) => <Tag>{r.source}</Tag> },
  { key: 'amount_mc', title: 'Granted', kind: 'num', scale: 1000, align: 'right', render: (r) => credits(r.amount_mc) },
  { key: 'remaining_mc', title: 'Remaining', kind: 'num', scale: 1000, align: 'right', render: (r) => <b>{credits(r.remaining_mc)}</b> },
  { key: 'expires_at', title: 'Expires', kind: 'time', render: (r) => when(r.expires_at) },
  { key: 'ref_id', title: 'Reference', kind: 'text', render: (r) => <Mono muted>{r.ref_id.slice(0, 28)}</Mono> },
  { key: 'created_at', title: 'Granted at', kind: 'time', render: (r) => when(r.created_at) },
]
const sessionCols: DCol<Session>[] = [
  { key: 'user_agent', title: 'Device', kind: 'text', render: (r) => <Typography.Text ellipsis style={{ maxWidth: 340 }}>{r.user_agent || 'Unknown'}</Typography.Text> },
  { key: 'ip', title: 'IP', kind: 'text', render: (r) => <Mono muted>{r.ip || '—'}</Mono> },
  { key: 'created_at', title: 'Started', kind: 'time', render: (r) => when(r.created_at) },
  { key: 'expires_at', title: 'Expires', kind: 'time', render: (r) => when(r.expires_at) },
  { key: 'state', title: 'State', kind: 'enum', options: opts(['active', 'expired', 'revoked']), render: (r) => <Status s={r.state} /> },
]
const payCols: DCol<Pay>[] = [
  { key: 'created_at', title: 'When', kind: 'time', render: (r) => when(r.created_at) },
  { key: 'purpose', title: 'For', kind: 'enum', options: [{ value: 'topup', label: 'Top-up' }, { value: 'subscription', label: 'Plan' }], render: (r) => `${r.purpose} · ${r.ref_id}` },
  { key: 'amount_poisha', title: 'Amount', kind: 'num', scale: 100, unit: '৳', align: 'right', render: (r) => taka(r.amount_poisha) },
  { key: 'status', title: 'Status', kind: 'enum', options: PAY_STATUS, render: (r) => <Status s={r.status} /> },
]

export function UserDetail() {
  const { id = '' } = useParams()
  const { can } = useAdmin()
  const { data: d, error, reload } = useLoad<Detail>('/users/' + id)
  const nav = useNavigate()
  const [dlg, setDlg] = useState<Dlg>(null)
  const [contact, setContact] = useState<{ email: string; phone: string } | null>(null)
  const [ledgerKey, bumpLedger] = useReload()
  const report = useReport()
  if (error && !d) return <LoadFailed error={error} />
  if (!d) return null
  const u = d.user
  const ws = u.workspace_id
  const act = async (path: string, data: object, reason: string, done: string) => {
    const m = await apost<Mutation>(`/users/${id}/${path}`, { reason, data })
    report(m, done)
    reload()
    bumpLedger()
  }
  const sub = d.subscriptions?.find((s) => s.status === 'active')
  const close = () => setDlg(null)
  return (
    <>
      <Breadcrumb style={{ marginBottom: 12 }} items={[{ title: <Link to="/admin/users">Users</Link> }, { title: u.display_name || short(u.id) }]} />
      <PageHead title={<Space wrap>{u.display_name || 'Unnamed user'}<Status s={u.status} /><Tag style={{ textTransform: 'capitalize' }}>{u.plan_id}</Tag><Tag>risk: {u.risk_tier}</Tag></Space>}
        sub={<>{contact ? <b>{contact.email || contact.phone}</b> : u.email || u.phone} · <Mono>{short(u.id)}</Mono> · joined {when(u.created_at)}</>}
        extra={<>
          {can('users:write') && u.status !== 'deleted' && <Button icon={<EditOutlined />} onClick={() => setDlg('edit')}>Edit</Button>}
          {!contact && u.status !== 'deleted' && <Button onClick={() => setDlg('reveal')}>Reveal contact</Button>}
          {can('credits:adjust') && ws && <Button type="primary" onClick={() => setDlg('adjust')}>Adjust credits</Button>}
          {can('users:sessions_revoke') && <Button onClick={() => setDlg('revoke')}>Sign out everywhere</Button>}
          {can('entitlements:write') && <Button onClick={() => setDlg('risk')}>Risk tier</Button>}
          {can('users:suspend') && (u.status === 'suspended'
            ? <Button onClick={() => setDlg('restore')}>Restore</Button>
            : <Button danger onClick={() => setDlg('suspend')}>Suspend</Button>)}
          {can('users:write') && u.status !== 'deleted' && <Button danger icon={<DeleteOutlined />} onClick={() => setDlg('delete')}>Delete</Button>}
        </>} />

      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col xs={12} lg={6}><Stat label="Available credits" value={credits(d.wallet?.available_mc ?? 0)} hint={`${credits(d.wallet?.held_mc ?? 0)} held`} /></Col>
        <Col xs={12} lg={6}><Stat label="Used, 30 days" value={credits(d.stats.credits_30d_mc)} hint={`${d.stats.generations_30d} generations · ${d.stats.failed_30d} failed`} /></Col>
        <Col xs={12} lg={6}><Stat label="Conversations" value={d.stats.conversations} hint="Content is never shown here" /></Col>
        <Col xs={12} lg={6}><Stat label="Subscription" value={u.plan_id[0].toUpperCase() + u.plan_id.slice(1)} hint={sub ? 'renews ' + when(sub.current_period_end) : 'free tier'} /></Col>
      </Row>

      {d.wallet && d.wallet.buckets.length > 0 && (
        <Card size="small" style={{ marginBottom: 16 }}>
          <Descriptions size="small" column={{ xs: 1, md: 3 }} title="Credit buckets"
            items={d.wallet.buckets.map((b) => ({ key: b.source, label: b.source, children: <>{credits(b.remaining_mc)} · until {when(b.expires_at)}</> }))} />
        </Card>
      )}

      <Tabs destroyOnHidden items={[
        { key: 'ledger', label: 'Ledger', children: ws ? <DataTable<Ledger> path={`/workspaces/${ws}/ledger`} columns={ledgerCols} reload={ledgerKey} searchPlaceholder="Description or admin" /> : <Empty description="No wallet." /> },
        { key: 'grants', label: 'Grants', children: ws ? <DataTable<Grant> path={`/workspaces/${ws}/grants`} columns={grantCols} reload={ledgerKey} searchPlaceholder="Reference" /> : <Empty description="No wallet." /> },
        { key: 'sessions', label: 'Sessions', children: <DataTable<Session> path={`/users/${id}/sessions`} columns={sessionCols} reload={ledgerKey} searchPlaceholder="Device or IP" /> },
        { key: 'devices', label: `Devices (${u.devices})`, children: <DevicesPanel userId={id} onChange={reload} /> },
        { key: 'subscriptions', label: 'Subscriptions', children: <SubsPanel userId={id} onChange={reload} /> },
        { key: 'payments', label: 'Payments', children: <DataTable<Pay> path={`/payments?user_id=${id}`} columns={payCols} searchPlaceholder="Payment ID or reference" /> },
      ]} />

      {dlg === 'edit' && <UserForm user={u} onClose={close} onDone={reload} />}
      {dlg === 'delete' && <DeleteUser user={u} onClose={close} onDone={() => nav('/admin/users')} />}
      {dlg === 'reveal' && (
        <FormModal title="Reveal contact details" note="This is recorded in the audit log with your reason." confirm="Reveal" onClose={close}
          onSubmit={async (_, reason) => { setContact(await apost(`/users/${id}/reveal`, { reason })) }} />
      )}
      {dlg === 'suspend' && (
        <FormModal title="Suspend this user" danger confirm="Suspend" note="Signs them out everywhere and blocks sign-in until restored."
          onClose={close} onSubmit={(_, r) => act('suspend', {}, r, 'User suspended')} />
      )}
      {dlg === 'restore' && <FormModal title="Restore this user" confirm="Restore" onClose={close} onSubmit={(_, r) => act('restore', {}, r, 'User restored')} />}
      {dlg === 'revoke' && (
        <FormModal title="Sign out everywhere" confirm="Sign out" note="Ends every session now. Open apps lose access within seconds."
          onClose={close} onSubmit={(_, r) => act('sessions/revoke', {}, r, 'Sessions revoked')} />
      )}
      {dlg === 'risk' && (
        <FormModal<{ tier: string }> title="Change risk tier" note="Applies on the user's next token refresh (≤ 15 min)." initialValues={{ tier: u.risk_tier }}
          onClose={close} onSubmit={(v, r) => act('risk-tier', { tier: v.tier }, r, 'Risk tier updated')}>
          <Form.Item name="tier" label="Risk tier"><Segmented block options={RISKS} /></Form.Item>
        </FormModal>
      )}
      {dlg === 'adjust' && ws && <AdjustCredits ws={ws} onClose={close} onDone={() => { reload(); bumpLedger() }} />}
    </>
  )
}

function AdjustCredits({ ws, onClose, onDone }: { ws: string; onClose: () => void; onDone: () => void }) {
  const report = useReport()
  const [form] = Form.useForm<{ amount: number; label: string; reason: string }>()
  const amount = Form.useWatch('amount', form) ?? 0
  const mc = Math.round(amount * 1000)
  return (
    <FormModal<{ amount: number; label: string }> form={form} title="Adjust credits" confirm="Apply" dual={Math.abs(mc) > 1_000_000} onClose={onClose}
      note={<>Positive adds an <b>adjust</b> grant valid 12 months; negative deducts available credits. Above 1,000 credits, or past 5,000 in 24 h, a second admin must approve.</>}
      onSubmit={async (v, reason) => {
        const m = await apost<Mutation>(`/workspaces/${ws}/credits`, { reason, data: { amount_mc: Math.round(v.amount * 1000), label: v.label ?? '' } })
        report(m, `Credits ${v.amount > 0 ? 'added' : 'deducted'}`)
        onDone()
      }}>
      <Row gutter={12}>
        <Col xs={24} sm={10}>
          <Form.Item name="amount" label={<>Credits (− deducts){mc !== 0 && <Typography.Text type="secondary" style={{ marginLeft: 6, fontSize: 12 }}>= {mc.toLocaleString('en-IN')} mc</Typography.Text>}</>}
            rules={[{ required: true, message: 'Enter an amount' }, { validator: (_, v) => (v ? Promise.resolve() : Promise.reject(new Error('Must not be zero'))) }]}>
            <InputNumber style={{ width: '100%' }} step={1} autoFocus />
          </Form.Item>
        </Col>
        <Col xs={24} sm={14}>
          <Form.Item name="label" label="Ledger label" tooltip="Shown in the user's ledger" rules={[{ max: 60 }]}>
            <Input placeholder="e.g. Outage goodwill" />
          </Form.Item>
        </Col>
      </Row>
    </FormModal>
  )
}

