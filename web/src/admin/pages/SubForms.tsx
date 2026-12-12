import { useState } from 'react'
import { Button, Checkbox, DatePicker, Form, Select, Tag } from 'antd'
import { DeleteOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons'
import dayjs, { type Dayjs } from 'dayjs'
import { adelete, apatch, apost, when, type Mutation } from '../api'
import { DataTable, type DCol } from '../DataTable'
import { FormModal, Status, useAdmin, useLoad, useReload, useReport } from '../ui'

export type Sub = {
  id: string; workspace_id: string; user_id: string; user_contact: string; plan_id: string; status: string
  current_period_start: string; current_period_end: string; cancel_at_period_end: boolean; gateway: string; created_at: string
}

const STATUSES = ['active', 'past_due', 'cancelled', 'expired'].map((s) => ({ value: s, label: s.replace('_', ' ') }))

type V = { plan_id: string; status: string; current_period_end: Dayjs; cancel_at_period_end: boolean; grant_credits: boolean }

/** Create (pass userId) or edit (pass sub) a subscription. */
export function SubForm({ userId, sub, onClose, onDone }: { userId?: string; sub?: Sub; onClose: () => void; onDone: () => void }) {
  const report = useReport()
  const edit = !!sub
  const plans = useLoad<{ items: { id: string; name: string; rank: number; active: boolean }[] }>('/catalog/plans?limit=200')
  if (!plans.data) return null
  const paid = plans.data.items.filter((p) => p.id !== 'bronze').sort((a, b) => a.rank - b.rank)
    .map((p) => ({ value: p.id, label: p.active ? p.name : `${p.name} (not offered)` }))
  return (
    <FormModal<V> title={edit ? 'Edit subscription' : 'New subscription'} confirm={edit ? 'Save' : 'Create'}
      note={edit
        ? 'Changing the plan does not grant or take back credits. Use Adjust credits on the user page for that.'
        : 'Starts now. Any live subscription this user has ends now.'}
      initialValues={sub
        ? { plan_id: sub.plan_id, status: sub.status, current_period_end: dayjs(sub.current_period_end), cancel_at_period_end: sub.cancel_at_period_end }
        : { plan_id: paid[0]?.value, current_period_end: dayjs().add(30, 'day'), cancel_at_period_end: false, grant_credits: true }}
      onClose={onClose}
      onSubmit={async (v, reason) => {
        const data: Record<string, unknown> = {
          plan_id: v.plan_id, current_period_end: v.current_period_end.toISOString(), cancel_at_period_end: !!v.cancel_at_period_end,
        }
        if (edit) data.status = v.status
        else data.grant_credits = !!v.grant_credits
        const m = edit
          ? await apatch<Mutation>(`/subscriptions/${sub.id}`, { reason, data })
          : await apost<Mutation>(`/users/${userId}/subscriptions`, { reason, data })
        report(m, edit ? 'Subscription updated' : 'Subscription created')
        onDone()
      }}>
      <Form.Item name="plan_id" label="Plan" rules={[{ required: true }]}><Select options={paid} /></Form.Item>
      {edit && <Form.Item name="status" label="Status" rules={[{ required: true }]}><Select options={STATUSES} /></Form.Item>}
      <Form.Item name="current_period_end" label="Period ends" rules={[{ required: true }]}>
        <DatePicker showTime style={{ width: '100%' }} disabledDate={(d) => d.isBefore(dayjs(sub?.current_period_start ?? undefined), 'day')} />
      </Form.Item>
      <Form.Item name="cancel_at_period_end" valuePropName="checked"><Checkbox>Ends at period end (does not renew)</Checkbox></Form.Item>
      {!edit && <Form.Item name="grant_credits" valuePropName="checked"><Checkbox>Grant the plan's monthly credits until the period ends</Checkbox></Form.Item>}
    </FormModal>
  )
}

export function DeleteSub({ sub, onClose, onDone }: { sub: Sub; onClose: () => void; onDone: () => void }) {
  const report = useReport()
  return (
    <FormModal title="Delete subscription" danger confirm="Delete"
      note="Removes the record for good. If it was live, the user drops to Bronze now. Credits already granted stay until they expire."
      onClose={onClose}
      onSubmit={async (_, reason) => {
        report(await adelete<Mutation>(`/subscriptions/${sub.id}`, { reason }), 'Subscription deleted')
        onDone()
      }} />
  )
}

/** A user's subscriptions with add, edit and delete. */
export function SubsPanel({ userId, onChange }: { userId: string; onChange?: () => void }) {
  const { can } = useAdmin()
  const write = can('subscriptions:write')
  const [reload, bump] = useReload()
  const [dlg, setDlg] = useState<null | { k: 'add' } | { k: 'edit' | 'delete'; s: Sub }>(null)
  const done = () => { bump(); onChange?.() }
  const cols: DCol<Sub>[] = [
    { key: 'plan_id', title: 'Plan', kind: 'text', render: (r) => <Tag style={{ textTransform: 'capitalize' }}>{r.plan_id}</Tag> },
    { key: 'status', title: 'Status', kind: 'enum', options: STATUSES, render: (r) => <>{<Status s={r.status} />}{r.cancel_at_period_end && <Tag color="orange" style={{ marginInlineStart: 6 }}>ends at period end</Tag>}</> },
    { key: 'current_period_start', title: 'Period start', kind: 'time', render: (r) => when(r.current_period_start) },
    { key: 'current_period_end', title: 'Period ends', kind: 'time', render: (r) => when(r.current_period_end) },
    { key: 'gateway', title: 'Source', kind: 'text', render: (r) => r.gateway },
  ]
  return (
    <>
      <DataTable<Sub> path={`/subscriptions?user_id=${userId}`} columns={cols} reload={reload} searchPlaceholder="Subscription ID"
        toolbar={write && <Button type="primary" icon={<PlusOutlined />} onClick={() => setDlg({ k: 'add' })}>Add subscription</Button>}
        actions={(s) => [
          { key: 'edit', label: 'Edit', icon: <EditOutlined />, hidden: !write, onClick: () => setDlg({ k: 'edit', s }) },
          { key: 'delete', label: 'Delete', icon: <DeleteOutlined />, danger: true, hidden: !write, onClick: () => setDlg({ k: 'delete', s }) },
        ]} />
      {dlg?.k === 'add' && <SubForm userId={userId} onClose={() => setDlg(null)} onDone={done} />}
      {dlg?.k === 'edit' && <SubForm sub={dlg.s} onClose={() => setDlg(null)} onDone={done} />}
      {dlg?.k === 'delete' && <DeleteSub sub={dlg.s} onClose={() => setDlg(null)} onDone={done} />}
    </>
  )
}
