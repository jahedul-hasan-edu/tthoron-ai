import { useEffect, useMemo, useState } from 'react'
import { Link, Navigate, NavLink, Route, Routes, useLocation } from 'react-router-dom'
import QRCode from 'qrcode'
import { aapi, adminToken, apost, onAdminAuth, setAdminToken, type Me } from './api'
import { AdminCtx, ToastHost, errText } from './ui'
import Overview from './pages/Overview'
import Users, { UserDetail } from './pages/Users'
import { Payments, Subscriptions } from './pages/Billing'
import Catalog from './pages/Catalog'
import { Finance, UsagePage } from './pages/Finance'
import Settings from './pages/Settings'
import Approvals from './pages/Approvals'
import Audit from './pages/Audit'
import Admins from './pages/Admins'
import './admin.css'

const NAV: { to: string; label: string; perm: string }[] = [
  { to: '/admin', label: 'Overview', perm: 'overview:read' },
  { to: '/admin/users', label: 'Users', perm: 'users:read' },
  { to: '/admin/payments', label: 'Payments', perm: 'payments:read' },
  { to: '/admin/subscriptions', label: 'Subscriptions', perm: 'payments:read' },
  { to: '/admin/catalog', label: 'Catalog', perm: 'catalog:read' },
  { to: '/admin/finance', label: 'Finance', perm: 'finance:read' },
  { to: '/admin/usage', label: 'Usage', perm: 'usage:read' },
  { to: '/admin/settings', label: 'Flags & settings', perm: 'overview:read' },
  { to: '/admin/approvals', label: 'Approvals', perm: 'approvals:read' },
  { to: '/admin/audit', label: 'Audit log', perm: 'audit:read' },
  { to: '/admin/admins', label: 'Admins', perm: 'admins:manage' },
]

export default function AdminApp() {
  const [tok, setTok] = useState(adminToken())
  useEffect(() => onAdminAuth(() => setTok(adminToken())), [])
  return <ToastHost>{tok ? <Console /> : <AdminSignIn />}</ToastHost>
}

function Console() {
  const [me, setMe] = useState<Me | null>(null)
  const [error, setError] = useState('')
  const [open, setOpen] = useState(false)
  const [pending, setPending] = useState(0)
  const loc = useLocation()
  useEffect(() => {
    aapi<Me>('/me').then(setMe).catch((e) => setError(errText(e)))
  }, [])
  useEffect(() => setOpen(false), [loc.pathname])
  useEffect(() => {
    if (!me?.permissions.includes('approvals:read')) return
    const load = () => aapi<{ items: unknown[] }>('/approvals?status=pending&limit=200').then((r) => setPending(r.items.length)).catch(() => {})
    load()
    const t = setInterval(load, 30000)
    return () => clearInterval(t)
  }, [me, loc.pathname])
  const ctx = useMemo(
    () =>
      me && {
        me,
        can: (p: string) => me.permissions.includes(p),
        signOut: () => {
          apost('/auth/logout').catch(() => {}).finally(() => setAdminToken(null))
        },
      },
    [me],
  )
  if (error) return <div className="auth"><div className="card error">{error}</div></div>
  if (!me || !ctx) return <div className="auth caption">Loading console…</div>
  const nav = NAV.filter((n) => ctx.can(n.perm))
  return (
    <AdminCtx.Provider value={ctx}>
      <div className="shell admin">
        <aside className={'side aside-admin' + (open ? ' open' : '')} aria-label="Admin navigation">
          <Link to="/admin" className="brandmark">
            <span className="knot" aria-hidden /> Tthoron <span className="chip admin-badge">Admin</span>
          </Link>
          <span className={'env env-' + me.env}>{me.env === 'local' || me.env === 'dev' ? 'Development' : me.env}</span>
          <nav className="nav">
            {nav.map((n) => (
              <NavLink key={n.to} to={n.to} end={n.to === '/admin'}>
                {n.label}
                {n.to === '/admin/approvals' && pending > 0 && <span className="count">{pending}</span>}
              </NavLink>
            ))}
          </nav>
          <span className="spacer" />
          <div className="side-foot small">
            <div style={{ padding: '0 8px', overflowWrap: 'anywhere' }}>{me.email}</div>
            <div className="caption" style={{ padding: '2px 8px 8px', color: 'inherit', opacity: 0.75 }}>
              {me.roles.join(' · ')}
            </div>
            <div className="row">
              <Link to="/" className="btn ghost small">User app</Link>
              <span className="spacer" />
              <button className="btn ghost small" onClick={ctx.signOut}>Sign out</button>
            </div>
          </div>
        </aside>
        {open && <div className="scrim side-scrim" onClick={() => setOpen(false)} />}
        <main className="main">
          <div className="topbar">
            <button className="btn ghost" onClick={() => setOpen(true)} aria-label="Open menu">☰</button>
            <b>Tthoron Admin</b>
          </div>
          <Routes>
            <Route index element={ctx.can('overview:read') ? <Overview /> : <Navigate to={nav[0]?.to ?? '/'} replace />} />
            <Route path="users" element={<Users />} />
            <Route path="users/:id" element={<UserDetail />} />
            <Route path="payments" element={<Payments />} />
            <Route path="subscriptions" element={<Subscriptions />} />
            <Route path="catalog" element={<Catalog />} />
            <Route path="finance" element={<Finance />} />
            <Route path="usage" element={<UsagePage />} />
            <Route path="settings" element={<Settings />} />
            <Route path="approvals" element={<Approvals />} />
            <Route path="audit" element={<Audit />} />
            <Route path="admins" element={<Admins />} />
            <Route path="*" element={<Navigate to="/admin" replace />} />
          </Routes>
        </main>
      </div>
    </AdminCtx.Provider>
  )
}

type Step = { k: 'email' } | { k: 'otp'; cid: string; dev?: string } | { k: 'totp'; mfa: string; secret?: string; qr?: string }

function AdminSignIn() {
  const [step, setStep] = useState<Step>({ k: 'email' })
  const [email, setEmail] = useState('')
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const run = async (fn: () => Promise<void>) => {
    setBusy(true)
    setError('')
    try {
      await fn()
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy(false)
    }
  }
  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    if (step.k === 'email')
      run(async () => {
        const r = await apost<{ challenge_id: string; dev_code?: string }>('/auth/otp/send', { email })
        setStep({ k: 'otp', cid: r.challenge_id, dev: r.dev_code })
        setCode('')
      })
    else if (step.k === 'otp')
      run(async () => {
        const r = await apost<{ mfa_token: string; enrolled: boolean; secret?: string; otpauth_uri?: string }>('/auth/otp/verify', {
          challenge_id: step.cid,
          code,
        })
        const qr = r.otpauth_uri ? await QRCode.toDataURL(r.otpauth_uri, { margin: 1, width: 200 }) : undefined
        setStep({ k: 'totp', mfa: r.mfa_token, secret: r.secret, qr })
        setCode('')
      })
    else
      run(async () => {
        const r = await apost<{ access_token: string }>('/auth/totp/verify', { mfa_token: step.mfa, code })
        setAdminToken(r.access_token)
      })
  }

  return (
    <div className="auth admin-auth">
      <form className="card" onSubmit={submit}>
        <div className="row">
          <span className="knot" aria-hidden />
          <b style={{ fontFamily: 'var(--font-display)', fontSize: 20 }}>Tthoron Admin</b>
          <span className="spacer" />
          <span className="chip">Staff only</span>
        </div>
        {step.k === 'email' && (
          <>
            <p className="small muted" style={{ margin: 0 }}>Sign in with your admin email. You'll confirm with an emailed code, then your authenticator app.</p>
            <div className="field">
              <label htmlFor="ae">Admin email</label>
              <input id="ae" className="input" type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} required autoFocus />
            </div>
          </>
        )}
        {step.k === 'otp' && (
          <>
            <p className="small muted" style={{ margin: 0 }}>If {email} is an admin account, a 6-digit code is on its way.</p>
            {step.dev && <div className="banner small">Development: your code is <b className="mono">{step.dev}</b></div>}
            <div className="field">
              <label htmlFor="ao">Email code</label>
              <input id="ao" className="input otp" inputMode="numeric" maxLength={6} value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))} autoFocus />
            </div>
          </>
        )}
        {step.k === 'totp' && (
          <>
            {step.qr ? (
              <>
                <p className="small" style={{ margin: 0 }}><b>Set up your authenticator.</b> Scan this with Google Authenticator, 1Password or similar. It's required for every admin sign-in.</p>
                <div className="qr">
                  <img src={step.qr} alt="Authenticator QR code" width={200} height={200} />
                </div>
                <details className="small">
                  <summary>Can't scan? Enter this key</summary>
                  <code className="mono secret">{step.secret}</code>
                </details>
              </>
            ) : (
              <p className="small muted" style={{ margin: 0 }}>Open your authenticator app and enter the current code for Tthoron Admin.</p>
            )}
            <div className="field">
              <label htmlFor="at">Authenticator code</label>
              <input id="at" className="input otp" inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))} autoFocus />
            </div>
          </>
        )}
        {error && <div className="error">{error}</div>}
        <button className="btn brand block" disabled={busy || (step.k !== 'email' && code.length !== 6)}>
          {busy ? 'Checking…' : step.k === 'email' ? 'Send code' : step.k === 'otp' ? 'Continue' : step.qr ? 'Verify and finish setup' : 'Sign in'}
        </button>
        {step.k !== 'email' && (
          <button type="button" className="btn ghost" onClick={() => { setStep({ k: 'email' }); setCode(''); setError('') }}>
            Start over
          </button>
        )}
        <Link to="/" className="caption" style={{ textAlign: 'center' }}>Back to Tthoron AI</Link>
      </form>
    </div>
  )
}
