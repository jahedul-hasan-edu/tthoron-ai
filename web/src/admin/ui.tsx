import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { ApiError } from '../api'
import { aapi, type Me, type Mutation, type Page } from './api'

// ── Session context ──
export const AdminCtx = createContext<{ me: Me; can: (p: string) => boolean; signOut: () => void } | null>(null)
export function useAdmin() {
  const v = useContext(AdminCtx)
  if (!v) throw new Error('AdminCtx missing')
  return v
}

// ── Toasts ──
type Toast = { id: number; text: string; kind: 'ok' | 'pending' | 'err' }
const ToastCtx = createContext<(text: string, kind?: Toast['kind']) => void>(() => {})
export const useToast = () => useContext(ToastCtx)
export function ToastHost({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([])
  const push = useCallback((text: string, kind: Toast['kind'] = 'ok') => {
    const id = Date.now() + Math.random()
    setToasts((t) => [...t, { id, text, kind }])
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), 5000)
  }, [])
  return (
    <ToastCtx.Provider value={push}>
      {children}
      <div className="toasts" role="status" aria-live="polite">
        {toasts.map((t) => (
          <div key={t.id} className={'toast ' + t.kind}>
            {t.text}
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  )
}

export const errText = (e: unknown) => (e instanceof ApiError || e instanceof Error ? e.message : 'Something went wrong')

/** Reports a mutation result: "Done" or "Sent for approval". */
export function useReport() {
  const toast = useToast()
  return (m: Mutation, done = 'Done') => {
    if (m.status === 'pending_approval') toast('Sent for approval. A second admin must approve it.', 'pending')
    else if (m.status === 'failed') toast('Failed: ' + (m.error ?? 'unknown error'), 'err')
    else toast(done, 'ok')
  }
}

// ── Data hooks ──
export function useLoad<T>(path: string | null) {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState('')
  const [n, setN] = useState(0)
  useEffect(() => {
    if (!path) return
    let live = true
    setError('')
    aapi<T>(path)
      .then((d) => live && setData(d))
      .catch((e) => live && setError(errText(e)))
    return () => {
      live = false
    }
  }, [path, n])
  return { data, error, reload: () => setN((x) => x + 1) }
}

export function useList<T>(path: string | null) {
  const [items, setItems] = useState<T[]>([])
  const [cursor, setCursor] = useState<string | undefined>()
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [n, setN] = useState(0)
  const sep = path?.includes('?') ? '&' : '?'
  useEffect(() => {
    if (!path) return
    let live = true
    setLoading(true)
    setError('')
    aapi<Page<T>>(path)
      .then((p) => {
        if (!live) return
        setItems(p.items)
        setCursor(p.next_cursor || undefined)
      })
      .catch((e) => live && setError(errText(e)))
      .finally(() => live && setLoading(false))
    return () => {
      live = false
    }
  }, [path, n])
  const more = async () => {
    if (!cursor || !path) return
    setLoading(true)
    try {
      const p = await aapi<Page<T>>(path + sep + 'cursor=' + encodeURIComponent(cursor))
      setItems((xs) => [...xs, ...p.items])
      setCursor(p.next_cursor || undefined)
    } catch (e) {
      setError(errText(e))
    } finally {
      setLoading(false)
    }
  }
  return { items, error, loading, more: cursor ? more : undefined, reload: () => setN((x) => x + 1) }
}

// ── Table ──
export type Col<T> = { label: string; cell: (r: T) => ReactNode; align?: 'right'; className?: string }
export function Table<T>({ rows, cols, onRow, empty = 'Nothing here yet.', rowKey }: {
  rows: T[]
  cols: Col<T>[]
  onRow?: (r: T) => void
  empty?: string
  rowKey: (r: T) => string
}) {
  return (
    <div className="tbl-wrap">
      <table className="tbl">
        <thead>
          <tr>
            {cols.map((c) => (
              <th key={c.label} style={{ textAlign: c.align ?? 'left' }}>
                {c.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr
              key={rowKey(r)}
              className={onRow ? 'click' : undefined}
              onClick={onRow ? () => onRow(r) : undefined}
              tabIndex={onRow ? 0 : undefined}
              onKeyDown={onRow ? (e) => e.key === 'Enter' && onRow(r) : undefined}
            >
              {cols.map((c) => (
                <td key={c.label} style={{ textAlign: c.align ?? 'left' }} className={c.className} data-label={c.label}>
                  {c.cell(r)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {rows.length === 0 && <div className="caption pad">{empty}</div>}
    </div>
  )
}

export function More({ more, loading }: { more?: () => void; loading: boolean }) {
  if (!more) return null
  return (
    <button className="btn" onClick={more} disabled={loading}>
      {loading ? 'Loading…' : 'Load more'}
    </button>
  )
}

// ── Dialog with mandatory reason ──
export function ActionDialog({ title, note, confirm = 'Confirm', danger, dual, wide, children, onSubmit, onClose }: {
  title: string
  wide?: boolean
  note?: ReactNode
  confirm?: string
  danger?: boolean
  dual?: boolean
  children?: ReactNode
  onSubmit: (reason: string) => Promise<void>
  onClose: () => void
}) {
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const ref = useRef<HTMLTextAreaElement>(null)
  useEffect(() => {
    const k = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [onClose])
  const go = async (e: React.FormEvent) => {
    e.preventDefault()
    if (reason.trim().length < 3) {
      setError('Give a reason (it goes in the audit log).')
      ref.current?.focus()
      return
    }
    setBusy(true)
    setError('')
    try {
      await onSubmit(reason.trim())
      onClose()
    } catch (err) {
      setError(errText(err))
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="scrim" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <form className={'dialog card' + (wide ? ' wide' : '')} role="dialog" aria-modal="true" aria-label={title} onSubmit={go}>
        <h3>{title}</h3>
        {note && <div className="small muted">{note}</div>}
        {children}
        <div className="field">
          <label htmlFor="reason">Reason (required, audited)</label>
          <textarea id="reason" ref={ref} className="input" rows={2} value={reason} onChange={(e) => setReason(e.target.value)} autoFocus={!children} />
        </div>
        {dual && <div className="banner small">Needs a second admin's approval before it takes effect.</div>}
        {error && <div className="error">{error}</div>}
        <div className="row">
          <span className="spacer" />
          <button type="button" className="btn" onClick={onClose}>
            Cancel
          </button>
          <button className={'btn ' + (danger ? 'danger-solid' : 'brand')} disabled={busy}>
            {busy ? 'Working…' : dual ? 'Request approval' : confirm}
          </button>
        </div>
      </form>
    </div>
  )
}

export function Stat({ label, value, hint, tone }: { label: string; value: ReactNode; hint?: ReactNode; tone?: 'warn' }) {
  return (
    <div className={'stat card' + (tone ? ' ' + tone : '')}>
      <div className="caption">{label}</div>
      <div className="stat-v">{value}</div>
      {hint && <div className="caption">{hint}</div>}
    </div>
  )
}

export function Status({ s }: { s: string }) {
  const tone =
    ['active', 'succeeded', 'executed', 'complete', 'approved'].includes(s) ? 'ok'
    : ['pending', 'pending_approval', 'created', 'degraded', 'past_due', 'running', 'review'].includes(s) ? 'warn'
    : ['failed', 'disabled', 'suspended', 'rejected', 'cancelled', 'refunded', 'expired', 'interrupted'].includes(s) ? 'bad'
    : ''
  return <span className={'pill ' + tone}>{s.replace(/_/g, ' ')}</span>
}

export function Tabs<T extends string>({ value, onChange, tabs }: { value: T; onChange: (t: T) => void; tabs: [T, string][] }) {
  return (
    <div className="tabs" role="tablist">
      {tabs.map(([k, l]) => (
        <button key={k} role="tab" aria-selected={value === k} className={value === k ? 'on' : ''} onClick={() => onChange(k)}>
          {l}
        </button>
      ))}
    </div>
  )
}

export function Json({ v }: { v: unknown }) {
  return <pre className="json">{JSON.stringify(v, null, 2)}</pre>
}
