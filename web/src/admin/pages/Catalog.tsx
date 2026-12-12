import { useState } from 'react'
import { Button, Card, Checkbox, Col, Form, Input, InputNumber, Row, Select, Space, Switch, Table, Tabs, Tag, Typography } from 'antd'
import {
  CheckCircleOutlined, DeleteOutlined, DollarOutlined, EditOutlined, EyeOutlined, LockOutlined, PlusOutlined, StopOutlined, WarningOutlined,
} from '@ant-design/icons'
import { credits, taka } from '../../api'
import { adelete, apatch, apost, aput, when, type Mutation } from '../api'
import { DataTable, type DCol } from '../DataTable'
import { FormModal, FormSection, Mono, PageHead, Status, ViewModal, useAdmin, useLoad, useReload, useReport } from '../ui'
import { opts } from './Users'

type Model = {
  id: string; provider_id: string; provider_status: string; provider_model_id: string; display_name: string; description: string
  tier: string; context_window: number; max_output: number; status: string; sort: number; fallback_model_ids: string[]
  price_id: string | null; in_mc_per_1k: number | null; out_mc_per_1k: number | null; image_mc: number | null
  price_effective_from: string | null; pending_price: boolean
  modes: Modality[]; cost_type: Cost; temperature: number | null; top_p: number | null; top_k: number | null
  reasoning_effort: Effort | null; base_url: string; empty_retries: number; timeout_s: number
}
type Modality = 'text' | 'image' | 'video'
type Cost = 'low' | 'medium' | 'high'
type Effort = 'none' | 'minimal' | 'low' | 'medium' | 'high'
const MODALITIES: Modality[] = ['text', 'image', 'video']
type Prompt = { id: string; name: string; system_prompt: string; active: boolean; sort: number; conversations: number }
type Plan = {
  id: string; name: string; rank: number; price_poisha: number; period: string; monthly_credits_mc: number
  entitlements: Record<string, unknown>; active: boolean; version: number; subscribers: number; pending_edit: boolean
}
type Product = { id: string; kind: string; price_poisha: number; credits_mc: number; validity_days: number; active: boolean; sold_30d: number; pending_edit: boolean }
type Provider = { id: string; name: string; status: string; models: number; base_url: string; key_stored: boolean }
type Items<T> = { items: T[] }

export default function Catalog() {
  return (
    <>
      <PageHead title="Catalog" sub="Models, system prompts, prices, plans and top-up packs. Price, plan and pack changes need a second admin; everything else applies at once." />
      <Tabs destroyOnHidden items={[
        { key: 'models', label: 'Models & prices', children: <Models /> },
        { key: 'prompts', label: 'System prompts', children: <Prompts /> },
        { key: 'plans', label: 'Plans', children: <Plans /> },
        { key: 'products', label: 'Top-up packs', children: <Products /> },
        { key: 'providers', label: 'Providers', children: <Providers /> },
      ]} />
    </>
  )
}

const perK = (mc: number | null) => (mc == null ? '—' : credits(mc))
const ACTIVE_OPTS = opts(['active', 'degraded', 'disabled'])

// ── Models ──
function Models() {
  const { can } = useAdmin()
  const [reload, bump] = useReload()
  const all = useLoad<Items<Model>>(`/catalog/models?limit=200&r=${reload}`)
  const providers = useLoad<Items<Provider>>('/catalog/providers?limit=200')
  const [dlg, setDlg] = useState<null | { k: 'new' } | { k: 'view' | 'edit' | 'price'; m: Model } | { k: 'status'; m: Model; to: string }>(null)
  const report = useReport()
  const close = () => setDlg(null)
  const cols: DCol<Model>[] = [
    { key: 'display_name', title: 'Model', kind: 'text', render: (m) => <div><b>{m.display_name}</b><div><Mono muted>{m.id} → {m.provider_model_id}</Mono></div></div> },
    { key: 'modes', title: 'Serves', kind: 'text', sort: false, render: (m) => <Space size={4}>{m.modes.map((x) => <Tag key={x}>{x}</Tag>)}</Space> },
    { key: 'tier', title: 'Tier', kind: 'enum', options: opts(['lite', 'standard', 'frontier']), render: (m) => <Tag color={m.tier === 'frontier' ? 'gold' : undefined}>{m.tier}</Tag> },
    { key: 'cost_type', title: 'Cost', kind: 'enum', options: opts(['low', 'medium', 'high']) },
    { key: 'provider_id', title: 'Provider', kind: 'text', render: (m) => <span>{m.provider_id}{m.provider_status === 'disabled' && <> · <Status s="disabled" /></>}</span> },
    { key: 'in_mc_per_1k', title: 'In / 1k tok', kind: 'num', nullable: true, align: 'right', render: (m) => perK(m.in_mc_per_1k) },
    { key: 'out_mc_per_1k', title: 'Out / 1k tok', kind: 'num', nullable: true, align: 'right',
      render: (m) => <>{perK(m.out_mc_per_1k)}{m.pending_price && <Tag color="orange" style={{ marginInlineStart: 6 }}>pending</Tag>}</> },
    { key: 'status', title: 'Status', kind: 'enum', options: ACTIVE_OPTS, render: (m) => <Status s={m.status} /> },
    { key: 'sort', title: 'Sort', kind: 'num', align: 'right' },
  ]
  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <Defaults models={all.data?.items ?? []} />
      <DataTable<Model> path="/catalog/models" columns={cols} reload={reload} searchPlaceholder="Model ID, name or provider model"
        onRow={(m) => setDlg({ k: 'view', m })}
        toolbar={can('catalog:write') && <Button type="primary" icon={<PlusOutlined />} onClick={() => setDlg({ k: 'new' })}>Add model</Button>}
        actions={(m) => [
          { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ k: 'view', m }) },
          { key: 'edit', label: 'Edit', icon: <EditOutlined />, hidden: !can('catalog:write'), onClick: () => setDlg({ k: 'edit', m }) },
          { key: 'price', label: 'Publish price…', icon: <DollarOutlined />, hidden: !can('pricing:write'), onClick: () => setDlg({ k: 'price', m }) },
          ...(['active', 'degraded', 'disabled'] as const).filter((s) => s !== m.status).map((s) => ({
            key: s, label: s === 'active' ? 'Enable' : s === 'degraded' ? 'Mark degraded' : 'Disable (kill switch)',
            icon: s === 'active' ? <CheckCircleOutlined /> : s === 'degraded' ? <WarningOutlined /> : <StopOutlined />,
            danger: s === 'disabled', hidden: !can('killswitch:write'), onClick: () => setDlg({ k: 'status', m, to: s }),
          })),
        ]} />
      <Typography.Text type="secondary" style={{ fontSize: 12 }}>
        Credits per 1,000 tokens. 1 credit = 1,000 mc. Disabled models and models of disabled providers disappear from the apps within 30 seconds.
        A new model starts disabled: publish its price, then enable it. Models can't be deleted (usage and prices reference them): disable them instead.
      </Typography.Text>
      {dlg?.k === 'view' && (
        <ViewModal title={dlg.m.display_name} onClose={close} width={720}
          footer={can('catalog:write') && <Button icon={<EditOutlined />} onClick={() => setDlg({ k: 'edit', m: dlg.m })}>Edit</Button>}
          items={[
            { label: 'Model ID', value: <Mono>{dlg.m.id}</Mono> },
            { label: 'Provider', value: <>{dlg.m.provider_id} · <Mono>{dlg.m.provider_model_id}</Mono></> },
            { label: 'Description', value: dlg.m.description || '—' },
            { label: 'Status', value: <Status s={dlg.m.status} /> },
            { label: 'Serves', value: dlg.m.modes.join(', ') },
            { label: 'Tier · cost', value: `${dlg.m.tier} · ${dlg.m.cost_type}` },
            { label: 'Limits', value: `${dlg.m.context_window.toLocaleString()} context · ${dlg.m.max_output.toLocaleString()} max output` },
            { label: 'Price', value: <>in {perK(dlg.m.in_mc_per_1k)} / out {perK(dlg.m.out_mc_per_1k)} per 1k · image {perK(dlg.m.image_mc)}{dlg.m.price_effective_from && <Typography.Text type="secondary"> · since {when(dlg.m.price_effective_from)}</Typography.Text>}</> },
            { label: 'Sampling', value: `temperature ${dlg.m.temperature ?? 'default'} · top p ${dlg.m.top_p ?? 'default'} · top k ${dlg.m.top_k ?? 'default'} · reasoning ${dlg.m.reasoning_effort ?? 'default'}` },
            { label: 'Connection', value: <><Mono>{dlg.m.base_url || "provider's base URL"}</Mono> · timeout {dlg.m.timeout_s}s · {dlg.m.empty_retries} empty-reply retries</> },
            { label: 'Fallbacks', value: dlg.m.fallback_model_ids.length ? dlg.m.fallback_model_ids.join(', ') : '—' },
            { label: 'Sort', value: dlg.m.sort },
          ]} />
      )}
      {dlg?.k === 'status' && (
        <FormModal title={`Set ${dlg.m.display_name} to ${dlg.to}`} danger={dlg.to === 'disabled'} confirm="Apply now" onClose={close}
          note={dlg.to === 'disabled' ? 'Kill switch: the model is hidden and new requests are refused immediately.' : undefined}
          onSubmit={async (_, reason) => { report(await apost<Mutation>(`/catalog/models/${dlg.m.id}/status`, { reason, data: { status: dlg.to } }), 'Status changed'); bump() }} />
      )}
      {(dlg?.k === 'new' || dlg?.k === 'edit') && (
        <ModelForm m={dlg.k === 'edit' ? dlg.m : null} providers={providers.data?.items ?? []} models={all.data?.items ?? []} onClose={close} onDone={bump} />
      )}
      {dlg?.k === 'price' && <PriceDialog m={dlg.m} onClose={close} onDone={bump} />}
    </Space>
  )
}

// Default model per modality: what web and mobile use unless the user picks another.
function Defaults({ models }: { models: Model[] }) {
  const { can } = useAdmin()
  const { data, reload } = useLoad<Items<{ modality: Modality; model_id: string }>>('/catalog/defaults')
  const [pick, setPick] = useState<{ modality: Modality; model_id: string } | null>(null)
  const report = useReport()
  const cur = (m: Modality) => data?.items.find((d) => d.modality === m)?.model_id ?? ''
  return (
    <Row gutter={[12, 12]}>
      {MODALITIES.map((mod) => {
        const choices = models.filter((m) => m.modes.includes(mod))
        const id = cur(mod)
        const m = models.find((x) => x.id === id)
        return (
          <Col key={mod} xs={24} md={8}>
            <Card size="small" title={<span style={{ textTransform: 'capitalize' }}>Default {mod} model</span>}>
              {can('catalog:write') ? (
                <Select style={{ width: '100%' }} value={id} onChange={(v) => setPick({ modality: mod, model_id: v })} aria-label={`Default ${mod} model`}
                  options={[{ value: '', label: choices.length ? 'None' : `No model serves ${mod}` },
                    ...choices.map((o) => ({ value: o.id, label: o.display_name + (o.status !== 'active' ? ` (${o.status})` : '') }))]} />
              ) : <b>{m?.display_name ?? 'None'}</b>}
              {m && m.status === 'disabled' && <Typography.Text type="danger" style={{ fontSize: 12 }}>Disabled: the apps get no default until it is enabled.</Typography.Text>}
            </Card>
          </Col>
        )
      })}
      {pick && (
        <FormModal title={`Set the default ${pick.modality} model`} confirm="Apply now" onClose={() => setPick(null)}
          note={pick.model_id ? `New ${pick.modality} chats on web and mobile use ${models.find((m) => m.id === pick.model_id)?.display_name} unless the user picks another model.` : `The apps will have no default ${pick.modality} model.`}
          onSubmit={async (_, reason) => { report(await aput<Mutation>(`/catalog/defaults/${pick.modality}`, { reason, data: { model_id: pick.model_id } }), 'Default updated'); reload() }} />
      )}
    </Row>
  )
}

type ModelV = {
  model_id: string; provider_id: string; provider_model_id: string; display_name: string; description: string; tier: string; sort: number
  context_window: number; max_output: number; fallbacks: string[]; cost_type: Cost; modes: Modality[]
  temperature: number | null; top_p: number | null; top_k: number | null; reasoning_effort: Effort | ''
  base_url: string; empty_retries: number; timeout_s: number
}

function ModelForm({ m, providers, models, onClose, onDone }: { m: Model | null; providers: Provider[]; models: Model[]; onClose: () => void; onDone: () => void }) {
  const report = useReport()
  const half = { xs: 24, sm: 12 }
  const quarter = { xs: 12, sm: 6 }
  return (
    <FormModal<ModelV> width={760} title={m ? 'Edit ' + m.display_name : 'Add a model'} confirm={m ? 'Save' : 'Add model'} onClose={onClose}
      note={m ? 'Applies to new messages within 30 seconds.' : 'The model is added disabled. Publish its price, then enable it.'}
      initialValues={{
        model_id: m?.id ?? '', provider_id: m?.provider_id ?? providers[0]?.id, provider_model_id: m?.provider_model_id ?? '',
        display_name: m?.display_name ?? '', description: m?.description ?? '', tier: m?.tier ?? 'lite', sort: m?.sort ?? 100,
        context_window: m?.context_window ?? 128000, max_output: m?.max_output ?? 4096, fallbacks: m?.fallback_model_ids ?? [],
        cost_type: m?.cost_type ?? 'medium', modes: m?.modes ?? ['text'], temperature: m?.temperature ?? null, top_p: m?.top_p ?? null,
        top_k: m?.top_k ?? null, reasoning_effort: m?.reasoning_effort ?? '', base_url: m?.base_url ?? '', empty_retries: m?.empty_retries ?? 1, timeout_s: m?.timeout_s ?? 180,
      }}
      onSubmit={async (v, reason) => {
        const data: Record<string, unknown> = {
          provider_model_id: v.provider_model_id.trim(), display_name: v.display_name.trim(), description: v.description ?? '', tier: v.tier,
          sort: v.sort, context_window: v.context_window, max_output: v.max_output, modes: v.modes, cost_type: v.cost_type,
          temperature: v.temperature ?? null, top_p: v.top_p ?? null, top_k: v.top_k ?? null, reasoning_effort: v.reasoning_effort || null,
          base_url: (v.base_url ?? '').trim(), empty_retries: v.empty_retries, timeout_s: v.timeout_s,
        }
        if (m) {
          data.fallback_model_ids = v.fallbacks ?? []
          report(await apatch<Mutation>(`/catalog/models/${m.id}`, { reason, data }), 'Model saved')
        } else {
          report(await apost<Mutation>('/catalog/models', { reason, data: { ...data, model_id: v.model_id.trim(), provider_id: v.provider_id } }), 'Model added')
        }
        onDone()
      }}>
      <FormSection>Identity</FormSection>
      <Row gutter={12}>
        <Col {...half}>
          <Form.Item name="model_id" label="Model ID (ours)" normalize={(v: string) => v.toLowerCase().replace(/[^a-z0-9._-]/g, '')} rules={[{ required: !m }]}>
            <Input className="mono" disabled={!!m} placeholder="or-gpt-4.1-mini" />
          </Form.Item>
        </Col>
        <Col {...half}><Form.Item name="display_name" label="Model name" rules={[{ required: true, whitespace: true }]}><Input /></Form.Item></Col>
        <Col {...half}>
          <Form.Item name="provider_id" label="Provider" rules={[{ required: true }]}>
            <Select disabled={!!m} options={providers.map((p) => ({ value: p.id, label: p.name }))} />
          </Form.Item>
        </Col>
        <Col {...half}><Form.Item name="provider_model_id" label="Provider model ID" rules={[{ required: true, whitespace: true }]}><Input className="mono" placeholder="openai/gpt-4.1-mini" /></Form.Item></Col>
        <Col xs={24} sm={14}><Form.Item name="description" label="Description"><Input /></Form.Item></Col>
        <Col xs={24} sm={10}>
          <Form.Item name="modes" label="Serves" rules={[{ required: true, type: 'array', min: 1, message: 'Pick at least one of text, image or video' }]}>
            <Checkbox.Group options={MODALITIES} />
          </Form.Item>
        </Col>
      </Row>
      <FormSection>Limits and cost</FormSection>
      <Row gutter={12}>
        <Col {...quarter}><Form.Item name="context_window" label="Context (tokens)" rules={[{ required: true }]}><InputNumber min={1} style={{ width: '100%' }} /></Form.Item></Col>
        <Col {...quarter}><Form.Item name="max_output" label="Max output" rules={[{ required: true }]}><InputNumber min={1} style={{ width: '100%' }} /></Form.Item></Col>
        <Col {...quarter}><Form.Item name="cost_type" label="Cost type"><Select options={opts(['low', 'medium', 'high'])} /></Form.Item></Col>
        <Col {...quarter}><Form.Item name="tier" label="Tier" tooltip="Which plans can use it"><Select options={opts(['lite', 'standard', 'frontier'])} /></Form.Item></Col>
      </Row>
      <FormSection>Sampling and reasoning · blank = provider default</FormSection>
      <Row gutter={12}>
        <Col xs={12} sm={6}><Form.Item name="temperature" label="Temperature"><InputNumber min={0} max={2} step={0.1} style={{ width: '100%' }} /></Form.Item></Col>
        <Col xs={12} sm={6}><Form.Item name="top_p" label="Top p"><InputNumber min={0} max={1} step={0.05} style={{ width: '100%' }} /></Form.Item></Col>
        <Col xs={12} sm={6}><Form.Item name="top_k" label="Top k"><InputNumber min={0} style={{ width: '100%' }} /></Form.Item></Col>
        <Col xs={12} sm={6}>
          <Form.Item name="reasoning_effort" label="Reasoning">
            <Select options={[{ value: '', label: 'Provider default' }, ...opts(['none', 'minimal', 'low', 'medium', 'high'])]} />
          </Form.Item>
        </Col>
      </Row>
      <FormSection>Connection</FormSection>
      <Row gutter={12}>
        <Col xs={24} sm={12}><Form.Item name="base_url" label="Base URL" tooltip="Blank uses the provider's"><Input className="mono" placeholder="https://…/v1" /></Form.Item></Col>
        <Col xs={8} sm={4}><Form.Item name="timeout_s" label="Timeout (s)"><InputNumber min={1} style={{ width: '100%' }} /></Form.Item></Col>
        <Col xs={8} sm={4}><Form.Item name="empty_retries" label="Retries" tooltip="Retries on an empty reply"><InputNumber min={0} max={5} style={{ width: '100%' }} /></Form.Item></Col>
        <Col xs={8} sm={4}><Form.Item name="sort" label="Sort" rules={[{ required: true }]}><InputNumber style={{ width: '100%' }} /></Form.Item></Col>
        {m && (
          <Col span={24}>
            <Form.Item name="fallbacks" label="Fallback models">
              <Select mode="multiple" allowClear options={models.filter((x) => x.id !== m.id).map((x) => ({ value: x.id, label: `${x.display_name} (${x.id})` }))} />
            </Form.Item>
          </Col>
        )}
      </Row>
    </FormModal>
  )
}

function PriceDialog({ m, onClose, onDone }: { m: Model; onClose: () => void; onDone: () => void }) {
  const hist = useLoad<Items<{ id: string; effective_from: string; in_mc_per_1k: number; out_mc_per_1k: number; image_mc: number }>>(`/catalog/models/${m.id}/prices`)
  const report = useReport()
  return (
    <FormModal<{ in: number; out: number; img: number }> title={'Publish a new price for ' + m.display_name} dual width={600} onClose={onClose}
      note="A new price version takes effect when the second admin approves. Existing holds keep the price they were reserved at."
      initialValues={{ in: m.in_mc_per_1k ?? undefined, out: m.out_mc_per_1k ?? undefined, img: m.image_mc ?? 0 }}
      onSubmit={async (v, reason) => {
        report(await apost<Mutation>(`/catalog/models/${m.id}/prices`, { reason, data: { in_mc_per_1k: v.in, out_mc_per_1k: v.out, image_mc: v.img } }))
        onDone()
      }}>
      <Row gutter={12}>
        <Col span={8}><Form.Item name="in" label="Input mc / 1k tok" rules={[{ required: true }]}><InputNumber min={0} precision={0} style={{ width: '100%' }} /></Form.Item></Col>
        <Col span={8}><Form.Item name="out" label="Output mc / 1k tok" rules={[{ required: true }]}><InputNumber min={0} precision={0} style={{ width: '100%' }} /></Form.Item></Col>
        <Col span={8}><Form.Item name="img" label="Image mc" rules={[{ required: true }]}><InputNumber min={0} precision={0} style={{ width: '100%' }} /></Form.Item></Col>
      </Row>
      <Table size="small" rowKey="id" pagination={{ pageSize: 5, size: 'small' }} dataSource={hist.data?.items ?? []}
        title={() => <Typography.Text strong>Price history</Typography.Text>} style={{ marginBottom: 10 }}
        columns={[
          { title: 'Effective', dataIndex: 'effective_from', render: (x: string) => when(x) },
          { title: 'In / out mc', align: 'right', render: (_, p) => `${p.in_mc_per_1k} / ${p.out_mc_per_1k}` },
          { title: 'Image mc', dataIndex: 'image_mc', align: 'right' },
        ]} />
    </FormModal>
  )
}

// ── System prompts ──
function Prompts() {
  const { can } = useAdmin()
  const [reload, bump] = useReload()
  const [dlg, setDlg] = useState<null | { k: 'new' } | { k: 'view' | 'edit' | 'delete'; p: Prompt }>(null)
  const report = useReport()
  const write = can('catalog:write')
  const close = () => setDlg(null)
  const cols: DCol<Prompt>[] = [
    { key: 'name', title: 'Category', kind: 'text', render: (p) => <div><b>{p.name}</b><div><Mono muted>{p.id}</Mono></div></div> },
    { key: 'system_prompt', title: 'System prompt', kind: 'text', sort: false,
      render: (p) => <Typography.Paragraph ellipsis={{ rows: 2 }} style={{ margin: 0, maxWidth: 520 }}>{p.system_prompt}</Typography.Paragraph> },
    { key: 'conversations', title: 'Chats', kind: 'num', align: 'right' },
    { key: 'active', title: 'Status', kind: 'bool', render: (p) => <Status s={p.active ? 'active' : 'disabled'} /> },
    { key: 'sort', title: 'Sort', kind: 'num', align: 'right' },
  ]
  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <Typography.Text type="secondary">The <b>General</b> prompt goes to every chat. A conversation's category prompt is added after it. Users pick a category in the apps; turning one off hides it and stops its prompt.</Typography.Text>
      <DataTable<Prompt> path="/catalog/prompts" columns={cols} reload={reload} searchPlaceholder="Category or prompt text"
        onRow={(p) => setDlg({ k: 'view', p })}
        toolbar={write && <Button type="primary" icon={<PlusOutlined />} onClick={() => setDlg({ k: 'new' })}>New category</Button>}
        actions={(p) => [
          { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ k: 'view', p }) },
          { key: 'edit', label: 'Edit', icon: <EditOutlined />, hidden: !write, onClick: () => setDlg({ k: 'edit', p }) },
          { key: 'delete', label: 'Delete', icon: <DeleteOutlined />, danger: true, hidden: !write || p.id === 'general', onClick: () => setDlg({ k: 'delete', p }) },
        ]} />
      {dlg?.k === 'view' && (
        <ViewModal title={dlg.p.name} onClose={close} width={720}
          footer={write && <Button icon={<EditOutlined />} onClick={() => setDlg({ k: 'edit', p: dlg.p })}>Edit</Button>}
          items={[
            { label: 'Category ID', value: <Mono>{dlg.p.id}</Mono> },
            { label: 'Status', value: <Status s={dlg.p.active ? 'active' : 'disabled'} /> },
            { label: 'Conversations', value: dlg.p.conversations },
            { label: 'Sort', value: dlg.p.sort },
            { label: 'System prompt', value: <Typography.Paragraph style={{ whiteSpace: 'pre-wrap', margin: 0 }}>{dlg.p.system_prompt}</Typography.Paragraph> },
          ]} />
      )}
      {(dlg?.k === 'new' || dlg?.k === 'edit') && <PromptForm p={dlg.k === 'edit' ? dlg.p : null} onClose={close} onDone={bump} />}
      {dlg?.k === 'delete' && (
        <FormModal danger title={`Delete ${dlg.p.name}?`} confirm="Delete" onClose={close}
          note="Only categories no conversation uses can be deleted. Turn a used one off instead."
          onSubmit={async (_, reason) => { report(await adelete<Mutation>(`/catalog/prompts/${encodeURIComponent(dlg.p.id)}`, { reason }), 'Category deleted'); bump() }} />
      )}
    </Space>
  )
}

function PromptForm({ p, onClose, onDone }: { p: Prompt | null; onClose: () => void; onDone: () => void }) {
  const report = useReport()
  return (
    <FormModal<{ id: string; name: string; system_prompt: string; sort: number; active: boolean }> width={760} title={p ? 'Edit ' + p.name : 'New category'}
      onClose={onClose} note="Applies to new messages within 30 seconds."
      initialValues={{ id: p?.id ?? '', name: p?.name ?? '', system_prompt: p?.system_prompt ?? '', sort: p?.sort ?? 100, active: p?.active ?? true }}
      onSubmit={async (v, reason) => {
        report(await aput<Mutation>(`/catalog/prompts/${encodeURIComponent(v.id ?? p?.id)}`, { reason, data: { create: !p, name: v.name, system_prompt: v.system_prompt, active: v.active, sort: v.sort ?? 0 } }), 'Saved')
        onDone()
      }}>
      <Row gutter={12}>
        <Col xs={24} sm={7}>
          <Form.Item name="id" label="Category ID" normalize={(v: string) => v.toLowerCase().replace(/[^a-z0-9_]/g, '')} rules={[{ required: !p }, { min: 2, max: 40 }]}>
            <Input className="mono" disabled={!!p} placeholder="travel" />
          </Form.Item>
        </Col>
        <Col xs={24} sm={9}><Form.Item name="name" label="Category name" rules={[{ required: true, whitespace: true }, { max: 60 }]}><Input /></Form.Item></Col>
        <Col xs={12} sm={4}><Form.Item name="sort" label="Sort"><InputNumber min={0} style={{ width: '100%' }} /></Form.Item></Col>
        <Col xs={12} sm={4}><Form.Item name="active" label="Enabled" valuePropName="checked" className="fm-inline-switch"><Switch /></Form.Item></Col>
      </Row>
      <Form.Item name="system_prompt" label="System prompt" rules={[{ required: true, whitespace: true }, { max: 8000 }]}>
        <Input.TextArea autoSize={{ minRows: 6, maxRows: 16 }} showCount maxLength={8000} />
      </Form.Item>
    </FormModal>
  )
}

// ── Plans ──
const entLabel: Record<string, string> = {
  features: 'Features', tiers: 'Model tiers', upstreams: 'Upstreams', daily_allowance_mc: 'Daily allowance',
  concurrency: 'Concurrent requests', rpm: 'Requests / min', max_input_tokens: 'Max input tokens',
  images_per_day: 'Images / day', videos_per_day: 'Videos / day', weave_max: 'Weave models',
  agents: 'Agents', devices: 'Devices', retention_days: 'History retention (days, 0 = forever)',
}
const fmtEnt = (k: string, v: unknown): string =>
  Array.isArray(v) ? (v.length ? v.join(', ') : '—') :
  v && typeof v === 'object' ? Object.entries(v).filter(([, on]) => on).map(([f]) => f).join(', ') || '—' : k.endsWith('_mc') && typeof v === 'number' ? credits(v) + ' cr' : typeof v === 'boolean' ? (v ? 'Yes' : 'No') : String(v ?? '—')

function Plans() {
  const { can } = useAdmin()
  const [reload, bump] = useReload()
  const [dlg, setDlg] = useState<null | { k: 'new' } | { k: 'view' | 'edit' | 'delete'; p: Plan }>(null)
  const report = useReport()
  const write = can('catalog:write')
  const cols: DCol<Plan>[] = [
    { key: 'name', title: 'Plan', kind: 'text', render: (p) => <Space><b>{p.name}</b>{p.pending_edit && <Tag color="orange">pending</Tag>}</Space> },
    { key: 'price_poisha', title: 'Price / month', kind: 'num', scale: 100, unit: '৳', align: 'right', render: (p) => (p.price_poisha ? taka(p.price_poisha) : 'Free') },
    { key: 'monthly_credits_mc', title: 'Monthly credits', kind: 'num', scale: 1000, align: 'right', render: (p) => credits(p.monthly_credits_mc) },
    { key: 'subscribers', title: 'Subscribers', kind: 'num', align: 'right' },
    { key: 'active', title: 'Offered', kind: 'bool', render: (p) => <Status s={p.active ? 'active' : 'inactive'} /> },
    { key: 'version', title: 'Version', kind: 'num', align: 'right', render: (p) => 'v' + p.version },
    { key: 'rank', title: 'Rank', kind: 'num', align: 'right' },
  ]
  return (
    <>
      <DataTable<Plan> path="/catalog/plans" columns={cols} reload={reload} searchPlaceholder="Plan ID or name" onRow={(p) => setDlg({ k: 'view', p })}
        toolbar={write && <Button type="primary" icon={<PlusOutlined />} onClick={() => setDlg({ k: 'new' })}>New plan</Button>}
        actions={(p) => [
          { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ k: 'view', p }) },
          { key: 'edit', label: 'Edit…', icon: <EditOutlined />, hidden: !write, onClick: () => setDlg({ k: 'edit', p }) },
          { key: 'delete', label: 'Delete…', icon: <DeleteOutlined />, danger: true, hidden: !write || p.id === 'bronze', onClick: () => setDlg({ k: 'delete', p }) },
        ]} />
      <Typography.Text type="secondary" style={{ fontSize: 12, display: 'block', marginTop: 8 }}>
        Creating, editing and deleting a plan each need a second admin's approval. Bronze is the free plan and can't be deleted. A plan with subscribers or payments can't be deleted either: turn off “Offered” to take it off sale.
      </Typography.Text>
      {dlg?.k === 'view' && (
        <ViewModal title={dlg.p.name} onClose={() => setDlg(null)} width={720}
          footer={can('catalog:write') && <Button icon={<EditOutlined />} onClick={() => setDlg({ k: 'edit', p: dlg.p })}>Edit…</Button>}
          items={[
            { label: 'Plan ID', value: <Mono>{dlg.p.id}</Mono> },
            { label: 'Price', value: dlg.p.price_poisha ? `${taka(dlg.p.price_poisha)} / ${dlg.p.period}` : 'Free' },
            { label: 'Monthly credits', value: credits(dlg.p.monthly_credits_mc) },
            { label: 'Subscribers', value: dlg.p.subscribers },
            { label: 'Status', value: <><Status s={dlg.p.active ? 'active' : 'inactive'} /> v{dlg.p.version}{dlg.p.pending_edit && <Tag color="orange" style={{ marginInlineStart: 6 }}>change pending</Tag>}</> },
            ...Object.entries(dlg.p.entitlements).map(([k, v]) => ({ label: entLabel[k] ?? k, value: fmtEnt(k, v) })),
          ]} />
      )}
      {dlg?.k === 'edit' && <PlanEdit p={dlg.p} onClose={() => setDlg(null)} onDone={bump} />}
      {dlg?.k === 'new' && <PlanNew onClose={() => setDlg(null)} onDone={bump} />}
      {dlg?.k === 'delete' && (
        <FormModal danger dual title={`Delete ${dlg.p.name}?`} confirm="Request deletion" onClose={() => setDlg(null)}
          note={dlg.p.subscribers ? `${dlg.p.subscribers} people are on this plan, so it can't be deleted. Turn off “Offered” instead.` : 'Only plans that nobody has subscribed to or paid for can be deleted.'}
          onSubmit={async (_, reason) => { report(await adelete<Mutation>(`/catalog/plans/${encodeURIComponent(dlg.p.id)}`, { reason })); bump() }} />
      )}
    </>
  )
}

function PlanEdit({ p, onClose, onDone }: { p: Plan; onClose: () => void; onDone: () => void }) {
  const report = useReport()
  return (
    <FormModal<{ name: string; price: number; cr: number; ent: string; active: boolean }> title={'Edit ' + p.name} dual width={680} onClose={onClose}
      note="Changes apply to new purchases and renewals after approval. Current periods keep what they paid for."
      initialValues={{ name: p.name, price: p.price_poisha / 100, cr: p.monthly_credits_mc / 1000, ent: JSON.stringify(p.entitlements, null, 2), active: p.active }}
      onSubmit={async (v, reason) => {
        const e = JSON.parse(v.ent)
        const data: Record<string, unknown> = {}
        if (v.name !== p.name) data.name = v.name
        const pp = Math.round(v.price * 100)
        if (pp !== p.price_poisha) data.price_poisha = pp
        const mc = Math.round(v.cr * 1000)
        if (mc !== p.monthly_credits_mc) data.monthly_credits_mc = mc
        if (JSON.stringify(e) !== JSON.stringify(p.entitlements)) data.entitlements = e
        if (v.active !== p.active) data.active = v.active
        if (Object.keys(data).length === 0) throw new Error('Nothing changed')
        report(await apatch<Mutation>(`/catalog/plans/${p.id}`, { reason, data }))
        onDone()
      }}>
      <Row gutter={12}>
        <Col xs={24} sm={7}><Form.Item name="name" label="Name" rules={[{ required: true }]}><Input /></Form.Item></Col>
        <Col xs={12} sm={6}><Form.Item name="price" label="Price (৳ / month)" rules={[{ required: true }]}><InputNumber min={0} precision={2} style={{ width: '100%' }} /></Form.Item></Col>
        <Col xs={12} sm={6}><Form.Item name="cr" label="Monthly credits" rules={[{ required: true }]}><InputNumber min={0} style={{ width: '100%' }} /></Form.Item></Col>
        <Col xs={24} sm={5}><Form.Item name="active" label="Offered" valuePropName="checked" className="fm-inline-switch"><Switch /></Form.Item></Col>
      </Row>
      <Form.Item name="ent" label="Entitlements (JSON)" rules={[{ validator: (_, v) => { try { JSON.parse(v); return Promise.resolve() } catch { return Promise.reject(new Error('Entitlements must be valid JSON')) } } }]}>
        <Input.TextArea autoSize={{ minRows: 6, maxRows: 16 }} spellCheck={false} className="mono" />
      </Form.Item>
    </FormModal>
  )
}

function PlanNew({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const report = useReport()
  const { data } = useLoad<Items<Plan>>('/catalog/plans?limit=200')
  if (!data) return null
  const plans = data.items
  const top = [...plans].sort((a, b) => b.rank - a.rank)[0]
  return (
    <FormModal<{ id: string; name: string; rank: number; price: number; cr: number; ent: string; active: boolean }> title="New plan" dual width={680} confirm="Request approval" onClose={onClose}
      note="A second admin approves it before it exists. Entitlements start as a copy of the highest plan: adjust them."
      initialValues={{ rank: (top?.rank ?? 0) + 1, cr: 0, active: false, ent: JSON.stringify(top?.entitlements ?? {}, null, 2) }}
      onSubmit={async (v, reason) => {
        report(await apost<Mutation>('/catalog/plans', { reason, data: {
          plan_id: v.id, name: v.name, rank: v.rank, price_poisha: Math.round(v.price * 100), monthly_credits_mc: Math.round(v.cr * 1000),
          entitlements: JSON.parse(v.ent), active: v.active,
        } }))
        onDone()
      }}>
      <Row gutter={12}>
        <Col xs={24} sm={8}><Form.Item name="id" label="Plan ID" extra="Lowercase, e.g. platinum. Can't be changed later."
          rules={[{ required: true }, { pattern: /^[a-z][a-z0-9_-]{1,31}$/, message: '2–32 lowercase letters, digits, - or _' }, { validator: (_, v) => plans.some((p) => p.id === v) ? Promise.reject(new Error('This ID is taken')) : Promise.resolve() }]}>
          <Input autoFocus /></Form.Item></Col>
        <Col xs={24} sm={10}><Form.Item name="name" label="Name" rules={[{ required: true, whitespace: true }]}><Input /></Form.Item></Col>
        <Col xs={24} sm={6}><Form.Item name="rank" label="Rank" extra="Higher = better" rules={[{ required: true }]}><InputNumber min={1} style={{ width: '100%' }} /></Form.Item></Col>
        <Col xs={12} sm={8}><Form.Item name="price" label="Price (৳ / month)" rules={[{ required: true }, { type: 'number', min: 0.01, message: 'Must be above ৳0' }]}><InputNumber min={0} precision={2} style={{ width: '100%' }} /></Form.Item></Col>
        <Col xs={12} sm={8}><Form.Item name="cr" label="Monthly credits" rules={[{ required: true }]}><InputNumber min={0} style={{ width: '100%' }} /></Form.Item></Col>
        <Col xs={24} sm={8}><Form.Item name="active" label="Offered" valuePropName="checked" className="fm-inline-switch" extra="Off = hidden from the app"><Switch /></Form.Item></Col>
      </Row>
      <Form.Item name="ent" label="Entitlements (JSON)" rules={[{ validator: (_, v) => { try { const o = JSON.parse(v); return o && typeof o === 'object' && !Array.isArray(o) ? Promise.resolve() : Promise.reject(new Error('Must be a JSON object')) } catch { return Promise.reject(new Error('Entitlements must be valid JSON')) } } }]}>
        <Input.TextArea autoSize={{ minRows: 6, maxRows: 16 }} spellCheck={false} className="mono" />
      </Form.Item>
    </FormModal>
  )
}

// ── Top-up packs ──
function Products() {
  const { can } = useAdmin()
  const [reload, bump] = useReload()
  const [dlg, setDlg] = useState<null | { k: 'new' } | { k: 'view' | 'edit' | 'delete'; p: Product }>(null)
  const report = useReport()
  const write = can('catalog:write')
  const close = () => setDlg(null)
  const cols: DCol<Product>[] = [
    { key: 'id', title: 'Pack', kind: 'text', render: (p) => <Space><Mono>{p.id}</Mono>{p.pending_edit && <Tag color="orange">pending</Tag>}</Space> },
    { key: 'price_poisha', title: 'Price', kind: 'num', scale: 100, unit: '৳', align: 'right', render: (p) => <b>{taka(p.price_poisha)}</b> },
    { key: 'credits_mc', title: 'Credits', kind: 'num', scale: 1000, align: 'right', render: (p) => credits(p.credits_mc) },
    { key: 'per', title: 'Per ৳1', align: 'right', render: (p) => <Typography.Text type="secondary">{(p.credits_mc / 1000 / (p.price_poisha / 100)).toFixed(1)}</Typography.Text> },
    { key: 'validity_days', title: 'Valid', kind: 'num', unit: 'days', align: 'right', render: (p) => `${p.validity_days} d` },
    { key: 'sold_30d', title: 'Sold, 30 d', kind: 'num', align: 'right' },
    { key: 'active', title: 'On sale', kind: 'bool', render: (p) => <Status s={p.active ? 'active' : 'disabled'} /> },
  ]
  return (
    <>
      <DataTable<Product> path="/catalog/products" columns={cols} reload={reload} searchPlaceholder="Pack ID" onRow={(p) => setDlg({ k: 'view', p })}
        toolbar={write && <Button type="primary" icon={<PlusOutlined />} onClick={() => setDlg({ k: 'new' })}>New pack</Button>}
        actions={(p) => [
          { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ k: 'view', p }) },
          { key: 'edit', label: 'Edit…', icon: <EditOutlined />, hidden: !write, onClick: () => setDlg({ k: 'edit', p }) },
          { key: 'delete', label: 'Delete…', icon: <DeleteOutlined />, danger: true, hidden: !write, onClick: () => setDlg({ k: 'delete', p }) },
        ]} />
      {dlg?.k === 'view' && (
        <ViewModal title={dlg.p.id} onClose={close}
          footer={write && <Button icon={<EditOutlined />} onClick={() => setDlg({ k: 'edit', p: dlg.p })}>Edit…</Button>}
          items={[
            { label: 'Pack ID', value: <Mono>{dlg.p.id}</Mono> },
            { label: 'Price', value: taka(dlg.p.price_poisha) },
            { label: 'Credits', value: credits(dlg.p.credits_mc) },
            { label: 'Valid for', value: `${dlg.p.validity_days} days` },
            { label: 'Sold, 30 days', value: dlg.p.sold_30d },
            { label: 'Status', value: <><Status s={dlg.p.active ? 'active' : 'disabled'} />{dlg.p.pending_edit && <Tag color="orange" style={{ marginInlineStart: 6 }}>change pending</Tag>}</> },
          ]} />
      )}
      {(dlg?.k === 'new' || dlg?.k === 'edit') && <ProductEdit p={dlg.k === 'edit' ? dlg.p : null} onClose={close} onDone={bump} />}
      {dlg?.k === 'delete' && (
        <FormModal danger dual title={`Delete ${dlg.p.id}?`} onClose={close}
          note="Only packs that were never bought can be deleted. Take a sold pack off sale instead."
          onSubmit={async (_, reason) => { report(await adelete<Mutation>(`/catalog/products/${encodeURIComponent(dlg.p.id)}`, { reason })); bump() }} />
      )}
    </>
  )
}

function ProductEdit({ p, onClose, onDone }: { p: Product | null; onClose: () => void; onDone: () => void }) {
  const report = useReport()
  return (
    <FormModal<{ id: string; price: number; cr: number; days: number; active: boolean }> title={p ? 'Edit ' + p.id : 'New top-up pack'} dual onClose={onClose}
      note="Top-up packs start at ৳5."
      initialValues={{ id: p?.id ?? 'topup_', price: p ? p.price_poisha / 100 : undefined, cr: p ? p.credits_mc / 1000 : undefined, days: p?.validity_days ?? 365, active: p?.active ?? true }}
      onSubmit={async (v, reason) => {
        const data = { create: !p, price_poisha: Math.round(v.price * 100), credits_mc: Math.round(v.cr * 1000), validity_days: v.days, active: v.active }
        report(await aput<Mutation>(`/catalog/products/${encodeURIComponent(p?.id ?? v.id)}`, { reason, data }))
        onDone()
      }}>
      <Row gutter={12}>
        <Col span={16}>
          <Form.Item name="id" label="Pack ID" normalize={(v: string) => v.replace(/[^a-z0-9_]/g, '')} rules={[{ required: true }]}>
            <Input className="mono" disabled={!!p} />
          </Form.Item>
        </Col>
        <Col span={8}><Form.Item name="active" label="On sale" valuePropName="checked" className="fm-inline-switch"><Switch /></Form.Item></Col>
        <Col span={8}><Form.Item name="price" label="Price (৳)" rules={[{ required: true }, { type: 'number', min: 5, message: 'At least ৳5' }]}><InputNumber min={0} precision={2} style={{ width: '100%' }} /></Form.Item></Col>
        <Col span={8}><Form.Item name="cr" label="Credits" rules={[{ required: true }, { type: 'number', min: 0.001 }]}><InputNumber min={0} style={{ width: '100%' }} /></Form.Item></Col>
        <Col span={8}><Form.Item name="days" label="Valid (days)" rules={[{ required: true }, { type: 'number', min: 1 }]}><InputNumber min={1} style={{ width: '100%' }} /></Form.Item></Col>
      </Row>
    </FormModal>
  )
}

// ── Providers ──
function Providers() {
  const { can } = useAdmin()
  const [reload, bump] = useReload()
  const [dlg, setDlg] = useState<null | { k: 'new' } | { k: 'view' | 'edit' | 'kill' | 'delete'; p: Provider }>(null)
  const report = useReport()
  const write = can('catalog:write')
  const close = () => setDlg(null)
  const cols: DCol<Provider>[] = [
    { key: 'name', title: 'Provider', kind: 'text', render: (p) => <div><b>{p.name}</b><div><Mono muted>{p.id}</Mono></div></div> },
    { key: 'base_url', title: 'Base URL', kind: 'text', render: (p) => p.base_url ? <Mono muted>{p.base_url}</Mono> : <Tag color="orange">not set</Tag> },
    { key: 'key_stored', title: 'API key', kind: 'bool', render: keyTag },
    { key: 'models', title: 'Models', kind: 'num', align: 'right' },
    { key: 'status', title: 'Status', kind: 'enum', options: opts(['active', 'disabled']), render: (p) => <Status s={p.status} /> },
  ]
  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <Typography.Text type="secondary">Any OpenAI-compatible API works. Providers are managed only here: each needs a base URL and an API key. Keys you enter are encrypted on the server and never shown again. New providers must also be added to a plan's <Mono>upstreams</Mono> before its users can reach them.</Typography.Text>
      <DataTable<Provider> path="/catalog/providers" columns={cols} reload={reload} searchPlaceholder="Provider or URL" onRow={(p) => setDlg({ k: 'view', p })}
        toolbar={write && <Button type="primary" icon={<PlusOutlined />} onClick={() => setDlg({ k: 'new' })}>Add provider</Button>}
        actions={(p) => [
          { key: 'view', label: 'View', icon: <EyeOutlined />, onClick: () => setDlg({ k: 'view', p }) },
          { key: 'edit', label: 'Edit', icon: <EditOutlined />, hidden: !write, onClick: () => setDlg({ k: 'edit', p }) },
          { key: 'kill', label: p.status === 'disabled' ? 'Re-enable' : 'Disable all models', icon: p.status === 'disabled' ? <CheckCircleOutlined /> : <StopOutlined />,
            danger: p.status !== 'disabled', hidden: !can('killswitch:write'), onClick: () => setDlg({ k: 'kill', p }) },
          { key: 'delete', label: 'Delete', icon: <DeleteOutlined />, danger: true, hidden: !write, onClick: () => setDlg({ k: 'delete', p }) },
        ]} />
      {dlg?.k === 'view' && (
        <ViewModal title={dlg.p.name} onClose={close}
          footer={write && <Button icon={<EditOutlined />} onClick={() => setDlg({ k: 'edit', p: dlg.p })}>Edit</Button>}
          items={[
            { label: 'Provider ID', value: <Mono>{dlg.p.id}</Mono> },
            { label: 'Base URL', value: dlg.p.base_url ? <Mono>{dlg.p.base_url}</Mono> : <Tag color="orange">not set</Tag> },
            { label: 'API key', value: keyTag(dlg.p) },
            { label: 'Models', value: dlg.p.models },
            { label: 'Status', value: <Status s={dlg.p.status} /> },
          ]} />
      )}
      {(dlg?.k === 'new' || dlg?.k === 'edit') && <ProviderForm p={dlg.k === 'edit' ? dlg.p : null} onClose={close} onDone={bump} />}
      {dlg?.k === 'kill' && (
        <FormModal title={(dlg.p.status === 'disabled' ? 'Re-enable ' : 'Disable ') + dlg.p.name} danger={dlg.p.status !== 'disabled'} confirm="Apply now" onClose={close}
          note={dlg.p.status !== 'disabled' ? `Hides all ${dlg.p.models} models from this provider until re-enabled.` : undefined}
          onSubmit={async (_, reason) => {
            report(await apost<Mutation>(`/catalog/providers/${dlg.p.id}/status`, { reason, data: { status: dlg.p.status === 'disabled' ? 'active' : 'disabled' } }), 'Provider updated')
            bump()
          }} />
      )}
      {dlg?.k === 'delete' && (
        <FormModal danger title={`Delete ${dlg.p.name}?`} confirm="Delete" onClose={close}
          note="Only providers without models can be deleted. Disable one that still has models instead."
          onSubmit={async (_, reason) => { report(await adelete<Mutation>(`/catalog/providers/${encodeURIComponent(dlg.p.id)}`, { reason }), 'Provider deleted'); bump() }} />
      )}
    </Space>
  )
}

// Shows whether a provider has a key. The key itself is write-only: the API never returns it.
function keyTag(p: Provider) {
  if (p.key_stored) return <Tag color="green" icon={<LockOutlined />}>Stored, encrypted</Tag>
  return <Tag color="orange">Not stored</Tag>
}

type ProviderV = { id: string; name: string; base_url: string; api_key: string; clear_api_key: boolean }

function ProviderForm({ p, onClose, onDone }: { p: Provider | null; onClose: () => void; onDone: () => void }) {
  const report = useReport()
  const [form] = Form.useForm<ProviderV & { reason: string }>()
  const typed = !!Form.useWatch('api_key', form)
  return (
    <FormModal<ProviderV> form={form} title={p ? 'Edit ' + p.name : 'Add a provider'} width={640} onClose={onClose}
      note="The API key is encrypted on the server before it is stored, and is never shown again."
      initialValues={{ id: p?.id ?? '', name: p?.name ?? '', base_url: p?.base_url ?? '', api_key: '', clear_api_key: false }}
      onSubmit={async (v, reason) => {
        const data: Record<string, unknown> = { create: !p, name: v.name, base_url: (v.base_url ?? '').trim() }
        const key = (v.api_key ?? '').trim()
        if (key) data.api_key = key
        else if (v.clear_api_key) data.clear_api_key = true
        report(await aput<Mutation>(`/catalog/providers/${encodeURIComponent(p?.id ?? v.id)}`, { reason, data }), 'Provider saved')
        onDone()
      }}>
      <Row gutter={12}>
        <Col span={12}>
          <Form.Item name="id" label="Provider ID" normalize={(v: string) => v.toLowerCase().replace(/[^a-z0-9._-]/g, '')} rules={[{ required: !p }, { min: 2, max: 64 }]}>
            <Input className="mono" disabled={!!p} placeholder="together" />
          </Form.Item>
        </Col>
        <Col span={12}><Form.Item name="name" label="Name" rules={[{ required: true, whitespace: true }]}><Input /></Form.Item></Col>
        <Col span={24}><Form.Item name="base_url" label="Base URL" rules={[{ required: true, whitespace: true }, { type: 'url' }]}><Input className="mono" placeholder="https://api.together.xyz/v1" /></Form.Item></Col>
        <Col span={24}>
          <Form.Item name="api_key" label="API key" tooltip="Write-only: encrypted on the server, never returned to the console"
            rules={[{ required: !p, message: 'Paste the API key' }, { pattern: /^\S{8,4096}$/, message: '8–4096 characters, no spaces' }]}>
            <Input.Password className="mono" autoComplete="new-password" spellCheck={false}
              placeholder={p?.key_stored ? 'A key is stored (hidden). Type a new one to replace it' : "Paste the provider's API key"} />
          </Form.Item>
        </Col>
        {p?.key_stored && !typed && (
          <Col span={24}>
            <Form.Item name="clear_api_key" valuePropName="checked" style={{ marginTop: -4 }}>
              <Checkbox>Remove the stored key (its models stop working until a new key is entered)</Checkbox>
            </Form.Item>
          </Col>
        )}
      </Row>
    </FormModal>
  )
}

