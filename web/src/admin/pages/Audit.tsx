import { useState } from 'react'
import { qs, when } from '../api'
import { Json, More, Status, Table, useAdmin, useList } from '../ui'

type Row = { id: string; created_at: string; actor_type: string; actor_email: string; action: string; target_type: string; target_id: string; ip: string; meta: unknown }

const day = (d: Date) => d.toISOString().slice(0, 10)

export default function Audit() {
  const { me } = useAdmin()
  const [from, setFrom] = useState(day(new Date(Date.now() - 7 * 86400e3)))
  const [to, setTo] = useState(day(new Date()))
  const [action, setAction] = useState('')
  const [target, setTarget] = useState('')
  const [reads, setReads] = useState(false)
  const [open, setOpen] = useState<Row | null>(null)
  const supportOnly = me.roles.every((r) => r === 'support')
  const toEnd = new Date(to + 'T00:00:00Z')
  toEnd.setUTCDate(toEnd.getUTCDate() + 1)
  const list = useList<Row>('/audit' + qs({
    from: from + 'T00:00:00Z', to: toEnd.toISOString().replace(/\.\d+Z$/, 'Z'),
    action, target_id: target, include_reads: reads ? 1 : undefined, limit: 50,
  }))
  return (
    <div className="page wide">
      <header>
        <h1>Audit log</h1>
        <p className="muted small">Append-only record of every admin action{supportOnly ? '. You see your own actions.' : '.'} Ranges are limited to 31 days.</p>
      </header>
      <div className="row wrap">
        <label className="small row">From <input className="input auto" type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></label>
        <label className="small row">To <input className="input auto" type="date" value={to} onChange={(e) => setTo(e.target.value)} /></label>
        <input className="input auto" placeholder="Action prefix, e.g. credits" value={action} onChange={(e) => setAction(e.target.value.trim())} aria-label="Action prefix" />
        <input className="input auto" placeholder="Target ID" value={target} onChange={(e) => setTarget(e.target.value.trim())} aria-label="Target ID" />
        <label className="small row"><input type="checkbox" checked={reads} onChange={(e) => setReads(e.target.checked)} /> Include page views</label>
      </div>
      {list.error && <div className="banner err">{list.error}</div>}
      <Table rows={list.items} rowKey={(r) => r.id} onRow={setOpen} cols={[
        { label: 'When', cell: (r) => <span className="caption nowrap">{when(r.created_at)}</span> },
        { label: 'Actor', cell: (r) => <span className="small">{r.actor_email || r.actor_type}</span> },
        { label: 'Action', cell: (r) => <Status s={r.action} /> },
        { label: 'Target', cell: (r) => <span className="caption mono">{r.target_type} {r.target_id.slice(0, 24)}</span> },
        { label: 'IP', cell: (r) => <span className="caption mono">{r.ip}</span> },
      ]} />
      <More more={list.more} loading={list.loading} />
      {open && (
        <div className="scrim" onMouseDown={(e) => e.target === e.currentTarget && setOpen(null)}>
          <aside className="drawer" role="dialog" aria-modal="true" aria-label="Audit entry">
            <div className="row"><h3>{open.action}</h3><span className="spacer" /><button className="btn ghost" onClick={() => setOpen(null)} aria-label="Close">✕</button></div>
            <dl className="kv">
              <dt>When</dt><dd>{when(open.created_at)}</dd>
              <dt>Actor</dt><dd>{open.actor_email || open.actor_type}</dd>
              <dt>Target</dt><dd className="mono small">{open.target_type} {open.target_id}</dd>
              <dt>IP</dt><dd className="mono small">{open.ip || '—'}</dd>
            </dl>
            <Json v={open.meta} />
          </aside>
        </div>
      )}
    </div>
  )
}
