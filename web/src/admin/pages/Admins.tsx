import { useState } from 'react'
import { apost, when, type Mutation } from '../api'
import { ActionDialog, Status, Table, useAdmin, useLoad, useReport } from '../ui'

type Adm = { id: string; email: string; display_name: string; roles: string[]; status: string; totp_enrolled: boolean; last_login_at: string | null; created_at: string; active_sessions: number }

const roleHelp: Record<string, string> = {
  support: 'Users, sessions, small credit adjustments, payments (read)',
  finance: 'Payments, refunds, subscriptions, finance, approvals',
  trust_safety: 'Suspend users, risk tiers, approvals',
  catalog: 'Models, prices, plans, packs, kill switches, approvals',
  superadmin: 'Everything, including flags, settings and admins',
}

function RolePicker({ value, onChange }: { value: string[]; onChange: (v: string[]) => void }) {
  return (
    <div className="roles">
      {Object.keys(roleHelp).map((r) => (
        <label key={r} className="role">
          <input type="checkbox" checked={value.includes(r)} onChange={(e) => onChange(e.target.checked ? [...value, r] : value.filter((x) => x !== r))} />
          <span><b>{r}</b><span className="caption"> {roleHelp[r]}</span></span>
        </label>
      ))}
    </div>
  )
}

export default function Admins() {
  const { me } = useAdmin()
  const { data, error, reload } = useLoad<{ items: Adm[] }>('/admins')
  const [dlg, setDlg] = useState<{ k: 'new' } | { k: 'roles' | 'disable' | 'enable' | 'reset'; a: Adm } | null>(null)
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const [roles, setRoles] = useState<string[]>([])
  const report = useReport()
  const run = async (path: string, data: object, reason: string, done: string) => {
    report(await apost<Mutation>(path, { reason, data }), done)
    reload()
  }
  return (
    <div className="page wide">
      <header className="row wrap">
        <div>
          <h1>Admins</h1>
          <p className="muted small" style={{ margin: 0 }}>New admins and role changes need a second admin's approval. Everyone signs in with an email code and an authenticator app.</p>
        </div>
        <span className="spacer" />
        <button className="btn brand" onClick={() => { setEmail(''); setName(''); setRoles(['support']); setDlg({ k: 'new' }) }}>Add admin</button>
      </header>
      {error && <div className="banner err">{error}</div>}
      <Table rows={data?.items ?? []} rowKey={(a) => a.id} cols={[
        { label: 'Admin', cell: (a) => <div><b>{a.display_name || a.email}</b>{a.id === me.id && <span className="caption"> (you)</span>}<div className="caption">{a.email}</div></div> },
        { label: 'Roles', cell: (a) => <span className="row wrap">{a.roles.map((r) => <span key={r} className="chip">{r}</span>)}</span> },
        { label: 'Status', cell: (a) => <><Status s={a.status} />{!a.totp_enrolled && <span className="pill warn" style={{ marginLeft: 6 }}>no authenticator</span>}</> },
        { label: 'Last sign-in', cell: (a) => <span className="caption nowrap">{when(a.last_login_at)}{a.active_sessions > 0 && ' · online'}</span> },
        { label: '', align: 'right', cell: (a) => a.id === me.id ? null : (
          <span className="row" style={{ justifyContent: 'flex-end' }}>
            <button className="btn ghost small" onClick={() => { setRoles(a.roles); setDlg({ k: 'roles', a }) }}>Roles</button>
            <button className="btn ghost small" onClick={() => setDlg({ k: 'reset', a })}>Reset 2FA</button>
            {a.status === 'active'
              ? <button className="btn danger small" onClick={() => setDlg({ k: 'disable', a })}>Disable</button>
              : <button className="btn ghost small" onClick={() => setDlg({ k: 'enable', a })}>Enable</button>}
          </span>
        ) },
      ]} />
      {dlg?.k === 'new' && (
        <ActionDialog title="Add an admin" dual onClose={() => setDlg(null)}
          onSubmit={(r) => run('/admins', { email, display_name: name, roles }, r, 'Admin created')}>
          <div className="form2">
            <label className="field"><span className="flabel">Email</span><input className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoFocus /></label>
            <label className="field"><span className="flabel">Name</span><input className="input" value={name} onChange={(e) => setName(e.target.value)} /></label>
          </div>
          <RolePicker value={roles} onChange={setRoles} />
        </ActionDialog>
      )}
      {dlg && dlg.k === 'roles' && (
        <ActionDialog title={'Roles for ' + dlg.a.email} dual onClose={() => setDlg(null)}
          onSubmit={(r) => run(`/admins/${dlg.a.id}/roles`, { roles }, r, 'Roles updated')}>
          <RolePicker value={roles} onChange={setRoles} />
        </ActionDialog>
      )}
      {dlg && dlg.k === 'disable' && (
        <ActionDialog title={'Disable ' + dlg.a.email} danger confirm="Disable" note="Ends their sessions now. They can't sign in until re-enabled."
          onClose={() => setDlg(null)} onSubmit={(r) => run(`/admins/${dlg.a.id}/disable`, {}, r, 'Admin disabled')} />
      )}
      {dlg && dlg.k === 'enable' && (
        <ActionDialog title={'Enable ' + dlg.a.email} confirm="Enable" onClose={() => setDlg(null)}
          onSubmit={(r) => run(`/admins/${dlg.a.id}/enable`, {}, r, 'Admin enabled')} />
      )}
      {dlg && dlg.k === 'reset' && (
        <ActionDialog title={'Reset authenticator for ' + dlg.a.email} confirm="Reset" note="Ends their sessions. Their next sign-in sets up a new authenticator."
          onClose={() => setDlg(null)} onSubmit={(r) => run(`/admins/${dlg.a.id}/reset-totp`, {}, r, 'Authenticator reset')} />
      )}
    </div>
  )
}
