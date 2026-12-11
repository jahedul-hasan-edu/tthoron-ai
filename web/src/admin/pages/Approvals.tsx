import { useState } from 'react'
import { Alert, Button, Form, Input, Space, Typography } from 'antd'
import { CheckOutlined, CloseOutlined, EyeOutlined, RedoOutlined } from '@ant-design/icons'
import { credits, taka } from '../../api'
import { apost, when, type Mutation } from '../api'
import { DataTable, type DCol } from '../DataTable'
import { FormModal, Json, PageHead, Status, ViewModal, useAdmin, useReload, useReport } from '../ui'
import { opts } from './Users'

type A = {
  id: string; action: string; payload: Record<string, unknown>; reason: string; requested_by: string; requester_email: string
  requested_at: string; status: string; decider_email: string | null; decided_at: string | null; decision_note: string | null
  executed_at: string | null; expires_at: string; error: string | null
}

const actionLabel: Record<string, string> = {
  'credits.adjust': 'Credit adjustment', 'refunds.create': 'Refund', 'pricing.publish': 'New model price',
  'plans.update': 'Plan change', 'products.upsert': 'Top-up pack change', 'products.delete': 'Top-up pack deletion',
  'admins.create': 'New admin', 'admins.roles': 'Admin roles change',
}

/** A readable one-liner for the common actions; the full payload is in the View modal. */
function summary(a: A) {
  const p = a.payload as Record<string, never>
  switch (a.action) {
    case 'credits.adjust': return `${p.amount_mc > 0 ? 'Add' : 'Deduct'} ${credits(Math.abs(p.amount_mc))} credits${p.label ? ` (“${p.label}”)` : ''}`
    case 'refunds.create': return `Refund ${taka(p.amount_poisha)} for payment ${String(p.intent_id).slice(0, 8)}…`
    case 'pricing.publish': return `${p.model_id}: ${p.in_mc_per_1k} in / ${p.out_mc_per_1k} out mc per 1k tokens`
    case 'plans.update': return `${p.plan_id}: ` + Object.keys(p).filter((k) => k !== 'plan_id').map((k) =>
      k === 'price_poisha' ? `price → ${taka(p[k])}` : k === 'monthly_credits_mc' ? `credits → ${credits(p[k])}` : k).join(', ')
    case 'products.upsert': return `${p.create ? 'Create' : 'Update'} ${p.product_id}: ${taka(p.price_poisha)} → ${credits(p.credits_mc)} credits`
    case 'products.delete': return `Delete ${p.product_id}`
    case 'admins.create': return `${p.email} as ${(p.roles as string[]).join(', ')}`
    case 'admins.roles': return `Roles → ${(p.roles as string[]).join(', ')}`
  }
  return ''
}

type Verb = 'approve' | 'reject' | 'retry'

export default function Approvals() {
  const { me, can } = useAdmin()
  const [reload, bump] = useReload()
  const [dlg, setDlg] = useState<null | { k: 'view'; a: A } | { k: Verb; a: A }>(null)
  const report = useReport()
  const close = () => setDlg(null)
  const decidable = (a: A, v: Verb) => can('approvals:decide') && a.requested_by !== me.id && (v === 'retry' ? a.status === 'failed' : a.status === 'pending')
  const cols: DCol<A>[] = [
    { key: 'action', title: 'Request', kind: 'enum', options: Object.entries(actionLabel).map(([value, label]) => ({ value, label })),
      render: (a) => <div><b>{actionLabel[a.action] ?? a.action}</b><div><Typography.Text type="secondary" style={{ fontSize: 12 }}>{summary(a)}</Typography.Text></div></div> },
    { key: 'status', title: 'Status', kind: 'enum', options: opts(['pending', 'approved', 'executed', 'failed', 'rejected', 'expired']), render: (a) => <Status s={a.status} /> },
    { key: 'requester_email', title: 'Requested by', kind: 'text', render: (a) => <>{a.requester_email}{a.requested_by === me.id && <Typography.Text type="secondary"> (you)</Typography.Text>}</> },
    { key: 'reason', title: 'Reason', kind: 'text', sort: false, render: (a) => <Typography.Text ellipsis style={{ maxWidth: 260 }}>“{a.reason}”</Typography.Text> },
    { key: 'requested_at', title: 'Requested', kind: 'time', render: (a) => when(a.requested_at) },
    { key: 'decider_email', title: 'Decided by', kind: 'text', nullable: true, render: (a) => a.decider_email ?? '—' },
    { key: 'expires_at', title: 'Expires', kind: 'time', render: (a) => when(a.expires_at) },
  ]
  return (
    <>
      <PageHead title="Approvals" sub="Dual control: prices, plans, packs, admin roles, large credit adjustments and large refunds need a second admin. Requests expire after 24 hours." />
      <DataTable<A> path="/approvals" columns={cols} reload={reload} searchPlaceholder="Action, reason, admin or error"
        defaultFilters={[{ field: 'status', op: 'in', value: ['pending', 'failed'] }]}
        onRow={(a) => setDlg({ k: 'view', a })}
        actions={(a) => [
          { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ k: 'view', a }) },
          { key: 'approve', label: 'Approve…', icon: <CheckOutlined />, hidden: !decidable(a, 'approve'), onClick: () => setDlg({ k: 'approve', a }) },
          { key: 'reject', label: 'Reject…', icon: <CloseOutlined />, danger: true, hidden: !decidable(a, 'reject'), onClick: () => setDlg({ k: 'reject', a }) },
          { key: 'retry', label: 'Retry', icon: <RedoOutlined />, hidden: !decidable(a, 'retry'), onClick: () => setDlg({ k: 'retry', a }) },
        ]} />
      {dlg?.k === 'view' && (
        <ViewModal title={actionLabel[dlg.a.action] ?? dlg.a.action} width={720} onClose={close}
          footer={<Space>
            {decidable(dlg.a, 'reject') && <Button danger icon={<CloseOutlined />} onClick={() => setDlg({ k: 'reject', a: dlg.a })}>Reject…</Button>}
            {decidable(dlg.a, 'approve') && <Button type="primary" icon={<CheckOutlined />} onClick={() => setDlg({ k: 'approve', a: dlg.a })}>Approve…</Button>}
            {decidable(dlg.a, 'retry') && <Button type="primary" icon={<RedoOutlined />} onClick={() => setDlg({ k: 'retry', a: dlg.a })}>Retry</Button>}
          </Space>}
          items={[
            { label: 'Summary', value: summary(dlg.a) || '—' },
            { label: 'Status', value: <Status s={dlg.a.status} /> },
            { label: 'Requested', value: <>{dlg.a.requester_email}{dlg.a.requested_by === me.id && ' (you)'} · {when(dlg.a.requested_at)}</> },
            { label: 'Reason', value: `“${dlg.a.reason}”` },
            { label: 'Decision', value: dlg.a.decider_email ? <>{dlg.a.status === 'rejected' ? 'Rejected' : 'Approved'} by {dlg.a.decider_email} · {when(dlg.a.decided_at)}{dlg.a.decision_note && ` · “${dlg.a.decision_note}”`}</> : '—' },
            { label: 'Executed', value: when(dlg.a.executed_at) },
            { label: 'Expires', value: when(dlg.a.expires_at) },
            { label: 'Payload', value: <Json v={dlg.a.payload} /> },
          ]}>
          {dlg.a.error && <Alert type="error" showIcon title={`Execution failed: ${dlg.a.error}`} style={{ marginTop: 12 }} />}
          {dlg.a.requested_by === me.id && ['pending', 'failed'].includes(dlg.a.status) && (
            <Alert type="info" showIcon title="You requested this. Another admin must decide it." style={{ marginTop: 12 }} />
          )}
        </ViewModal>
      )}
      {dlg && dlg.k !== 'view' && (
        <FormModal<{ note: string }> reason={false} danger={dlg.k === 'reject'}
          title={`${dlg.k === 'approve' ? 'Approve' : dlg.k === 'reject' ? 'Reject' : 'Retry'}: ${actionLabel[dlg.a.action] ?? dlg.a.action}`}
          confirm={dlg.k === 'approve' ? 'Approve and apply' : dlg.k === 'reject' ? 'Reject' : 'Retry now'}
          note={summary(dlg.a) || undefined} onClose={close}
          onSubmit={async (v) => {
            const m = await apost<Mutation>(`/approvals/${dlg.a.id}/${dlg.k}`, { note: v.note ?? '' })
            report(m, dlg.k === 'reject' ? 'Rejected' : 'Approved and applied')
            bump()
          }}>
          <Form.Item name="note" label="Note (optional)"><Input.TextArea rows={2} maxLength={500} autoFocus /></Form.Item>
        </FormModal>
      )}
    </>
  )
}
