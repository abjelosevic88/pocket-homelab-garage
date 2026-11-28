import { useState } from 'react'
import { api, V1 } from '../../lib/api'
import type { TyreSet, TyreSwap, Vehicle } from '../../lib/types'
import { fmtDate, todayISO } from '../../lib/format'
import { fmtNum, fmtOdo } from '../../lib/units'
import { Card, Confirm, Empty, Field, Loading, Modal, Segmented, useAsync, useToast } from '../../components/ui'
import { AmountInput } from '../../components/Money'
import { MoneyBook, moneyBody, useMoneyStatus, type MoneyChoice } from '../../components/MoneyBook'
import { useVehicle } from './ctx'
import { Icon } from '../../components/icons'

const SEASON_LABEL: Record<string, string> = {
  summer: 'Summer', winter: 'Winter', all_season: 'All-season', track: 'Track', other: 'Other',
}

interface TyresResp { sets: TyreSet[]; swaps: TyreSwap[] }

export default function TyresTab() {
  const { vehicle: v, reload: reloadOv, canEdit } = useVehicle()
  const { toast } = useToast()
  const { data, loading, reload } = useAsync(() => api.get<TyresResp>(`${V1}/vehicles/${v.id}/tyres`), [v.id])
  const [edit, setEdit] = useState<TyreSet | null | 'new'>(null)
  const [mount, setMount] = useState<TyreSet | null>(null)
  const [del, setDel] = useState<TyreSet | null>(null)

  const done = () => { setEdit(null); setMount(null); reload(); reloadOv() }
  const sets = data?.sets || []
  const swaps = data?.swaps || []
  const active = sets.find(s => s.active)

  if (loading && !data) return <Loading />

  return (
    <>
      <div className="toolbar">
        <span className="muted small">Track summer &amp; winter sets, km driven per set, DOT age, tread depth and storage location.</span>
        <span className="spacer" />
        {canEdit && <button className="btn primary sm" onClick={() => setEdit('new')}>+ Add tyre set</button>}
      </div>

      {sets.length === 0 ? (
        <Card><Empty title="No tyre sets yet">{canEdit && 'Add your summer and winter tyres to track km per set, tread wear, DOT age and seasonal swaps.'}</Empty></Card>
      ) : (
        <div className="tyre-grid mb">
          {sets.map(t => {
            const treadWarn = t.tread_mm > 0 && ((t.season === 'winter' && t.tread_mm < 4) || t.tread_mm < 2.5)
            const ageWarn = t.age_years >= 6
            return (
              <div key={t.id} className={`tyre-card ${t.active ? 'active' : ''}`}>
                <div className="row" style={{ justifyContent: 'space-between', alignItems: 'flex-start', gap: 8 }}>
                  <div>
                    <div className="row" style={{ gap: 6, flexWrap: 'wrap' }}>
                      <b>{t.name}</b>
                      <span className={`badge ${t.active ? 'cat' : ''}`}>{SEASON_LABEL[t.season] || t.season}</span>
                      {t.active && <span className="badge ok-badge">Mounted</span>}
                    </div>
                    <div className="muted small mt-xs">{[t.brand, t.model, t.size].filter(Boolean).join(' · ') || 'No size recorded'}</div>
                  </div>
                </div>
                <div className="tyre-metrics">
                  <div><span className="muted small">Driven</span><b>{fmtNum(t.total_km)} {v.odometer_unit}</b></div>
                  <div><span className="muted small">Tread</span><b className={treadWarn ? 'bad' : ''}>{t.tread_mm > 0 ? `${t.tread_mm.toFixed(1)} mm` : '—'}</b></div>
                  <div><span className="muted small">DOT / Age</span><b className={ageWarn ? 'bad' : ''}>{t.dot || '—'}{t.age_years > 0 ? ` (${t.age_years.toFixed(1)}y)` : ''}</b></div>
                </div>
                <div className="muted small">
                  {t.active
                    ? <>Mounted {t.mounted_at ? fmtDate(t.mounted_at, false) : ''}{t.mounted_odo > 0 ? ` at ${fmtOdo(t.mounted_odo, v.odometer_unit)}` : ''}</>
                    : <>{t.storage_location ? `Stored: ${t.storage_location}` : 'In storage'}</>}
                </div>
                {(treadWarn || ageWarn) && (
                  <div className="small bad">
                    {treadWarn && <>Low tread ({t.tread_mm.toFixed(1)} mm). </>}
                    {ageWarn && <>Tyres are {t.age_years.toFixed(1)} years old — check rubber condition.</>}
                  </div>
                )}
                {t.notes && <div className="muted small">{t.notes}</div>}
                {canEdit && (
                  <div className="row mt-xs" style={{ gap: 6, flexWrap: 'wrap' }}>
                    {!t.active && <button className="btn primary sm" onClick={() => setMount(t)}>Mount now</button>}
                    {t.active && <button className="btn sm" onClick={() => setMount(t)}>Log tread check</button>}
                    <button className="btn ghost sm" onClick={() => setEdit(t)}>Edit</button>
                    <button className="btn ghost sm icon-only danger-text" onClick={() => setDel(t)} title="Delete"><Icon name="trash" size={14} /></button>
                  </div>
                )}
              </div>
            )
          })}
        </div>
      )}

      {swaps.length > 0 && (
        <Card title="Swap & tread history" flush>
          <table className="table compact">
            <thead><tr><th>Date</th><th>Tyre set</th><th className="num">Odometer</th><th className="num">Tread</th><th>Notes</th></tr></thead>
            <tbody>
              {swaps.map(sw => (
                <tr key={sw.id}>
                  <td>{fmtDate(sw.date)}</td>
                  <td><b>{sw.set_name || `#${sw.tyre_set_id}`}</b> <span className="badge">{SEASON_LABEL[sw.season] || sw.season}</span></td>
                  <td className="num">{sw.odometer > 0 ? fmtOdo(sw.odometer, v.odometer_unit, false) : '—'}</td>
                  <td className="num">{sw.tread_mm > 0 ? `${sw.tread_mm.toFixed(1)} mm` : '—'}</td>
                  <td className="muted small">{sw.notes}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}

      {!active && sets.length > 0 && <p className="muted small mt">Tip: click <b>Mount now</b> on the set currently on the car so Pocket Garage counts kilometres on it automatically.</p>}
      {edit && <TyreModal vehicle={v} tyre={edit === 'new' ? undefined : edit} onClose={() => setEdit(null)} onSaved={done} />}
      {mount && <MountTyreModal vehicle={v} tyre={mount} onClose={() => setMount(null)} onSaved={done} />}
      {del && <Confirm title={`Delete “${del.name}”?`} message="Its swap log entries are deleted too." onCancel={() => setDel(null)} onConfirm={async () => { await api.del(`${V1}/vehicles/${v.id}/tyres/${del.id}`); toast('Deleted'); setDel(null); reload(); reloadOv() }} />}
    </>
  )
}

function TyreModal({ vehicle, tyre, onClose, onSaved }: { vehicle: Vehicle; tyre?: TyreSet; onClose: () => void; onSaved: () => void }) {
  const { toast } = useToast()
  const [f, setF] = useState({
    name: tyre?.name || '', season: tyre?.season || 'summer', brand: tyre?.brand || '', model: tyre?.model || '',
    size: tyre?.size || vehicle.specs?.tyre_size || '', dot: tyre?.dot || '', purchase_date: tyre?.purchase_date || '',
    purchase_price: tyre?.purchase_price ?? null as number | null, currency: tyre?.currency || vehicle.currency,
    tread_mm: tyre?.tread_mm || 0, storage_location: tyre?.storage_location || '', active: tyre?.active ?? false,
    mounted_at: tyre?.mounted_at || todayISO(), mounted_odo: tyre?.mounted_odo || Math.round(vehicle.summary?.odometer_estimate || 0),
    accumulated_km: tyre?.accumulated_km || 0, notes: tyre?.notes || '',
  })
  const [busy, setBusy] = useState(false)
  const set = (k: string, v: unknown) => setF(x => ({ ...x, [k]: v }))
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true)
    const body = { ...f, purchase_price: f.purchase_price || 0 }
    try {
      if (tyre) await api.put(`${V1}/vehicles/${vehicle.id}/tyres/${tyre.id}`, body)
      else await api.post(`${V1}/vehicles/${vehicle.id}/tyres`, body)
      toast(tyre ? 'Tyre set saved' : 'Tyre set added')
      onSaved()
    } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Modal title={tyre ? 'Edit tyre set' : 'Add tyre set'} onClose={onClose} size="lg">
      <form onSubmit={submit} className="grid" style={{ gap: 14 }}>
        <Field group label="Season">
          <Segmented value={f.season} onChange={v => set('season', v)} size="sm" options={[
            { value: 'summer', label: 'Summer' }, { value: 'winter', label: 'Winter' },
            { value: 'all_season', label: 'All-season' }, { value: 'track', label: 'Track' }, { value: 'other', label: 'Other' },
          ]} />
        </Field>
        <div className="three-col tight">
          <Field label="Name"><input value={f.name} onChange={e => set('name', e.target.value)} placeholder="Summer 16&quot;" autoFocus /></Field>
          <Field label="Brand"><input value={f.brand} onChange={e => set('brand', e.target.value)} placeholder="Sava" /></Field>
          <Field label="Model"><input value={f.model} onChange={e => set('model', e.target.value)} placeholder="Intensa UHP 2" /></Field>
        </div>
        <div className="three-col tight">
          <Field label="Size"><input value={f.size} onChange={e => set('size', e.target.value)} placeholder="205/45 R16" /></Field>
          <Field label="DOT (WWYY)" help="4 digits on sidewall, e.g. 2422"><input value={f.dot} onChange={e => set('dot', e.target.value)} placeholder="2422" maxLength={4} className="mono" /></Field>
          <Field label="Tread depth (mm)"><input type="number" step="0.1" value={f.tread_mm || ''} onChange={e => set('tread_mm', Number(e.target.value))} placeholder="7.0" /></Field>
        </div>
        <div className="three-col tight">
          <Field label="Bought on"><input type="date" value={f.purchase_date} onChange={e => set('purchase_date', e.target.value)} /></Field>
          <Field label="Purchase cost"><AmountInput amount={f.purchase_price} currency={f.currency} onAmount={m => set('purchase_price', m)} onCurrency={c => set('currency', c)} /></Field>
          <Field label="Storage location"><input value={f.storage_location} onChange={e => set('storage_location', e.target.value)} placeholder="Garage shelf / hotel" /></Field>
        </div>
        <div className="two-col tight">
          <Field label={`Prior ${vehicle.odometer_unit} on this set`}><input type="number" value={f.accumulated_km || ''} onChange={e => set('accumulated_km', Number(e.target.value))} /></Field>
          <Field group label="Status"><label className="row" style={{ paddingTop: 8 }}><input type="checkbox" checked={f.active} onChange={e => set('active', e.target.checked)} style={{ width: 'auto' }} /> Currently mounted on vehicle</label></Field>
        </div>
        {f.active && (
          <div className="two-col tight">
            <Field label="Mounted on"><input type="date" value={f.mounted_at} onChange={e => set('mounted_at', e.target.value)} /></Field>
            <Field label={`Mounted at odometer (${vehicle.odometer_unit})`}><input type="number" value={f.mounted_odo || ''} onChange={e => set('mounted_odo', Number(e.target.value))} /></Field>
          </div>
        )}
        <Field label="Notes"><textarea rows={2} value={f.notes} onChange={e => set('notes', e.target.value)} /></Field>
        <div className="form-actions"><button type="button" className="btn" onClick={onClose}>Cancel</button><button className="btn primary" disabled={busy}>Save</button></div>
      </form>
    </Modal>
  )
}

function MountTyreModal({ vehicle, tyre, onClose, onSaved }: { vehicle: Vehicle; tyre: TyreSet; onClose: () => void; onSaved: () => void }) {
  const { toast } = useToast()
  const ms = useMoneyStatus(vehicle.id)
  const [mc, setMc] = useState<MoneyChoice | null>(null)
  const [f, setF] = useState({
    date: todayISO(), odometer: Math.round(vehicle.summary?.odometer_estimate || 0),
    tread_mm: tyre.tread_mm || 0, notes: '', log_record: !tyre.active,
    cost: null as number | null, currency: vehicle.currency, vendor: '',
  })
  const [busy, setBusy] = useState(false)
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true)
    try {
      await api.post(`${V1}/vehicles/${vehicle.id}/tyres/${tyre.id}/mount`, { ...f, cost: f.cost || 0, ...moneyBody(f.log_record ? mc : null) })
      toast(tyre.active ? 'Tread check logged' : `${tyre.name} mounted`)
      onSaved()
    } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Modal title={tyre.active ? `Tread check: ${tyre.name}` : `Mount ${tyre.name}`} onClose={onClose}>
      <form onSubmit={submit} className="grid" style={{ gap: 14 }}>
        <div className="three-col tight">
          <Field label="Date"><input type="date" value={f.date} onChange={e => setF({ ...f, date: e.target.value })} required /></Field>
          <Field label={`Odometer (${vehicle.odometer_unit})`}><input type="number" value={f.odometer || ''} onChange={e => setF({ ...f, odometer: Number(e.target.value) })} required /></Field>
          <Field label="Tread (mm)"><input type="number" step="0.1" value={f.tread_mm || ''} onChange={e => setF({ ...f, tread_mm: Number(e.target.value) })} /></Field>
        </div>
        <Field label="Notes"><input value={f.notes} onChange={e => setF({ ...f, notes: e.target.value })} placeholder="Balanced, rotated front/rear" /></Field>
        {!tyre.active && (
          <>
            <label className="row"><input type="checkbox" checked={f.log_record} onChange={e => setF({ ...f, log_record: e.target.checked })} style={{ width: 'auto' }} /> Also log a tyre swap service record &amp; roll forward tyre reminder</label>
            {f.log_record && (
              <>
                <div className="two-col tight">
                  <Field label="Cost (optional)"><AmountInput amount={f.cost} currency={f.currency} onAmount={m => setF({ ...f, cost: m })} onCurrency={c => setF({ ...f, currency: c })} /></Field>
                  <Field label="Tyre shop / vendor"><input value={f.vendor} onChange={e => setF({ ...f, vendor: e.target.value })} placeholder="Vulkanizer" /></Field>
                </div>
                <MoneyBook status={ms} value={mc} onChange={setMc} hasCost={!!f.cost} />
              </>
            )}
          </>
        )}
        <div className="form-actions"><button type="button" className="btn" onClick={onClose}>Cancel</button><button className="btn primary" disabled={busy}>Save</button></div>
      </form>
    </Modal>
  )
}
