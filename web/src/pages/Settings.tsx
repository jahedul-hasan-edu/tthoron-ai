import { useEffect, useState } from 'react'
import { ApiError, patch, type Me } from '../api'
import { signOut } from '../App'
import { useSession } from '../session'

export default function Settings() {
  const { me, refresh } = useSession()
  const [name, setName] = useState('')
  const [locale, setLocale] = useState('en')
  const [msg, setMsg] = useState('')

  useEffect(() => {
    if (me) {
      setName(me.display_name)
      setLocale(me.locale)
    }
  }, [me])

  async function save() {
    setMsg('')
    try {
      await patch<Me>('/v1/me', { display_name: name, locale })
      await refresh()
      setMsg('Saved.')
    } catch (e) {
      setMsg(e instanceof ApiError ? e.message : 'Network error')
    }
  }

  return (
    <div className="page">
      <h1>Settings</h1>
      <div className="card" style={{ display: 'grid', gap: 14, maxWidth: 520 }}>
        <div className="field">
          <label htmlFor="nm">Name</label>
          <input id="nm" className="input" value={name} maxLength={60} onChange={(e) => setName(e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor="lc">Language</label>
          <select id="lc" className="input" value={locale} onChange={(e) => setLocale(e.target.value)}>
            <option value="en">English</option>
            <option value="bn">বাংলা</option>
          </select>
        </div>
        <div className="caption">Signed in as {me?.email ?? me?.phone}</div>
        <div className="row">
          <button className="btn brand" onClick={save}>
            Save
          </button>
          {msg && <span className="small muted">{msg}</span>}
        </div>
      </div>
      <div className="card" style={{ maxWidth: 520, display: 'grid', gap: 8 }}>
        <h2>Privacy</h2>
        <p className="small muted" style={{ margin: 0 }}>
          Your chats are never used to train models. Prompts never appear in our logs.
        </p>
      </div>
      <div>
        <button className="btn danger" onClick={() => signOut()}>
          Sign out
        </button>
      </div>
    </div>
  )
}
