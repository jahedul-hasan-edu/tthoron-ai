import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { api, ApiError, credits, idem, post, stream, type Conversation, type Message, type Model } from '../api'
import { useSession } from '../session'

// Starter prompts drawn from the launch customer categories (00 §3). `id` is the prompt category
// (admin-managed system prompt) a chat started from the starter uses.
const STARTERS = [
  { id: 'students', cat: 'Students', text: 'Explain photosynthesis simply for a class 8 student, with a short quiz at the end.' },
  { id: 'job_seekers', cat: 'Job seekers', text: 'Give me 10 BCS preliminary practice questions on Bangladesh affairs with answers.' },
  { id: 'content_creators', cat: 'Content creators', text: 'Write 5 catchy Facebook captions in Bangla for a winter pitha festival post.' },
  { id: 'small_business', cat: 'Small business', text: 'Write a product description for handmade jamdani sarees for my online shop.' },
  { id: 'language_learners', cat: 'Language learners', text: 'Correct the grammar in this IELTS Task 2 paragraph and explain each fix: ' },
  { id: 'health', cat: 'Health & wellness', text: 'Explain what HbA1c on a blood test report means, in plain language.' },
]

const tierLabel = { lite: 'Lite', standard: 'Standard', frontier: 'Frontier' } as const
const needs = (m: Model) => (m.tier === 'frontier' ? 'Gold' : 'Silver')

type Live = { genId: string | null; text: string; status: 'streaming' | 'done'; credits_mc?: number; error?: string }

export default function Chat({ onChanged }: { onChanged: () => void }) {
  const { id } = useParams()
  const nav = useNavigate()
  const { me, wallet, models, defaults, categories, refresh } = useSession()
  const [convId, setConvId] = useState<string | undefined>(id)
  const [msgs, setMsgs] = useState<Message[]>([])
  const [live, setLive] = useState<Live | null>(null)
  const [pendingUser, setPendingUser] = useState<string | null>(null)
  const [input, setInput] = useState('')
  const [modelId, setModelId] = useState('')
  const [categoryId, setCategoryId] = useState('')
  const [error, setError] = useState<ApiError | null>(null)
  const createdRef = useRef<string | null>(null)
  const scrollRef = useRef<HTMLDivElement>(null)
  const taRef = useRef<HTMLTextAreaElement>(null)

  const ent = me?.entitlements
  const allowed = (m: Model) => !!ent && ent.tiers.includes(m.tier) && ent.upstreams.includes(m.provider_id)
  const model = models.find((m) => m.id === modelId)
  const streaming = live?.status === 'streaming'

  // Route changes: load a conversation, or reset for a new chat (but not for the one we just created).
  useEffect(() => {
    if (id && id === createdRef.current) return
    createdRef.current = null
    setConvId(id)
    setLive(null)
    setPendingUser(null)
    setError(null)
    if (!id) {
      setMsgs([])
      setCategoryId('')
      return
    }
    Promise.all([api<Conversation>(`/v1/conversations/${id}`), api<{ items: Message[] }>(`/v1/conversations/${id}/messages`)])
      .then(([c, r]) => {
        setMsgs(r.items)
        if (c.model_id) setModelId(c.model_id)
        setCategoryId(c.category_id ?? '')
      })
      .catch(() => nav('/', { replace: true }))
  }, [id, nav])

  // Default lens: the backend's default text model when the plan allows it, else the first allowed one.
  useEffect(() => {
    if (!modelId && ent && models.length) {
      const def = models.find((m) => m.id === defaults.text)
      const first = def && allowed(def) ? def : models.find(allowed)
      if (first) setModelId(first.id)
    }
  }, [ent, models, modelId, defaults]) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const el = scrollRef.current
    if (el && el.scrollHeight - el.scrollTop - el.clientHeight < 200) el.scrollTop = el.scrollHeight
  }, [msgs, live?.text, pendingUser])

  // Cost Halo: local estimate from catalog rates (00 §6.7).
  const estimate = useMemo(() => {
    if (!model || !input.trim()) return null
    const hist = msgs.reduce((n, m) => n + m.content.length / 4 + 4, 0)
    const inTok = input.length / 4 + 4 + hist + 40
    const lo = (inTok * model.price.in_mc_per_1k + 150 * model.price.out_mc_per_1k) / 1000
    const hi = (inTok * model.price.in_mc_per_1k + Math.min(model.max_output, 4096) * model.price.out_mc_per_1k) / 1000
    return { lo, hi }
  }, [model, input, msgs])
  const halo = estimate && wallet ? Math.min(1, estimate.hi / Math.max(1, wallet.available_mc)) : 0

  async function send(text = input) {
    const content = text.trim()
    if (!content || streaming || !model) return
    setError(null)
    setInput('')
    let cid = convId
    try {
      if (!cid) {
        const c = await post<Conversation>('/v1/conversations', { model_id: model.id, category_id: categoryId || undefined })
        cid = c.id
        createdRef.current = c.id
        setConvId(c.id)
        nav(`/c/${c.id}`, { replace: true })
      }
      setPendingUser(content)
      setLive({ genId: null, text: '', status: 'streaming' })
      for await (const ev of stream(`/v1/conversations/${cid}/messages`, { content, model_id: model.id }, { 'Idempotency-Key': idem() })) {
        if (ev.event === 'meta') setLive((l) => l && { ...l, genId: ev.data.generation_id })
        else if (ev.event === 'delta') setLive((l) => l && { ...l, text: ev.data.replace ? ev.data.t : l.text + ev.data.t })
        else if (ev.event === 'usage') setLive((l) => l && { ...l, credits_mc: ev.data.credits_mc })
        else if (ev.event === 'error') setLive((l) => l && { ...l, error: ev.data.code })
        else if (ev.event === 'done') setLive((l) => l && { ...l, status: 'done' })
      }
      const r = await api<{ items: Message[] }>(`/v1/conversations/${cid}/messages`)
      setMsgs(r.items)
      setLive(null)
      setPendingUser(null)
    } catch (e) {
      setLive(null)
      setPendingUser(null)
      setInput(content)
      setError(e instanceof ApiError ? e : new ApiError(0, { title: 'Connection lost. Try again.', code: 'network' }))
    } finally {
      onChanged()
      refresh().catch(() => {})
      taRef.current?.focus()
    }
  }

  async function stop() {
    if (live?.genId) await post(`/v1/generations/${live.genId}/cancel`).catch(() => {})
  }

  function onKey(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault()
      send()
    }
  }

  const empty = msgs.length === 0 && !pendingUser

  return (
    <>
      <div className="thread" ref={scrollRef} aria-live="polite">
        {empty ? (
          <div className="empty">
            <span className="knot" style={{ width: 44, height: 44 }} aria-hidden />
            <h1>What can I help with{me ? `, ${me.display_name}` : ''}?</h1>
            <p className="muted" style={{ margin: 0 }}>
              Ask in English or বাংলা. You'll see the cost before you send.
            </p>
            {categories.length > 0 && (
              <div className="cats" role="radiogroup" aria-label="Category">
                {[{ id: '', name: 'General' }, ...categories].map((c) => (
                  <button key={c.id} role="radio" aria-checked={categoryId === c.id} className={'cat' + (categoryId === c.id ? ' on' : '')} onClick={() => setCategoryId(c.id)}>
                    {c.name}
                  </button>
                ))}
              </div>
            )}
            <div className="starters">
              {STARTERS.map((s) => (
                <button key={s.cat} className="starter" onClick={() => { setInput(s.text); if (categories.some((c) => c.id === s.id)) setCategoryId(s.id); taRef.current?.focus() }}>
                  <b>{s.cat}</b>
                  {s.text}
                </button>
              ))}
            </div>
          </div>
        ) : (
          <div className="thread-inner">
            {msgs.map((m) => (m.role === 'user' ? <UserMsg key={m.id} text={m.content} /> : <AiMsg key={m.id} m={m} models={models} />))}
            {pendingUser && <UserMsg text={pendingUser} />}
            {live && (
              <div className={'msg-ai' + (streaming ? ' live' : '')}>
                {live.text ? <Markdown remarkPlugins={[remarkGfm]}>{live.text}</Markdown> : <span className="muted">Thinking…</span>}
                {live.error && <div className="error small">The reply was interrupted ({live.error}).</div>}
              </div>
            )}
          </div>
        )}
      </div>

      <div className="dock-wrap">
        {error && <ErrorBanner e={error} />}
        <div className="dock">
          <textarea
            ref={taRef}
            rows={Math.min(6, Math.max(1, input.split('\n').length))}
            placeholder="Message Tthoron AI…"
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={onKey}
            aria-label="Message"
          />
          <div className="row">
            <label className="sr-only" htmlFor="lens">Model</label>
            <select id="lens" className="lens" value={modelId} onChange={(e) => setModelId(e.target.value)} disabled={streaming}>
              {models.map((m) => (
                <option key={m.id} value={m.id} disabled={!allowed(m)}>
                  {m.display_name} · {tierLabel[m.tier]}
                  {allowed(m) ? '' : ` · needs ${needs(m)}`}
                </option>
              ))}
            </select>
            <span className="caption">
              {estimate ? `≈ ${credits(estimate.lo * 1000)}–${credits(estimate.hi * 1000)} credits` : model ? `${tierLabel[model.tier]} model` : ''}
            </span>
            <span className="spacer" />
            {streaming ? (
              <button className="send" onClick={stop} aria-label="Stop generating" title="Stop">
                ■
              </button>
            ) : (
              <button
                className="send"
                onClick={() => send()}
                disabled={!input.trim() || !model}
                aria-label={estimate ? `Send, about ${credits(estimate.hi * 1000)} credits` : 'Send'}
                style={{ ['--halo' as string]: halo > 0.25 ? 0.6 : 0.15 }}
              >
                ↑
              </button>
            )}
          </div>
        </div>
      </div>
    </>
  )
}

function UserMsg({ text }: { text: string }) {
  return <div className="msg-user">{text}</div>
}

function AiMsg({ m, models }: { m: Message; models: Model[] }) {
  const name = models.find((x) => x.id === m.model_id)?.display_name ?? m.model_id
  return (
    <div className="msg-ai">
      {m.content ? <Markdown remarkPlugins={[remarkGfm]}>{m.content}</Markdown> : <span className="muted">No reply.</span>}
      <div className="msg-meta caption">
        <span>{name}</span>
        <span>{m.credits_mc ? `${credits(m.credits_mc)} credits` : 'free'}</span>
        {m.status !== 'complete' && <span className="error">{m.status}</span>}
        <button className="btn ghost caption" style={{ padding: 0 }} onClick={() => navigator.clipboard?.writeText(m.content)}>
          Copy
        </button>
      </div>
    </div>
  )
}

function ErrorBanner({ e }: { e: ApiError }) {
  const action =
    e.code === 'plan.model_not_allowed' || e.code === 'plan.feature_not_included' ? (
      <Link to="/plans">See plans</Link>
    ) : e.code === 'credits.insufficient' ? (
      <Link to="/wallet">Top up from ৳5</Link>
    ) : null
  return (
    <div className="banner err" role="alert" style={{ maxWidth: 800, margin: '0 auto 8px' }}>
      {e.message} {action}
    </div>
  )
}
