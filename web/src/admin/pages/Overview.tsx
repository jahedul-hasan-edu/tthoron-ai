import { Link } from 'react-router-dom'
import { credits, taka } from '../../api'
import { qs, when } from '../api'
import { Stat, Status, useAdmin, useLoad } from '../ui'

type O = {
  users: number; new_users_7d: number; active_users_7d: number
  revenue_30d_poisha: number; fees_30d_poisha: number; payments_30d: number
  credits_issued_30d_mc: number; credits_consumed_30d_mc: number
  generations_24h: number; failed_24h: number; pending_approvals: number; failed_approvals: number
  plans: { plan_id: string; count: number }[]
  trend: { day: string; generations: number; credits_mc: number }[]
}
type AuditRow = { id: string; created_at: string; actor_email: string; action: string; target_type: string; target_id: string }

export default function Overview() {
  const { can } = useAdmin()
  const { data: o, error } = useLoad<O>('/overview')
  const now = new Date()
  const from = new Date(now.getTime() - 7 * 86400e3).toISOString().replace(/\.\d+Z$/, 'Z')
  const to = new Date(now.getTime() + 60e3).toISOString().replace(/\.\d+Z$/, 'Z')
  const audit = useLoad<{ items: AuditRow[] }>(can('audit:read') ? '/audit' + qs({ from, to, limit: 8 }) : null)
  if (error) return <div className="page wide"><div className="banner err">{error}</div></div>
  if (!o) return <div className="page wide caption">Loading…</div>
  const peak = Math.max(1, ...o.trend.map((d) => d.generations))
  const errRate = o.generations_24h ? (o.failed_24h / o.generations_24h) * 100 : 0
  return (
    <div className="page wide">
      <header>
        <h1>Overview</h1>
        <p className="muted small">Last 30 days unless noted. Updated {when(new Date().toISOString())}.</p>
      </header>
      {(o.pending_approvals > 0 || o.failed_approvals > 0) && (
        <Link to="/admin/approvals" className="banner" style={{ textDecoration: 'none' }}>
          {o.pending_approvals} request{o.pending_approvals === 1 ? '' : 's'} waiting for approval
          {o.failed_approvals > 0 && ` · ${o.failed_approvals} failed to execute`} →
        </Link>
      )}
      <div className="stats">
        <Stat label="Users" value={o.users.toLocaleString('en-IN')} hint={`+${o.new_users_7d} this week · ${o.active_users_7d} active`} />
        <Stat label="Revenue" value={taka(o.revenue_30d_poisha)} hint={`${o.payments_30d} payments · fees ${taka(o.fees_30d_poisha)}`} />
        <Stat label="Credits issued" value={credits(o.credits_issued_30d_mc)} hint={`${credits(o.credits_consumed_30d_mc)} consumed`} />
        <Stat label="Generations, 24 h" value={o.generations_24h.toLocaleString('en-IN')} hint={`${errRate.toFixed(1)}% failed`} tone={errRate > 5 ? 'warn' : undefined} />
      </div>
      <div className="grid2">
        <section className="card">
          <h3>Generations, 14 days</h3>
          <div className="bars" aria-label="Generations per day">
            {o.trend.map((d) => (
              <div key={d.day} title={`${d.day}: ${d.generations} generations, ${credits(d.credits_mc)} credits`}>
                <i style={{ height: `${(d.generations / peak) * 110}px` }} />
                <span className="caption">{d.day.slice(8)}</span>
              </div>
            ))}
          </div>
        </section>
        <section className="card">
          <h3>Plans</h3>
          <table className="tbl compact">
            <tbody>
              {o.plans.map((p) => (
                <tr key={p.plan_id}>
                  <td style={{ textTransform: 'capitalize' }}>{p.plan_id}</td>
                  <td style={{ textAlign: 'right' }}><b>{p.count.toLocaleString('en-IN')}</b></td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="caption">Bronze counts workspaces without a paid subscription.</p>
        </section>
      </div>
      {audit.data && (
        <section className="card">
          <div className="row">
            <h3>Recent admin activity</h3>
            <span className="spacer" />
            <Link to="/admin/audit" className="small">Audit log →</Link>
          </div>
          <table className="tbl compact">
            <tbody>
              {audit.data.items.map((a) => (
                <tr key={a.id}>
                  <td className="caption nowrap">{when(a.created_at)}</td>
                  <td><Status s={a.action} /></td>
                  <td className="small">{a.actor_email || 'system'}</td>
                  <td className="caption mono">{a.target_type} {a.target_id.slice(0, 12)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {audit.data.items.length === 0 && <p className="caption">No admin activity this week.</p>}
        </section>
      )}
    </div>
  )
}
