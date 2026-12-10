import { useEffect, useState, type FormEvent } from 'react'
import { Navigate, useLocation, useNavigate } from 'react-router-dom'
import { ApiError, api, deviceId, post, setTokens, type Tokens } from '../api'
import { useSession } from '../session'

type Channel = 'email' | 'sms' | 'whatsapp'
type Sent = { challenge_id: string; expires_in: number; dev_code?: string }

const LABEL: Record<Channel, string> = { email: 'Email', sms: 'SMS', whatsapp: 'WhatsApp' }
const isPhone = (c: Channel) => c !== 'email'

export default function SignIn() {
  const { signedIn } = useSession()
  const nav = useNavigate()
  const from = (useLocation().state as { from?: string } | null)?.from ?? '/'
  const [channels, setChannels] = useState<Channel[]>(['email'])
  const [channel, setChannel] = useState<Channel>('email')
  const [email, setEmail] = useState('')
  const [phone, setPhone] = useState('')
  const [sent, setSent] = useState<Sent | null>(null)
  const [code, setCode] = useState('')
  const [err, setErr] = useState('')
  const [alts, setAlts] = useState<Channel[]>([])
  const [busy, setBusy] = useState(false)

  // Only offer the channels the server can deliver right now; email stays as the fallback if this fails.
  useEffect(() => {
    api<{ channels: Channel[] }>('/v1/auth/otp/channels')
      .then((r) => {
        const list = r.channels.filter((c): c is Channel => c in LABEL)
        if (list.length) {
          setChannels(list)
          setChannel((c) => (list.includes(c) ? c : list[0]))
        }
      })
      .catch(() => {})
  }, [])

  if (signedIn) return <Navigate to={from} replace />

  const dest = isPhone(channel) ? phone : email
  const shownDest = isPhone(channel) ? `+880 ${phone.replace(/^0/, '')}` : email

  function pick(c: Channel) {
    setChannel(c)
    setErr('')
    setAlts([])
  }

  async function send(e?: FormEvent) {
    e?.preventDefault()
    setErr('')
    setAlts([])
    setBusy(true)
    try {
      const r = await post<Sent>('/v1/auth/otp/send', { channel, destination: dest })
      setSent(r)
      setCode(r.dev_code ?? '')
    } catch (e) {
      if (e instanceof ApiError) {
        setErr(e.message)
        const a = (e.data.alternatives as Channel[] | undefined)?.filter((c) => channels.includes(c)) ?? []
        setAlts(a)
      } else setErr('Network error. Is the API running?')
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

  const sentVia = channel === 'email' ? '' : ` by ${LABEL[channel]}`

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
            {channels.length > 1 && (
              <div className="seg" role="tablist" aria-label="Get your code by" style={{ gridTemplateColumns: `repeat(${channels.length}, 1fr)` }}>
                {channels.map((c) => (
                  <button key={c} type="button" role="tab" aria-selected={channel === c} className={channel === c ? 'on' : ''} onClick={() => pick(c)}>
                    {LABEL[c]}
                  </button>
                ))}
              </div>
            )}
            {isPhone(channel) ? (
              <div className="field">
                <label htmlFor="dest">Mobile number</label>
                <input
                  id="dest"
                  className="input"
                  autoFocus
                  required
                  type="tel"
                  inputMode="numeric"
                  placeholder="01XXXXXXXXX"
                  value={phone}
                  onChange={(e) => setPhone(e.target.value.replace(/[^\d+]/g, '').slice(0, 14))}
                  autoComplete="tel"
                />
              </div>
            ) : (
              <div className="field">
                <label htmlFor="dest">Email address</label>
                <input
                  id="dest"
                  className="input"
                  autoFocus
                  required
                  type="email"
                  placeholder="you@example.com"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  autoComplete="email"
                />
              </div>
            )}
            {err && (
              <div className="error" role="alert">
                {err}
                {alts.length > 0 && (
                  <div className="row" style={{ gap: 8, marginTop: 8, flexWrap: 'wrap' }}>
                    {alts.map((c) => (
                      <button key={c} type="button" className="btn ghost" onClick={() => pick(c)}>
                        Use {LABEL[c]}
                      </button>
                    ))}
                  </div>
                )}
              </div>
            )}
            <button className="btn primary block" disabled={busy || !dest}>
              {busy ? 'Sending…' : channel === 'email' ? 'Send code' : `Send code by ${LABEL[channel]}`}
            </button>
          </form>
        ) : (
          <form onSubmit={verify} style={{ display: 'grid', gap: 14 }}>
            <div className="field">
              <label htmlFor="code">
                Enter the 6-digit code sent{sentVia} to {shownDest}
              </label>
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
            {sent.dev_code && <div className="banner">Local dev: the code is filled in for you.</div>}
            {err && <div className="error" role="alert">{err}</div>}
            <button className="btn primary block" disabled={busy || code.length !== 6}>
              {busy ? 'Verifying…' : 'Continue'}
            </button>
            <button type="button" className="btn ghost" onClick={() => { setSent(null); setCode(''); setErr('') }}>
              {isPhone(channel) ? 'Use a different number or method' : 'Use a different email or method'}
            </button>
          </form>
        )}
      </div>
    </div>
  )
}
