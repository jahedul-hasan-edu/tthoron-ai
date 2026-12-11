// Admin API client (/admin/v1). Separate token store from the user app: an admin session is never
// mixed with a user session. Sessions end after 30 min idle or 8 h; a 401 signs the console out.
import { ApiError } from '../api'

const BASE = ((import.meta.env.VITE_ADMIN_API_URL as string | undefined) ?? (import.meta.env.VITE_API_URL as string | undefined) ?? '').replace(/\/$/, '')
const KEY = 'tthoron.admin'

let token: string | null = sessionStorage.getItem(KEY)
const listeners = new Set<() => void>()

export function setAdminToken(t: string | null) {
  token = t
  if (t) sessionStorage.setItem(KEY, t)
  else sessionStorage.removeItem(KEY)
  listeners.forEach((l) => l())
}
export const adminToken = () => token
export function onAdminAuth(fn: () => void) {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}

export async function aapi<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  if (init.body) headers.set('Content-Type', 'application/json')
  if (token) headers.set('Authorization', `Bearer ${token}`)
  const r = await fetch(`${BASE}/admin/v1${path}`, { ...init, headers })
  const data = await r.json().catch(() => ({ title: r.statusText }))
  if (r.status === 401 && token) setAdminToken(null)
  if (!r.ok) throw new ApiError(r.status, data)
  return data as T
}

export const apost = <T>(path: string, body: unknown = {}) => aapi<T>(path, { method: 'POST', body: JSON.stringify(body) })
export const aput = <T>(path: string, body: unknown) => aapi<T>(path, { method: 'PUT', body: JSON.stringify(body) })
export const apatch = <T>(path: string, body: unknown) => aapi<T>(path, { method: 'PATCH', body: JSON.stringify(body) })
export const adelete = <T>(path: string, body: unknown = {}) => aapi<T>(path, { method: 'DELETE', body: JSON.stringify(body) })

/** Result of every mutation: done now, or queued for a second admin. */
export type Mutation = { status: 'executed' | 'pending_approval' | 'failed' | 'rejected'; approval_id?: string; result?: unknown; error?: string }

export type Me = { id: string; email: string; roles: string[]; permissions: string[]; env: string; idle_timeout_s: number }

/** One page of a server-side table (see backend admin/listing.go). total comes with the first page only. */
export type Page<T> = { items: T[]; next_cursor?: string; total?: number; sort?: string; order?: 'asc' | 'desc' }

export type FilterOp = 'eq' | 'ne' | 'contains' | 'starts' | 'ends' | 'in' | 'nin' | 'gt' | 'gte' | 'lt' | 'lte' | 'between' | 'null' | 'notnull'
export type Filter = { field: string; op: FilterOp; value?: unknown }

export const qs = (o: Record<string, string | number | undefined>) => {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== '') p.set(k, String(v))
  const s = p.toString()
  return s ? '?' + s : ''
}

export const when = (iso?: string | null) =>
  iso ? new Date(iso).toLocaleString('en-GB', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' }) : '—'
export const short = (id?: string | null) => (id ? id.slice(0, 8) + '…' + id.slice(-4) : '—')
