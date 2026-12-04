import { useState } from 'react'
import { Link } from 'react-router-dom'
import { credits, taka } from '../../api'
import { apost, qs, short, when, type Mutation } from '../api'
import { ActionDialog, Json, More, Status, Table, useAdmin, useList, useLoad, useReport } from '../ui'

type Intent = {
  id: string; user_id: string; user_contact: string; workspace_id: string; purpose: string; ref_id: string
  amount_poisha: number; refunded_poisha: number; credits_mc: number; gateway: string; gateway_ref: string | null; gateway_fee_poisha: number
  status: string; created_at: string; updated_at: string
}
type Detail = {
  intent: Intent
  events: { id: string; kind: string; gateway_event_id: string; verified: boolean; payload: unknown; received_at: string }[]
  refund_threshold_poisha: number
}

export function Payments() {
  const [status, setStatus] = useState('')
  const [purpose, setPurpose] = useState('')
  const [open, setOpen] = useState<string | null>(null)
  const list = useList<Intent>('/payments' + qs({ status, purpose }))
  return (
    <div className="page wide">
      <header>
        <h1>Payments</h1>
        <p className="muted small">Payment intents across all gateways. Minimum purchase is ৳5.</p>
      </header>
      <div className="row wrap">
        <select className="input auto" value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Status">
          <option value="">All statuses</option>
          {['created', 'pending', 'succeeded', 'failed', 'cancelled', 'expired', 'partially_refunded', 'refunded'].map((s) => <option key={s}>{s}</option>)}
        </select>
        <select className="input auto" value={purpose} onChange={(e) => setPurpose(e.target.value)} aria-label="Purpose">
          <option value="">Top-ups and plans</option>
          <option value="topup">Top-ups</option>
          <option value="subscription">Subscriptions</option>
        </select>
      </div>
      {list.error && <div className="banner err">{list.error}</div>}
      <Table rows={list.items} rowKey={(r) => r.id} onRow={(r) => setOpen(r.id)} cols={[
        { label: 'When', cell: (r) => <span className="caption nowrap">{when(r.created_at)}</span> },
        { label: 'User', cell: (r) => <Link to={'/admin/users/' + r.user_id} onClick={(e) => e.stopPropagation()} className="small">{r.user_contact}</Link> },
        { label: 'For', cell: (r) => <span className="small">{r.purpose === 'topup' ? 'Top-up' : 'Plan'} · {r.ref_id}</span> },
        { label: 'Amount', align: 'right', cell: (r) => <b>{taka(r.amount_poisha)}</b> },
        { label: 'Fee', align: 'right', cell: (r) => <span className="caption">{taka(r.gateway_fee_poisha)}</span> },
        { label: 'Status', cell: (r) => <Status s={r.status} /> },
      ]} />
      <More more={list.more} loading={list.loading} />
      {open && <PaymentDrawer id={open} onClose={() => setOpen(null)} onChanged={list.reload} />}
    </div>
  )
}

function PaymentDrawer({ id, onClose, onChanged }: { id: string; onClose: () => void; onChanged: () => void }) {
  const { can } = useAdmin()
  const { data: d, error, reload } = useLoad<Detail>('/payments/' + id)
  const [refund, setRefund] = useState(false)
  const [amt, setAmt] = useState('')
  const report = useReport()
  return (
    <div className="scrim" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <aside className="drawer" role="dialog" aria-modal="true" aria-label="Payment detail">
        <div className="row">
          <h3>Payment</h3>
          <span className="spacer" />
          <button className="btn ghost" onClick={onClose} aria-label="Close">✕</button>
        </div>
        {error && <div className="banner err">{error}</div>}
        {d && (
          <>
            <dl className="kv">
              <dt>ID</dt><dd className="mono small">{d.intent.id}</dd>
              <dt>Status</dt><dd><Status s={d.intent.status} /></dd>
              <dt>Amount</dt><dd><b>{taka(d.intent.amount_poisha)}</b> · fee {taka(d.intent.gateway_fee_poisha)}{d.intent.refunded_poisha > 0 && <> · <span className="neg">refunded {taka(d.intent.refunded_poisha)}</span></>}</dd>
              <dt>For</dt><dd>{d.intent.purpose} · {d.intent.ref_id}{d.intent.credits_mc > 0 && ` · ${credits(d.intent.credits_mc)} credits`}</dd>
              <dt>Gateway</dt><dd>{d.intent.gateway} <span className="mono caption">{d.intent.gateway_ref ?? ''}</span></dd>
              <dt>User</dt><dd><Link to={'/admin/users/' + d.intent.user_id}>{d.intent.user_contact}</Link></dd>
              <dt>Created</dt><dd>{when(d.intent.created_at)}</dd>
              <dt>Updated</dt><dd>{when(d.intent.updated_at)}</dd>
            </dl>
            {can('refunds:create') && (d.intent.status === 'succeeded' || d.intent.status === 'partially_refunded') && (
              <button className="btn danger" onClick={() => { setAmt(((d.intent.amount_poisha - d.intent.refunded_poisha) / 100).toFixed(2)); setRefund(true) }}>Refund…</button>
            )}
            <h4>Gateway events</h4>
            {d.events.length === 0 && <p className="caption">No events.</p>}
            {d.events.map((e) => (
              <details key={e.id} className="event">
                <summary><Status s={e.kind} /> <span className="caption">{when(e.received_at)} · {e.verified ? 'verified' : 'unverified'}</span></summary>
                <Json v={e.payload} />
              </details>
            ))}
          </>
        )}
        {refund && d && (() => {
          const left = d.intent.amount_poisha - d.intent.refunded_poisha
          const want = Math.round(parseFloat(amt) * 100)
          const full = want === left
          return (
            <ActionDialog title="Refund payment" danger confirm={`Refund ${Number.isFinite(want) ? taka(want) : ''}`} dual={want > d.refund_threshold_poisha}
              note={full
                ? (d.intent.purpose === 'topup'
                  ? 'Reverses the unused credits from this top-up and marks the payment refunded.'
                  : 'Reverses the unused plan credits, ends the subscription now and marks the payment refunded.')
                : 'Reverses a matching share of the unused credits and marks the payment partially refunded.'}
              onClose={() => setRefund(false)}
              onSubmit={async (reason) => {
                if (!Number.isFinite(want) || want <= 0 || want > left) throw new Error(`Enter an amount up to ${taka(left)}`)
                report(await apost<Mutation>(`/payments/${id}/refund`, { reason, data: { amount_poisha: want } }), 'Refunded')
                reload()
                onChanged()
              }}>
              <label className="field"><span className="flabel">Amount (৳) · up to {taka(left)}</span>
                <input className="input" inputMode="decimal" value={amt} onChange={(e) => setAmt(e.target.value)} autoFocus /></label>
            </ActionDialog>
          )
        })()}
      </aside>
    </div>
  )
}

type Sub = {
  id: string; workspace_id: string; user_id: string; user_contact: string; plan_id: string; status: string
  current_period_start: string; current_period_end: string; cancel_at_period_end: boolean; gateway: string; created_at: string
}

export function Subscriptions() {
  const { can } = useAdmin()
  const [status, setStatus] = useState('active')
  const [plan, setPlan] = useState('')
  const list = useList<Sub>('/subscriptions' + qs({ status, plan_id: plan }))
  const [dlg, setDlg] = useState<{ s: Sub; k: 'cancel' | 'end' | 'extend' } | null>(null)
  const [days, setDays] = useState('7')
  const report = useReport()
  return (
    <div className="page wide">
      <header>
        <h1>Subscriptions</h1>
        <p className="muted small">Silver and Gold subscriptions. Bronze is the free default and has no rows.</p>
      </header>
      <div className="row wrap">
        <select className="input auto" value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Status">
          <option value="">All statuses</option>
          {['active', 'past_due', 'cancelled', 'expired'].map((s) => <option key={s}>{s}</option>)}
        </select>
        <select className="input auto" value={plan} onChange={(e) => setPlan(e.target.value)} aria-label="Plan">
          <option value="">All plans</option>
          <option value="silver">Silver</option>
          <option value="gold">Gold</option>
        </select>
      </div>
      {list.error && <div className="banner err">{list.error}</div>}
      <Table rows={list.items} rowKey={(r) => r.id} cols={[
        { label: 'User', cell: (r) => <Link to={'/admin/users/' + r.user_id} className="small">{r.user_contact}</Link> },
        { label: 'Plan', cell: (r) => <span className="chip" style={{ textTransform: 'capitalize' }}>{r.plan_id}</span> },
        { label: 'Status', cell: (r) => <><Status s={r.status} />{r.cancel_at_period_end && <span className="caption"> · ends at period end</span>}</> },
        { label: 'Period ends', cell: (r) => <span className="caption nowrap">{when(r.current_period_end)}</span> },
        { label: 'ID', cell: (r) => <span className="mono caption">{short(r.id)}</span> },
        { label: '', align: 'right', cell: (r) => can('subscriptions:write') && ['active', 'past_due'].includes(r.status) ? (
          <span className="row" style={{ justifyContent: 'flex-end' }}>
            <button className="btn ghost small" onClick={() => setDlg({ s: r, k: 'extend' })}>Extend</button>
            {!r.cancel_at_period_end && <button className="btn ghost small" onClick={() => setDlg({ s: r, k: 'cancel' })}>Cancel</button>}
            <button className="btn danger small" onClick={() => setDlg({ s: r, k: 'end' })}>End now</button>
          </span>
        ) : null },
      ]} />
      <More more={list.more} loading={list.loading} />
      {dlg && (
        <ActionDialog
          title={dlg.k === 'extend' ? 'Extend subscription' : dlg.k === 'cancel' ? 'Cancel at period end' : 'End subscription now'}
          danger={dlg.k === 'end'}
          note={dlg.k === 'end' ? 'The workspace drops to Bronze immediately. Unused plan credits stay until they expire.' : dlg.k === 'cancel' ? 'The plan stays active until ' + when(dlg.s.current_period_end) + '.' : undefined}
          onClose={() => setDlg(null)}
          onSubmit={async (reason) => {
            const m = dlg.k === 'extend'
              ? await apost<Mutation>(`/subscriptions/${dlg.s.id}/extend`, { reason, data: { days: parseInt(days, 10) } })
              : await apost<Mutation>(`/subscriptions/${dlg.s.id}/cancel`, { reason, data: { immediate: dlg.k === 'end' } })
            report(m, 'Subscription updated')
            list.reload()
          }}>
          {dlg.k === 'extend' && (
            <div className="field">
              <label htmlFor="days">Days to add (1–90)</label>
              <input id="days" className="input" inputMode="numeric" value={days} onChange={(e) => setDays(e.target.value.replace(/\D/g, ''))} />
            </div>
          )}
        </ActionDialog>
      )}
    </div>
  )
}
