import { useState } from 'react'
import { credits, taka } from '../../api'
import { apatch, apost, aput, when, type Mutation } from '../api'
import { ActionDialog, Status, Table, Tabs, useAdmin, useLoad, useReport } from '../ui'

type Model = {
  id: string; provider_id: string; provider_status: string; provider_model_id: string; display_name: string; description: string
  tier: string; context_window: number; max_output: number; status: string; sort: number; fallback_model_ids: string[]
  price_id: string | null; in_mc_per_1k: number | null; out_mc_per_1k: number | null; image_mc: number | null
  price_effective_from: string | null; pending_price: boolean
}
type Plan = {
  id: string; name: string; rank: number; price_poisha: number; period: string; monthly_credits_mc: number
  entitlements: Record<string, unknown>; active: boolean; version: number; subscribers: number; pending_edit: boolean
}
type Product = { id: string; kind: string; price_poisha: number; credits_mc: number; validity_days: number; active: boolean; sold_30d: number; pending_edit: boolean }
type Provider = { id: string; name: string; status: string; models: number }

type T = 'models' | 'plans' | 'products' | 'providers'

export default function Catalog() {
  const [tab, setTab] = useState<T>('models')
  return (
    <div className="page wide">
      <header>
        <h1>Catalog</h1>
        <p className="muted small">Models, prices, plans and top-up packs. Price, plan and pack changes need a second admin; kill switches apply at once.</p>
      </header>
      <Tabs value={tab} onChange={setTab} tabs={[['models', 'Models & prices'], ['plans', 'Plans'], ['products', 'Top-up packs'], ['providers', 'Providers']]} />
      {tab === 'models' && <Models />}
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
  const [edit, setEdit] = useState<Model | null>(null)
  const [price, setPrice] = useState<Model | null>(null)
  const [kill, setKill] = useState<{ m: Model; to: string } | null>(null)
  const report = useReport()
  return (
    <>
      {error && <div className="banner err">{error}</div>}
      <Table rows={data?.items ?? []} rowKey={(m) => m.id} cols={[
        { label: 'Model', cell: (m) => <div><b>{m.display_name}</b><div className="caption mono">{m.id}</div></div> },
        { label: 'Tier', cell: (m) => <span className={'chip' + (m.tier === 'frontier' ? ' accent' : '')}>{m.tier}</span> },
        { label: 'Provider', cell: (m) => <span className="small">{m.provider_id}{m.provider_status === 'disabled' && <> · <Status s="disabled" /></>}</span> },
        { label: 'In / out per 1k tok', align: 'right', cell: (m) => <span className="small nowrap">{perK(m.in_mc_per_1k)} / {perK(m.out_mc_per_1k)}{m.pending_price && <span className="pill warn" style={{ marginLeft: 6 }}>pending</span>}</span> },
        { label: 'Status', cell: (m) => can('killswitch:write') ? (
          <select className="input auto slim" value={m.status} aria-label={'Status of ' + m.display_name}
            onChange={(e) => setKill({ m, to: e.target.value })}>
            <option value="active">active</option><option value="degraded">degraded</option><option value="disabled">disabled</option>
          </select>
        ) : <Status s={m.status} /> },
        { label: '', align: 'right', cell: (m) => (
          <span className="row" style={{ justifyContent: 'flex-end' }}>
            {can('catalog:write') && <button className="btn ghost small" onClick={() => setEdit(m)}>Edit</button>}
            {can('pricing:write') && <button className="btn ghost small" onClick={() => setPrice(m)}>Price</button>}
          </span>
        ) },
      ]} />
      <p className="caption">Credits per 1,000 tokens. 1 credit = 1,000 mc. Disabled models and models of disabled providers disappear from the app within 30 seconds.</p>
      {kill && (
        <ActionDialog title={`Set ${kill.m.display_name} to ${kill.to}`} danger={kill.to === 'disabled'} confirm="Apply now"
          note={kill.to === 'disabled' ? 'Kill switch: the model is hidden and new requests are refused immediately.' : undefined}
          onClose={() => setKill(null)}
          onSubmit={async (reason) => { report(await apost<Mutation>(`/catalog/models/${kill.m.id}/status`, { reason, data: { status: kill.to } }), 'Status changed'); reload() }} />
      )}
      {edit && <ModelEdit m={edit} onClose={() => setEdit(null)} onDone={reload} />}
      {price && <PriceDialog m={price} onClose={() => setPrice(null)} onDone={reload} />}
    </>
  )
}

function ModelEdit({ m, onClose, onDone }: { m: Model; onClose: () => void; onDone: () => void }) {
  const [f, setF] = useState({ display_name: m.display_name, description: m.description, tier: m.tier, sort: String(m.sort), max_output: String(m.max_output), fallbacks: m.fallback_model_ids.join(', ') })
  const report = useReport()
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF({ ...f, [k]: e.target.value })
  return (
    <ActionDialog title={'Edit ' + m.display_name} confirm="Save" onClose={onClose}
      onSubmit={async (reason) => {
        report(await apatch<Mutation>(`/catalog/models/${m.id}`, { reason, data: {
          display_name: f.display_name, description: f.description, tier: f.tier, sort: parseInt(f.sort, 10), max_output: parseInt(f.max_output, 10),
          fallback_model_ids: f.fallbacks.split(',').map((s) => s.trim()).filter(Boolean),
        } }), 'Model saved')
        onDone()
      }}>
      <div className="form2">
        <label className="field"><span className="flabel">Display name</span><input className="input" value={f.display_name} onChange={set('display_name')} /></label>
        <label className="field"><span className="flabel">Tier</span>
          <select className="input" value={f.tier} onChange={set('tier')}><option>lite</option><option>standard</option><option>frontier</option></select></label>
        <label className="field span2"><span className="flabel">Description</span><input className="input" value={f.description} onChange={set('description')} /></label>
        <label className="field"><span className="flabel">Sort</span><input className="input" inputMode="numeric" value={f.sort} onChange={set('sort')} /></label>
        <label className="field"><span className="flabel">Max output tokens</span><input className="input" inputMode="numeric" value={f.max_output} onChange={set('max_output')} /></label>
        <label className="field span2"><span className="flabel">Fallback model IDs (comma-separated)</span><input className="input" value={f.fallbacks} onChange={set('fallbacks')} /></label>
      </div>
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
  const report = useReport()
  return (
    <>
      {error && <div className="banner err">{error}</div>}
      <Table rows={data?.items ?? []} rowKey={(p) => p.id} cols={[
        { label: 'Provider', cell: (p) => <div><b>{p.name}</b><div className="caption mono">{p.id}</div></div> },
        { label: 'Models', align: 'right', cell: (p) => p.models },
        { label: 'Status', cell: (p) => <Status s={p.status} /> },
        { label: '', align: 'right', cell: (p) => can('killswitch:write') ? (
          <button className={'btn small ' + (p.status === 'disabled' ? '' : 'danger')} onClick={() => setKill(p)}>{p.status === 'disabled' ? 'Re-enable' : 'Disable all models'}</button>
        ) : null },
      ]} />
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
