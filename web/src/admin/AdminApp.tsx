import { useEffect, useMemo, useState } from 'react'
import { Link, Navigate, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import QRCode from 'qrcode'
import {
  Alert, App as AntApp, Avatar, Badge, Button, Card, ConfigProvider, Drawer, Dropdown, Flex, Form, Grid, Input, Layout, Menu, Result,
  Spin, Steps, Tag, Typography, theme,
} from 'antd'
import {
  AppstoreOutlined, AuditOutlined, BarChartOutlined, CheckSquareOutlined, CreditCardOutlined, DashboardOutlined, DollarOutlined,
  LogoutOutlined, MenuOutlined, SafetyOutlined, SettingOutlined, SyncOutlined, TeamOutlined, UserOutlined,
} from '@ant-design/icons'
import { aapi, adminToken, apost, onAdminAuth, setAdminToken, type Me, type Page } from './api'
import { AdminCtx, errText } from './ui'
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

const NAV: { to: string; label: string; perm: string; icon: React.ReactNode }[] = [
  { to: '/admin', label: 'Overview', perm: 'overview:read', icon: <DashboardOutlined /> },
  { to: '/admin/users', label: 'Users', perm: 'users:read', icon: <UserOutlined /> },
  { to: '/admin/payments', label: 'Payments', perm: 'payments:read', icon: <CreditCardOutlined /> },
  { to: '/admin/subscriptions', label: 'Subscriptions', perm: 'payments:read', icon: <SyncOutlined /> },
  { to: '/admin/catalog', label: 'Catalog', perm: 'catalog:read', icon: <AppstoreOutlined /> },
  { to: '/admin/finance', label: 'Finance', perm: 'finance:read', icon: <DollarOutlined /> },
  { to: '/admin/usage', label: 'Usage', perm: 'usage:read', icon: <BarChartOutlined /> },
  { to: '/admin/settings', label: 'Flags & settings', perm: 'overview:read', icon: <SettingOutlined /> },
  { to: '/admin/approvals', label: 'Approvals', perm: 'approvals:read', icon: <CheckSquareOutlined /> },
  { to: '/admin/audit', label: 'Audit log', perm: 'audit:read', icon: <AuditOutlined /> },
  { to: '/admin/admins', label: 'Admins', perm: 'admins:manage', icon: <TeamOutlined /> },
]

const BRAND = '#2b3a67'

function useDark() {
  const mq = typeof window !== 'undefined' ? window.matchMedia('(prefers-color-scheme: dark)') : null
  const [dark, setDark] = useState(!!mq?.matches)
  useEffect(() => {
    if (!mq) return
    const f = (e: MediaQueryListEvent) => setDark(e.matches)
    mq.addEventListener('change', f)
    return () => mq.removeEventListener('change', f)
  }, [mq])
  return dark
}

export default function AdminApp() {
  const [tok, setTok] = useState(adminToken())
  const dark = useDark()
  useEffect(() => onAdminAuth(() => setTok(adminToken())), [])
  return (
    <ConfigProvider
      theme={{
        algorithm: dark ? theme.darkAlgorithm : theme.defaultAlgorithm,
        token: { colorPrimary: dark ? '#7f93e0' : BRAND, borderRadius: 8, fontFamily: "'Hind Siliguri', system-ui, sans-serif" },
        components: {
          Layout: { siderBg: dark ? '#141a30' : BRAND, headerBg: dark ? '#151922' : '#fffdf9', bodyBg: dark ? '#0e1117' : '#f7f5f0', headerPadding: '0 20px' },
          Menu: { darkItemBg: 'transparent', darkSubMenuItemBg: 'transparent', darkItemSelectedBg: 'rgba(255,255,255,.16)' },
          Table: { headerBg: dark ? '#1b2030' : '#f4f2ec' },
        },
      }}>
      <AntApp>{tok ? <Console /> : <AdminSignIn />}</AntApp>
    </ConfigProvider>
  )
}

function SideNav({ nav, pending, onGo }: { nav: typeof NAV; pending: number; onGo?: () => void }) {
  const loc = useLocation()
  const go = useNavigate()
  const sel = [...nav].reverse().find((n) => (n.to === '/admin' ? loc.pathname === '/admin' || loc.pathname === '/admin/' : loc.pathname.startsWith(n.to)))?.to
  return (
    <Menu theme="dark" mode="inline" selectedKeys={sel ? [sel] : []} style={{ borderInlineEnd: 0 }}
      onClick={(e) => { go(e.key); onGo?.() }}
      items={nav.map((n) => ({
        key: n.to, icon: n.icon,
        label: n.to === '/admin/approvals' && pending > 0
          ? <Flex justify="space-between" align="center">{n.label}<Badge count={pending} color="#f2a93b" style={{ color: '#1a1300' }} /></Flex>
          : n.label,
      }))} />
  )
}

function Brand({ env }: { env: string }) {
  const dev = env === 'local' || env === 'dev'
  return (
    <Flex vertical gap={6} style={{ padding: '18px 20px 14px' }}>
      <Link to="/admin" style={{ color: '#fff', textDecoration: 'none', display: 'flex', alignItems: 'center', gap: 8 }}>
        <span className="knot" aria-hidden />
        <b style={{ fontFamily: 'var(--font-display)', fontSize: 18 }}>Tthoron</b>
        <Tag color="#f2a93b" style={{ color: '#1a1300', marginInlineEnd: 0 }}>Admin</Tag>
      </Link>
      <Tag color={dev ? 'default' : 'red'} style={{ alignSelf: 'flex-start', textTransform: 'uppercase', fontSize: 11 }} variant="filled">
        {dev ? 'Development' : env}
      </Tag>
    </Flex>
  )
}

function Console() {
  const [me, setMe] = useState<Me | null>(null)
  const [error, setError] = useState('')
  const [drawer, setDrawer] = useState(false)
  const [pending, setPending] = useState(0)
  const loc = useLocation()
  const screens = Grid.useBreakpoint()
  const { token } = theme.useToken()
  useEffect(() => {
    aapi<Me>('/me').then(setMe).catch((e) => setError(errText(e)))
  }, [])
  useEffect(() => {
    if (!me?.permissions.includes('approvals:read')) return
    const f = encodeURIComponent(JSON.stringify([{ field: 'status', op: 'eq', value: 'pending' }]))
    const load = () => aapi<Page<unknown>>(`/approvals?limit=1&filters=${f}`).then((r) => setPending(r.total ?? 0)).catch(() => {})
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
  if (error) return <Result status="error" title="Couldn't open the console" subTitle={error} extra={<Button onClick={() => setAdminToken(null)}>Sign in again</Button>} />
  if (!me || !ctx) return <Flex justify="center" align="center" style={{ height: '100vh' }}><Spin description="Loading console…" size="large"><div style={{ width: 120 }} /></Spin></Flex>
  const nav = NAV.filter((n) => ctx.can(n.perm))
  const wide = screens.lg !== false
  const userMenu = (
    <Dropdown trigger={['click']} menu={{
      items: [
        { key: 'who', label: <div><b>{me.email}</b><div style={{ fontSize: 12, opacity: .7 }}>{me.roles.join(' · ')}</div></div>, disabled: true },
        { type: 'divider' },
        { key: 'app', icon: <SafetyOutlined />, label: <Link to="/">Open the user app</Link> },
        { key: 'out', icon: <LogoutOutlined />, label: 'Sign out', danger: true, onClick: ctx.signOut },
      ],
    }}>
      <Button type="text" style={{ height: 40 }}>
        <Avatar size="small" style={{ background: BRAND }}>{me.email[0]?.toUpperCase()}</Avatar>
        {wide && <span style={{ marginInlineStart: 6 }}>{me.email}</span>}
      </Button>
    </Dropdown>
  )
  return (
    <AdminCtx.Provider value={ctx}>
      <Layout style={{ minHeight: '100vh' }} className="admin-console">
        {wide && (
          <Layout.Sider width={236} style={{ position: 'sticky', top: 0, height: '100vh', overflow: 'auto' }}>
            <Brand env={me.env} />
            <SideNav nav={nav} pending={pending} />
          </Layout.Sider>
        )}
        <Drawer open={!wide && drawer} onClose={() => setDrawer(false)} placement="left" size={260} closable={false}
          styles={{ body: { padding: 0, background: token.Layout?.siderBg ?? BRAND } }}>
          <Brand env={me.env} />
          <SideNav nav={nav} pending={pending} onGo={() => setDrawer(false)} />
        </Drawer>
        <Layout>
          <Layout.Header style={{ display: 'flex', alignItems: 'center', gap: 12, borderBottom: `1px solid ${token.colorBorderSecondary}`, position: 'sticky', top: 0, zIndex: 10 }}>
            {!wide && <Button type="text" icon={<MenuOutlined />} onClick={() => setDrawer(true)} aria-label="Open menu" />}
            <Typography.Text strong>{nav.find((n) => (n.to === '/admin' ? loc.pathname === '/admin' : loc.pathname.startsWith(n.to)))?.label ?? 'Tthoron Admin'}</Typography.Text>
            <span style={{ flex: 1 }} />
            {userMenu}
          </Layout.Header>
          <Layout.Content style={{ padding: wide ? 24 : 12, maxWidth: 1440, width: '100%', margin: '0 auto' }}>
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
          </Layout.Content>
        </Layout>
      </Layout>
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
  const submit = () => {
    if (step.k === 'email')
      run(async () => {
        const r = await apost<{ challenge_id: string; dev_code?: string }>('/auth/otp/send', { email })
        setStep({ k: 'otp', cid: r.challenge_id, dev: r.dev_code })
        setCode('')
      })
    else if (step.k === 'otp')
      run(async () => {
        const r = await apost<{ mfa_token: string; enrolled: boolean; secret?: string; otpauth_uri?: string }>('/auth/otp/verify', { challenge_id: step.cid, code })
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
  const current = step.k === 'email' ? 0 : step.k === 'otp' ? 1 : 2

  return (
    <Flex justify="center" align="center" style={{ minHeight: '100vh', padding: 16 }} className="admin-auth">
      <Card style={{ width: 420, maxWidth: '100%' }}
        title={<Flex align="center" gap={8}><span className="knot" aria-hidden /><span style={{ fontFamily: 'var(--font-display)' }}>Tthoron Admin</span><span style={{ flex: 1 }} /><Tag>Staff only</Tag></Flex>}>
        <Steps size="small" current={current} items={[{ title: 'Email' }, { title: 'Code' }, { title: 'Authenticator' }]} style={{ marginBottom: 20 }} />
        <Form layout="vertical" onFinish={submit} requiredMark={false}>
          {step.k === 'email' && (
            <>
              <Typography.Paragraph type="secondary">Sign in with your admin email. You'll confirm with an emailed code, then your authenticator app.</Typography.Paragraph>
              <Form.Item label="Admin email" required>
                <Input type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} autoFocus size="large" />
              </Form.Item>
            </>
          )}
          {step.k === 'otp' && (
            <>
              <Typography.Paragraph type="secondary">If {email} is an admin account, a 6-digit code is on its way.</Typography.Paragraph>
              {step.dev && <Alert type="info" showIcon style={{ marginBottom: 16 }} title={<>Development: your code is <b style={{ fontFamily: 'var(--font-mono)' }}>{step.dev}</b></>} />}
              <Form.Item label="Email code">
                <Input.OTP length={6} value={code} onChange={setCode} autoFocus size="large" formatter={(s) => s.replace(/\D/g, '')} />
              </Form.Item>
            </>
          )}
          {step.k === 'totp' && (
            <>
              {step.qr ? (
                <>
                  <Typography.Paragraph><b>Set up your authenticator.</b> Scan this with Google Authenticator, 1Password or similar. It's required for every admin sign-in.</Typography.Paragraph>
                  <Flex justify="center" style={{ marginBottom: 12 }}><img src={step.qr} alt="Authenticator QR code" width={200} height={200} /></Flex>
                  <Typography.Paragraph type="secondary" style={{ fontSize: 12 }}>
                    Can't scan? Enter this key: <Typography.Text copyable code>{step.secret}</Typography.Text>
                  </Typography.Paragraph>
                </>
              ) : (
                <Typography.Paragraph type="secondary">Open your authenticator app and enter the current code for Tthoron Admin.</Typography.Paragraph>
              )}
              <Form.Item label="Authenticator code">
                <Input.OTP length={6} value={code} onChange={setCode} autoFocus size="large" formatter={(s) => s.replace(/\D/g, '')} />
              </Form.Item>
            </>
          )}
          {error && <Alert type="error" showIcon title={error} style={{ marginBottom: 16 }} />}
          <Button type="primary" htmlType="submit" block size="large" loading={busy} disabled={step.k === 'email' ? !email : code.length !== 6}>
            {step.k === 'email' ? 'Send code' : step.k === 'otp' ? 'Continue' : step.qr ? 'Verify and finish setup' : 'Sign in'}
          </Button>
          {step.k !== 'email' && (
            <Button type="link" block onClick={() => { setStep({ k: 'email' }); setCode(''); setError('') }}>Start over</Button>
          )}
          <Flex justify="center" style={{ marginTop: 8 }}><Link to="/">Back to Tthoron AI</Link></Flex>
        </Form>
      </Card>
    </Flex>
  )
}
