import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { Button, Collapse, Form, InputNumber, Space, Tag, Typography } from 'antd'
import { ClockCircleOutlined, DeleteOutlined, EditOutlined, EyeOutlined, RollbackOutlined, StopOutlined, UserOutlined } from '@ant-design/icons'
import { credits, taka } from '../../api'
import { apost, short, when, type Mutation } from '../api'
import { DataTable, type DCol } from '../DataTable'
import { FormModal, Json, LoadFailed, Mono, PageHead, Status, ViewModal, useAdmin, useLoad, useReload, useReport } from '../ui'
import { PAY_STATUS, PLAN_OPTS, opts } from './Users'
import { DeleteSub, SubForm, type Sub } from './SubForms'

type Intent = {
  id: string; user_id: string; user_contact: string; workspace_id: string; purpose: string; ref_id: string
  amount_poisha: number; refunded_poisha: number; credits_mc: number; gateway: string; gateway_ref: string | null; gateway_fee_poisha: number
  status: string; created_at: string; updated_at: string
}
type Detail = {
  intent: Intent
  events: { id: string; kind: string; gateway_event_id: string; verified: boolean; payload: unknown; received_at: string }[]
  refund_threshold_poisha: number
}

const GATEWAYS = opts(['fake', 'sslcommerz', 'bkash', 'nagad', 'play'])
const refundable = (p: Intent) => p.status === 'succeeded' || p.status === 'partially_refunded'

export function Payments() {
  const nav = useNavigate()
  const { can } = useAdmin()
  const [reload, bump] = useReload()
  const [dlg, setDlg] = useState<null | { k: 'view' | 'refund'; p: Intent }>(null)
  const cols: DCol<Intent>[] = [
    { key: 'created_at', title: 'When', kind: 'time', render: (r) => when(r.created_at) },
    { key: 'user_id', title: 'User', render: (r) => <Link to={'/admin/users/' + r.user_id} onClick={(e) => e.stopPropagation()}>{r.user_contact}</Link> },
    { key: 'purpose', title: 'Purpose', kind: 'enum', options: [{ value: 'topup', label: 'Top-up' }, { value: 'subscription', label: 'Plan' }],
      render: (r) => (r.purpose === 'topup' ? 'Top-up' : 'Plan') },
    { key: 'ref_id', title: 'Item', kind: 'text', render: (r) => <Mono>{r.ref_id}</Mono> },
    { key: 'amount_poisha', title: 'Amount', kind: 'num', scale: 100, unit: '৳', align: 'right', render: (r) => <b>{taka(r.amount_poisha)}</b> },
    { key: 'refunded_poisha', title: 'Refunded', kind: 'num', scale: 100, unit: '৳', align: 'right',
      render: (r) => (r.refunded_poisha ? <Typography.Text type="danger">{taka(r.refunded_poisha)}</Typography.Text> : '—') },
    { key: 'gateway_fee_poisha', title: 'Fee', kind: 'num', scale: 100, unit: '৳', align: 'right', render: (r) => <Typography.Text type="secondary">{taka(r.gateway_fee_poisha)}</Typography.Text> },
    { key: 'gateway', title: 'Gateway', kind: 'enum', options: GATEWAYS },
    { key: 'status', title: 'Status', kind: 'enum', options: PAY_STATUS, render: (r) => <Status s={r.status} /> },
  ]
  return (
    <>
      <PageHead title="Payments" sub="Payment intents across all gateways. Minimum purchase is ৳5. Payments are records: they can be viewed and refunded, not edited or deleted." />
      <DataTable<Intent> path="/payments" columns={cols} reload={reload} searchPlaceholder="Payment ID, item or gateway reference"
        onRow={(p) => setDlg({ k: 'view', p })}
        actions={(p) => [
          { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ k: 'view', p }) },
          { key: 'user', label: 'Open user', icon: <UserOutlined />, onClick: () => nav('/admin/users/' + p.user_id) },
          { key: 'refund', label: 'Refund…', icon: <RollbackOutlined />, danger: true, hidden: !can('refunds:create') || !refundable(p), onClick: () => setDlg({ k: 'refund', p }) },
        ]} />
      {dlg?.k === 'view' && <PaymentView id={dlg.p.id} onClose={() => setDlg(null)} onRefund={(p) => setDlg({ k: 'refund', p })} />}
      {dlg?.k === 'refund' && <RefundModal id={dlg.p.id} onClose={() => setDlg(null)} onDone={bump} />}
    </>
  )
}

function PaymentView({ id, onClose, onRefund }: { id: string; onClose: () => void; onRefund: (p: Intent) => void }) {
  const { can } = useAdmin()
  const { data: d, error } = useLoad<Detail>('/payments/' + id)
  if (!d) return <ViewModal title="Payment" onClose={onClose} items={[]}>{error ? <LoadFailed error={error} /> : null}</ViewModal>
  const i = d.intent
  return (
    <ViewModal title={<>Payment · <Mono>{short(i.id)}</Mono></>} width={720} onClose={onClose}
      footer={can('refunds:create') && refundable(i) && <Button danger icon={<RollbackOutlined />} onClick={() => onRefund(i)}>Refund…</Button>}
      items={[
        { label: 'ID', value: <Mono>{i.id}</Mono> },
        { label: 'Status', value: <Status s={i.status} /> },
        { label: 'Amount', value: <><b>{taka(i.amount_poisha)}</b> · fee {taka(i.gateway_fee_poisha)}{i.refunded_poisha > 0 && <Typography.Text type="danger"> · refunded {taka(i.refunded_poisha)}</Typography.Text>}</> },
        { label: 'For', value: <>{i.purpose} · {i.ref_id}{i.credits_mc > 0 && ` · ${credits(i.credits_mc)} credits`}</> },
        { label: 'Gateway', value: <>{i.gateway} <Mono muted>{i.gateway_ref ?? ''}</Mono></> },
        { label: 'User', value: <Link to={'/admin/users/' + i.user_id}>{i.user_contact}</Link> },
        { label: 'Created', value: when(i.created_at) },
        { label: 'Updated', value: when(i.updated_at) },
      ]}>
      <Typography.Title level={5} style={{ marginTop: 16 }}>Gateway events</Typography.Title>
      {d.events.length === 0 ? <Typography.Text type="secondary">No events.</Typography.Text> : (
        <Collapse size="small" items={d.events.map((e) => ({
          key: e.id,
          label: <Space><Status s={e.kind} /><Typography.Text type="secondary">{when(e.received_at)}</Typography.Text><Tag color={e.verified ? 'green' : 'orange'}>{e.verified ? 'verified' : 'unverified'}</Tag></Space>,
          children: <Json v={e.payload} />,
        }))} />
      )}
    </ViewModal>
  )
}

function RefundModal({ id, onClose, onDone }: { id: string; onClose: () => void; onDone: () => void }) {
  const report = useReport()
  const { data: d } = useLoad<Detail>('/payments/' + id)
  const [form] = Form.useForm<{ amount: number; reason: string }>()
  const amount = Form.useWatch('amount', form)
  if (!d) return null
  const left = d.intent.amount_poisha - d.intent.refunded_poisha
  const want = Math.round((amount ?? 0) * 100)
  const full = want === left
  return (
    <FormModal<{ amount: number }> form={form} title="Refund payment" danger confirm={`Refund ${want > 0 ? taka(want) : ''}`} dual={want > d.refund_threshold_poisha}
      initialValues={{ amount: left / 100 }} onClose={onClose}
      note={full
        ? (d.intent.purpose === 'topup' ? 'Reverses the unused credits from this top-up and marks the payment refunded.' : 'Reverses the unused plan credits, ends the subscription now and marks the payment refunded.')
        : 'Reverses a matching share of the unused credits and marks the payment partially refunded.'}
      onSubmit={async (v, reason) => {
        report(await apost<Mutation>(`/payments/${id}/refund`, { reason, data: { amount_poisha: Math.round(v.amount * 100) } }), 'Refunded')
        onDone()
      }}>
      <Form.Item name="amount" label={`Amount (৳) · up to ${taka(left)}`}
        rules={[{ required: true }, { type: 'number', min: 0.01, max: left / 100, message: `Enter an amount up to ${taka(left)}` }]}>
        <InputNumber style={{ width: '100%' }} precision={2} prefix="৳" autoFocus />
      </Form.Item>
    </FormModal>
  )
}


export function Subscriptions() {
  const { can } = useAdmin()
  const [reload, bump] = useReload()
  const [dlg, setDlg] = useState<{ s: Sub; k: 'view' | 'cancel' | 'end' | 'extend' | 'edit' | 'delete' } | null>(null)
  const report = useReport()
  const live = (s: Sub) => can('subscriptions:write') && ['active', 'past_due'].includes(s.status)
  const cols: DCol<Sub>[] = [
    { key: 'user_id', title: 'User', render: (r) => <Link to={'/admin/users/' + r.user_id} onClick={(e) => e.stopPropagation()}>{r.user_contact}</Link> },
    { key: 'plan_id', title: 'Plan', kind: 'enum', options: PLAN_OPTS.filter((p) => p.value !== 'bronze'), render: (r) => <Tag style={{ textTransform: 'capitalize' }}>{r.plan_id}</Tag> },
    { key: 'status', title: 'Status', kind: 'enum', options: opts(['active', 'past_due', 'cancelled', 'expired']), render: (r) => <Status s={r.status} /> },
    { key: 'cancel_at_period_end', title: 'Renews', kind: 'bool', render: (r) => (r.cancel_at_period_end ? <Tag color="orange">ends at period end</Tag> : 'yes') },
    { key: 'current_period_start', title: 'Period start', kind: 'time', render: (r) => when(r.current_period_start) },
    { key: 'current_period_end', title: 'Period ends', kind: 'time', render: (r) => when(r.current_period_end) },
    { key: 'gateway', title: 'Gateway', kind: 'enum', options: GATEWAYS },
    { key: 'created_at', title: 'Started', kind: 'time', render: (r) => when(r.created_at) },
  ]
  return (
    <>
      <PageHead title="Subscriptions" sub="Silver and Gold subscriptions. Bronze is the free default and has no rows. Add one from a user's page." />
      <DataTable<Sub> path="/subscriptions" columns={cols} reload={reload} searchPlaceholder="Subscription ID"
        defaultFilters={[{ field: 'status', op: 'in', value: ['active', 'past_due'] }]}
        onRow={(s) => setDlg({ s, k: 'view' })}
        actions={(s) => [
          { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ s, k: 'view' }) },
          { key: 'edit', label: 'Edit', icon: <EditOutlined />, hidden: !can('subscriptions:write'), onClick: () => setDlg({ s, k: 'edit' }) },
          { key: 'extend', label: 'Extend…', icon: <ClockCircleOutlined />, hidden: !live(s), onClick: () => setDlg({ s, k: 'extend' }) },
          { key: 'cancel', label: 'Cancel at period end', icon: <StopOutlined />, hidden: !live(s) || s.cancel_at_period_end, onClick: () => setDlg({ s, k: 'cancel' }) },
          { key: 'end', label: 'End now', icon: <StopOutlined />, danger: true, hidden: !live(s), onClick: () => setDlg({ s, k: 'end' }) },
          { key: 'delete', label: 'Delete', icon: <DeleteOutlined />, danger: true, hidden: !can('subscriptions:write'), onClick: () => setDlg({ s, k: 'delete' }) },
        ]} />
      {dlg?.k === 'view' && (
        <ViewModal title={<>Subscription · <Mono>{short(dlg.s.id)}</Mono></>} onClose={() => setDlg(null)}
          footer={live(dlg.s) && <Space><Button onClick={() => setDlg({ ...dlg, k: 'extend' })}>Extend…</Button><Button danger onClick={() => setDlg({ ...dlg, k: 'end' })}>End now</Button></Space>}
          items={[
            { label: 'ID', value: <Mono>{dlg.s.id}</Mono> },
            { label: 'User', value: <Link to={'/admin/users/' + dlg.s.user_id}>{dlg.s.user_contact}</Link> },
            { label: 'Plan', value: <Tag style={{ textTransform: 'capitalize' }}>{dlg.s.plan_id}</Tag> },
            { label: 'Status', value: <><Status s={dlg.s.status} />{dlg.s.cancel_at_period_end && <Tag color="orange" style={{ marginInlineStart: 6 }}>ends at period end</Tag>}</> },
            { label: 'Current period', value: `${when(dlg.s.current_period_start)} → ${when(dlg.s.current_period_end)}` },
            { label: 'Gateway', value: dlg.s.gateway },
            { label: 'Workspace', value: <Mono>{dlg.s.workspace_id}</Mono> },
            { label: 'Started', value: when(dlg.s.created_at) },
          ]} />
      )}
      {dlg?.k === 'edit' && <SubForm sub={dlg.s} onClose={() => setDlg(null)} onDone={bump} />}
      {dlg?.k === 'delete' && <DeleteSub sub={dlg.s} onClose={() => setDlg(null)} onDone={bump} />}
      {dlg && (dlg.k === 'cancel' || dlg.k === 'end' || dlg.k === 'extend') && (
        <FormModal<{ days: number }>
          title={dlg.k === 'extend' ? 'Extend subscription' : dlg.k === 'cancel' ? 'Cancel at period end' : 'End subscription now'}
          danger={dlg.k === 'end'} confirm={dlg.k === 'extend' ? 'Extend' : dlg.k === 'cancel' ? 'Cancel at period end' : 'End now'}
          initialValues={{ days: 7 }}
          note={dlg.k === 'end' ? 'The workspace drops to Bronze immediately. Unused plan credits stay until they expire.' : dlg.k === 'cancel' ? 'The plan stays active until ' + when(dlg.s.current_period_end) + '.' : undefined}
          onClose={() => setDlg(null)}
          onSubmit={async (v, reason) => {
            const m = dlg.k === 'extend'
              ? await apost<Mutation>(`/subscriptions/${dlg.s.id}/extend`, { reason, data: { days: v.days } })
              : await apost<Mutation>(`/subscriptions/${dlg.s.id}/cancel`, { reason, data: { immediate: dlg.k === 'end' } })
            report(m, 'Subscription updated')
            bump()
          }}>
          {dlg.k === 'extend' && (
            <Form.Item name="days" label="Days to add" rules={[{ required: true }, { type: 'number', min: 1, max: 90 }]}>
              <InputNumber min={1} max={90} style={{ width: '100%' }} suffix="days" autoFocus />
            </Form.Item>
          )}
        </FormModal>
      )}
    </>
  )
}
