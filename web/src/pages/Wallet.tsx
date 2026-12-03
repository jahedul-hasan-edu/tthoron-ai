import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api, ApiError, credits, idem, post, taka, type Intent, type LedgerRow, type Product } from '../api'
import { useSession } from '../session'

const sourceLabel: Record<string, string> = { daily: 'Daily free allowance', plan: 'Plan credits', promo: 'Promo', topup: 'Top-up', adjust: 'Adjustment' }

function expiry(iso: string, withTime: boolean) {
  const d = new Date(iso)
  return d.toLocaleString('en-GB', {
    day: 'numeric',
    month: 'short',
    year: d.getFullYear() !== new Date().getFullYear() ? 'numeric' : undefined,
    hour: withTime ? '2-digit' : undefined,
    minute: withTime ? '2-digit' : undefined,
  })
}

export default function Wallet() {
  const { wallet, refresh } = useSession()
  const [products, setProducts] = useState<Product[]>([])
  const [minPoisha, setMinPoisha] = useState(500)
  const [ledger, setLedger] = useState<LedgerRow[]>([])
  const [custom, setCustom] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const [params, setParams] = useSearchParams()
  const [result, setResult] = useState<Intent | null>(null)

  const loadLedger = () => api<{ items: LedgerRow[] }>('/v1/credits/ledger').then((r) => setLedger(r.items))

  useEffect(() => {
    api<{ items: Product[]; min_topup_poisha: number }>('/v1/products').then((r) => {
      setProducts(r.items)
      setMinPoisha(r.min_topup_poisha)
    })
    loadLedger().catch(() => {})
  }, [])

  // Returning from checkout: the redirect is only a hint; the intent status comes from the server.
  useEffect(() => {
    const id = params.get('intent')
    if (!id) return
    api<Intent>(`/v1/payments/intents/${id}`)
      .then((i) => {
        setResult(i)
        refresh()
        loadLedger()
      })
      .catch(() => {})
      .finally(() => setParams({}, { replace: true }))
  }, [params, setParams, refresh])

  async function buy(body: Record<string, unknown>) {
    setErr('')
    setBusy(true)
    try {
      const i = await post<Intent>('/v1/payments/intents', { purpose: 'topup', gateway: 'fake', ...body }, { 'Idempotency-Key': idem() })
      window.location.assign(i.checkout_url!)
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : 'Network error')
      setBusy(false)
    }
  }

  const customTaka = Number(custom)
  const customValid = Number.isInteger(customTaka) && customTaka * 100 >= minPoisha && customTaka <= 50000

  return (
    <div className="page">
      <h1>Wallet</h1>
      {result && (
        <div className={'banner ' + (result.status === 'succeeded' ? 'ok' : 'err')} role="status">
          {result.status === 'succeeded'
            ? result.purpose === 'topup'
              ? `Payment received: ${credits(result.credits_mc)} credits added.`
              : 'Payment received: your plan is active.'
            : `Payment ${result.status}. No money was taken.`}
        </div>
      )}
      <div className="card" style={{ display: 'grid', gap: 12 }}>
        <div className="caption">Available</div>
        <div className="balance">
          {wallet ? credits(wallet.available_mc) : '…'} <span className="muted small">credits</span>
        </div>
        {wallet && wallet.held_mc > 0 && <div className="caption">{credits(wallet.held_mc)} reserved for replies in progress</div>}
        <div style={{ display: 'grid', gap: 6 }}>
          {wallet?.buckets.map((b) => (
            <div key={b.source} className="row small">
              <span>{sourceLabel[b.source] ?? b.source}</span>
              <span className="spacer" />
              <b>{credits(b.remaining_mc)}</b>
              <span className="caption">· expires {expiry(b.expires_at, b.source === 'daily')}</span>
            </div>
          ))}
        </div>
        <div className="caption">Credits are used in this order: daily allowance → plan → promo → top-up.</div>
      </div>

      <div className="card" style={{ display: 'grid', gap: 14 }}>
        <div className="row">
          <h2>Top up</h2>
          <span className="spacer" />
          <span className="chip accent">Test mode</span>
        </div>
        <p className="muted small" style={{ margin: 0 }}>
          Minimum {taka(minPoisha)}. Top-up credits last 12 months and work on every plan. On Bronze they also unlock Standard models.
        </p>
        <div className="packs">
          {products.map((p) => {
            const bonus = Math.round((p.credits_mc / (p.price_poisha / 100) / 10000 - 1) * 100)
            return (
              <button key={p.id} className="pack" disabled={busy} onClick={() => buy({ ref_id: p.id })}>
                <span className="t">{credits(p.credits_mc)}</span>
                <span className="caption">credits</span>
                <span className="row small">
                  <b>{taka(p.price_poisha)}</b>
                  {bonus > 0 && <span className="chip accent">+{bonus}%</span>}
                </span>
              </button>
            )
          })}
        </div>
        <form
          className="row"
          style={{ flexWrap: 'wrap' }}
          onSubmit={(e) => {
            e.preventDefault()
            if (customValid) buy({ ref_id: 'custom', amount_poisha: customTaka * 100 })
          }}
        >
          <div className="field" style={{ flex: '1 1 180px' }}>
            <label htmlFor="amt">Custom amount (৳)</label>
            <input id="amt" className="input" inputMode="numeric" placeholder="e.g. 50" value={custom} onChange={(e) => setCustom(e.target.value.replace(/\D/g, ''))} />
          </div>
          <div style={{ alignSelf: 'end', display: 'grid', gap: 4 }}>
            <span className="caption">{customValid ? `${credits(customTaka * 10000)} credits` : custom ? `Minimum top-up is ${taka(minPoisha)}` : ' '}</span>
            <button className="btn primary" disabled={!customValid || busy}>
              Pay {customValid ? taka(customTaka * 100) : ''}
            </button>
          </div>
        </form>
        {err && <div className="error">{err}</div>}
      </div>

      <div className="card">
        <h2 style={{ marginBottom: 8 }}>History</h2>
        {ledger.length === 0 ? (
          <p className="muted small">No activity yet.</p>
        ) : (
          <table className="ledger">
            <tbody>
              {ledger.map((r) => (
                <tr key={r.id}>
                  <td>
                    {r.label || r.kind}
                    <div className="caption">{new Date(r.created_at).toLocaleString('en-GB', { dateStyle: 'medium', timeStyle: 'short' })}</div>
                  </td>
                  <td style={{ textAlign: 'right' }} className={r.amount_mc > 0 ? 'amt-pos' : ''}>
                    {r.amount_mc > 0 ? '+' : '−'}
                    {credits(Math.abs(r.amount_mc))}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
}
