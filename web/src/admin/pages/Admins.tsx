import { useState } from 'react'
import { Button, Checkbox, Col, Form, Input, Row, Space, Tag, Typography } from 'antd'
import { CheckCircleOutlined, EyeOutlined, KeyOutlined, PlusOutlined, StopOutlined, TeamOutlined } from '@ant-design/icons'
import { apost, when, type Mutation } from '../api'
import { DataTable, type DCol } from '../DataTable'
import { FormModal, Mono, PageHead, Status, ViewModal, useAdmin, useReload, useReport } from '../ui'
import { opts } from './Users'

type Adm = { id: string; email: string; display_name: string; roles: string[]; status: string; totp_enrolled: boolean; last_login_at: string | null; created_at: string; active_sessions: number }

const roleHelp: Record<string, string> = {
  support: 'Users, sessions, small credit adjustments, payments (read)',
  finance: 'Payments, refunds, subscriptions, finance, approvals',
  trust_safety: 'Suspend users, risk tiers, approvals',
  catalog: 'Models, prices, plans, packs, kill switches, approvals',
  superadmin: 'Everything, including flags, settings and admins',
}

const RolePicker = (
  <Checkbox.Group style={{ display: 'grid', gap: 4 }} options={Object.entries(roleHelp).map(([r, help]) => ({
    value: r, label: <span><b>{r}</b> <Typography.Text type="secondary" style={{ fontSize: 12 }}>{help}</Typography.Text></span>,
  }))} />
)
const roleRule = [{ required: true, type: 'array' as const, min: 1, message: 'Pick at least one role' }]

export default function Admins() {
  const { me } = useAdmin()
  const [reload, bump] = useReload()
  const [dlg, setDlg] = useState<{ k: 'new' } | { k: 'view' | 'roles' | 'disable' | 'enable' | 'reset'; a: Adm } | null>(null)
  const report = useReport()
  const close = () => setDlg(null)
  const run = async (path: string, data: object, reason: string, done: string) => {
    report(await apost<Mutation>(path, { reason, data }), done)
    bump()
  }
  const cols: DCol<Adm>[] = [
    { key: 'email', title: 'Admin', kind: 'text',
      render: (a) => <div><b>{a.display_name || a.email}</b>{a.id === me.id && <Typography.Text type="secondary"> (you)</Typography.Text>}<div><Typography.Text type="secondary" style={{ fontSize: 12 }}>{a.email}</Typography.Text></div></div> },
    { key: 'roles', title: 'Roles', kind: 'text', sort: false, render: (a) => <Space size={4} wrap>{a.roles.map((r) => <Tag key={r}>{r}</Tag>)}</Space> },
    { key: 'status', title: 'Status', kind: 'enum', options: opts(['active', 'disabled']), render: (a) => <Status s={a.status} /> },
    { key: 'totp_enrolled', title: 'Authenticator', kind: 'bool', render: (a) => (a.totp_enrolled ? <Tag color="green">set up</Tag> : <Tag color="orange">not set up</Tag>) },
    { key: 'last_login_at', title: 'Last sign-in', kind: 'time', nullable: true, render: (a) => <>{when(a.last_login_at)}{a.active_sessions > 0 && <Tag color="green" style={{ marginInlineStart: 6 }}>online</Tag>}</> },
    { key: 'created_at', title: 'Added', kind: 'time', render: (a) => when(a.created_at) },
  ]
  return (
    <>
      <PageHead title="Admins" sub="New admins and role changes need a second admin's approval. Everyone signs in with an email code and an authenticator app. Admins are disabled, not deleted, so the audit log keeps who did what." />
      <DataTable<Adm> path="/admins" columns={cols} reload={reload} searchPlaceholder="Email or name" onRow={(a) => setDlg({ k: 'view', a })}
        toolbar={<Button type="primary" icon={<PlusOutlined />} onClick={() => setDlg({ k: 'new' })}>Add admin</Button>}
        actions={(a) => {
          const self = a.id === me.id
          return [
            { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ k: 'view', a }) },
            { key: 'roles', label: 'Edit roles…', icon: <TeamOutlined />, hidden: self, onClick: () => setDlg({ k: 'roles', a }) },
            { key: 'reset', label: 'Reset authenticator', icon: <KeyOutlined />, hidden: self, onClick: () => setDlg({ k: 'reset', a }) },
            a.status === 'active'
              ? { key: 'disable', label: 'Disable', icon: <StopOutlined />, danger: true, hidden: self, onClick: () => setDlg({ k: 'disable', a }) }
              : { key: 'enable', label: 'Enable', icon: <CheckCircleOutlined />, hidden: self, onClick: () => setDlg({ k: 'enable', a }) },
          ]
        }} />
      {dlg?.k === 'view' && (
        <ViewModal title={dlg.a.display_name || dlg.a.email} onClose={close}
          footer={dlg.a.id !== me.id && <Button icon={<TeamOutlined />} onClick={() => setDlg({ k: 'roles', a: dlg.a })}>Edit roles…</Button>}
          items={[
            { label: 'Email', value: dlg.a.email },
            { label: 'ID', value: <Mono>{dlg.a.id}</Mono> },
            { label: 'Roles', value: <Space size={4} wrap>{dlg.a.roles.map((r) => <Tag key={r}>{r}</Tag>)}</Space> },
            { label: 'Status', value: <Status s={dlg.a.status} /> },
            { label: 'Authenticator', value: dlg.a.totp_enrolled ? 'set up' : 'not set up' },
            { label: 'Last sign-in', value: <>{when(dlg.a.last_login_at)}{dlg.a.active_sessions > 0 && ` · ${dlg.a.active_sessions} active session(s)`}</> },
            { label: 'Added', value: when(dlg.a.created_at) },
          ]} />
      )}
      {dlg?.k === 'new' && (
        <FormModal<{ email: string; display_name: string; roles: string[] }> title="Add an admin" dual width={600} onClose={close} initialValues={{ roles: ['support'] }}
          onSubmit={(v, r) => run('/admins', { email: v.email.trim(), display_name: v.display_name ?? '', roles: v.roles }, r, 'Admin created')}>
          <Row gutter={12}>
            <Col xs={24} sm={12}><Form.Item name="email" label="Email" rules={[{ required: true, type: 'email' }]}><Input autoFocus /></Form.Item></Col>
            <Col xs={24} sm={12}><Form.Item name="display_name" label="Name"><Input /></Form.Item></Col>
          </Row>
          <Form.Item name="roles" label="Roles" rules={roleRule}>{RolePicker}</Form.Item>
        </FormModal>
      )}
      {dlg?.k === 'roles' && (
        <FormModal<{ roles: string[] }> title={'Roles for ' + dlg.a.email} dual width={600} onClose={close} initialValues={{ roles: dlg.a.roles }}
          onSubmit={(v, r) => run(`/admins/${dlg.a.id}/roles`, { roles: v.roles }, r, 'Roles updated')}>
          <Form.Item name="roles" label="Roles" rules={roleRule}>{RolePicker}</Form.Item>
        </FormModal>
      )}
      {dlg?.k === 'disable' && (
        <FormModal title={'Disable ' + dlg.a.email} danger confirm="Disable" note="Ends their sessions now. They can't sign in until re-enabled."
          onClose={close} onSubmit={(_, r) => run(`/admins/${dlg.a.id}/disable`, {}, r, 'Admin disabled')} />
      )}
      {dlg?.k === 'enable' && (
        <FormModal title={'Enable ' + dlg.a.email} confirm="Enable" onClose={close} onSubmit={(_, r) => run(`/admins/${dlg.a.id}/enable`, {}, r, 'Admin enabled')} />
      )}
      {dlg?.k === 'reset' && (
        <FormModal title={'Reset authenticator for ' + dlg.a.email} confirm="Reset" note="Ends their sessions. Their next sign-in sets up a new authenticator."
          onClose={close} onSubmit={(_, r) => run(`/admins/${dlg.a.id}/reset-totp`, {}, r, 'Authenticator reset')} />
      )}
    </>
  )
}
