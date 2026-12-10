import { useState } from 'react'
import { credits, taka } from '../../api'
import { apatch, apost, aput, when, type Mutation } from '../api'
import { ActionDialog, Status, Table, Tabs, useAdmin, useLoad, useReport } from '../ui'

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
type Provider = { id: string; name: string; status: string; models: number; base_url: string; api_key_env: string; key_set: boolean }

type T = 'models' | 'prompts' | 'plans' | 'products' | 'providers'

export default function Catalog() {
  const [tab, setTab] = useState<T>('models')
  return (
    <div className="page wide">
      <header>
        <h1>Catalog</h1>
        <p className="muted small">Models, system prompts, prices, plans and top-up packs. Price, plan and pack changes need a second admin; everything else applies at once.</p>
      </header>
      <Tabs value={tab} onChange={setTab} tabs={[['models', 'Models & prices'], ['prompts', 'System prompts'], ['plans', 'Plans'], ['products', 'Top-up packs'], ['providers', 'Providers']]} />
      {tab === 'models' && <Models />}
      {tab === 'prompts' && <Prompts />}
      {tab === 'plans' && <Plans />}
      {tab === 'products' && <Products />}
      {tab === 'providers' && <Providers />}
    </div>
  )
}

const perK = (mc: number | null) => (mc == null ? '—' : credits(mc))

function Models() {
  const { can } = useAdmin()
  const { data, error, reload } = useLoad<{ items: Model[] }>('/catalog/models')
  const providers = useLoad<{ items: Provider[] }>('/catalog/providers')
  const [edit, setEdit] = useState<Model | 'new' | null>(null)
  const [price, setPrice] = useState<Model | null>(null)
  const [kill, setKill] = useState<{ m: Model; to: string } | null>(null)
  const report = useReport()
  const models = data?.items ?? []
  return (
    <>
      {error && <div className="banner err">{error}</div>}
      <Defaults models={models} />
      {can('catalog:write') && <div className="row"><span className="spacer" /><button className="btn brand" onClick={() => setEdit('new')}>Add model</button></div>}
      <Table rows={models} rowKey={(m) => m.id} cols={[
        { label: 'Model', cell: (m) => <div><b>{m.display_name}</b><div className="caption mono">{m.id} → {m.provider_model_id}</div></div> },
        { label: 'Serves', cell: (m) => <span className="row" style={{ gap: 4 }}>{m.modes.map((x) => <span key={x} className="chip">{x}</span>)}</span> },
        { label: 'Tier · cost', cell: (m) => <span className="small nowrap"><span className={'chip' + (m.tier === 'frontier' ? ' accent' : '')}>{m.tier}</span> {m.cost_type}</span> },
        { label: 'Provider', cell: (m) => <span className="small">{m.provider_id}{m.provider_status === 'disabled' && <> · <Status s="disabled" /></>}</span> },
        { label: 'In / out per 1k tok', align: 'right', cell: (m) => <span className="small nowrap">{perK(m.in_mc_per_1k)} / {perK(m.out_mc_per_1k)}{m.pending_price && <span className="pill warn" style={{ marginLeft: 6 }}>pending</span>}</span> },
        { label: 'Status', cell: (m) => can('killswitch:write') ? (
          <select className="input auto slim" value={m.status} aria-label={'Status of ' + m.display_name}
            onChange={(e) => setKill({ m, to: e.target.value })}>
            <option value="active">enabled</option><option value="degraded">degraded</option><option value="disabled">disabled</option>
          </select>
        ) : <Status s={m.status} /> },
        { label: '', align: 'right', cell: (m) => (
          <span className="row" style={{ justifyContent: 'flex-end' }}>
            {can('catalog:write') && <button className="btn ghost small" onClick={() => setEdit(m)}>Edit</button>}
            {can('pricing:write') && <button className="btn ghost small" onClick={() => setPrice(m)}>Price</button>}
          </span>
        ) },
      ]} />
      <p className="caption">Credits per 1,000 tokens. 1 credit = 1,000 mc. Disabled models and models of disabled providers disappear from the apps within 30 seconds. A new model starts disabled: publish its price, then enable it.</p>
      {kill && (
        <ActionDialog title={`Set ${kill.m.display_name} to ${kill.to}`} danger={kill.to === 'disabled'} confirm="Apply now"
          note={kill.to === 'disabled' ? 'Kill switch: the model is hidden and new requests are refused immediately.' : undefined}
          onClose={() => setKill(null)}
          onSubmit={async (reason) => { report(await apost<Mutation>(`/catalog/models/${kill.m.id}/status`, { reason, data: { status: kill.to } }), 'Status changed'); reload() }} />
      )}
      {edit && <ModelForm m={edit === 'new' ? null : edit} providers={providers.data?.items ?? []} onClose={() => setEdit(null)} onDone={reload} />}
      {price && <PriceDialog m={price} onClose={() => setPrice(null)} onDone={reload} />}
    </>
  )
}

// Default model per modality: what web and mobile use unless the user picks another.
function Defaults({ models }: { models: Model[] }) {
  const { can } = useAdmin()
  const { data, reload } = useLoad<{ items: { modality: Modality; model_id: string }[] }>('/catalog/defaults')
  const [pick, setPick] = useState<{ modality: Modality; model_id: string } | null>(null)
  const report = useReport()
  const cur = (m: Modality) => data?.items.find((d) => d.modality === m)?.model_id ?? ''
  return (
    <>
      <div className="defaults">
        {MODALITIES.map((mod) => {
          const opts = models.filter((m) => m.modes.includes(mod))
          const id = cur(mod)
          const m = models.find((x) => x.id === id)
          return (
            <div key={mod} className="card" style={{ padding: 12 }}>
              <div className="caption" style={{ textTransform: 'capitalize' }}>Default {mod} model</div>
              {can('catalog:write') ? (
                <select className="input slim" value={id} aria-label={`Default ${mod} model`} onChange={(e) => setPick({ modality: mod, model_id: e.target.value })}>
                  <option value="">{opts.length ? 'None' : `No model serves ${mod}`}</option>
                  {opts.map((o) => <option key={o.id} value={o.id}>{o.display_name}{o.status !== 'active' ? ` (${o.status})` : ''}</option>)}
                </select>
              ) : <b>{m?.display_name ?? 'None'}</b>}
              {m && m.status === 'disabled' && <div className="caption" style={{ color: 'var(--danger)' }}>Disabled: the apps get no default until it is enabled.</div>}
            </div>
          )
        })}
      </div>
      {pick && (
        <ActionDialog title={`Set the default ${pick.modality} model`} confirm="Apply now" onClose={() => setPick(null)}
          note={pick.model_id ? `New ${pick.modality} chats on web and mobile use ${models.find((m) => m.id === pick.model_id)?.display_name} unless the user picks another model.` : `The apps will have no default ${pick.modality} model.`}
          onSubmit={async (reason) => { report(await aput<Mutation>(`/catalog/defaults/${pick.modality}`, { reason, data: { model_id: pick.model_id } }), 'Default updated'); reload() }} />
      )}
    </>
  )
}

const num = (v: string) => (v.trim() === '' ? null : Number(v))
const optStr = (v: number | null | undefined) => (v == null ? '' : String(v))

function ModelForm({ m, providers, onClose, onDone }: { m: Model | null; providers: Provider[]; onClose: () => void; onDone: () => void }) {
  const [f, setF] = useState({
    model_id: m?.id ?? '', provider_id: m?.provider_id ?? providers[0]?.id ?? '', provider_model_id: m?.provider_model_id ?? '',
    display_name: m?.display_name ?? '', description: m?.description ?? '', tier: m?.tier ?? 'lite', sort: String(m?.sort ?? 100),
    context_window: String(m?.context_window ?? 128000), max_output: String(m?.max_output ?? 4096),
    fallbacks: m?.fallback_model_ids.join(', ') ?? '', cost_type: m?.cost_type ?? 'medium',
    temperature: optStr(m?.temperature), top_p: optStr(m?.top_p), top_k: optStr(m?.top_k), reasoning_effort: m?.reasoning_effort ?? '',
    base_url: m?.base_url ?? '', empty_retries: String(m?.empty_retries ?? 1), timeout_s: String(m?.timeout_s ?? 180),
  })
  const [modes, setModes] = useState<Modality[]>(m?.modes ?? ['text'])
  const report = useReport()
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF({ ...f, [k]: e.target.value })
  const toggle = (x: Modality) => setModes(modes.includes(x) ? modes.filter((y) => y !== x) : [...modes, x])
  const int = (v: string) => parseInt(v, 10)
  return (
    <ActionDialog wide title={m ? 'Edit ' + m.display_name : 'Add a model'} confirm={m ? 'Save' : 'Add model'} onClose={onClose}
      note={m ? 'Applies to new messages within 30 seconds.' : 'The model is added disabled. Publish its price, then enable it from the Status column.'}
      onSubmit={async (reason) => {
        if (!modes.length) throw new Error('Pick at least one of text, image or video')
        const data: Record<string, unknown> = {
          provider_model_id: f.provider_model_id.trim(), display_name: f.display_name.trim(), description: f.description, tier: f.tier,
          sort: int(f.sort), context_window: int(f.context_window), max_output: int(f.max_output), modes, cost_type: f.cost_type,
          temperature: num(f.temperature), top_p: num(f.top_p), top_k: num(f.top_k), reasoning_effort: f.reasoning_effort || null,
          base_url: f.base_url.trim(), empty_retries: int(f.empty_retries), timeout_s: int(f.timeout_s),
        }
        if (m) {
          data.fallback_model_ids = f.fallbacks.split(',').map((s) => s.trim()).filter(Boolean)
          report(await apatch<Mutation>(`/catalog/models/${m.id}`, { reason, data }), 'Model saved')
        } else {
          report(await apost<Mutation>('/catalog/models', { reason, data: { ...data, model_id: f.model_id.trim(), provider_id: f.provider_id } }), 'Model added')
        }
        onDone()
      }}>
      <fieldset>
        <legend>Identity</legend>
        <div className="form2">
          <label className="field"><span className="flabel">Model ID (ours)</span><input className="input mono" value={f.model_id} disabled={!!m} placeholder="or-gpt-4.1-mini" onChange={(e) => setF({ ...f, model_id: e.target.value.toLowerCase().replace(/[^a-z0-9._-]/g, '') })} /></label>
          <label className="field"><span className="flabel">Model name</span><input className="input" value={f.display_name} onChange={set('display_name')} /></label>
          <label className="field"><span className="flabel">Provider</span>
            <select className="input" value={f.provider_id} disabled={!!m} onChange={set('provider_id')}>{providers.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>
          <label className="field"><span className="flabel">Provider model ID</span><input className="input mono" value={f.provider_model_id} placeholder="openai/gpt-4.1-mini" onChange={set('provider_model_id')} /></label>
          <label className="field span2"><span className="flabel">Description</span><input className="input" value={f.description} onChange={set('description')} /></label>
        </div>
      </fieldset>
      <fieldset>
        <legend>Serves</legend>
        <div className="row" style={{ gap: 16 }}>
          {MODALITIES.map((x) => <label key={x} className="row small"><input type="checkbox" checked={modes.includes(x)} onChange={() => toggle(x)} /> {x}</label>)}
        </div>
      </fieldset>
      <fieldset>
        <legend>Limits and cost</legend>
        <div className="form2 three">
          <label className="field"><span className="flabel">Context window (tokens)</span><input className="input" inputMode="numeric" value={f.context_window} onChange={set('context_window')} /></label>
          <label className="field"><span className="flabel">Max output tokens</span><input className="input" inputMode="numeric" value={f.max_output} onChange={set('max_output')} /></label>
          <label className="field"><span className="flabel">Cost type</span>
            <select className="input" value={f.cost_type} onChange={set('cost_type')}><option>low</option><option>medium</option><option>high</option></select></label>
          <label className="field"><span className="flabel">Tier (plan access)</span>
            <select className="input" value={f.tier} onChange={set('tier')}><option>lite</option><option>standard</option><option>frontier</option></select></label>
          <label className="field"><span className="flabel">Sort</span><input className="input" inputMode="numeric" value={f.sort} onChange={set('sort')} /></label>
        </div>
      </fieldset>
      <fieldset>
        <legend>Sampling and reasoning (blank = provider default)</legend>
        <div className="form2 three">
          <label className="field"><span className="flabel">Temperature (0–2)</span><input className="input" inputMode="decimal" value={f.temperature} onChange={set('temperature')} /></label>
          <label className="field"><span className="flabel">Top p (0–1)</span><input className="input" inputMode="decimal" value={f.top_p} onChange={set('top_p')} /></label>
          <label className="field"><span className="flabel">Top k</span><input className="input" inputMode="numeric" value={f.top_k} onChange={set('top_k')} /></label>
          <label className="field"><span className="flabel">Reasoning effort</span>
            <select className="input" value={f.reasoning_effort} onChange={set('reasoning_effort')}>
              <option value="">Provider default</option><option>none</option><option>minimal</option><option>low</option><option>medium</option><option>high</option>
            </select></label>
        </div>
      </fieldset>
      <fieldset>
        <legend>Connection</legend>
        <div className="form2 three">
          <label className="field span2"><span className="flabel">Base URL (blank = provider's)</span><input className="input mono" value={f.base_url} placeholder="https://…/v1" onChange={set('base_url')} /></label>
          <label className="field"><span className="flabel">Timeout (seconds)</span><input className="input" inputMode="numeric" value={f.timeout_s} onChange={set('timeout_s')} /></label>
          <label className="field"><span className="flabel">Empty-reply retries (0–5)</span><input className="input" inputMode="numeric" value={f.empty_retries} onChange={set('empty_retries')} /></label>
          {m && <label className="field span2"><span className="flabel">Fallback model IDs (comma-separated)</span><input className="input" value={f.fallbacks} onChange={set('fallbacks')} /></label>}
        </div>
      </fieldset>
    </ActionDialog>
  )
}

function Prompts() {
  const { can } = useAdmin()
  const { data, error, reload } = useLoad<{ items: Prompt[] }>('/catalog/prompts')
  const [edit, setEdit] = useState<Prompt | 'new' | null>(null)
  return (
    <>
      {error && <div className="banner err">{error}</div>}
      <p className="caption">The <b>General</b> prompt goes to every chat. A conversation's category prompt is added after it. Users pick a category in the apps; turning one off hides it and stops its prompt.</p>
      {can('catalog:write') && <div className="row"><span className="spacer" /><button className="btn brand" onClick={() => setEdit('new')}>New category</button></div>}
      <Table rows={data?.items ?? []} rowKey={(p) => p.id} onRow={can('catalog:write') ? setEdit : undefined} cols={[
        { label: 'Category', cell: (p) => <div><b>{p.name}</b><div className="caption mono">{p.id}</div></div> },
        { label: 'System prompt', cell: (p) => <div className="small prompt-text">{p.system_prompt.length > 220 ? p.system_prompt.slice(0, 220) + '…' : p.system_prompt}</div> },
        { label: 'Chats', align: 'right', cell: (p) => p.conversations },
        { label: 'Status', cell: (p) => <Status s={p.active ? 'active' : 'disabled'} /> },
      ]} />
      {edit && <PromptForm p={edit === 'new' ? null : edit} onClose={() => setEdit(null)} onDone={reload} />}
    </>
  )
}

function PromptForm({ p, onClose, onDone }: { p: Prompt | null; onClose: () => void; onDone: () => void }) {
  const [id, setId] = useState(p?.id ?? '')
  const [name, setName] = useState(p?.name ?? '')
  const [prompt, setPrompt] = useState(p?.system_prompt ?? '')
  const [sort, setSort] = useState(String(p?.sort ?? 100))
  const [active, setActive] = useState(p?.active ?? true)
  const report = useReport()
  return (
    <ActionDialog wide title={p ? 'Edit ' + p.name : 'New category'} confirm="Save" onClose={onClose} note="Applies to new messages within 30 seconds."
      onSubmit={async (reason) => {
        report(await aput<Mutation>(`/catalog/prompts/${encodeURIComponent(id)}`, { reason, data: { create: !p, name, system_prompt: prompt, active, sort: parseInt(sort, 10) || 0 } }), 'Saved')
        onDone()
      }}>
      <div className="form2 three">
        <label className="field"><span className="flabel">Category ID</span><input className="input mono" value={id} disabled={!!p} placeholder="travel" onChange={(e) => setId(e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, ''))} /></label>
        <label className="field"><span className="flabel">Category name</span><input className="input" value={name} onChange={(e) => setName(e.target.value)} /></label>
        <label className="field"><span className="flabel">Sort</span><input className="input" inputMode="numeric" value={sort} onChange={(e) => setSort(e.target.value.replace(/\D/g, ''))} /></label>
      </div>
      <label className="field">
        <span className="flabel">System prompt ({prompt.length.toLocaleString()} / 8,000)</span>
        <textarea className="input" rows={10} value={prompt} maxLength={8000} onChange={(e) => setPrompt(e.target.value)} />
      </label>
      <label className="row small"><input type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)} /> Enabled</label>
    </ActionDialog>
  )
}

function PriceDialog({ m, onClose, onDone }: { m: Model; onClose: () => void; onDone: () => void }) {
  const hist = useLoad<{ items: { id: string; effective_from: string; in_mc_per_1k: number; out_mc_per_1k: number; image_mc: number }[] }>(`/catalog/models/${m.id}/prices`)
  const [inp, setIn] = useState(String(m.in_mc_per_1k ?? ''))
  const [out, setOut] = useState(String(m.out_mc_per_1k ?? ''))
  const [img, setImg] = useState(String(m.image_mc ?? 0))
  const report = useReport()
  return (
    <ActionDialog title={'Publish a new price for ' + m.display_name} dual onClose={onClose}
      note="A new price version takes effect when the second admin approves. Existing holds keep the price they were reserved at."
      onSubmit={async (reason) => {
        report(await apost<Mutation>(`/catalog/models/${m.id}/prices`, { reason, data: { in_mc_per_1k: +inp, out_mc_per_1k: +out, image_mc: +img } }))
        onDone()
      }}>
      <div className="form2 three">
        <label className="field"><span className="flabel">Input mc / 1k tok</span><input className="input" inputMode="numeric" value={inp} onChange={(e) => setIn(e.target.value.replace(/\D/g, ''))} /></label>
        <label className="field"><span className="flabel">Output mc / 1k tok</span><input className="input" inputMode="numeric" value={out} onChange={(e) => setOut(e.target.value.replace(/\D/g, ''))} /></label>
        <label className="field"><span className="flabel">Image mc</span><input className="input" inputMode="numeric" value={img} onChange={(e) => setImg(e.target.value.replace(/\D/g, ''))} /></label>
      </div>
      <details className="small">
        <summary>Price history ({hist.data?.items.length ?? 0})</summary>
        <table className="tbl compact">
          <tbody>
            {hist.data?.items.map((p) => (
              <tr key={p.id}><td className="caption">{when(p.effective_from)}</td><td style={{ textAlign: 'right' }}>{p.in_mc_per_1k} / {p.out_mc_per_1k} mc</td></tr>
            ))}
          </tbody>
        </table>
      </details>
    </ActionDialog>
  )
}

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
  const { data, error, reload } = useLoad<{ items: Plan[] }>('/catalog/plans')
  const [edit, setEdit] = useState<Plan | null>(null)
  const plans = data?.items ?? []
  const keys = [...new Set(plans.flatMap((p) => Object.keys(p.entitlements)))]
  return (
    <>
      {error && <div className="banner err">{error}</div>}
      <div className="tbl-wrap">
        <table className="tbl matrix">
          <thead>
            <tr>
              <th />
              {plans.map((p) => (
                <th key={p.id}>
                  <div className="row"><b className="plan-name">{p.name}</b>{!p.active && <Status s="inactive" />}{p.pending_edit && <span className="pill warn">pending</span>}</div>
                  <div className="caption">v{p.version} · {p.subscribers} subscribers</div>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            <tr><td className="caption">Price / month</td>{plans.map((p) => <td key={p.id}><b>{p.price_poisha ? taka(p.price_poisha) : 'Free'}</b></td>)}</tr>
            <tr><td className="caption">Monthly credits</td>{plans.map((p) => <td key={p.id}>{credits(p.monthly_credits_mc)}</td>)}</tr>
            {keys.map((k) => (
              <tr key={k}><td className="caption">{entLabel[k] ?? k}</td>{plans.map((p) => <td key={p.id} className="small">{fmtEnt(k, p.entitlements[k])}</td>)}</tr>
            ))}
            {can('catalog:write') && (
              <tr><td />{plans.map((p) => <td key={p.id}><button className="btn small" onClick={() => setEdit(p)}>Edit {p.name}</button></td>)}</tr>
            )}
          </tbody>
        </table>
      </div>
      {edit && <PlanEdit p={edit} onClose={() => setEdit(null)} onDone={reload} />}
    </>
  )
}

function PlanEdit({ p, onClose, onDone }: { p: Plan; onClose: () => void; onDone: () => void }) {
  const [name, setName] = useState(p.name)
  const [price, setPrice] = useState(String(p.price_poisha / 100))
  const [cr, setCr] = useState(String(p.monthly_credits_mc / 1000))
  const [ent, setEnt] = useState(JSON.stringify(p.entitlements, null, 2))
  const [active, setActive] = useState(p.active)
  const report = useReport()
  return (
    <ActionDialog title={'Edit ' + p.name} dual onClose={onClose}
      note="Changes apply to new purchases and renewals after approval. Current periods keep what they paid for."
      onSubmit={async (reason) => {
        let e: unknown
        try { e = JSON.parse(ent) } catch { throw new Error('Entitlements must be valid JSON') }
        const data: Record<string, unknown> = {}
        if (name !== p.name) data.name = name
        const pp = Math.round(parseFloat(price) * 100)
        if (pp !== p.price_poisha) data.price_poisha = pp
        const mc = Math.round(parseFloat(cr) * 1000)
        if (mc !== p.monthly_credits_mc) data.monthly_credits_mc = mc
        if (JSON.stringify(e) !== JSON.stringify(p.entitlements)) data.entitlements = e
        if (active !== p.active) data.active = active
        if (Object.keys(data).length === 0) throw new Error('Nothing changed')
        report(await apatch<Mutation>(`/catalog/plans/${p.id}`, { reason, data }))
        onDone()
      }}>
      <div className="form2 three">
        <label className="field"><span className="flabel">Name</span><input className="input" value={name} onChange={(e) => setName(e.target.value)} /></label>
        <label className="field"><span className="flabel">Price (৳ / month)</span><input className="input" inputMode="decimal" value={price} onChange={(e) => setPrice(e.target.value)} /></label>
        <label className="field"><span className="flabel">Monthly credits</span><input className="input" inputMode="decimal" value={cr} onChange={(e) => setCr(e.target.value)} /></label>
      </div>
      <label className="field">
        <span className="flabel">Entitlements (JSON)</span>
        <textarea className="input mono json-edit" rows={10} spellCheck={false} value={ent} onChange={(e) => setEnt(e.target.value)} />
      </label>
      <label className="row small"><input type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)} /> Offered to customers</label>
    </ActionDialog>
  )
}

function Products() {
  const { can } = useAdmin()
  const { data, error, reload } = useLoad<{ items: Product[] }>('/catalog/products')
  const [edit, setEdit] = useState<Product | 'new' | null>(null)
  return (
    <>
      {error && <div className="banner err">{error}</div>}
      {can('catalog:write') && <div className="row"><span className="spacer" /><button className="btn brand" onClick={() => setEdit('new')}>New pack</button></div>}
      <Table rows={data?.items ?? []} rowKey={(p) => p.id} onRow={can('catalog:write') ? setEdit : undefined} cols={[
        { label: 'Pack', cell: (p) => <span className="mono small">{p.id}</span> },
        { label: 'Price', align: 'right', cell: (p) => <b>{taka(p.price_poisha)}</b> },
        { label: 'Credits', align: 'right', cell: (p) => credits(p.credits_mc) },
        { label: 'Per ৳1', align: 'right', cell: (p) => <span className="caption">{(p.credits_mc / 1000 / (p.price_poisha / 100)).toFixed(1)}</span> },
        { label: 'Valid', align: 'right', cell: (p) => <span className="caption">{p.validity_days} d</span> },
        { label: 'Sold, 30 d', align: 'right', cell: (p) => p.sold_30d },
        { label: 'Status', cell: (p) => <>{<Status s={p.active ? 'active' : 'disabled'} />}{p.pending_edit && <span className="pill warn" style={{ marginLeft: 6 }}>pending</span>}</> },
      ]} />
      {edit && <ProductEdit p={edit === 'new' ? null : edit} onClose={() => setEdit(null)} onDone={reload} />}
    </>
  )
}

function ProductEdit({ p, onClose, onDone }: { p: Product | null; onClose: () => void; onDone: () => void }) {
  const [id, setId] = useState(p?.id ?? 'topup_')
  const [price, setPrice] = useState(p ? String(p.price_poisha / 100) : '')
  const [cr, setCr] = useState(p ? String(p.credits_mc / 1000) : '')
  const [days, setDays] = useState(String(p?.validity_days ?? 365))
  const [active, setActive] = useState(p?.active ?? true)
  const report = useReport()
  return (
    <ActionDialog title={p ? 'Edit ' + p.id : 'New top-up pack'} dual onClose={onClose} note="Top-up packs start at ৳5."
      onSubmit={async (reason) => {
        const data = { create: !p, price_poisha: Math.round(parseFloat(price) * 100), credits_mc: Math.round(parseFloat(cr) * 1000), validity_days: parseInt(days, 10), active }
        report(await aput<Mutation>(`/catalog/products/${encodeURIComponent(id)}`, { reason, data }))
        onDone()
      }}>
      <div className="form2">
        <label className="field span2"><span className="flabel">Pack ID</span><input className="input mono" value={id} disabled={!!p} onChange={(e) => setId(e.target.value.replace(/[^a-z0-9_]/g, ''))} /></label>
        <label className="field"><span className="flabel">Price (৳)</span><input className="input" inputMode="decimal" value={price} onChange={(e) => setPrice(e.target.value)} /></label>
        <label className="field"><span className="flabel">Credits</span><input className="input" inputMode="decimal" value={cr} onChange={(e) => setCr(e.target.value)} /></label>
        <label className="field"><span className="flabel">Valid for (days)</span><input className="input" inputMode="numeric" value={days} onChange={(e) => setDays(e.target.value.replace(/\D/g, ''))} /></label>
        <label className="row small" style={{ alignSelf: 'end' }}><input type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)} /> On sale</label>
      </div>
    </ActionDialog>
  )
}

function Providers() {
  const { can } = useAdmin()
  const { data, error, reload } = useLoad<{ items: Provider[] }>('/catalog/providers')
  const [kill, setKill] = useState<Provider | null>(null)
  const [edit, setEdit] = useState<Provider | 'new' | null>(null)
  const report = useReport()
  return (
    <>
      {error && <div className="banner err">{error}</div>}
      <p className="caption">Any OpenAI-compatible API works. API keys stay in the server's environment: name the variable here, set its value in the server's <span className="mono">.env</span>. New providers must also be added to a plan's <span className="mono">upstreams</span> before its users can reach them.</p>
      {can('catalog:write') && <div className="row"><span className="spacer" /><button className="btn brand" onClick={() => setEdit('new')}>Add provider</button></div>}
      <Table rows={data?.items ?? []} rowKey={(p) => p.id} cols={[
        { label: 'Provider', cell: (p) => <div><b>{p.name}</b><div className="caption mono">{p.id}</div></div> },
        { label: 'Base URL', cell: (p) => <span className="small mono">{p.base_url || 'server default'}</span> },
        { label: 'API key', cell: (p) => p.api_key_env ? <span className="small"><span className="mono">{p.api_key_env}</span> · {p.key_set ? <Status s="active" /> : <span className="pill warn">not set</span>}</span> : <span className="pill warn">none</span> },
        { label: 'Models', align: 'right', cell: (p) => p.models },
        { label: 'Status', cell: (p) => <Status s={p.status} /> },
        { label: '', align: 'right', cell: (p) => (
          <span className="row" style={{ justifyContent: 'flex-end' }}>
            {can('catalog:write') && <button className="btn ghost small" onClick={() => setEdit(p)}>Edit</button>}
            {can('killswitch:write') && <button className={'btn small ' + (p.status === 'disabled' ? '' : 'danger')} onClick={() => setKill(p)}>{p.status === 'disabled' ? 'Re-enable' : 'Disable all models'}</button>}
          </span>
        ) },
      ]} />
      {edit && <ProviderForm p={edit === 'new' ? null : edit} onClose={() => setEdit(null)} onDone={reload} />}
      {kill && (
        <ActionDialog title={(kill.status === 'disabled' ? 'Re-enable ' : 'Disable ') + kill.name} danger={kill.status !== 'disabled'} confirm="Apply now"
          note={kill.status !== 'disabled' ? `Hides all ${kill.models} models from this provider until re-enabled.` : undefined}
          onClose={() => setKill(null)}
          onSubmit={async (reason) => {
            report(await apost<Mutation>(`/catalog/providers/${kill.id}/status`, { reason, data: { status: kill.status === 'disabled' ? 'active' : 'disabled' } }), 'Provider updated')
            reload()
          }} />
      )}
    </>
  )
}

function ProviderForm({ p, onClose, onDone }: { p: Provider | null; onClose: () => void; onDone: () => void }) {
  const [id, setId] = useState(p?.id ?? '')
  const [name, setName] = useState(p?.name ?? '')
  const [base, setBase] = useState(p?.base_url ?? '')
  const [env, setEnv] = useState(p?.api_key_env ?? '')
  const report = useReport()
  return (
    <ActionDialog title={p ? 'Edit ' + p.name : 'Add a provider'} confirm="Save" onClose={onClose}
      note="The key itself never goes in the console: set the variable on the server and restart the API."
      onSubmit={async (reason) => {
        report(await aput<Mutation>(`/catalog/providers/${encodeURIComponent(id)}`, { reason, data: { create: !p, name, base_url: base.trim(), api_key_env: env } }), 'Provider saved')
        onDone()
      }}>
      <div className="form2">
        <label className="field"><span className="flabel">Provider ID</span><input className="input mono" value={id} disabled={!!p} placeholder="together" onChange={(e) => setId(e.target.value.toLowerCase().replace(/[^a-z0-9._-]/g, ''))} /></label>
        <label className="field"><span className="flabel">Name</span><input className="input" value={name} onChange={(e) => setName(e.target.value)} /></label>
        <label className="field span2"><span className="flabel">Base URL (blank = server default)</span><input className="input mono" value={base} placeholder="https://api.together.xyz/v1" onChange={(e) => setBase(e.target.value)} /></label>
        <label className="field span2"><span className="flabel">API key environment variable</span><input className="input mono" value={env} placeholder="TOGETHER_API_KEY" onChange={(e) => setEnv(e.target.value.toUpperCase().replace(/[^A-Z0-9_]/g, ''))} /></label>
      </div>
    </ActionDialog>
  )
}
