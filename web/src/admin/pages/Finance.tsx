import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Alert, Button, Card, Col, DatePicker, Form, InputNumber, Row, Segmented, Skeleton, Space, Table, Typography } from 'antd'
import { DeleteOutlined, EditOutlined, EyeOutlined, PlusOutlined } from '@ant-design/icons'
import dayjs, { type Dayjs } from 'dayjs'
import { credits, taka } from '../../api'
import { adelete, aput, qs, short, when, type Mutation } from '../api'
import { DataTable, type DCol } from '../DataTable'
import { FormModal, Mono, PageHead, Stat, Status, ViewModal, useAdmin, useLoad, useReload, useReport } from '../ui'
import { opts } from './Users'

type R = '7d' | '30d' | '90d'
type MarginRow = {
  model_id: string; provider: string; generations: number; credits_mc: number; provider_cost_usd_micros: number
  credit_value_poisha: number; provider_cost_poisha: number; margin_poisha: number; margin_pct: number
}
type Margin = {
  range_days: number; fx_day: string; effective_usd_bdt: number; openrouter_fee_pct: number
  totals: { credit_value_poisha: number; provider_cost_poisha: number; gross_payments_poisha: number; gateway_fees_poisha: number; infra_poisha: number; net_poisha: number }
}
type FX = { day: string; usd_bdt: number; effective_usd_bdt: number; openrouter_fee_pct: number }
type Infra = { month: string; storage_vm_bdt_poisha: number }

const RangePick = ({ r, set }: { r: R; set: (r: R) => void }) => (
  <Segmented<R> value={r} onChange={set} options={[{ value: '7d', label: '7 days' }, { value: '30d', label: '30 days' }, { value: '90d', label: '90 days' }]} />
)

const marginCols: DCol<MarginRow>[] = [
  { key: 'model_id', title: 'Model', kind: 'text', render: (x) => <Mono>{x.model_id}</Mono> },
  { key: 'provider', title: 'Provider', kind: 'text' },
  { key: 'generations', title: 'Generations', kind: 'num', align: 'right', render: (x) => x.generations.toLocaleString('en-IN') },
  { key: 'credits_mc', title: 'Credits', kind: 'num', scale: 1000, align: 'right', render: (x) => credits(x.credits_mc) },
  { key: 'credit_value_poisha', title: 'Value', kind: 'num', scale: 100, unit: '৳', align: 'right', render: (x) => taka(x.credit_value_poisha) },
  { key: 'provider_cost_poisha', title: 'Cost', kind: 'num', scale: 100, unit: '৳', align: 'right', render: (x) => taka(x.provider_cost_poisha) },
  { key: 'margin_pct', title: 'Margin', kind: 'num', unit: '%', align: 'right',
    render: (x) => <Typography.Text strong type={x.margin_poisha < 0 ? 'danger' : undefined}>{x.margin_pct.toFixed(0)}%</Typography.Text> },
]

export function Finance() {
  const { can } = useAdmin()
  const [r, setR] = useState<R>('30d')
  const { data: m, error } = useLoad<Margin>('/finance/margin' + qs({ range: r }))
  const [fxKey, bumpFx] = useReload()
  const [infKey, bumpInf] = useReload()
  const [dlg, setDlg] = useState<null | { k: 'fx'; f?: FX } | { k: 'infra'; i?: Infra } | { k: 'fx-view' | 'fx-del'; f: FX } | { k: 'inf-del'; i: Infra }>(null)
  const report = useReport()
  const write = can('finance:write')
  const close = () => setDlg(null)
  const fxCols: DCol<FX>[] = [
    { key: 'day', title: 'Day', kind: 'text' },
    { key: 'usd_bdt', title: 'Mid ৳/$', kind: 'num', align: 'right' },
    { key: 'effective_usd_bdt', title: 'Effective ৳/$', kind: 'num', align: 'right', render: (f) => <b>{f.effective_usd_bdt}</b> },
    { key: 'openrouter_fee_pct', title: 'OR fee', kind: 'num', unit: '%', align: 'right', render: (f) => `${f.openrouter_fee_pct}%` },
  ]
  const infCols: DCol<Infra>[] = [
    { key: 'month', title: 'Month', kind: 'text' },
    { key: 'storage_vm_bdt_poisha', title: 'Storage + VM', kind: 'num', scale: 100, unit: '৳', align: 'right', render: (i) => taka(i.storage_vm_bdt_poisha) },
  ]
  return (
    <>
      <PageHead title="Finance" extra={<RangePick r={r} set={setR} />}
        sub="Margin = credit value at ৳1 = 10 credits, minus provider cost at the effective USD→BDT rate plus the OpenRouter fee. Net also subtracts gateway fees and infrastructure." />
      {error && <Alert type="error" showIcon title={error} style={{ marginBottom: 16 }} />}
      {!m ? <Skeleton active /> : (
        <>
          {!m.fx_day && <Alert type="warning" showIcon style={{ marginBottom: 16 }} title="No FX rate recorded yet, so provider costs show as ৳0. Record today's rate below." />}
          <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
            <Col xs={12} lg={6}><Stat label="Payments" value={taka(m.totals.gross_payments_poisha)} hint={`fees ${taka(m.totals.gateway_fees_poisha)}`} /></Col>
            <Col xs={12} lg={6}><Stat label="Credits used (value)" value={taka(m.totals.credit_value_poisha)} /></Col>
            <Col xs={12} lg={6}><Stat label="Provider cost" value={taka(m.totals.provider_cost_poisha)} hint={m.fx_day ? `৳${m.effective_usd_bdt}/$ · ${m.fx_day}` : 'no FX rate'} /></Col>
            <Col xs={12} lg={6}><Stat label="Net" value={taka(m.totals.net_poisha)} hint={`infra ${taka(m.totals.infra_poisha)}`} tone={m.totals.net_poisha < 0 ? 'warn' : undefined} /></Col>
          </Row>
        </>
      )}
      <DataTable<MarginRow> title="Margin by model" path={'/finance/margin/models' + qs({ range: r })} rowKey="model_id" columns={marginCols}
        searchPlaceholder="Model ID" empty="No usage in this period." />
      <Row gutter={[16, 16]} style={{ marginTop: 16 }}>
        <Col xs={24} lg={14}>
          <DataTable<FX> title="FX rates" path="/finance/fx" rowKey="day" columns={fxCols} reload={fxKey} size="small" pageSize={10} search={false}
            toolbar={write && <Button icon={<PlusOutlined />} onClick={() => setDlg({ k: 'fx' })}>Record rate</Button>}
            actions={(f) => [
              { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ k: 'fx-view', f }) },
              { key: 'edit', label: 'Edit', icon: <EditOutlined />, hidden: !write, onClick: () => setDlg({ k: 'fx', f }) },
              { key: 'delete', label: 'Delete', icon: <DeleteOutlined />, danger: true, hidden: !write, onClick: () => setDlg({ k: 'fx-del', f }) },
            ]} />
        </Col>
        <Col xs={24} lg={10}>
          <DataTable<Infra> title="Infrastructure" path="/finance/infra" rowKey="month" columns={infCols} reload={infKey} size="small" pageSize={10} search={false}
            empty="None yet. Storage and VM costs per month."
            toolbar={write && <Button icon={<PlusOutlined />} onClick={() => setDlg({ k: 'infra' })}>Record month</Button>}
            actions={(i) => [
              { key: 'edit', label: 'Edit', icon: <EditOutlined />, hidden: !write, onClick: () => setDlg({ k: 'infra', i }) },
              { key: 'delete', label: 'Delete', icon: <DeleteOutlined />, danger: true, hidden: !write, onClick: () => setDlg({ k: 'inf-del', i }) },
            ]} />
        </Col>
      </Row>
      {dlg?.k === 'fx-view' && (
        <ViewModal title={`FX rate · ${dlg.f.day}`} onClose={close} items={[
          { label: 'Day', value: dlg.f.day },
          { label: 'Mid-market', value: `৳${dlg.f.usd_bdt} per $` },
          { label: 'Effective', value: `৳${dlg.f.effective_usd_bdt} per $` },
          { label: 'OpenRouter fee', value: `${dlg.f.openrouter_fee_pct}%` },
        ]} />
      )}
      {dlg?.k === 'fx' && (
        <FormModal<{ day: Dayjs; usd_bdt: number; effective_usd_bdt: number; openrouter_fee_pct: number }> title={dlg.f ? `Edit FX rate · ${dlg.f.day}` : 'Record FX rate'}
          note="Effective rate = mid-market + exchange spread + bank charges." onClose={close}
          initialValues={{ day: dayjs(dlg.f?.day), usd_bdt: dlg.f?.usd_bdt, effective_usd_bdt: dlg.f?.effective_usd_bdt, openrouter_fee_pct: dlg.f?.openrouter_fee_pct ?? 5.5 }}
          onSubmit={async (v, reason) => {
            report(await aput<Mutation>('/finance/fx', { reason, data: { day: v.day.format('YYYY-MM-DD'), usd_bdt: v.usd_bdt, effective_usd_bdt: v.effective_usd_bdt, openrouter_fee_pct: v.openrouter_fee_pct } }), 'Rate saved')
            bumpFx()
          }}>
          <Row gutter={12}>
            <Col span={12}><Form.Item name="day" label="Day" rules={[{ required: true }]}><DatePicker style={{ width: '100%' }} disabled={!!dlg.f} /></Form.Item></Col>
            <Col span={12}><Form.Item name="openrouter_fee_pct" label="OpenRouter fee %" rules={[{ required: true }]}><InputNumber min={0} step={0.1} style={{ width: '100%' }} /></Form.Item></Col>
            <Col span={12}><Form.Item name="usd_bdt" label="Mid-market ৳ per $" rules={[{ required: true }, { type: 'number', min: 0.01 }]}><InputNumber min={0} style={{ width: '100%' }} /></Form.Item></Col>
            <Col span={12}>
              <Form.Item name="effective_usd_bdt" label="Effective ৳ per $" dependencies={['usd_bdt']}
                rules={[{ required: true }, ({ getFieldValue }) => ({ validator: (_, v) => (v >= (getFieldValue('usd_bdt') ?? 0) ? Promise.resolve() : Promise.reject(new Error('At least the mid-market rate'))) })]}>
                <InputNumber min={0} style={{ width: '100%' }} />
              </Form.Item>
            </Col>
          </Row>
        </FormModal>
      )}
      {dlg?.k === 'fx-del' && (
        <FormModal danger title={`Delete the FX rate for ${dlg.f.day}?`} confirm="Delete" onClose={close}
          note="Margins then use the most recent remaining rate."
          onSubmit={async (_, reason) => { report(await adelete<Mutation>(`/finance/fx/${dlg.f.day}`, { reason }), 'Rate deleted'); bumpFx() }} />
      )}
      {dlg?.k === 'infra' && (
        <FormModal<{ month: Dayjs; amount: number }> title={dlg.i ? `Edit infrastructure · ${dlg.i.month}` : 'Record infrastructure cost'} onClose={close}
          initialValues={{ month: dayjs(dlg.i ? dlg.i.month + '-01' : undefined), amount: dlg.i ? dlg.i.storage_vm_bdt_poisha / 100 : undefined }}
          onSubmit={async (v, reason) => {
            report(await aput<Mutation>('/finance/infra', { reason, data: { month: v.month.format('YYYY-MM'), storage_vm_bdt_poisha: Math.round(v.amount * 100) } }), 'Saved')
            bumpInf()
          }}>
          <Row gutter={12}>
            <Col span={12}><Form.Item name="month" label="Month" rules={[{ required: true }]}><DatePicker picker="month" style={{ width: '100%' }} disabled={!!dlg.i} /></Form.Item></Col>
            <Col span={12}><Form.Item name="amount" label="Storage + VM (৳)" rules={[{ required: true }, { type: 'number', min: 0 }]}><InputNumber min={0} precision={2} style={{ width: '100%' }} /></Form.Item></Col>
          </Row>
        </FormModal>
      )}
      {dlg?.k === 'inf-del' && (
        <FormModal danger title={`Delete infrastructure cost for ${dlg.i.month}?`} confirm="Delete" onClose={close}
          onSubmit={async (_, reason) => { report(await adelete<Mutation>(`/finance/infra/${dlg.i.month}`, { reason }), 'Deleted'); bumpInf() }} />
      )}
    </>
  )
}

type URow = { key: string; generations: number; in_tokens: number; out_tokens: number; credits_mc: number; failed: number; avg_ttft_ms: number | null }
type Gen = {
  id: string; user_id: string; kind: string; model_id: string; status: string; error_code: string | null; started_at: string; finished_at: string | null
  ttft_ms: number | null; duration_ms: number | null; in_tokens: number; out_tokens: number; credits_mc: number
}

const usageCols: DCol<URow>[] = [
  { key: 'key', title: 'Model', kind: 'text', render: (m) => <Mono>{m.key}</Mono> },
  { key: 'generations', title: 'Generations', kind: 'num', align: 'right', render: (m) => m.generations.toLocaleString('en-IN') },
  { key: 'failed', title: 'Failed', kind: 'num', align: 'right' },
  { key: 'in_tokens', title: 'In tokens', kind: 'num', align: 'right', render: (m) => m.in_tokens.toLocaleString('en-IN') },
  { key: 'out_tokens', title: 'Out tokens', kind: 'num', align: 'right', render: (m) => m.out_tokens.toLocaleString('en-IN') },
  { key: 'credits_mc', title: 'Credits', kind: 'num', scale: 1000, align: 'right', render: (m) => credits(m.credits_mc) },
  { key: 'avg_ttft_ms', title: 'Avg TTFT', kind: 'num', unit: 'ms', nullable: true, align: 'right', render: (m) => (m.avg_ttft_ms == null ? '—' : `${m.avg_ttft_ms} ms`) },
]

export function UsagePage() {
  const [r, setR] = useState<R>('30d')
  const [view, setView] = useState<Gen | null>(null)
  const { data, error } = useLoad<{ by_day: URow[]; by_mode: URow[] }>('/usage' + qs({ range: r }))
  const peak = Math.max(1, ...(data?.by_day.map((d) => d.credits_mc) ?? [1]))
  const genCols: DCol<Gen>[] = [
    { key: 'started_at', title: 'Started', kind: 'time', render: (g) => when(g.started_at) },
    { key: 'model_id', title: 'Model', kind: 'text', render: (g) => <Mono>{g.model_id}</Mono> },
    { key: 'kind', title: 'Kind', kind: 'enum', options: opts(['chat', 'image', 'video', 'compare']) },
    { key: 'user_id', title: 'User', kind: 'text', render: (g) => <Link to={'/admin/users/' + g.user_id} onClick={(e) => e.stopPropagation()}><Mono>{short(g.user_id)}</Mono></Link> },
    { key: 'status', title: 'Status', kind: 'enum', options: opts(['queued', 'running', 'complete', 'cancelled', 'interrupted', 'failed']),
      render: (g) => <Space size={4}><Status s={g.status} />{g.error_code && <Typography.Text type="secondary">{g.error_code}</Typography.Text>}</Space> },
    { key: 'in_tokens', title: 'In', kind: 'num', align: 'right' },
    { key: 'out_tokens', title: 'Out', kind: 'num', align: 'right' },
    { key: 'ttft_ms', title: 'TTFT', kind: 'num', unit: 'ms', nullable: true, align: 'right', render: (g) => (g.ttft_ms == null ? '—' : `${g.ttft_ms} ms`) },
    { key: 'credits_mc', title: 'Credits', kind: 'num', scale: 1000, align: 'right', render: (g) => credits(g.credits_mc) },
  ]
  return (
    <>
      <PageHead title="Usage" sub="Platform-wide generations. Prompts and replies are never shown." extra={<RangePick r={r} set={setR} />} />
      {error && <Alert type="error" showIcon title={error} style={{ marginBottom: 16 }} />}
      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col xs={24} lg={14}>
          <Card size="small" title="Credits per day" loading={!data}>
            <div className="bars">
              {data?.by_day.map((d) => (
                <div key={d.key} title={`${d.key}: ${credits(d.credits_mc)} credits, ${d.generations} generations`}>
                  <i style={{ height: `${(d.credits_mc / peak) * 110}px` }} />
                  {data.by_day.length <= 31 && <span>{d.key.slice(8)}</span>}
                </div>
              ))}
              {data?.by_day.length === 0 && <Typography.Text type="secondary">No usage.</Typography.Text>}
            </div>
          </Card>
        </Col>
        <Col xs={24} lg={10}>
          <Card size="small" title="By mode" loading={!data}>
            <Table size="small" rowKey="key" pagination={false} dataSource={data?.by_mode ?? []} columns={[
              { title: 'Mode', dataIndex: 'key' },
              { title: 'Generations', dataIndex: 'generations', align: 'right' },
              { title: 'Credits', align: 'right', render: (_, x: URow) => credits(x.credits_mc) },
            ]} />
          </Card>
        </Col>
      </Row>
      <Space orientation="vertical" size={16} style={{ width: '100%' }}>
        <DataTable<URow> title="By model" path={'/usage/models' + qs({ range: r })} rowKey="key" columns={usageCols} searchPlaceholder="Model ID" pageSize={10} />
        <DataTable<Gen> title="Generations" path="/generations" columns={genCols} searchPlaceholder="ID, user ID, model or error code" onRow={setView}
          actions={(g) => [{ key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setView(g) }]} />
      </Space>
      {view && (
        <ViewModal title={<>Generation · <Mono>{short(view.id)}</Mono></>} onClose={() => setView(null)} items={[
          { label: 'ID', value: <Mono>{view.id}</Mono> },
          { label: 'User', value: <Link to={'/admin/users/' + view.user_id}><Mono>{view.user_id}</Mono></Link> },
          { label: 'Model · kind', value: <><Mono>{view.model_id}</Mono> · {view.kind}</> },
          { label: 'Status', value: <Space><Status s={view.status} />{view.error_code && <Mono>{view.error_code}</Mono>}</Space> },
          { label: 'Started', value: when(view.started_at) },
          { label: 'Finished', value: when(view.finished_at) },
          { label: 'Timing', value: `TTFT ${view.ttft_ms ?? '—'} ms · total ${view.duration_ms ?? '—'} ms` },
          { label: 'Tokens', value: `${view.in_tokens.toLocaleString()} in → ${view.out_tokens.toLocaleString()} out` },
          { label: 'Credits', value: credits(view.credits_mc) },
        ]} />
      )}
    </>
  )
}
