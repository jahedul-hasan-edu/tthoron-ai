import { useState } from 'react'
import { Alert, Button, Card, Col, Descriptions, Form, Input, Row, Space, Switch, Tag, Typography } from 'antd'
import { EditOutlined, EyeOutlined, PoweroffOutlined } from '@ant-design/icons'
import { aput, when, type Mutation } from '../api'
import { DataTable, type DCol } from '../DataTable'
import { FormModal, Json, Mono, PageHead, Status, ViewModal, useAdmin, useLoad, useReload, useReport } from '../ui'

type Flag = { key: string; rules: { enabled?: boolean } & Record<string, unknown>; enabled: boolean; updated_at: string }
type Setting = { key: string; value: unknown; updated_at: string; updated_by: string | null }

const flagHelp: Record<string, string> = {
  'feature.image': 'Image generation (Silver and Gold).',
  'feature.video': 'Video generation (Gold).',
  'feature.weave': 'Weave: ask several models at once.',
  free_topup_unlocks_standard: 'Bronze users with top-up credits can use standard-tier models.',
}

export default function Settings() {
  const { can } = useAdmin()
  const settings = useLoad<{ items: Setting[] }>('/settings')
  const [flagKey, bumpFlags] = useReload()
  const [dlg, setDlg] = useState<null | { k: 'flip' | 'view' | 'edit'; f: Flag } | { k: 'maint'; enabled: boolean } | { k: 'ver' }>(null)
  const report = useReport()
  const get = (k: string) => settings.data?.items.find((s) => s.key === k)
  const m = (get('maintenance')?.value as { enabled: boolean; message: string } | undefined) ?? { enabled: false, message: '' }
  const minVer = (get('min_app_version')?.value as string | undefined) ?? ''
  const gateways = (get('payment_gateways')?.value as Record<string, boolean> | undefined) ?? {}
  const edit = can('flags:write')
  const close = () => setDlg(null)
  const saveSetting = async (key: string, value: unknown, reason: string) => {
    report(await aput<Mutation>(`/settings/${key}`, { reason, data: { value } }), 'Saved')
    settings.reload()
  }
  const flagCols: DCol<Flag>[] = [
    { key: 'key', title: 'Flag', kind: 'text', render: (f) => <div><Mono>{f.key}</Mono>{flagHelp[f.key] && <div><Typography.Text type="secondary" style={{ fontSize: 12 }}>{flagHelp[f.key]}</Typography.Text></div>}</div> },
    { key: 'enabled', title: 'On', kind: 'bool',
      render: (f) => <Switch checked={f.enabled} disabled={!edit} aria-label={f.key} onClick={(_, e) => { e.stopPropagation(); setDlg({ k: 'flip', f }) }} /> },
    { key: 'updated_at', title: 'Updated', kind: 'time', render: (f) => when(f.updated_at) },
  ]
  return (
    <>
      <PageHead title="Flags & settings"
        sub={<>Served to every client through <Mono>/v1/config</Mono>. Changes apply at once and are audited.{!edit && ' Only a superadmin can change these.'}</>} />
      <Card size="small" style={{ marginBottom: 16, ...(m.enabled ? { borderColor: '#faad14' } : {}) }}>
        <Row align="middle" gutter={16}>
          <Col flex="auto">
            <Typography.Title level={5} style={{ margin: 0 }}>Maintenance mode {m.enabled && <Tag color="orange">on</Tag>}</Typography.Title>
            <Typography.Text type="secondary">{m.enabled ? `“${m.message || 'No message'}”` : 'Off. The apps work normally.'}</Typography.Text>
          </Col>
          {edit && <Col><Button danger={!m.enabled} type={m.enabled ? 'primary' : 'default'} icon={<PoweroffOutlined />} onClick={() => setDlg({ k: 'maint', enabled: !m.enabled })}>{m.enabled ? 'Turn off' : 'Turn on'}</Button></Col>}
        </Row>
      </Card>
      <Row gutter={[16, 16]}>
        <Col xs={24} lg={15}>
          <DataTable<Flag> title="Feature flags" path="/flags" rowKey="key" columns={flagCols} reload={flagKey} size="small" searchPlaceholder="Flag key"
            onRow={(f) => setDlg({ k: 'view', f })}
            actions={(f) => [
              { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ k: 'view', f }) },
              { key: 'edit', label: 'Edit rules', icon: <EditOutlined />, hidden: !edit, onClick: () => setDlg({ k: 'edit', f }) },
              { key: 'flip', label: f.enabled ? 'Turn off' : 'Turn on', icon: <PoweroffOutlined />, danger: f.enabled, hidden: !edit, onClick: () => setDlg({ k: 'flip', f }) },
            ]} />
        </Col>
        <Col xs={24} lg={9}>
          <Card size="small" title="Clients" loading={settings.loading && !settings.data}>
            <Descriptions size="small" column={1} items={[
              { key: 'v', label: 'Minimum app version', children: <Space><Mono>{minVer}</Mono>{edit && <Button size="small" type="link" icon={<EditOutlined />} onClick={() => setDlg({ k: 'ver' })}>Change</Button>}</Space> },
              ...Object.entries(gateways).map(([g, on]) => ({
                key: g, label: g === 'fake' ? 'Test checkout (local only)' : g[0].toUpperCase() + g.slice(1),
                children: <Status s={on ? 'enabled' : 'off'} />,
              })),
            ]} />
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>Older Android builds are asked to update. Real gateway adapters (SSLCommerz, bKash, Nagad) are not built yet.</Typography.Text>
          </Card>
        </Col>
      </Row>

      {dlg?.k === 'view' && (
        <ViewModal title={<Mono>{dlg.f.key}</Mono>} onClose={close}
          footer={edit && <Button icon={<EditOutlined />} onClick={() => setDlg({ k: 'edit', f: dlg.f })}>Edit rules</Button>}
          items={[
            { label: 'Status', value: <Status s={dlg.f.enabled ? 'enabled' : 'off'} /> },
            { label: 'What it does', value: flagHelp[dlg.f.key] ?? '—' },
            { label: 'Updated', value: when(dlg.f.updated_at) },
            { label: 'Rules', value: <Json v={dlg.f.rules} /> },
          ]} />
      )}
      {dlg?.k === 'flip' && (
        <FormModal title={`${dlg.f.enabled ? 'Turn off' : 'Turn on'} ${dlg.f.key}`} confirm="Apply now" danger={dlg.f.enabled} onClose={close}
          onSubmit={async (_, reason) => {
            report(await aput<Mutation>(`/flags/${dlg.f.key}`, { reason, data: { value: { ...dlg.f.rules, enabled: !dlg.f.enabled } } }), 'Flag updated')
            bumpFlags()
          }} />
      )}
      {dlg?.k === 'edit' && (
        <FormModal<{ rules: string }> title={<>Edit <Mono>{dlg.f.key}</Mono></>} confirm="Apply now" width={600} onClose={close}
          initialValues={{ rules: JSON.stringify(dlg.f.rules, null, 2) }}
          onSubmit={async (v, reason) => {
            report(await aput<Mutation>(`/flags/${dlg.f.key}`, { reason, data: { value: JSON.parse(v.rules) } }), 'Flag updated')
            bumpFlags()
          }}>
          <Form.Item name="rules" label="Rules (JSON)" rules={[{ validator: (_, v) => { try { const o = JSON.parse(v); return o && typeof o === 'object' && !Array.isArray(o) ? Promise.resolve() : Promise.reject(new Error('Must be a JSON object')) } catch { return Promise.reject(new Error('Must be valid JSON')) } } }]}>
            <Input.TextArea autoSize={{ minRows: 4, maxRows: 14 }} className="mono" spellCheck={false} />
          </Form.Item>
        </FormModal>
      )}
      {dlg?.k === 'maint' && (
        <FormModal<{ message: string }> title={dlg.enabled ? 'Turn on maintenance mode' : 'Turn off maintenance mode'} danger={dlg.enabled} confirm="Apply now"
          note={dlg.enabled ? 'Clients show this message and stop sending requests.' : undefined} initialValues={{ message: m.message }}
          onClose={close} onSubmit={(v, r) => saveSetting('maintenance', { enabled: dlg.enabled, message: v.message ?? m.message }, r)}>
          {dlg.enabled && <Form.Item name="message" label="Message for users"><Input placeholder="We'll be back in 15 minutes." autoFocus /></Form.Item>}
        </FormModal>
      )}
      {dlg?.k === 'ver' && (
        <FormModal<{ v: string }> title="Minimum app version" onClose={close} initialValues={{ v: minVer }}
          onSubmit={(v, r) => saveSetting('min_app_version', v.v.trim(), r)}>
          <Form.Item name="v" label="Version" rules={[{ required: true, pattern: /^\d+\.\d+\.\d+$/, message: 'Use a version like 1.2.0' }]}>
            <Input className="mono" autoFocus />
          </Form.Item>
        </FormModal>
      )}
      {settings.error && <Alert type="error" showIcon title={settings.error} style={{ marginTop: 16 }} />}
    </>
  )
}
