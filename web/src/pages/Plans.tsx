import { useEffect, useState } from 'react'
import { api, ApiError, credits, idem, post, taka, type Intent, type Plan, type Subscription } from '../api'
import { useSession } from '../session'

const tierNames: Record<string, string> = { lite: 'Lite', standard: 'Standard', frontier: 'Frontier' }

export default function Plans() {
  const { me, refresh } = useSession()
  const [plans, setPlans] = useState<Plan[]>([])
  const [sub, setSub] = useState<Subscription | null>(null)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState('')

  const load = () => api<Subscription>('/v1/billing/subscription').then(setSub)
  useEffect(() => {
    api<{ items: Plan[] }>('/v1/plans').then((r) => setPlans(r.items))
    load().catch(() => {})
  }, [])

  const current = me?.entitlements.plan_id ?? sub?.plan_id

  async function choose(p: Plan) {
    setErr('')
    setBusy(p.id)
    try {
      const i = await post<Intent>('/v1/payments/intents', { purpose: 'subscription', ref_id: p.id, gateway: 'fake' }, { 'Idempotency-Key': idem() })
      window.location.assign(i.checkout_url!)
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : 'Network error')
      setBusy('')
    }
  }

  async function toggleCancel(cancel: boolean) {
    setBusy('cancel')
    try {
      setSub(await post<Subscription>(`/v1/billing/subscription/${cancel ? 'cancel' : 'resume'}`))
      refresh()
    } finally {
      setBusy('')
    }
  }

  return (
    <div className="page">
      <div>
        <h1>Plans</h1>
        <p className="muted" style={{ margin: '4px 0 0' }}>
          Prices include VAT. Top-up credits stay with you on every plan.
        </p>
      </div>
      <div className="grid3">
        {plans.map((p) => {
          const e = p.entitlements
          const isCur = p.id === current
          const hero = p.id === 'gold'
          return (
            <div key={p.id} className={'card plan' + (isCur ? ' current' : '') + (hero ? ' hero' : '')}>
              <div className="row">
                <h2>{p.name}</h2>
                <span className="spacer" />
                {isCur && <span className="chip accent">Current</span>}
              </div>
              <div>
                <span className="price">{p.price_poisha ? taka(p.price_poisha) : 'Free'}</span>
                {p.price_poisha > 0 && <span className="muted small"> / month</span>}
              </div>
              <div className="small muted">
                {p.monthly_credits_mc ? `${credits(p.monthly_credits_mc)} credits / month` : `${credits(e.daily_allowance_mc)} free credits / day + wallet`}
              </div>
              <ul className="feat" aria-label={`${p.name} features`}>
                <Feat on={e.features.text}>Text generation</Feat>
                <Feat on={e.features.image}>Image generation</Feat>
                <Feat on={e.features.video}>Video generation</Feat>
              </ul>
              <ul className="feat small">
                <li>Models: {e.tiers.map((t: string) => tierNames[t]).join(' + ')}</li>
                <li>{e.concurrency} parallel {e.concurrency > 1 ? 'replies' : 'reply'} · {e.rpm} messages/min</li>
                <li>{(e.max_input_tokens / 1000).toFixed(0)}k tokens per message</li>
                <li>{e.retention_days ? `${e.retention_days}-day history` : 'Unlimited history'}</li>
              </ul>
              {p.price_poisha > 0 && !isCur && (
                <button className={'btn block ' + (hero ? 'primary' : 'brand')} disabled={!!busy} onClick={() => choose(p)}>
                  {busy === p.id ? 'Opening checkout…' : `Get ${p.name}`}
                </button>
              )}
              {isCur && sub?.current_period_end && (
                <div className="small" style={{ display: 'grid', gap: 6 }}>
                  <span className="muted">
                    {sub.cancel_at_period_end ? 'Ends' : 'Renews'} {new Date(sub.current_period_end).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })}
                  </span>
                  <button className="btn ghost" style={{ justifySelf: 'start', padding: 0 }} disabled={!!busy} onClick={() => toggleCancel(!sub.cancel_at_period_end)}>
                    {sub.cancel_at_period_end ? 'Keep my plan' : 'Cancel at period end'}
                  </button>
                </div>
              )}
              {p.id === 'bronze' && me?.entitlements.topup_unlock && isCur && (
                <span className="chip">Standard models unlocked by your top-up</span>
              )}
            </div>
          )
        })}
      </div>
      {err && <div className="banner err">{err}</div>}
      <p className="caption">Checkout runs in test mode (no real money) until the SSLCommerz, bKash and Nagad adapters are connected.</p>
    </div>
  )
}

function Feat({ on, children }: { on: boolean; children: string }) {
  return (
    <li>
      <span className={on ? 'yes' : 'no'} aria-hidden>
        {on ? '✓' : '—'}
      </span>
      <span className={on ? '' : 'no'}>
        {children}
        <span className="sr-only">{on ? ' included' : ' not included'}</span>
      </span>
    </li>
  )
}
