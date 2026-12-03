import { useState, type FormEvent } from 'react'
import { Navigate, useLocation, useNavigate } from 'react-router-dom'
import { ApiError, deviceId, post, setTokens, type Tokens } from '../api'
import { useSession } from '../session'

type Sent = { challenge_id: string; expires_in: number; dev_code?: string }

export default function SignIn() {
  const { signedIn } = useSession()
  const nav = useNavigate()
  const from = (useLocation().state as { from?: string } | null)?.from ?? '/'
  const [channel, setChannel] = useState<'email' | 'sms'>('email')
  const [dest, setDest] = useState('')
  const [sent, setSent] = useState<Sent | null>(null)
  const [code, setCode] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)

  if (signedIn) return <Navigate to={from} replace />

  async function send(e: FormEvent) {
    e.preventDefault()
    setErr('')
    setBusy(true)
    try {
      const r = await post<Sent>('/v1/auth/otp/send', { channel, destination: dest })
      setSent(r)
      if (r.dev_code) setCode(r.dev_code)
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : 'Network error. Is the API running?')
    } finally {
      setBusy(false)
    }
  }

  async function verify(e: FormEvent) {
    e.preventDefault()
    setErr('')
    setBusy(true)
    try {
      const t = await post<Tokens>('/v1/auth/otp/verify', { challenge_id: sent!.challenge_id, code, device_id: deviceId() })
      setTokens(t)
      nav(from, { replace: true })
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : 'Network error')
      if (e instanceof ApiError && (e.code === 'auth.otp_locked' || e.message.includes('expired'))) setSent(null)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="auth">
      <div className="card">
        <div className="row">
          <span className="knot" aria-hidden />
          <h1>Tthoron AI</h1>
        </div>
        <p className="muted small" style={{ margin: 0 }}>
          One account, one BDT wallet, many AI models. Start free on Bronze.
        </p>
        {!sent ? (
          <form onSubmit={send} style={{ display: 'grid', gap: 14 }}>
            <div className="seg" role="tablist" aria-label="Sign-in method">
              <button type="button" role="tab" aria-selected={channel === 'email'} className={channel === 'email' ? 'on' : ''} onClick={() => setChannel('email')}>
                Email
              </button>
              <button type="button" role="tab" aria-selected={channel === 'sms'} className={channel === 'sms' ? 'on' : ''} onClick={() => setChannel('sms')}>
                Phone
              </button>
            </div>
            <div className="field">
              <label htmlFor="dest">{channel === 'email' ? 'Email address' : 'Mobile number'}</label>
              <input
                id="dest"
                className="input"
                autoFocus
                required
                type={channel === 'email' ? 'email' : 'tel'}
                placeholder={channel === 'email' ? 'you@example.com' : '01XXXXXXXXX'}
                value={dest}
                onChange={(e) => setDest(e.target.value)}
                autoComplete={channel === 'email' ? 'email' : 'tel'}
              />
            </div>
            {err && <div className="error" role="alert">{err}</div>}
            <button className="btn primary block" disabled={busy || !dest}>
              {busy ? 'Sending…' : 'Send code'}
            </button>
          </form>
        ) : (
          <form onSubmit={verify} style={{ display: 'grid', gap: 14 }}>
            <div className="field">
              <label htmlFor="code">Enter the 6-digit code sent to {dest}</label>
              <input
                id="code"
                className="input otp"
                autoFocus
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={6}
                value={code}
                onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))}
              />
            </div>
            {sent.dev_code && <div className="banner">Local dev: no SMS/email gateway, so the code is filled in for you.</div>}
            {err && <div className="error" role="alert">{err}</div>}
            <button className="btn primary block" disabled={busy || code.length !== 6}>
              {busy ? 'Verifying…' : 'Continue'}
            </button>
            <button type="button" className="btn ghost" onClick={() => { setSent(null); setCode(''); setErr('') }}>
              Use a different {channel === 'email' ? 'email' : 'number'}
            </button>
          </form>
        )}
      </div>
    </div>
  )
}
