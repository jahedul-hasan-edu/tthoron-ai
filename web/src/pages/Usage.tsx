import { useEffect, useState } from 'react'
import { api, credits } from '../api'
import { useSession } from '../session'

type Row = { key: string; requests: number; in_tokens: number; out_tokens: number; credits_mc: number }
type Summary = { items: Row[]; total: Row }

export default function Usage() {
  const { models } = useSession()
  const [range, setRange] = useState('7d')
  const [byDay, setByDay] = useState<Summary | null>(null)
  const [byModel, setByModel] = useState<Summary | null>(null)

  useEffect(() => {
    api<Summary>(`/v1/usage/summary?range=${range}&group_by=day`).then(setByDay)
    api<Summary>(`/v1/usage/summary?range=${range}&group_by=model`).then(setByModel)
  }, [range])

  const max = Math.max(1, ...(byDay?.items.map((r) => r.credits_mc) ?? [1]))
  const name = (id: string) => models.find((m) => m.id === id)?.display_name ?? id

  return (
    <div className="page">
      <div className="row">
        <h1>Usage</h1>
        <span className="spacer" />
        <div className="seg" style={{ gridTemplateColumns: 'repeat(3, auto)' }}>
          {['7d', '30d', '90d'].map((r) => (
            <button key={r} className={r === range ? 'on' : ''} onClick={() => setRange(r)}>
              {r}
            </button>
          ))}
        </div>
      </div>
      <div className="grid3">
        <Stat label="Credits used" value={credits(byDay?.total.credits_mc ?? 0)} />
        <Stat label="Replies" value={String(byDay?.total.requests ?? 0)} />
        <Stat label="Tokens out" value={(byDay?.total.out_tokens ?? 0).toLocaleString('en-IN')} />
      </div>
      <div className="card">
        <h2 style={{ marginBottom: 12 }}>Credits per day</h2>
        {byDay?.items.length ? (
          <div className="bars" role="img" aria-label="Credits used per day">
            {byDay.items.map((r) => (
              <div key={r.key} title={`${r.key}: ${credits(r.credits_mc)} credits`}>
                <i style={{ height: `${(r.credits_mc / max) * 110}px` }} />
                <span className="caption">{r.key.slice(5)}</span>
              </div>
            ))}
          </div>
        ) : (
          <p className="muted small">No usage in this range.</p>
        )}
      </div>
      <div className="card">
        <h2 style={{ marginBottom: 8 }}>By model</h2>
        <table className="ledger">
          <tbody>
            {byModel?.items.map((r) => (
              <tr key={r.key}>
                <td>{name(r.key)}</td>
                <td className="caption">{r.requests} replies</td>
                <td style={{ textAlign: 'right' }}>{credits(r.credits_mc)} credits</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="card">
      <div className="caption">{label}</div>
      <div className="balance">{value}</div>
    </div>
  )
}
