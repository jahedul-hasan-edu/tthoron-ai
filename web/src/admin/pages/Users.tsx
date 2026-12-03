import { useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { credits, taka } from '../../api'
import { apost, qs, short, when, type Mutation } from '../api'
import { ActionDialog, More, Status, Table, Tabs, useAdmin, useList, useLoad, useReport } from '../ui'

type U = {
  id: string; display_name: string; email: string; phone: string; status: string; risk_tier: string
  created_at: string; suspended_until: string | null; workspace_id: string | null; plan_id: string; balance_mc: number
}

export default function Users() {
  const [sp, setSp] = useSearchParams()
  const [q, setQ] = useState(sp.get('q') ?? '')
  const status = sp.get('status') ?? ''
  const nav = useNavigate()
  const list = useList<U>('/users' + qs({ q: sp.get('q') ?? '', status }))
  return (
    <div className="page wide">
      <header>
        <h1>Users</h1>
        <p className="muted small">Look up by exact email, phone (01… or +880…) or user / workspace ID. Contact details are masked.</p>
      </header>
      <form className="row wrap" onSubmit={(e) => { e.preventDefault(); setSp(q ? { q } : {}) }}>
        <input className="input grow" placeholder="email, phone or ID" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Search users" />
        <button className="btn brand">Search</button>
        {!sp.get('q') && (
          <select className="input auto" value={status} onChange={(e) => setSp(e.target.value ? { status: e.target.value } : {})} aria-label="Status">
            <option value="">All statuses</option>
            <option value="active">Active</option>
            <option value="suspended">Suspended</option>
            <option value="restricted">Restricted</option>
          </select>
        )}
      </form>
      {list.error && <div className="banner err">{list.error}</div>}
      <Table
        rows={list.items}
        rowKey={(u) => u.id}
        onRow={(u) => nav('/admin/users/' + u.id)}
        empty={sp.get('q') ? 'No exact match.' : 'No users yet.'}
        cols={[
          { label: 'User', cell: (u) => <div><b>{u.display_name || 'Unnamed'}</b><div className="caption">{u.email || u.phone}</div></div> },
          { label: 'Plan', cell: (u) => <span className="chip" style={{ textTransform: 'capitalize' }}>{u.plan_id}</span> },
          { label: 'Status', cell: (u) => <Status s={u.status} /> },
          { label: 'Risk', cell: (u) => <span className="small">{u.risk_tier}</span> },
          { label: 'Balance', align: 'right', cell: (u) => credits(u.balance_mc) },
          { label: 'Joined', cell: (u) => <span className="caption nowrap">{when(u.created_at)}</span> },
        ]}
      />
      <More more={list.more} loading={list.loading} />
    </div>
  )
}

type Detail = {
  user: U
  stats: { conversations: number; generations_30d: number; credits_30d_mc: number; failed_30d: number }
  sessions: { id: string; user_agent: string; ip: string; created_at: string; expires_at: string; revoked_at: string | null }[]
  wallet?: { balance_mc: number; held_mc: number; available_mc: number; buckets: { source: string; remaining_mc: number; expires_at: string }[] }
  subscriptions?: { id: string; plan_id: string; status: string; current_period_end: string; cancel_at_period_end: boolean }[]
}
type Ledger = { id: string; kind: string; amount_mc: number; balance_after_mc: number; label: string; actor_email: string | null; created_at: string }
type Grant = { id: string; source: string; amount_mc: number; remaining_mc: number; expires_at: string; ref_id: string }
type Dlg = null | 'suspend' | 'restore' | 'revoke' | 'risk' | 'adjust' | 'reveal'

export function UserDetail() {
  const { id = '' } = useParams()
  const { can } = useAdmin()
  const { data: d, error, reload } = useLoad<Detail>('/users/' + id)
  const [tab, setTab] = useState<'ledger' | 'grants' | 'sessions' | 'payments'>('ledger')
  const [dlg, setDlg] = useState<Dlg>(null)
  const [contact, setContact] = useState<{ email: string; phone: string } | null>(null)
  const [tier, setTier] = useState('standard')
  const [amount, setAmount] = useState('')
  const [label, setLabel] = useState('')
  const report = useReport()
  const ws = d?.user.workspace_id
  const ledger = useList<Ledger>(ws ? `/workspaces/${ws}/ledger?limit=25` : null)
  const grants = useLoad<{ items: Grant[] }>(ws && tab === 'grants' ? `/workspaces/${ws}/grants` : null)
  const pays = useList<{ id: string; purpose: string; ref_id: string; amount_poisha: number; status: string; created_at: string }>(
    tab === 'payments' ? '/payments' + qs({ user_id: id, limit: 25 }) : null,
  )
  if (error) return <div className="page wide"><div className="banner err">{error}</div></div>
  if (!d) return <div className="page wide caption">Loading…</div>
  const u = d.user
  const act = async (path: string, data: object, reason: string, done: string) => {
    const m = await apost<Mutation>(`/users/${id}/${path}`, { reason, data })
    report(m, done)
    reload()
    ledger.reload()
  }
  const mc = Math.round(parseFloat(amount || '0') * 1000)
  const big = Math.abs(mc) > 1_000_000
  return (
    <div className="page wide">
      <Link to="/admin/users" className="small">← Users</Link>
      <header className="row wrap">
        <div>
          <h1 style={{ marginBottom: 4 }}>{u.display_name || 'Unnamed user'}</h1>
          <div className="small muted">
            {contact ? <b>{contact.email || contact.phone}</b> : u.email || u.phone} · <span className="mono">{short(u.id)}</span> · joined {when(u.created_at)}
          </div>
        </div>
        <span className="spacer" />
        <Status s={u.status} />
        <span className="chip" style={{ textTransform: 'capitalize' }}>{u.plan_id}</span>
        <span className="chip lock">risk: {u.risk_tier}</span>
      </header>

      <div className="row wrap">
        {!contact && <button className="btn" onClick={() => setDlg('reveal')}>Reveal contact</button>}
        {can('credits:adjust') && ws && <button className="btn brand" onClick={() => setDlg('adjust')}>Adjust credits</button>}
        {can('users:sessions_revoke') && <button className="btn" onClick={() => setDlg('revoke')}>Sign out everywhere</button>}
        {can('entitlements:write') && <button className="btn" onClick={() => { setTier(u.risk_tier); setDlg('risk') }}>Risk tier</button>}
        {can('users:suspend') && (u.status === 'suspended'
          ? <button className="btn" onClick={() => setDlg('restore')}>Restore</button>
          : <button className="btn danger" onClick={() => setDlg('suspend')}>Suspend</button>)}
      </div>

      <div className="stats">
        <div className="stat card"><div className="caption">Available</div><div className="stat-v">{credits(d.wallet?.available_mc ?? 0)}</div>
          <div className="caption">{credits(d.wallet?.held_mc ?? 0)} held</div></div>
        <div className="stat card"><div className="caption">Used, 30 days</div><div className="stat-v">{credits(d.stats.credits_30d_mc)}</div>
          <div className="caption">{d.stats.generations_30d} generations · {d.stats.failed_30d} failed</div></div>
        <div className="stat card"><div className="caption">Conversations</div><div className="stat-v">{d.stats.conversations}</div>
          <div className="caption">Content is never shown here</div></div>
        <div className="stat card"><div className="caption">Subscription</div><div className="stat-v" style={{ textTransform: 'capitalize' }}>{u.plan_id}</div>
          <div className="caption">{d.subscriptions?.find((s) => s.status === 'active') ? 'renews ' + when(d.subscriptions.find((s) => s.status === 'active')!.current_period_end) : 'free tier'}</div></div>
      </div>

      {d.wallet && d.wallet.buckets.length > 0 && (
        <div className="row wrap">
          {d.wallet.buckets.map((b) => (
            <span key={b.source} className="chip lock">{b.source}: {credits(b.remaining_mc)} · until {when(b.expires_at)}</span>
          ))}
        </div>
      )}

      <Tabs value={tab} onChange={setTab} tabs={[['ledger', 'Ledger'], ['grants', 'Grants'], ['sessions', 'Sessions'], ['payments', 'Payments']]} />
      {tab === 'ledger' && (
        <>
          <Table rows={ledger.items} rowKey={(r) => r.id} cols={[
            { label: 'When', cell: (r) => <span className="caption nowrap">{when(r.created_at)}</span> },
            { label: 'Kind', cell: (r) => <Status s={r.kind} /> },
            { label: 'Description', cell: (r) => <span className="small">{r.label}{r.actor_email && <span className="caption"> · by {r.actor_email}</span>}</span> },
            { label: 'Amount', align: 'right', cell: (r) => <span className={r.amount_mc > 0 ? 'amt-pos' : ''}>{r.amount_mc > 0 ? '+' : ''}{credits(r.amount_mc)}</span> },
            { label: 'Balance', align: 'right', cell: (r) => credits(r.balance_after_mc) },
          ]} />
          <More more={ledger.more} loading={ledger.loading} />
        </>
      )}
      {tab === 'grants' && (
        <Table rows={grants.data?.items ?? []} rowKey={(r) => r.id} cols={[
          { label: 'Source', cell: (r) => <span className="chip lock">{r.source}</span> },
          { label: 'Granted', align: 'right', cell: (r) => credits(r.amount_mc) },
          { label: 'Remaining', align: 'right', cell: (r) => <b>{credits(r.remaining_mc)}</b> },
          { label: 'Expires', cell: (r) => <span className="caption nowrap">{when(r.expires_at)}</span> },
          { label: 'Reference', cell: (r) => <span className="caption mono">{r.ref_id.slice(0, 28)}</span> },
        ]} />
      )}
      {tab === 'sessions' && (
        <Table rows={d.sessions} rowKey={(r) => r.id} empty="No sessions." cols={[
          { label: 'Device', cell: (r) => <span className="small clip">{r.user_agent || 'Unknown'}</span> },
          { label: 'IP', cell: (r) => <span className="mono caption">{r.ip || '—'}</span> },
          { label: 'Started', cell: (r) => <span className="caption nowrap">{when(r.created_at)}</span> },
          { label: 'State', cell: (r) => <Status s={r.revoked_at ? 'revoked' : new Date(r.expires_at) < new Date() ? 'expired' : 'active'} /> },
        ]} />
      )}
      {tab === 'payments' && (
        <>
          <Table rows={pays.items} rowKey={(r) => r.id} cols={[
            { label: 'When', cell: (r) => <span className="caption nowrap">{when(r.created_at)}</span> },
            { label: 'For', cell: (r) => <span className="small">{r.purpose} · {r.ref_id}</span> },
            { label: 'Amount', align: 'right', cell: (r) => taka(r.amount_poisha) },
            { label: 'Status', cell: (r) => <Status s={r.status} /> },
          ]} />
          <More more={pays.more} loading={pays.loading} />
        </>
      )}

      {dlg === 'reveal' && (
        <ActionDialog title="Reveal contact details" note="This is recorded in the audit log with your reason." confirm="Reveal" onClose={() => setDlg(null)}
          onSubmit={async (reason) => { setContact(await apost(`/users/${id}/reveal`, { reason })) }} />
      )}
      {dlg === 'suspend' && (
        <ActionDialog title="Suspend this user" danger confirm="Suspend" note="Signs them out everywhere and blocks sign-in until restored."
          onClose={() => setDlg(null)} onSubmit={(r) => act('suspend', {}, r, 'User suspended')} />
      )}
      {dlg === 'restore' && (
        <ActionDialog title="Restore this user" confirm="Restore" onClose={() => setDlg(null)} onSubmit={(r) => act('restore', {}, r, 'User restored')} />
      )}
      {dlg === 'revoke' && (
        <ActionDialog title="Sign out everywhere" confirm="Sign out" note="Ends every session now. Open apps lose access within seconds."
          onClose={() => setDlg(null)} onSubmit={(r) => act('sessions/revoke', {}, r, 'Sessions revoked')} />
      )}
      {dlg === 'risk' && (
        <ActionDialog title="Change risk tier" confirm="Save" note="Applies on the user's next token refresh (≤ 15 min)." onClose={() => setDlg(null)}
          onSubmit={(r) => act('risk-tier', { tier }, r, 'Risk tier updated')}>
          <div className="seg three">
            {['trusted', 'standard', 'limited'].map((t) => (
              <button type="button" key={t} className={tier === t ? 'on' : ''} onClick={() => setTier(t)}>{t}</button>
            ))}
          </div>
        </ActionDialog>
      )}
      {dlg === 'adjust' && ws && (
        <ActionDialog title="Adjust credits" dual={big}
          note={<>Positive adds an <b>adjust</b> grant valid 12 months; negative deducts available credits. Above 1,000 credits, or past 5,000 in 24 h, a second admin must approve.</>}
          onClose={() => { setDlg(null); setAmount(''); setLabel('') }}
          onSubmit={async (reason) => {
            if (!mc) throw new Error('Enter an amount')
            const m = await apost<Mutation>(`/workspaces/${ws}/credits`, { reason, data: { amount_mc: mc, label } })
            report(m, `Credits ${mc > 0 ? 'added' : 'deducted'}`)
            reload()
            ledger.reload()
            setAmount('')
            setLabel('')
          }}>
          <div className="field">
            <label htmlFor="amt">Credits (use − to deduct)</label>
            <input id="amt" className="input" inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value.replace(/[^\d.-]/g, ''))} autoFocus />
          </div>
          <div className="field">
            <label htmlFor="lbl">Label shown in the user's ledger</label>
            <input id="lbl" className="input" maxLength={60} value={label} onChange={(e) => setLabel(e.target.value)} placeholder="e.g. Outage goodwill" />
          </div>
          {mc !== 0 && <div className="caption">= {mc.toLocaleString('en-IN')} mc</div>}
        </ActionDialog>
      )}
    </div>
  )
}
