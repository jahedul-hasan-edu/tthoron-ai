import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { Alert, App, Card, Descriptions, Flex, Form, Input, Modal, Statistic, Tag, Typography, type FormInstance } from 'antd'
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

// ── Data hook (non-table reads: detail records, reports) ──
export function useLoad<T>(path: string | null) {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [n, setN] = useState(0)
  useEffect(() => {
    if (!path) return
    let live = true
    setError('')
    setLoading(true)
    aapi<T>(path)
      .then((d) => live && setData(d))
      .catch((e) => live && setError(errText(e)))
      .finally(() => live && setLoading(false))
    return () => {
      live = false
    }
  }, [path, n])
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

// ── Modal form with a mandatory, audited reason ──
// Every create / update / destructive action opens one of these (never a page). Children are
// Form.Items; onSubmit gets their values plus the reason. Throwing shows the error in the modal.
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
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const ok = async () => {
    let values: V & { reason: string }
    try {
      values = await form.validateFields()
    } catch {
      return
    }
    setBusy(true)
    setError('')
    try {
      const { reason: r, ...rest } = values
      await onSubmit(rest as unknown as V, (r ?? '').trim())
      onClose()
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal open title={title} width={width} onCancel={onClose} onOk={ok} mask={{ closable: false }} destroyOnHidden className="fm"
      okText={dual ? 'Request approval' : confirm} okButtonProps={{ danger, loading: busy }}
      footer={(_, { OkBtn, CancelBtn }) => (
        <Flex align="center" gap={8}>
          {dual && <Typography.Text type="warning" style={{ fontSize: 12, marginRight: 'auto', textAlign: 'left' }}>Needs a second admin's approval.</Typography.Text>}
          <Flex gap={8} style={{ marginLeft: 'auto' }}><CancelBtn /><OkBtn /></Flex>
        </Flex>
      )}>
      <Form form={form} layout="vertical" initialValues={initialValues as never} requiredMark={mark} onFinish={ok}>
        {note && <Alert type={danger ? 'warning' : 'info'} showIcon title={note} className="fm-note" />}
        {children}
        {reason && (
          <Form.Item name="reason" label="Reason (audited)"
            rules={[{ required: true, whitespace: true, min: 3, message: 'Give a reason (it goes in the audit log).' }]}>
            <Input.TextArea autoSize={{ minRows: 1, maxRows: 4 }} maxLength={500} placeholder="Why are you doing this?" autoFocus={!children} />
          </Form.Item>
        )}
        {error && <Alert type="error" showIcon title={error} className="fm-note" />}
        <button type="submit" hidden />
      </Form>
    </Modal>
  )
}

// Required fields get a small asterisk; optional ones stay clean (no "(optional)" noise in tight rows).
const mark = (label: ReactNode, { required }: { required: boolean }) =>
  required ? <>{label}<span className="fm-req">*</span></> : label

// Small section label inside a form modal (instead of a heading with big margins).
export function FormSection({ children }: { children: ReactNode }) {
  return <div className="fm-sec">{children}</div>
}

// ── Read-only record modal (the ⋮ → View action) ──
export function ViewModal({ title, items, footer, onClose, width = 640, children }: {
  title: ReactNode
  items: { label: ReactNode; value: ReactNode; span?: number }[]
  footer?: ReactNode
  onClose: () => void
  width?: number
  children?: ReactNode
}) {
  return (
    <Modal open title={title} width={width} onCancel={onClose} footer={footer ?? null} destroyOnHidden>
      <Descriptions bordered size="small" column={1} style={{ marginTop: 12 }}
        items={items.map((x, i) => ({ key: i, label: x.label, children: x.value, span: x.span }))} />
      {children}
    </Modal>
  )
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
