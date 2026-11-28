import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, upload, V1 } from '../../lib/api'
import { useApp } from '../../lib/app-context'
import type { VehicleMember, VehicleShare } from '../../lib/types'
import { fmtDate } from '../../lib/format'
import { Card, Confirm, Field, Modal, useAsync, useToast } from '../../components/ui'
import { Select } from '../../components/Select'
import { useVehicle } from './ctx'
import { Icon } from '../../components/icons'

export default function VehicleSettings() {
  const { vehicle: v, reload, overview, canEdit } = useVehicle()
  const { users, user, settings, reloadVehicles } = useApp()
  const { toast } = useToast()
  const navigate = useNavigate()
  const [f, setF] = useState({ firefly_tag: v.firefly_tag, dawarich: v.dawarich })
  const [members, setMembers] = useState<VehicleMember[]>(v.members || [])
  const [del, setDel] = useState(false)
  const [busy, setBusy] = useState('')
  const [bookOpts, setBookOpts] = useState({ prices: true, notes: true, fuel: false })
  const [shareModal, setShareModal] = useState(false)
  const { data: shares, reload: reloadShares } = useAsync(() => api.get<VehicleShare[]>(`${V1}/vehicles/${v.id}/shares`), [v.id])

  const isOwner = v.role === 'owner' && v.owner_id === user?.id
  const save = async () => { setBusy('save'); try { await api.put(`${V1}/vehicles/${v.id}`, f); toast('Saved'); reload() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy('') } }
  const saveMembers = async () => { setBusy('members'); try { await api.put(`${V1}/vehicles/${v.id}/members`, { members }); toast('Sharing saved'); reload() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy('') } }
  const img = async (file: File) => { try { await upload(`${V1}/vehicles/${v.id}/image`, 'file', file); toast('Photo saved'); reload(); reloadVehicles() } catch (e) { toast((e as Error).message, 'err') } }
  const others = users.filter(u => u.id !== v.owner_id)
  const baseOrigin = settings?.base_url || window.location.origin
  const copyLink = async (token: string) => {
    const url = `${baseOrigin.replace(/\/$/, '')}/share/${token}`
    try { await navigator.clipboard.writeText(url); toast('Share link copied') } catch { toast(url) }
  }
  const revokeShare = async (sh: VehicleShare) => {
    try { await api.del(`${V1}/vehicles/${v.id}/shares/${sh.id}`); toast('Share link revoked'); reloadShares() } catch (e) { toast((e as Error).message, 'err') }
  }
  const bookURL = `${V1}/vehicles/${v.id}/service-book?prices=${bookOpts.prices ? 1 : 0}&notes=${bookOpts.notes ? 1 : 0}&fuel=${bookOpts.fuel ? 1 : 0}`

  return (
    <div className="two-col">
      <div className="grid" style={{ gap: 16 }}>
        <Card title={<><Icon name="tag" size={16} />Tag</>}>
          <p className="muted small">Added to every transaction Garage books in Pocket Money for this vehicle (for example <code>skoda</code>), so Money can show what the car costs.{!isOwner && ' Only the owner changes it.'}</p>
          <div className="row">
            <input value={f.firefly_tag} onChange={e => setF({ ...f, firefly_tag: e.target.value })} placeholder="skoda" disabled={!isOwner} style={{ maxWidth: 240 }} />
            {isOwner && <button className="btn primary sm" onClick={save} disabled={busy === 'save'}>Save</button>}
          </div>
        </Card>
        <Card title={<><Icon name="route" size={16} />Location history</>} actions={<span className={`badge ${overview.integrations.dawarich ? 'cat' : ''}`}>{overview.integrations.dawarich ? `on · ${overview.location?.name || 'Dawarich'}` : settings?.location_works ? 'off' : 'not configured'}</span>}>
          <p className="muted small">Driving kilometres from your location history ({overview.location?.name || 'Dawarich'}, chosen under Settings → Connected apps) are added on top of your last odometer reading, so reminders by distance stay accurate between fill-ups. Switch it on for the vehicle you drive with the phone that records.</p>
          <label className="row"><input type="checkbox" checked={f.dawarich} onChange={e => setF({ ...f, dawarich: e.target.checked })} style={{ width: 'auto' }} disabled={!isOwner || !settings?.location_works} /> This vehicle drives the recorded kilometres{!isOwner && <span className="muted small"> (the owner's location history; only the owner switches it)</span>}</label>
          {isOwner && <div className="mt-sm"><button className="btn primary sm" onClick={save} disabled={busy === 'save'}>Save</button></div>}
        </Card>
        <Card title="Photo">
          <div className="row">{v.has_image && <img src={`${V1}/vehicles/${v.id}/image?v=${v.updated_at}`} alt="" style={{ width: 120, height: 80, objectFit: 'cover', borderRadius: 8 }} />}<label className="btn sm">Upload…<input type="file" accept="image/*" hidden onChange={e => e.target.files?.[0] && img(e.target.files[0])} /></label>{v.has_image && <button className="btn ghost sm" onClick={async () => { await api.del(`${V1}/vehicles/${v.id}/image`); reload(); reloadVehicles() }}>Remove</button>}</div>
        </Card>
      </div>
      <div className="grid" style={{ gap: 16 }}>
        <Card title={<><Icon name="printer" size={16} />Printable PDF Service Book</>}>
          <p className="muted small">Open a clean, print-ready service booklet (specs, tyres, full maintenance history) to save as PDF or hand to a buyer.</p>
          <div className="row mb-sm" style={{ gap: 14, flexWrap: 'wrap' }}>
            <label className="row small"><input type="checkbox" checked={bookOpts.prices} onChange={e => setBookOpts({ ...bookOpts, prices: e.target.checked })} style={{ width: 'auto' }} /> Include prices</label>
            <label className="row small"><input type="checkbox" checked={bookOpts.notes} onChange={e => setBookOpts({ ...bookOpts, notes: e.target.checked })} style={{ width: 'auto' }} /> Include notes</label>
            <label className="row small"><input type="checkbox" checked={bookOpts.fuel} onChange={e => setBookOpts({ ...bookOpts, fuel: e.target.checked })} style={{ width: 'auto' }} /> Include fuel log</label>
          </div>
          <a className="btn primary sm" href={bookURL} target="_blank" rel="noreferrer"><Icon name="printer" size={14} />Open Service Book</a>
        </Card>

        <Card title={<><Icon name="share" size={16} />Public read-only share links</>} actions={canEdit && <button className="btn sm" onClick={() => setShareModal(true)}>+ Create link</button>}>
          <p className="muted small">Share a revocable read-only service book URL (great when selling a car). Private notes and prices can be hidden.</p>
          {!shares || shares.length === 0 ? <p className="muted small">No active share links.</p> : (
            <div className="grid" style={{ gap: 8 }}>
              {shares.map(sh => (
                <div key={sh.id} className="share-row">
                  <div className="grow">
                    <div><b>{sh.label}</b> <span className="muted small">· {sh.views} view{sh.views === 1 ? '' : 's'}</span></div>
                    <div className="muted small">
                      {[sh.show_prices ? 'prices' : 'no prices', sh.show_notes ? 'notes' : 'no notes', sh.show_fuel ? 'fuel' : ''].filter(Boolean).join(' · ')}
                      {sh.expires_at && ` · expires ${fmtDate(sh.expires_at, false)}`}
                    </div>
                  </div>
                  <div className="row" style={{ gap: 4 }}>
                    <button className="btn ghost sm" onClick={() => copyLink(sh.token)} title="Copy URL"><Icon name="copy" size={14} />Copy</button>
                    <a className="btn ghost sm" href={`/share/${sh.token}`} target="_blank" rel="noreferrer" title="Preview"><Icon name="external" size={14} /></a>
                    {canEdit && <button className="btn ghost sm icon-only danger-text" onClick={() => revokeShare(sh)} title="Revoke"><Icon name="trash" size={14} /></button>}
                  </div>
                </div>
              ))}
            </div>
          )}
        </Card>

        <Card title="Sharing (household users)">
          <p className="muted small">Owner: <b>{v.members?.find(m => m.role === 'owner')?.name || '—'}</b>. Editors log and edit; viewers only read.</p>
          {others.length === 0 ? <p className="muted small">Add people under Settings → Users first.</p> : others.map(u => {
            const m = members.find(x => x.user_id === u.id)
            return <div key={u.id} className="row mb-sm" style={{ justifyContent: 'space-between' }}><span>{u.name || u.email}</span><Select value={m?.role || ''} onChange={r => setMembers(ms => r ? [...ms.filter(x => x.user_id !== u.id), { user_id: u.id, name: u.name, email: u.email, role: r as 'editor' }] : ms.filter(x => x.user_id !== u.id))} options={[{ value: 'editor', label: 'Editor' }, { value: 'viewer', label: 'Viewer' }]} placeholder="No access" clearLabel="No access" className="sm" /></div>
          })}
          {isOwner && others.length > 0 && <button className="btn primary sm" onClick={saveMembers} disabled={busy === 'members'}>Save sharing</button>}
        </Card>
        <Card title="Export">
          <div className="row" style={{ flexWrap: 'wrap' }}>
            <a className="btn sm" href={`${V1}/vehicles/${v.id}/export/vehicle.json`}>JSON backup</a>
            <a className="btn sm" href={`${V1}/vehicles/${v.id}/export/records.csv`}>Records CSV</a>
            <a className="btn sm" href={`${V1}/vehicles/${v.id}/export/fuel.csv`}>Fuel CSV</a>
            <a className="btn sm" href={`${V1}/vehicles/${v.id}/export/odometer.csv`}>Odometer CSV</a>
            <a className="btn sm" href={`${V1}/vehicles/${v.id}/export/calendar.ics`}>Calendar .ics</a>
          </div>
          <p className="muted small mt-sm">The JSON backup imports again under Settings → Import. Subscribe a phone to <code>{settings?.base_url || ''}/cal/{v.id}.ics?token=…</code> with an API token for live reminders.</p>
        </Card>
        {isOwner && <Card title="Danger zone"><button className="btn danger" onClick={() => setDel(true)}>Delete vehicle</button><p className="muted small mt-sm">Removes every fill-up, record, reminder, plan, note and document. Archive it instead if you sold it.</p></Card>}
      </div>
      {shareModal && <CreateShareModal vehicleId={v.id} onClose={() => setShareModal(false)} onCreated={() => { setShareModal(false); reloadShares() }} />}
      {del && <Confirm title={`Delete ${v.display_name}?`} message="Everything about this vehicle is deleted. This cannot be undone." onCancel={() => setDel(false)} onConfirm={async () => { await api.del(`${V1}/vehicles/${v.id}`); reloadVehicles(); navigate('/vehicles') }} />}
    </div>
  )
}

function CreateShareModal({ vehicleId, onClose, onCreated }: { vehicleId: number; onClose: () => void; onCreated: () => void }) {
  const { toast } = useToast()
  const [f, setF] = useState({ label: 'Buyer service book', show_prices: true, show_notes: false, show_fuel: false, expires_at: '' })
  const [busy, setBusy] = useState(false)
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true)
    try {
      const sh = await api.post<VehicleShare>(`${V1}/vehicles/${vehicleId}/shares`, f)
      const url = `${window.location.origin}/share/${sh.token}`
      try { await navigator.clipboard.writeText(url) } catch {}
      toast('Share link created & copied')
      onCreated()
    } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Modal title="Create public share link" onClose={onClose}>
      <form onSubmit={submit} className="grid" style={{ gap: 14 }}>
        <Field label="Label"><input value={f.label} onChange={e => setF({ ...f, label: e.target.value })} placeholder="OLX / Buyer link" autoFocus /></Field>
        <Field label="Expires on (optional)"><input type="date" value={f.expires_at} onChange={e => setF({ ...f, expires_at: e.target.value })} /></Field>
        <div className="grid" style={{ gap: 8 }}>
          <label className="row"><input type="checkbox" checked={f.show_prices} onChange={e => setF({ ...f, show_prices: e.target.checked })} style={{ width: 'auto' }} /> Show costs / prices</label>
          <label className="row"><input type="checkbox" checked={f.show_notes} onChange={e => setF({ ...f, show_notes: e.target.checked })} style={{ width: 'auto' }} /> Show private notes</label>
          <label className="row"><input type="checkbox" checked={f.show_fuel} onChange={e => setF({ ...f, show_fuel: e.target.checked })} style={{ width: 'auto' }} /> Show fuel history</label>
        </div>
        <div className="form-actions"><button type="button" className="btn" onClick={onClose}>Cancel</button><button className="btn primary" disabled={busy}>Create link</button></div>
      </form>
    </Modal>
  )
}
