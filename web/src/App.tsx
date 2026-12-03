import { lazy, Suspense, useCallback, useEffect, useState } from 'react'
import { Link, Navigate, NavLink, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import { api, credits, post, setTokens, type Conversation } from './api'
import { SessionProvider, planName, useSession } from './session'
import SignIn from './pages/SignIn'
import Chat from './pages/Chat'
import Wallet from './pages/Wallet'
import Plans from './pages/Plans'
import Usage from './pages/Usage'
import Settings from './pages/Settings'

// The admin console is its own lazily loaded chunk: users never download it.
const AdminApp = lazy(() => import('./admin/AdminApp'))

export default function App() {
  return (
    <SessionProvider>
      <Routes>
        <Route path="/signin" element={<SignIn />} />
        <Route
          path="/admin/*"
          element={
            <Suspense fallback={<div className="auth caption">Loading console…</div>}>
              <AdminApp />
            </Suspense>
          }
        />
        <Route path="/*" element={<Protected />} />
      </Routes>
    </SessionProvider>
  )
}

function Protected() {
  const { signedIn } = useSession()
  const loc = useLocation()
  if (!signedIn) return <Navigate to="/signin" replace state={{ from: loc.pathname + loc.search }} />
  return <Shell />
}

function Shell() {
  const { me, wallet } = useSession()
  const [convos, setConvos] = useState<Conversation[]>([])
  const [open, setOpen] = useState(false)
  const loc = useLocation()
  const nav = useNavigate()

  const loadConvos = useCallback(() => {
    api<{ items: Conversation[] }>('/v1/conversations').then((r) => setConvos(r.items)).catch(() => {})
  }, [])
  useEffect(loadConvos, [loadConvos])
  useEffect(() => setOpen(false), [loc.pathname])

  const plan = me?.entitlements.plan_id
  const dailyMax = me?.entitlements.daily_allowance_mc ?? 0
  const avail = wallet?.available_mc ?? 0
  const fill = dailyMax > 0 ? Math.min(1, avail / dailyMax) : avail > 0 ? 1 : 0

  return (
    <div className="shell">
      <aside className={'side' + (open ? ' open' : '')} aria-label="Navigation">
        <Link to="/" className="brandmark">
          <span className="knot" aria-hidden /> Tthoron AI
        </Link>
        <button className="btn brand block" onClick={() => nav('/')}>
          + New chat
        </button>
        <nav className="nav">
          <NavLink to="/wallet">Wallet</NavLink>
          <NavLink to="/plans">Plans</NavLink>
          <NavLink to="/usage">Usage</NavLink>
          <NavLink to="/settings">Settings</NavLink>
        </nav>
        <div className="caption" style={{ padding: '0 10px' }}>
          Recent
        </div>
        <div className="convos">
          {convos.map((c) => (
            <NavLink key={c.id} to={`/c/${c.id}`} className={({ isActive }) => 'convo' + (isActive ? ' active' : '')}>
              <span>{c.title || 'New chat'}</span>
            </NavLink>
          ))}
          {convos.length === 0 && <div className="caption" style={{ padding: '0 10px' }}>No chats yet.</div>}
        </div>
        <div className="side-foot">
          <Link to="/wallet" style={{ textDecoration: 'none', color: 'inherit', display: 'grid', gap: 6, padding: '0 8px' }}>
            <div className="row small">
              <span className="chip">{planName(plan) || '…'}</span>
              <span className="spacer" />
              <b>{credits(avail)}</b>&nbsp;credits
            </div>
            <div className="meter" aria-hidden>
              <i style={{ width: `${fill * 100}%` }} />
            </div>
          </Link>
        </div>
      </aside>
      <main className="main">
        <div className="topbar">
          <button className="btn ghost" onClick={() => setOpen(true)} aria-label="Open menu">
            ☰
          </button>
          <b>Tthoron AI</b>
        </div>
        <Routes>
          <Route path="/" element={<Chat onChanged={loadConvos} />} />
          <Route path="/c/:id" element={<Chat onChanged={loadConvos} />} />
          <Route path="/wallet" element={<Wallet />} />
          <Route path="/plans" element={<Plans />} />
          <Route path="/usage" element={<Usage />} />
          <Route path="/settings" element={<Settings />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </main>
    </div>
  )
}

export async function signOut() {
  try {
    await post('/v1/auth/logout')
  } finally {
    setTokens(null)
  }
}
