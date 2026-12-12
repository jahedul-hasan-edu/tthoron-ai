import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { App, Button, Card, Descriptions, Drawer, Flex, Form, Input, Result, Statistic, Tag, Typography, type FormInstance } from 'antd'
import { EditOutlined, ExclamationCircleOutlined, EyeOutlined, SafetyCertificateOutlined } from '@ant-design/icons'
import { ApiError } from '../api'
import { aapi, type Me, type Mutation } from './api'

// ── Session context ──
export const AdminCtx = createContext<{ me: Me; can: (p: string) => boolean; signOut: () => void } | null>(null)
export function useAdmin() {
  const v = useContext(AdminCtx)
  if (!v) throw new Error('AdminCtx missing')
  return v
}

export const errText = (e: unknown) => (e instanceof ApiError || e instanceof Error ? e.message : 'Something went wrong')

/** Reports a mutation result: "Done" or "Sent for approval". */
export function useReport() {
  const { message } = App.useApp()
  return useCallback((m: Mutation, done = 'Done') => {
    if (m.status === 'pending_approval') message.warning('Sent for approval. A second admin must approve it.', 5)
    else if (m.status === 'failed') message.error('Failed: ' + (m.error ?? 'unknown error'), 6)
    else message.success(done)
  }, [message])
}

/** A counter to pass to <DataTable reload>; bump() refetches the current page. */
export function useReload(): [number, () => void] {
  const [n, setN] = useState(0)
  return [n, useCallback(() => setN((x) => x + 1), [])]
}

// ── Page loader: one progress bar per page, however many reads are in flight ──
const BusyCtx = createContext<(d: number) => void>(() => {})

/** Reports a read in flight to the page's single loader. Components never draw their own spinner. */
export function useBusy(on: boolean) {
  const add = useContext(BusyCtx)
  useEffect(() => {
    if (!on) return
    add(1)
    return () => add(-1)
  }, [on, add])
}

/** Wraps the page area and draws one top progress bar while any read inside it is loading. */
export function PageLoader({ children }: { children: ReactNode }) {
  const [n, setN] = useState(0)
  const add = useCallback((d: number) => setN((x) => x + d), [])
  return (
    <BusyCtx.Provider value={add}>
      {n > 0 && <div className="page-loader" role="progressbar" aria-label="Loading" />}
      {children}
    </BusyCtx.Provider>
  )
}

// ── Data hook (non-table reads: detail records, reports) ──
export function useLoad<T>(path: string | null) {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [n, setN] = useState(0)
  const { message } = App.useApp()
  useEffect(() => {
    if (!path) return
    let live = true
    setError('')
    setLoading(true)
    aapi<T>(path)
      .then((d) => live && setData(d))
      .catch((e) => {
        if (!live) return
        const t = errText(e)
        setError(t)
        message.error({ content: t, key: 'load:' + t, duration: 6 })
      })
      .finally(() => live && setLoading(false))
    return () => {
      live = false
    }
  }, [path, n, message])
  useBusy(loading)
  return { data, error, loading, reload: useCallback(() => setN((x) => x + 1), []) }
}

// ── Page header ──
export function PageHead({ title, sub, extra }: { title: ReactNode; sub?: ReactNode; extra?: ReactNode }) {
  return (
    <Flex justify="space-between" align="flex-start" gap={16} wrap style={{ marginBottom: 16 }}>
      <div style={{ minWidth: 0, flex: 1 }}>
        <Typography.Title level={3} style={{ margin: 0 }}>{title}</Typography.Title>
        {sub && <Typography.Paragraph type="secondary" style={{ margin: '4px 0 0', maxWidth: 820 }}>{sub}</Typography.Paragraph>}
      </div>
      {extra && <Flex gap={8} wrap>{extra}</Flex>}
    </Flex>
  )
}

// ── Side panels ──
// Every create / update / destructive action and every record view opens a panel that slides in from
// the right (never a page, never a centred dialog). Header and footer are tinted by what the panel does:
// edit (brand), danger (red), dual control (amber), view (neutral). Feedback goes to toasts, not banners.
type Tone = 'edit' | 'danger' | 'dual' | 'view'
const toneIcon: Record<Tone, ReactNode> = {
  edit: <EditOutlined />, danger: <ExclamationCircleOutlined />, dual: <SafetyCertificateOutlined />, view: <EyeOutlined />,
}

function PanelHead({ tone, title, sub }: { tone: Tone; title: ReactNode; sub?: ReactNode }) {
  return (
    <Flex gap={12} align="flex-start">
      <span className="dr-icon">{toneIcon[tone]}</span>
      <div style={{ minWidth: 0 }}>
        <div className="dr-title">{title}</div>
        {sub && <div className="dr-sub">{sub}</div>}
      </div>
    </Flex>
  )
}

const panelWidth = (w: number) => `min(${w}px, 100vw)`

// Form panel with a mandatory, audited reason. Children are Form.Items; onSubmit gets their values
// plus the reason. Throwing keeps the panel open and shows the error as a toast.
export function FormModal<V extends object = Record<string, never>>({
  title, note, confirm = 'Save', danger, dual, width = 520, initialValues, children, onSubmit, onClose, reason = true, form: ext,
}: {
  title: ReactNode
  note?: ReactNode
  confirm?: string
  danger?: boolean
  dual?: boolean
  width?: number
  initialValues?: Partial<V>
  children?: ReactNode
  onSubmit: (values: V, reason: string) => Promise<void>
  onClose: () => void
  reason?: boolean
  form?: FormInstance<V & { reason: string }>
}) {
  const [own] = Form.useForm<V & { reason: string }>()
  const form = ext ?? own
  const { message } = App.useApp()
  const [busy, setBusy] = useState(false)
  const tone: Tone = danger ? 'danger' : dual ? 'dual' : 'edit'
  const ok = async () => {
    let values: V & { reason: string }
    try {
      values = await form.validateFields()
    } catch {
      message.warning({ content: 'Check the highlighted fields.', key: 'form-invalid' })
      return
    }
    setBusy(true)
    try {
      const { reason: r, ...rest } = values
      await onSubmit(rest as unknown as V, (r ?? '').trim())
      onClose()
    } catch (e) {
      message.error({ content: errText(e), key: 'form-error', duration: 6 })
    } finally {
      setBusy(false)
    }
  }
  return (
    <Drawer open placement="right" size={panelWidth(width)} onClose={onClose} mask={{ closable: false }} destroyOnHidden
      className={`fm dr dr-${tone}`} title={<PanelHead tone={tone} title={title} sub={note} />}
      footer={
        <Flex align="center" gap={8}>
          <span className="dr-foot-note">{dual ? "Needs a second admin's approval" : reason ? 'Recorded in the audit log' : ''}</span>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="primary" danger={danger} loading={busy} onClick={ok}>{dual ? 'Request approval' : confirm}</Button>
        </Flex>
      }>
      <Form form={form} layout="vertical" initialValues={initialValues as never} requiredMark={mark} onFinish={ok}>
        {children}
        {reason && (
          <Form.Item name="reason" label="Reason (audited)"
            rules={[{ required: true, whitespace: true, min: 3, message: 'Give a reason (it goes in the audit log).' }]}>
            <Input.TextArea autoSize={{ minRows: 2, maxRows: 5 }} maxLength={500} placeholder="Why are you doing this?" autoFocus={!children} />
          </Form.Item>
        )}
        <button type="submit" hidden />
      </Form>
    </Drawer>
  )
}

// Required fields get a small asterisk; optional ones stay clean (no "(optional)" noise in tight rows).
const mark = (label: ReactNode, { required }: { required: boolean }) =>
  required ? <>{label}<span className="fm-req">*</span></> : label

// Small section label inside a form panel (instead of a heading with big margins).
export function FormSection({ children }: { children: ReactNode }) {
  return <div className="fm-sec">{children}</div>
}

// ── Read-only record panel (the ⋮ → View action) ──
export function ViewModal({ title, sub, items, footer, onClose, width = 640, children }: {
  title: ReactNode
  sub?: ReactNode
  items: { label: ReactNode; value: ReactNode; span?: number }[]
  footer?: ReactNode
  onClose: () => void
  width?: number
  children?: ReactNode
}) {
  return (
    <Drawer open placement="right" size={panelWidth(width)} onClose={onClose} destroyOnHidden className="dr dr-view"
      title={<PanelHead tone="view" title={title} sub={sub} />}
      footer={
        <Flex align="center" gap={8} wrap>
          <span className="dr-foot-note" />
          {footer}
          <Button onClick={onClose}>Close</Button>
        </Flex>
      }>
      {items.length > 0 && (
        <Descriptions bordered size="small" column={1}
          items={items.map((x, i) => ({ key: i, label: x.label, children: x.value, span: x.span }))} />
      )}
      {children}
    </Drawer>
  )
}

// A failed page load: shown in place of the page (the error itself is also toasted).
export function LoadFailed({ error, retry }: { error: string; retry?: () => void }) {
  return <Result status="warning" title="Couldn't load this" subTitle={error} extra={retry && <Button onClick={retry}>Try again</Button>} />
}

export function Stat({ label, value, hint, tone }: { label: string; value: ReactNode; hint?: ReactNode; tone?: 'warn' }) {
  return (
    <Card size="small" style={tone ? { borderColor: '#faad14', background: 'rgba(250,173,20,.06)' } : undefined}>
      <Statistic title={label} value={value as string} styles={{ content: { fontSize: 24 } }} />
      {hint && <Typography.Text type="secondary" style={{ fontSize: 12 }}>{hint}</Typography.Text>}
    </Card>
  )
}

const tones: [string, string[]][] = [
  ['success', ['active', 'succeeded', 'executed', 'complete', 'approved', 'enabled', 'yes']],
  ['warning', ['pending', 'pending_approval', 'created', 'degraded', 'past_due', 'running', 'review', 'restricted', 'partially_refunded']],
  ['error', ['failed', 'disabled', 'suspended', 'rejected', 'cancelled', 'refunded', 'expired', 'interrupted', 'deleted', 'revoked']],
]
export function Status({ s }: { s: string }) {
  const color = tones.find(([, l]) => l.includes(s))?.[0] ?? 'default'
  return <Tag color={color} style={{ marginInlineEnd: 0 }}>{s.replace(/_/g, ' ')}</Tag>
}

export function Json({ v }: { v: unknown }) {
  return (
    <pre style={{ margin: 0, maxHeight: 360, overflow: 'auto', fontSize: 12, padding: 12, borderRadius: 8, background: 'rgba(127,127,127,.08)' }}>
      {JSON.stringify(v, null, 2)}
    </pre>
  )
}

export const Mono = ({ children, muted }: { children: ReactNode; muted?: boolean }) => (
  <Typography.Text code={false} type={muted ? 'secondary' : undefined} style={{ fontFamily: 'var(--font-mono)', fontSize: 12 }}>{children}</Typography.Text>
)
