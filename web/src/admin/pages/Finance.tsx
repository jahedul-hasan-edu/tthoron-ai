import { useState } from 'react'
import { Link } from 'react-router-dom'
import { credits, taka } from '../../api'
import { aput, qs, short, when, type Mutation } from '../api'
import { ActionDialog, More, Stat, Status, Table, Tabs, useAdmin, useList, useLoad, useReport } from '../ui'

type R = '7d' | '30d' | '90d'
type Margin = {
  range_days: number; fx_day: string; effective_usd_bdt: number; openrouter_fee_pct: number
  by_model: { model_id: string; provider: string; generations: number; credits_mc: number; provider_cost_usd_micros: number
    credit_value_poisha: number; provider_cost_poisha: number; margin_poisha: number; margin_pct: number }[]
  totals: { credit_value_poisha: number; provider_cost_poisha: number; gross_payments_poisha: number; gateway_fees_poisha: number; infra_poisha: number; net_poisha: number }
}
type FX = { day: string; usd_bdt: number; effective_usd_bdt: number; openrouter_fee_pct: number }
type Infra = { month: string; storage_vm_bdt_poisha: number }

function RangePick({ r, set }: { r: R; set: (r: R) => void }) {
  return <Tabs value={r} onChange={set} tabs={[['7d', '7 days'], ['30d', '30 days'], ['90d', '90 days']]} />
}

export function Finance() {
  const { can } = useAdmin()
  const [r, setR] = useState<R>('30d')
  const { data: m, error } = useLoad<Margin>('/finance/margin' + qs({ range: r }))
  const fx = useLoad<{ items: FX[] }>('/finance/fx')
  const infra = useLoad<{ items: Infra[] }>('/finance/infra')
  const [dlg, setDlg] = useState<'fx' | 'infra' | null>(null)
  const today = new Date().toISOString().slice(0, 10)
  const [fxf, setFx] = useState({ day: today, usd_bdt: '', effective_usd_bdt: '', openrouter_fee_pct: '5.5' })
  const [inf, setInf] = useState({ month: today.slice(0, 7), amount: '' })
  const report = useReport()
  return (
    <div className="page wide">
      <header>
        <h1>Finance</h1>
        <p className="muted small">Margin = credit value at ৳1 = 10 credits, minus provider cost at the effective USD→BDT rate plus the OpenRouter fee. Net also subtracts gateway fees and infrastructure.</p>
      </header>
      <RangePick r={r} set={setR} />
      {error && <div className="banner err">{error}</div>}
      {m && (
        <>
          {!m.fx_day && <div className="banner">No FX rate recorded yet, so provider costs show as ৳0. Add today's rate below.</div>}
          <div className="stats">
            <Stat label="Payments" value={taka(m.totals.gross_payments_poisha)} hint={`fees ${taka(m.totals.gateway_fees_poisha)}`} />
            <Stat label="Credits used (value)" value={taka(m.totals.credit_value_poisha)} />
            <Stat label="Provider cost" value={taka(m.totals.provider_cost_poisha)} hint={m.fx_day ? `৳${m.effective_usd_bdt}/$ · ${m.fx_day}` : 'no FX rate'} />
            <Stat label="Net" value={taka(m.totals.net_poisha)} hint={`infra ${taka(m.totals.infra_poisha)}`} tone={m.totals.net_poisha < 0 ? 'warn' : undefined} />
          </div>
          <Table rows={m.by_model} rowKey={(x) => x.model_id} empty="No usage in this period." cols={[
            { label: 'Model', cell: (x) => <span className="mono small">{x.model_id}</span> },
            { label: 'Provider', cell: (x) => <span className="small">{x.provider}</span> },
            { label: 'Generations', align: 'right', cell: (x) => x.generations.toLocaleString('en-IN') },
            { label: 'Credits', align: 'right', cell: (x) => credits(x.credits_mc) },
            { label: 'Value', align: 'right', cell: (x) => taka(x.credit_value_poisha) },
            { label: 'Cost', align: 'right', cell: (x) => taka(x.provider_cost_poisha) },
            { label: 'Margin', align: 'right', cell: (x) => <b className={x.margin_poisha < 0 ? 'neg' : ''}>{x.margin_pct.toFixed(0)}%</b> },
          ]} />
        </>
      )}
      <div className="grid2">
        <section className="card">
          <div className="row"><h3>FX rates</h3><span className="spacer" />{can('finance:write') && <button className="btn small" onClick={() => setDlg('fx')}>Record rate</button>}</div>
          <table className="tbl compact">
            <thead><tr><th>Day</th><th style={{ textAlign: 'right' }}>Mid</th><th style={{ textAlign: 'right' }}>Effective</th><th style={{ textAlign: 'right' }}>OR fee</th></tr></thead>
            <tbody>{fx.data?.items.map((f) => <tr key={f.day}><td className="small">{f.day}</td><td style={{ textAlign: 'right' }}>{f.usd_bdt}</td><td style={{ textAlign: 'right' }}><b>{f.effective_usd_bdt}</b></td><td style={{ textAlign: 'right' }}>{f.openrouter_fee_pct}%</td></tr>)}</tbody>
          </table>
          {fx.data?.items.length === 0 && <p className="caption">None yet.</p>}
        </section>
        <section className="card">
          <div className="row"><h3>Infrastructure</h3><span className="spacer" />{can('finance:write') && <button className="btn small" onClick={() => setDlg('infra')}>Record month</button>}</div>
          <table className="tbl compact">
            <tbody>{infra.data?.items.map((i) => <tr key={i.month}><td className="small">{i.month}</td><td style={{ textAlign: 'right' }}>{taka(i.storage_vm_bdt_poisha)}</td></tr>)}</tbody>
          </table>
          {infra.data?.items.length === 0 && <p className="caption">None yet. Storage and VM costs per month.</p>}
        </section>
      </div>
      {dlg === 'fx' && (
        <ActionDialog title="Record FX rate" onClose={() => setDlg(null)} confirm="Save"
          note="Effective rate = mid-market + exchange spread + bank charges."
          onSubmit={async (reason) => {
            report(await aput<Mutation>('/finance/fx', { reason, data: { day: fxf.day, usd_bdt: +fxf.usd_bdt, effective_usd_bdt: +fxf.effective_usd_bdt, openrouter_fee_pct: +fxf.openrouter_fee_pct } }), 'Rate saved')
            fx.reload()
          }}>
          <div className="form2">
            <label className="field"><span className="flabel">Day</span><input className="input" type="date" value={fxf.day} onChange={(e) => setFx({ ...fxf, day: e.target.value })} /></label>
            <label className="field"><span className="flabel">Mid-market ৳ per $</span><input className="input" inputMode="decimal" value={fxf.usd_bdt} onChange={(e) => setFx({ ...fxf, usd_bdt: e.target.value })} /></label>
            <label className="field"><span className="flabel">Effective ৳ per $</span><input className="input" inputMode="decimal" value={fxf.effective_usd_bdt} onChange={(e) => setFx({ ...fxf, effective_usd_bdt: e.target.value })} /></label>
            <label className="field"><span className="flabel">OpenRouter fee %</span><input className="input" inputMode="decimal" value={fxf.openrouter_fee_pct} onChange={(e) => setFx({ ...fxf, openrouter_fee_pct: e.target.value })} /></label>
          </div>
        </ActionDialog>
      )}
      {dlg === 'infra' && (
        <ActionDialog title="Record infrastructure cost" onClose={() => setDlg(null)} confirm="Save"
          onSubmit={async (reason) => {
            report(await aput<Mutation>('/finance/infra', { reason, data: { month: inf.month, storage_vm_bdt_poisha: Math.round(parseFloat(inf.amount) * 100) } }), 'Saved')
            infra.reload()
          }}>
          <div className="form2">
            <label className="field"><span className="flabel">Month</span><input className="input" type="month" value={inf.month} onChange={(e) => setInf({ ...inf, month: e.target.value })} /></label>
            <label className="field"><span className="flabel">Storage + VM (৳)</span><input className="input" inputMode="decimal" value={inf.amount} onChange={(e) => setInf({ ...inf, amount: e.target.value })} /></label>
          </div>
        </ActionDialog>
      )}
    </div>
  )
}

type URow = { key: string; generations: number; in_tokens: number; out_tokens: number; credits_mc: number; failed: number; avg_ttft_ms: number | null }
type Gen = { id: string; user_id: string; kind: string; model_id: string; status: string; error_code: string | null; started_at: string; ttft_ms: number | null; duration_ms: number | null; in_tokens: number; out_tokens: number; credits_mc: number }

export function UsagePage() {
  const [r, setR] = useState<R>('30d')
  const [status, setStatus] = useState('')
  const { data, error } = useLoad<{ by_day: URow[]; by_model: URow[]; by_mode: URow[] }>('/usage' + qs({ range: r }))
  const gens = useList<Gen>('/generations' + qs({ status, limit: 50 }))
  const peak = Math.max(1, ...(data?.by_day.map((d) => d.credits_mc) ?? [1]))
  return (
    <div className="page wide">
      <header>
        <h1>Usage</h1>
        <p className="muted small">Platform-wide generations. Prompts and replies are never shown.</p>
      </header>
      <RangePick r={r} set={setR} />
      {error && <div className="banner err">{error}</div>}
      {data && (
        <div className="grid2">
          <section className="card">
            <h3>Credits per day</h3>
            <div className="bars">
              {data.by_day.map((d) => (
                <div key={d.key} title={`${d.key}: ${credits(d.credits_mc)} credits, ${d.generations} generations`}>
                  <i style={{ height: `${(d.credits_mc / peak) * 110}px` }} />
                  {data.by_day.length <= 31 && <span className="caption">{d.key.slice(8)}</span>}
                </div>
              ))}
              {data.by_day.length === 0 && <p className="caption">No usage.</p>}
            </div>
          </section>
          <section className="card">
            <h3>By model</h3>
            <table className="tbl compact">
              <thead><tr><th>Model</th><th style={{ textAlign: 'right' }}>Gens</th><th style={{ textAlign: 'right' }}>Credits</th><th style={{ textAlign: 'right' }}>TTFT</th></tr></thead>
              <tbody>{data.by_model.map((m) => (
                <tr key={m.key}><td className="mono small">{m.key}</td><td style={{ textAlign: 'right' }}>{m.generations}{m.failed > 0 && <span className="caption"> ({m.failed} failed)</span>}</td>
                  <td style={{ textAlign: 'right' }}>{credits(m.credits_mc)}</td><td style={{ textAlign: 'right' }} className="caption">{m.avg_ttft_ms ?? '—'} ms</td></tr>
              ))}</tbody>
            </table>
          </section>
        </div>
      )}
      <div className="row">
        <h3>Generations</h3>
        <span className="spacer" />
        <select className="input auto" value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Generation status">
          <option value="">All</option>{['complete', 'running', 'failed', 'cancelled', 'interrupted'].map((s) => <option key={s}>{s}</option>)}
        </select>
      </div>
      <Table rows={gens.items} rowKey={(g) => g.id} cols={[
        { label: 'Started', cell: (g) => <span className="caption nowrap">{when(g.started_at)}</span> },
        { label: 'Model', cell: (g) => <span className="mono small">{g.model_id}</span> },
        { label: 'User', cell: (g) => <Link to={'/admin/users/' + g.user_id} className="mono caption">{short(g.user_id)}</Link> },
        { label: 'Status', cell: (g) => <><Status s={g.status} />{g.error_code && <span className="caption"> {g.error_code}</span>}</> },
        { label: 'Tokens', align: 'right', cell: (g) => <span className="caption">{g.in_tokens} → {g.out_tokens}</span> },
        { label: 'TTFT', align: 'right', cell: (g) => <span className="caption">{g.ttft_ms ?? '—'} ms</span> },
        { label: 'Credits', align: 'right', cell: (g) => credits(g.credits_mc) },
      ]} />
      <More more={gens.more} loading={gens.loading} />
    </div>
  )
}
