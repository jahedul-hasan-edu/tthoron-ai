import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { api, isSignedIn, onAuthChange, type Category, type Me, type Model, type Wallet } from './api'

type Session = {
  signedIn: boolean
  me: Me | null
  wallet: Wallet | null
  models: Model[] // text models; the backend decides the default
  defaults: { text?: string; image?: string; video?: string }
  categories: Category[]
  refresh: () => Promise<void>
}

const Ctx = createContext<Session | null>(null)

export function SessionProvider({ children }: { children: ReactNode }) {
  const [signedIn, setSignedIn] = useState(isSignedIn())
  const [me, setMe] = useState<Me | null>(null)
  const [wallet, setWallet] = useState<Wallet | null>(null)
  const [models, setModels] = useState<Model[]>([])
  const [defaults, setDefaults] = useState<Session['defaults']>({})
  const [categories, setCategories] = useState<Category[]>([])

  useEffect(() => onAuthChange(setSignedIn), [])
  useEffect(() => {
    api<{ items: Model[]; defaults: Session['defaults'] }>('/v1/models?modality=text')
      .then((r) => {
        setModels(r.items)
        setDefaults(r.defaults ?? {})
      })
      .catch(() => {})
    api<{ items: Category[] }>('/v1/prompt-categories').then((r) => setCategories(r.items)).catch(() => {})
  }, [])

  const refresh = useCallback(async () => {
    if (!isSignedIn()) return
    const [m, w] = await Promise.all([api<Me>('/v1/me'), api<Wallet>('/v1/credits/wallet')])
    setMe(m)
    setWallet(w)
  }, [])

  useEffect(() => {
    if (signedIn) refresh().catch(() => {})
    else {
      setMe(null)
      setWallet(null)
    }
  }, [signedIn, refresh])

  return <Ctx.Provider value={{ signedIn, me, wallet, models, defaults, categories, refresh }}>{children}</Ctx.Provider>
}

export function useSession() {
  const s = useContext(Ctx)
  if (!s) throw new Error('SessionProvider missing')
  return s
}

export const planName = (id?: string) => (id ? id[0].toUpperCase() + id.slice(1) : '')
