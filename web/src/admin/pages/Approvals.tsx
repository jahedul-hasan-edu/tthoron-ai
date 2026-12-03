import { useState } from 'react'
import { credits, taka } from '../../api'
import { apost, when, type Mutation } from '../api'
import { errText, Json, More, Status, Tabs, useAdmin, useList, useReport } from '../ui'

type A = {
  id: string; action: string; payload: Record<string, unknown>; reason: string; requested_by: string; requester_email: string
  requested_at: string; status: string; decider_email: string | null; decided_at: string | null; decision_note: string | null
  executed_at: string | null; expires_at: string; error: string | null
}

const actionLabel: Record<string, string> = {
  'credits.adjust': 'Credit adjustment', 'refunds.create': 'Refund', 'pricing.publish': 'New model price',
  'plans.update': 'Plan change', 'products.upsert': 'Top-up pack change', 'admins.create': 'New admin', 'admins.roles': 'Admin roles change',
}

/** A readable one-liner for the common actions; the full payload is always shown below it. */
function summary(a: A) {
  const p = a.payload as Record<string, never>
  switch (a.action) {
    case 'credits.adjust': return `${p.amount_mc > 0 ? 'Add' : 'Deduct'} ${credits(Math.abs(p.amount_mc))} credits${p.label ? ` (“${p.label}”)` : ''}`
    case 'refunds.create': return `Refund ${taka(p.amount_poisha)} for payment ${String(p.intent_id).slice(0, 8)}…`
    case 'pricing.publish': return `${p.model_id}: ${p.in_mc_per_1k} in / ${p.out_mc_per_1k} out mc per 1k tokens`
    case 'plans.update': return `${p.plan_id}: ` + Object.keys(p).filter((k) => k !== 'plan_id').map((k) =>
      k === 'price_poisha' ? `price → ${taka(p[k])}` : k === 'monthly_credits_mc' ? `credits → ${credits(p[k])}` : k).join(', ')
    case 'products.upsert': return `${p.create ? 'Create' : 'Update'} ${p.product_id}: ${taka(p.price_poisha)} → ${credits(p.credits_mc)} credits`
    case 'admins.create': return `${p.email} as ${(p.roles as string[]).join(', ')}`
    case 'admins.roles': return `Roles → ${(p.roles as string[]).join(', ')}`
  }
  return ''
}

export default function Approvals() {
  const { me, can } = useAdmin()
  const [status, setStatus] = useState<'pending' | 'failed' | 'executed' | 'rejected' | 'expired' | ''>('pending')
  const list = useList<A>('/approvals' + (status ? '?status=' + status : ''))
  const [notes, setNotes] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState('')
  const [err, setErr] = useState<Record<string, string>>({})
  const report = useReport()
  const decide = async (a: A, verb: 'approve' | 'reject' | 'retry') => {
    setBusy(a.id + verb)
    setErr({ ...err, [a.id]: '' })
    try {
      const m = await apost<Mutation>(`/approvals/${a.id}/${verb}`, { note: notes[a.id] ?? '' })
      report(m, verb === 'reject' ? 'Rejected' : 'Approved and applied')
      list.reload()
    } catch (e) {
      setErr({ ...err, [a.id]: errText(e) })
    } finally {
      setBusy('')
    }
  }
  return (
    <div className="page wide">
      <header>
        <h1>Approvals</h1>
        <p className="muted small">Dual control: prices, plans, packs, admin roles, large credit adjustments and large refunds need a second admin. Requests expire after 24 hours.</p>
      </header>
      <Tabs value={status} onChange={setStatus} tabs={[['pending', 'Pending'], ['failed', 'Failed'], ['executed', 'Done'], ['rejected', 'Rejected'], ['expired', 'Expired'], ['', 'All']]} />
      {list.error && <div className="banner err">{list.error}</div>}
      {list.items.length === 0 && !list.loading && <p className="caption">Nothing here.</p>}
      {list.items.map((a) => {
        const mine = a.requested_by === me.id
        const open = a.status === 'pending' || a.status === 'failed'
        return (
          <article key={a.id} className="card approval">
            <div className="row wrap">
              <b>{actionLabel[a.action] ?? a.action}</b>
              <Status s={a.status} />
              <span className="spacer" />
              <span className="caption">{when(a.requested_at)}</span>
            </div>
            {summary(a) && <div className="summary">{summary(a)}</div>}
            <div className="small">
              <span className="muted">Requested by</span> {a.requester_email}{mine && ' (you)'} · <span className="muted">Reason:</span> “{a.reason}”
            </div>
            {a.decider_email && (
              <div className="small"><span className="muted">{a.status === 'rejected' ? 'Rejected' : 'Approved'} by</span> {a.decider_email} · {when(a.decided_at)}{a.decision_note && ` · “${a.decision_note}”`}</div>
            )}
            {a.error && <div className="banner err small">Execution failed: {a.error}</div>}
            <details className="small"><summary>Payload</summary><Json v={a.payload} /></details>
            {open && can('approvals:decide') && (
              mine ? (
                <div className="caption">You requested this. Another admin must decide it.</div>
              ) : (
                <div className="row wrap">
                  <input className="input grow" placeholder="Note (optional)" value={notes[a.id] ?? ''} onChange={(e) => setNotes({ ...notes, [a.id]: e.target.value })} aria-label="Decision note" />
                  {a.status === 'pending' ? (
                    <>
                      <button className="btn danger" disabled={!!busy} onClick={() => decide(a, 'reject')}>Reject</button>
                      <button className="btn brand" disabled={!!busy} onClick={() => decide(a, 'approve')}>{busy === a.id + 'approve' ? 'Applying…' : 'Approve'}</button>
                    </>
                  ) : (
                    <button className="btn brand" disabled={!!busy} onClick={() => decide(a, 'retry')}>Retry</button>
                  )}
                </div>
              )
            )}
            {a.status === 'pending' && <div className="caption">Expires {when(a.expires_at)}</div>}
            {err[a.id] && <div className="error">{err[a.id]}</div>}
          </article>
        )
      })}
      <More more={list.more} loading={list.loading} />
    </div>
  )
}
