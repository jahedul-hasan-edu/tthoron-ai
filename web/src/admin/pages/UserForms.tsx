import { useState } from 'react'
import { Button, Checkbox, Col, Flex, Form, Input, Row, Segmented, Select, Tag } from 'antd'
import { DeleteOutlined, EditOutlined, EyeOutlined, PauseCircleOutlined, PlayCircleOutlined, PlusOutlined } from '@ant-design/icons'
import { adelete, apatch, apost, short, when, type Mutation } from '../api'
import { DataTable, type DCol } from '../DataTable'
import { FormModal, Mono, Status, ViewModal, useAdmin, useLoad, useReload, useReport } from '../ui'

export type UserRow = {
  id: string; display_name: string; email: string; phone: string; status: string; risk_tier: string
  created_at: string; suspended_until: string | null; workspace_id: string | null; plan_id: string; balance_mc: number
  device_id: string | null; devices: number; active_devices: number; primary_platform: string
}

export type Device = {
  id: string; user_id: string; token: string; platform: string; device_id: string; is_active: boolean
  user_ip: string; primary: boolean; created_at: string; updated_at: string
}

export const RISKS = ['trusted', 'standard', 'limited']
const STATUSES = ['active', 'restricted', 'suspended']
const platformName = (p: string) => (p === 'ios' ? 'iOS' : p === 'android' ? 'Android' : p)

// ── Create / edit user ──
type UserForm = { name: string; status: string; email: string; phone: string; risk_tier: string; device_id: string }

export function UserForm({ user, onClose, onDone }: { user?: UserRow; onClose: () => void; onDone: (id?: string) => void }) {
  const report = useReport()
  const devices = useLoad<{ items: Device[] }>(user ? `/users/${user.id}/devices?limit=200` : null)
  const edit = !!user
  return (
    <FormModal<UserForm> width={640} title={edit ? `Edit ${user.display_name || 'user'}` : 'New user'} confirm={edit ? 'Save' : 'Create user'}
      note={edit
        ? 'Email and phone are masked: leave them blank to keep the current ones. Plan and balance change from the user\'s page (subscription, credits).'
        : 'The user signs in with the email or phone. A personal workspace and wallet (Bronze plan, 0 credits) are created with the account.'}
      initialValues={{ name: user?.display_name ?? '', status: user?.status ?? 'active', risk_tier: user?.risk_tier ?? 'standard', device_id: user?.device_id ?? '' }}
      onClose={onClose}
      onSubmit={async (v, reason) => {
        const data: Record<string, unknown> = { name: v.name ?? '', risk_tier: v.risk_tier, status: v.status }
        if (v.email?.trim()) data.email = v.email.trim()
        if (v.phone?.trim()) data.phone = v.phone.trim()
        if (edit && (v.device_id || null) !== (user.device_id || null)) data.device_id = v.device_id || null
        if (!edit && !data.email && !data.phone) throw new Error('Give an email or a phone number')
        const m = edit ? await apatch<Mutation>(`/users/${user.id}`, { reason, data }) : await apost<Mutation>('/users', { reason, data })
        report(m, edit ? 'User updated' : 'User created')
        onDone((m.result as { user_id?: string } | undefined)?.user_id)
      }}>
      <Row gutter={12}>
        <Col xs={24} sm={12}>
          <Form.Item name="name" label="Name" rules={[{ max: 60 }]}>
            <Input autoFocus placeholder={edit ? '' : 'Defaults to the email name'} />
          </Form.Item>
        </Col>
        <Col xs={24} sm={12}>
          <Form.Item name="status" label="Status">
            <Select options={STATUSES.map((s) => ({ value: s, label: s }))} />
          </Form.Item>
        </Col>
        <Col xs={24} sm={12}>
          <Form.Item name="email" label="Email" rules={[{ type: 'email' }]}>
            <Input placeholder={edit ? user.email || 'none' : 'name@example.com'} />
          </Form.Item>
        </Col>
        <Col xs={24} sm={12}>
          <Form.Item name="phone" label="Phone">
            <Input inputMode="tel" placeholder={edit ? user.phone || 'none' : '01XXXXXXXXX'} />
          </Form.Item>
        </Col>
        <Col xs={24} sm={edit ? 12 : 24}>
          <Form.Item name="risk_tier" label="Risk tier" tooltip="Applies on the user's next token refresh (≤ 15 min). Suspending signs them out everywhere.">
            <Segmented block options={RISKS} />
          </Form.Item>
        </Col>
        {edit && (
          <Col xs={24} sm={12}>
            <Form.Item name="device_id" label="Primary device">
              <Select loading={devices.loading} options={[{ value: '', label: 'None' }, ...(devices.data?.items ?? [])
                .filter((d) => d.is_active || d.id === user.device_id)
                .map((d) => ({ value: d.id, label: `${platformName(d.platform)} · ${d.device_id}${d.is_active ? '' : ' (inactive)'}` }))]} />
            </Form.Item>
          </Col>
        )}
      </Row>
    </FormModal>
  )
}

export function DeleteUser({ user, onClose, onDone }: { user: UserRow; onClose: () => void; onDone: () => void }) {
  const report = useReport()
  return (
    <FormModal danger title={`Delete ${user.display_name || 'this user'}?`} confirm="Delete user" onClose={onClose}
      note={<>Signs them out everywhere, deletes their devices and removes their email and phone. The account keeps its ID so payments and the credit ledger stay intact. <b>This can't be undone.</b></>}
      onSubmit={async (_, reason) => {
        report(await adelete<Mutation>(`/users/${user.id}`, { reason }), 'User deleted')
        onDone()
      }} />
  )
}

// ── Devices ──
type DeviceFormV = { platform: string; device_id: string; token: string; user_ip: string; is_active: boolean; primary: boolean }

export function DeviceForm({ userId, device, onClose, onDone }: { userId: string; device?: Device; onClose: () => void; onDone: () => void }) {
  const report = useReport()
  const [form] = Form.useForm<DeviceFormV & { reason: string }>()
  const active = Form.useWatch('is_active', form)
  const edit = !!device
  return (
    <FormModal<DeviceFormV> form={form} width={640} title={edit ? 'Edit device' : 'Add device'} confirm={edit ? 'Save' : 'Add device'} onClose={onClose}
      note="The device ID is the phone's own identifier (Android ID or iOS identifierForVendor). The token is its push notification token."
      initialValues={{ platform: device?.platform ?? 'android', device_id: device?.device_id ?? '', token: device?.token ?? '', user_ip: device?.user_ip ?? '', is_active: device?.is_active ?? true, primary: device?.primary ?? false }}
      onSubmit={async (v, reason) => {
        const data = { platform: v.platform, device_id: v.device_id.trim(), token: v.token ?? '', user_ip: v.user_ip?.trim() || null, is_active: v.is_active, primary: v.is_active && v.primary }
        const m = edit ? await apatch<Mutation>(`/devices/${device.id}`, { reason, data }) : await apost<Mutation>(`/users/${userId}/devices`, { reason, data })
        report(m, edit ? 'Device updated' : 'Device added')
        onDone()
      }}>
      <Row gutter={12}>
        <Col xs={24} sm={8}>
          <Form.Item name="platform" label="Platform"><Select options={[{ value: 'android', label: 'Android' }, { value: 'ios', label: 'iOS' }]} /></Form.Item>
        </Col>
        <Col xs={24} sm={16}>
          <Form.Item name="device_id" label="Device ID" rules={[{ required: true, whitespace: true, message: 'Enter the device ID' }, { max: 200 }]}>
            <Input className="mono" autoFocus />
          </Form.Item>
        </Col>
        <Col xs={24} sm={8}>
          <Form.Item name="user_ip" label="User IP"><Input className="mono" placeholder="optional" /></Form.Item>
        </Col>
        <Col xs={24} sm={16}>
          <Form.Item name="token" label="Push token" rules={[{ max: 4096 }]}>
            <Input.TextArea className="mono" autoSize={{ minRows: 1, maxRows: 4 }} placeholder="optional" />
          </Form.Item>
        </Col>
      </Row>
      <Flex gap={16} wrap style={{ marginBottom: 10 }}>
        <Form.Item name="is_active" valuePropName="checked" noStyle><Checkbox>Active (receives notifications)</Checkbox></Form.Item>
        <Form.Item name="primary" valuePropName="checked" noStyle><Checkbox disabled={!active}>Primary device</Checkbox></Form.Item>
      </Flex>
    </FormModal>
  )
}

type DevDlg = null | { kind: 'add' } | { kind: 'edit' | 'view' | 'delete' | 'toggle'; d: Device }

export function DevicesPanel({ userId, onChange }: { userId: string; onChange?: () => void }) {
  const { can } = useAdmin()
  const report = useReport()
  const [reload, bump] = useReload()
  const [dlg, setDlg] = useState<DevDlg>(null)
  const done = () => { bump(); onChange?.() }
  const write = can('users:write')
  const cols: DCol<Device>[] = [
    { key: 'platform', title: 'Device', kind: 'enum', options: [{ value: 'android', label: 'Android' }, { value: 'ios', label: 'iOS' }],
      render: (d) => <div><b>{platformName(d.platform)}</b>{d.primary && <Tag color="blue" style={{ marginInlineStart: 6 }}>primary</Tag>}<div><Mono muted>{d.device_id}</Mono></div></div> },
    { key: 'token', title: 'Push token', render: (d) => <Mono muted>{d.token ? d.token.slice(0, 16) + '…' : '—'}</Mono> },
    { key: 'user_ip', title: 'User IP', kind: 'text', render: (d) => <Mono muted>{d.user_ip || '—'}</Mono> },
    { key: 'is_active', title: 'Status', kind: 'bool', render: (d) => <Status s={d.is_active ? 'active' : 'inactive'} /> },
    { key: 'created_at', title: 'Registered', kind: 'time', render: (d) => when(d.created_at) },
    { key: 'updated_at', title: 'Updated', kind: 'time', render: (d) => when(d.updated_at) },
  ]
  return (
    <>
      <DataTable<Device> path={`/users/${userId}/devices`} columns={cols} reload={reload} searchPlaceholder="Device ID, IP or token"
        onRow={(d) => setDlg({ kind: 'view', d })}
        toolbar={write && <Button type="primary" icon={<PlusOutlined />} onClick={() => setDlg({ kind: 'add' })}>Add device</Button>}
        actions={(d) => [
          { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ kind: 'view', d }) },
          { key: 'edit', label: 'Edit', icon: <EditOutlined />, hidden: !write, onClick: () => setDlg({ kind: 'edit', d }) },
          { key: 'toggle', label: d.is_active ? 'Deactivate' : 'Activate', icon: d.is_active ? <PauseCircleOutlined /> : <PlayCircleOutlined />, hidden: !write, onClick: () => setDlg({ kind: 'toggle', d }) },
          { key: 'delete', label: 'Delete', icon: <DeleteOutlined />, danger: true, hidden: !write, onClick: () => setDlg({ kind: 'delete', d }) },
        ]} />
      {dlg?.kind === 'view' && (
        <ViewModal title={<>Device · <Mono>{short(dlg.d.id)}</Mono></>} onClose={() => setDlg(null)}
          footer={write && <Button icon={<EditOutlined />} onClick={() => setDlg({ kind: 'edit', d: dlg.d })}>Edit</Button>}
          items={[
            { label: 'ID (ours)', value: <Mono>{dlg.d.id}</Mono> },
            { label: 'Platform', value: platformName(dlg.d.platform) },
            { label: 'Device ID', value: <Mono>{dlg.d.device_id}</Mono> },
            { label: 'Status', value: <><Status s={dlg.d.is_active ? 'active' : 'inactive'} />{dlg.d.primary && <Tag color="blue" style={{ marginInlineStart: 6 }}>primary</Tag>}</> },
            { label: 'User IP', value: <Mono>{dlg.d.user_ip || '—'}</Mono> },
            { label: 'Push token', value: <Mono>{dlg.d.token || '—'}</Mono> },
            { label: 'Registered', value: when(dlg.d.created_at) },
            { label: 'Updated', value: when(dlg.d.updated_at) },
          ]} />
      )}
      {(dlg?.kind === 'add' || dlg?.kind === 'edit') && (
        <DeviceForm userId={userId} device={dlg.kind === 'edit' ? dlg.d : undefined} onClose={() => setDlg(null)} onDone={done} />
      )}
      {dlg?.kind === 'toggle' && (
        <FormModal title={dlg.d.is_active ? 'Deactivate device' : 'Activate device'} confirm={dlg.d.is_active ? 'Deactivate' : 'Activate'}
          note={dlg.d.is_active ? 'It stops receiving notifications. If it was the primary device, the newest active device becomes primary.' : 'It receives notifications again.'}
          onClose={() => setDlg(null)}
          onSubmit={async (_, reason) => {
            report(await apatch<Mutation>(`/devices/${dlg.d.id}`, { reason, data: { is_active: !dlg.d.is_active } }), dlg.d.is_active ? 'Device deactivated' : 'Device activated')
            done()
          }} />
      )}
      {dlg?.kind === 'delete' && (
        <FormModal danger title="Delete device" confirm="Delete"
          note={<>Removes <Mono>{dlg.d.device_id}</Mono> and its push token. The app registers it again the next time the user signs in on it.</>}
          onClose={() => setDlg(null)}
          onSubmit={async (_, reason) => {
            report(await adelete<Mutation>(`/devices/${dlg.d.id}`, { reason }), 'Device deleted')
            done()
          }} />
      )}
    </>
  )
}
