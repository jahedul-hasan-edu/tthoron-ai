import { useState } from 'react'
import { aput, when, type Mutation } from '../api'
import { ActionDialog, useAdmin, useLoad, useReport } from '../ui'

type Flag = { key: string; rules: { enabled?: boolean } & Record<string, unknown>; updated_at: string }
type Setting = { key: string; value: unknown; updated_at: string; updated_by: string | null }

const flagHelp: Record<string, string> = {
  'feature.image': 'Image generation (Silver and Gold).',
  'feature.video': 'Video generation (Gold).',
  'feature.weave': 'Weave: ask several models at once.',
  free_topup_unlocks_standard: 'Bronze users with top-up credits can use standard-tier models.',
}

export default function Settings() {
  const { can } = useAdmin()
  const flags = useLoad<{ items: Flag[] }>('/flags')
  const settings = useLoad<{ items: Setting[] }>('/settings')
  const [flip, setFlip] = useState<Flag | null>(null)
  const [maint, setMaint] = useState<{ enabled: boolean; message: string } | null>(null)
  const [ver, setVer] = useState<string | null>(null)
  const report = useReport()
  const get = (k: string) => settings.data?.items.find((s) => s.key === k)
  const m = (get('maintenance')?.value as { enabled: boolean; message: string } | undefined) ?? { enabled: false, message: '' }
  const minVer = (get('min_app_version')?.value as string | undefined) ?? ''
  const gateways = (get('payment_gateways')?.value as Record<string, boolean> | undefined) ?? {}
  const edit = can('flags:write')
  const saveSetting = async (key: string, value: unknown, reason: string) => {
    report(await aput<Mutation>(`/settings/${key}`, { reason, data: { value } }), 'Saved')
    settings.reload()
  }
  return (
    <div className="page wide">
      <header>
        <h1>Flags & settings</h1>
        <p className="muted small">Served to every client through <span className="mono">/v1/config</span>. Changes apply at once and are audited.{!edit && ' Only a superadmin can change these.'}</p>
      </header>

      <section className={'card' + (m.enabled ? ' warn-card' : '')}>
        <div className="row wrap">
          <div>
            <h3>Maintenance mode</h3>
            <p className="small muted" style={{ margin: 0 }}>{m.enabled ? `On: “${m.message || 'No message'}”` : 'Off. The apps work normally.'}</p>
          </div>
          <span className="spacer" />
          {edit && <button className={'btn ' + (m.enabled ? 'brand' : 'danger')} onClick={() => setMaint({ enabled: !m.enabled, message: m.message })}>{m.enabled ? 'Turn off' : 'Turn on'}</button>}
        </div>
      </section>

      <div className="grid2">
        <section className="card">
          <h3>Feature flags</h3>
          {flags.data?.items.map((f) => (
            <div key={f.key} className="flag-row">
              <div>
                <div className="mono small">{f.key}</div>
                <div className="caption">{flagHelp[f.key] ?? ''} Updated {when(f.updated_at)}</div>
              </div>
              <span className="spacer" />
              <button className={'switch' + (f.rules.enabled ? ' on' : '')} role="switch" aria-checked={!!f.rules.enabled} aria-label={f.key}
                disabled={!edit} onClick={() => setFlip(f)} />
            </div>
          ))}
        </section>
        <section className="card">
          <h3>Clients</h3>
          <div className="flag-row">
            <div><div className="small">Minimum app version</div><div className="caption">Older Android builds are asked to update.</div></div>
            <span className="spacer" />
            <b className="mono">{minVer}</b>
            {edit && <button className="btn ghost small" onClick={() => setVer(minVer)}>Change</button>}
          </div>
          <h4 style={{ marginBottom: 4 }}>Payment gateways</h4>
          {Object.entries(gateways).map(([g, on]) => (
            <div key={g} className="flag-row">
              <span className="small" style={{ textTransform: 'capitalize' }}>{g === 'fake' ? 'Test checkout (local only)' : g}</span>
              <span className="spacer" />
              <span className={'pill ' + (on ? 'ok' : '')}>{on ? 'enabled' : 'off'}</span>
            </div>
          ))}
          <p className="caption">Real gateway adapters (SSLCommerz, bKash, Nagad) are not built yet.</p>
        </section>
      </div>

      {flip && (
        <ActionDialog title={`${flip.rules.enabled ? 'Turn off' : 'Turn on'} ${flip.key}`} confirm="Apply now" onClose={() => setFlip(null)}
          onSubmit={async (reason) => {
            report(await aput<Mutation>(`/flags/${flip.key}`, { reason, data: { value: { ...flip.rules, enabled: !flip.rules.enabled } } }), 'Flag updated')
            flags.reload()
          }} />
      )}
      {maint && (
        <ActionDialog title={maint.enabled ? 'Turn on maintenance mode' : 'Turn off maintenance mode'} danger={maint.enabled} confirm="Apply now"
          note={maint.enabled ? 'Clients show this message and stop sending requests.' : undefined}
          onClose={() => setMaint(null)} onSubmit={(r) => saveSetting('maintenance', maint, r)}>
          {maint.enabled && (
            <label className="field"><span className="flabel">Message for users</span>
              <input className="input" value={maint.message} onChange={(e) => setMaint({ ...maint, message: e.target.value })} placeholder="We'll be back in 15 minutes." autoFocus /></label>
          )}
        </ActionDialog>
      )}
      {ver !== null && (
        <ActionDialog title="Minimum app version" confirm="Save" onClose={() => setVer(null)}
          onSubmit={async (r) => {
            if (!/^\d+\.\d+\.\d+$/.test(ver)) throw new Error('Use a version like 1.2.0')
            await saveSetting('min_app_version', ver, r)
          }}>
          <label className="field"><span className="flabel">Version</span><input className="input mono" value={ver} onChange={(e) => setVer(e.target.value)} autoFocus /></label>
        </ActionDialog>
      )}
    </div>
  )
}
