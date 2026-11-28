import { useEffect, useRef, useState } from 'react'
import { api, uploadForm, V1 } from '../lib/api'
import type { ContactResult, Doc, ReceiptScanResult, SplitGroup, Vehicle, VehicleSpecs } from '../lib/types'
import { fmtBytes, fmtDate } from '../lib/format'
import { Field, Loading, Modal, Segmented, useToast } from './ui'
import { Money } from './Money'
import { Icon } from './icons'

// ---------- Glovebox / Quick Specs Modal ----------

export function SpecsModal({ vehicle, onClose, onSaved }: { vehicle: Vehicle; onClose: () => void; onSaved: (v: Vehicle) => void }) {
  const { toast } = useToast()
  const [sp, setSp] = useState<VehicleSpecs>({ ...(vehicle.specs || {}), custom: [...(vehicle.specs?.custom || [])] })
  const [busy, setBusy] = useState(false)
  const [contacts, setContacts] = useState<ContactResult[]>([])
  const [cQuery, setCQuery] = useState('')

  useEffect(() => {
    if (cQuery.trim().length < 2) { setContacts([]); return }
    const t = setTimeout(() => {
      api.get<{ contacts: ContactResult[] }>(`${V1}/contacts/search?q=${encodeURIComponent(cQuery)}`)
        .then(r => setContacts(r.contacts || [])).catch(() => setContacts([]))
    }, 250)
    return () => clearTimeout(t)
  }, [cQuery])

  const set = (k: keyof VehicleSpecs, v: unknown) => setSp(x => ({ ...x, [k]: v }))
  const save = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true)
    const cleaned: VehicleSpecs = { ...sp, custom: (sp.custom || []).filter(c => c.label.trim() && c.value.trim()) }
    try {
      const updated = await api.put<Vehicle>(`${V1}/vehicles/${vehicle.id}`, { specs: cleaned })
      toast('Glovebox specs saved')
      onSaved(updated)
    } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  const custom = sp.custom || []
  return (
    <Modal title="Glovebox & quick specs" onClose={onClose} size="lg">
      <form onSubmit={save} className="grid" style={{ gap: 14 }}>
        <div className="three-col tight">
          <Field label="Tyre size"><input value={sp.tyre_size || ''} onChange={e => set('tyre_size', e.target.value)} placeholder="205/45 R16" /></Field>
          <Field label="Pressure (front)"><input value={sp.tyre_pressure_front || ''} onChange={e => set('tyre_pressure_front', e.target.value)} placeholder="2.2 bar" /></Field>
          <Field label="Pressure (rear)"><input value={sp.tyre_pressure_rear || ''} onChange={e => set('tyre_pressure_rear', e.target.value)} placeholder="2.1 bar" /></Field>
        </div>
        <div className="three-col tight">
          <Field label="Oil viscosity"><input value={sp.oil_viscosity || ''} onChange={e => set('oil_viscosity', e.target.value)} placeholder="5W-30" /></Field>
          <Field label="Oil capacity"><input value={sp.oil_capacity || ''} onChange={e => set('oil_capacity', e.target.value)} placeholder="4.3 L" /></Field>
          <Field label="Oil spec"><input value={sp.oil_spec || ''} onChange={e => set('oil_spec', e.target.value)} placeholder="VW 507.00" /></Field>
        </div>
        <div className="three-col tight">
          <Field label="Wipers (front)"><input value={sp.wiper_front || ''} onChange={e => set('wiper_front', e.target.value)} placeholder="530 / 530 mm" /></Field>
          <Field label="Wiper (rear)"><input value={sp.wiper_rear || ''} onChange={e => set('wiper_rear', e.target.value)} placeholder="400 mm" /></Field>
          <Field label="Battery"><input value={sp.battery_spec || ''} onChange={e => set('battery_spec', e.target.value)} placeholder="12V 74Ah 680A" /></Field>
        </div>
        <div className="three-col tight">
          <Field label="Headlight bulb"><input value={sp.bulb_headlight || ''} onChange={e => set('bulb_headlight', e.target.value)} placeholder="H7" /></Field>
          <Field label="Brake / tail bulb"><input value={sp.bulb_brake || ''} onChange={e => set('bulb_brake', e.target.value)} placeholder="P21/5W" /></Field>
          <Field label="Coolant / Engine code"><input value={sp.coolant_spec || ''} onChange={e => set('coolant_spec', e.target.value)} placeholder="G13 · CAYC" /></Field>
        </div>
        <div className="three-col tight">
          <Field label="Insurance company"><input value={sp.insurance_company || ''} onChange={e => set('insurance_company', e.target.value)} placeholder="Dunav Osiguranje" /></Field>
          <Field label="Policy number"><input value={sp.insurance_policy || ''} onChange={e => set('insurance_policy', e.target.value)} className="mono" /></Field>
          <Field label="Roadside phone"><input value={sp.roadside_phone || ''} onChange={e => set('roadside_phone', e.target.value)} placeholder="+387 ..." /></Field>
        </div>
        <div className="two-col tight">
          <Field label="Mechanic / workshop" help="Type to search Pocket Contacts">
            <input value={sp.mechanic_name || ''} onChange={e => { set('mechanic_name', e.target.value); setCQuery(e.target.value) }} placeholder="Zeljo" />
            {contacts.length > 0 && <div className="contact-pop">{contacts.slice(0, 5).map(c => (
              <button key={c.id} type="button" className="contact-opt" onClick={() => { setSp(x => ({ ...x, mechanic_name: c.company ? `${c.name} (${c.company})` : c.name, mechanic_phone: c.phone || x.mechanic_phone })); setContacts([]) }}>
                <b>{c.name}</b>{c.company && <span className="muted"> · {c.company}</span>}{c.phone && <span className="muted small"> · {c.phone}</span>}
              </button>
            ))}</div>}
          </Field>
          <Field label="Mechanic phone"><input value={sp.mechanic_phone || ''} onChange={e => set('mechanic_phone', e.target.value)} placeholder="+387 ..." /></Field>
        </div>
        <Field group label="Custom glovebox notes">
          <div className="grid" style={{ gap: 6 }}>
            {custom.map((pair, i) => (
              <div key={i} className="row" style={{ gap: 6 }}>
                <input value={pair.label} onChange={e => set('custom', custom.map((p, j) => j === i ? { ...p, label: e.target.value } : p))} placeholder="Label (e.g. Paint code)" />
                <input value={pair.value} onChange={e => set('custom', custom.map((p, j) => j === i ? { ...p, value: e.target.value } : p))} placeholder="Value (e.g. LF9R)" />
                <button type="button" className="btn ghost sm" onClick={() => set('custom', custom.filter((_, j) => j !== i))}><Icon name="x" size={14} /></button>
              </div>
            ))}
            <div><button type="button" className="btn sm" onClick={() => set('custom', [...custom, { label: '', value: '' }])}>+ Add field</button></div>
          </div>
        </Field>
        <div className="form-actions"><button type="button" className="btn" onClick={onClose}>Cancel</button><button className="btn primary" disabled={busy}>Save specs</button></div>
      </form>
    </Modal>
  )
}

// ---------- Receipt Scanner & Linked Documents Widget ----------

export function ReceiptAttachmentBar({
  vehicleId, linkKind, linkId, pendingFiles, onPendingChange, onScanned,
}: {
  vehicleId: number
  linkKind: 'fuel' | 'record'
  linkId?: number
  pendingFiles: File[]
  onPendingChange: (files: File[]) => void
  onScanned?: (res: ReceiptScanResult) => void
}) {
  const { toast } = useToast()
  const [docs, setDocs] = useState<Doc[]>([])
  const [scanning, setScanning] = useState(false)
  const scanRef = useRef<HTMLInputElement>(null)
  const attachRef = useRef<HTMLInputElement>(null)

  const loadDocs = () => {
    if (!linkId) return
    api.get<Doc[]>(`${V1}/vehicles/${vehicleId}/documents?link_kind=${linkKind}&link_id=${linkId}`)
      .then(setDocs).catch(() => {})
  }
  useEffect(() => { loadDocs() }, [vehicleId, linkKind, linkId]) // eslint-disable-line react-hooks/exhaustive-deps

  const handleScan = async (file: File) => {
    setScanning(true)
    try {
      const res = await uploadForm<ReceiptScanResult>(`${V1}/vehicles/${vehicleId}/receipt/scan`, file)
      if (linkId) {
        await uploadForm(`${V1}/vehicles/${vehicleId}/documents`, file, {
          name: file.name.replace(/\.[^.]+$/, '') || 'Receipt', kind: 'receipt', link_kind: linkKind, link_id: String(linkId),
        })
        loadDocs()
      } else {
        onPendingChange([...pendingFiles, file])
      }
      if (onScanned) onScanned(res)
      if (res.cost || res.volume || res.station || res.date) {
        toast('Receipt scanned & fields filled')
      } else if (res.warnings?.length) {
        toast(res.warnings[0])
      } else {
        toast('Receipt attached (no numbers detected)')
      }
    } catch (e) { toast((e as Error).message, 'err') } finally { setScanning(false) }
  }

  const handleAttach = async (files: FileList) => {
    const arr = Array.from(files)
    if (linkId) {
      try {
        for (const f of arr) {
          await uploadForm(`${V1}/vehicles/${vehicleId}/documents`, f, {
            name: f.name.replace(/\.[^.]+$/, '') || 'Receipt', kind: 'receipt', link_kind: linkKind, link_id: String(linkId),
          })
        }
        toast('Receipt attached')
        loadDocs()
      } catch (e) { toast((e as Error).message, 'err') }
    } else {
      onPendingChange([...pendingFiles, ...arr])
    }
  }

  const removeDoc = async (d: Doc) => {
    try {
      await api.del(`${V1}/vehicles/${vehicleId}/documents/${d.id}`)
      loadDocs()
    } catch (e) { toast((e as Error).message, 'err') }
  }

  return (
    <div className="receipt-bar">
      <div className="row" style={{ gap: 8, flexWrap: 'wrap' }}>
        <input ref={scanRef} type="file" accept="image/*,.pdf,.txt" capture="environment" hidden onChange={e => { const f = e.target.files?.[0]; e.target.value = ''; if (f) handleScan(f) }} />
        <input ref={attachRef} type="file" accept="image/*,.pdf" multiple hidden onChange={e => { if (e.target.files?.length) handleAttach(e.target.files); e.target.value = '' }} />
        <button type="button" className="btn sm" onClick={() => scanRef.current?.click()} disabled={scanning}>
          <Icon name="camera" size={14} />{scanning ? 'Scanning…' : 'Scan receipt'}
        </button>
        <button type="button" className="btn ghost sm" onClick={() => attachRef.current?.click()}>
          <Icon name="paperclip" size={14} />Attach file
        </button>
      </div>
      {(docs.length > 0 || pendingFiles.length > 0) && (
        <div className="receipt-chips mt-sm">
          {docs.map(d => (
            <span key={d.id} className="receipt-chip">
              <a href={`${V1}/vehicles/${vehicleId}/documents/${d.id}/file`} target="_blank" rel="noreferrer">
                <Icon name="paperclip" size={12} /> {d.name} <span className="muted">({fmtBytes(d.bytes)})</span>
              </a>
              <button type="button" className="icon-btn" onClick={() => removeDoc(d)} title="Delete receipt"><Icon name="x" size={12} /></button>
            </span>
          ))}
          {pendingFiles.map((f, i) => (
            <span key={i} className="receipt-chip pending">
              <Icon name="paperclip" size={12} /> {f.name} <span className="muted">(attaches on save)</span>
              <button type="button" className="icon-btn" onClick={() => onPendingChange(pendingFiles.filter((_, j) => j !== i))}><Icon name="x" size={12} /></button>
            </span>
          ))}
        </div>
      )}
    </div>
  )
}

export async function uploadPendingReceipts(vehicleId: number, linkKind: 'fuel' | 'record', linkId: number, files: File[]) {
  for (const f of files) {
    await uploadForm(`${V1}/vehicles/${vehicleId}/documents`, f, {
      name: f.name.replace(/\.[^.]+$/, '') || 'Receipt',
      kind: 'receipt',
      link_kind: linkKind,
      link_id: String(linkId),
    })
  }
}

export function LinkedDocsPreview({ vehicleId, linkKind, linkId }: { vehicleId: number; linkKind: 'fuel' | 'record'; linkId: number }) {
  const [docs, setDocs] = useState<Doc[] | null>(null)
  useEffect(() => {
    api.get<Doc[]>(`${V1}/vehicles/${vehicleId}/documents?link_kind=${linkKind}&link_id=${linkId}`)
      .then(setDocs).catch(() => setDocs([]))
  }, [vehicleId, linkKind, linkId])
  if (!docs || docs.length === 0) return null
  return (
    <div className="receipt-chips mt-sm">
      {docs.map(d => (
        <a key={d.id} className="receipt-chip" href={`${V1}/vehicles/${vehicleId}/documents/${d.id}/file`} target="_blank" rel="noreferrer">
          <Icon name="paperclip" size={12} /> {d.name} <span className="muted">({fmtBytes(d.bytes)})</span>
        </a>
      ))}
    </div>
  )
}

// ---------- Starter Reminder Pack Modal ----------

const STARTER_PACK = [
  { key: 'oil', title: 'Oil & filter change', hint: 'Every 1 year or 10,000 km' },
  { key: 'registration', title: 'Registration & inspection', hint: 'Yearly (30 d warning)' },
  { key: 'tyres', title: 'Seasonal tyre swap', hint: 'Every 6 months' },
  { key: 'timing_belt', title: 'Timing belt & water pump', hint: 'Every 5 years or 90,000 km' },
  { key: 'brake_fluid', title: 'Brake fluid flush', hint: 'Every 2 years or 40,000 km' },
  { key: 'filters', title: 'Air & cabin filters', hint: 'Every 1 year or 15,000 km' },
  { key: 'insurance', title: 'Insurance renewal', hint: 'Yearly (30 d warning)' },
]

export function ReminderPackModal({ vehicle, defaultKeys, onClose, onSaved }: { vehicle: Vehicle; defaultKeys?: string[]; onClose: () => void; onSaved: () => void }) {
  const { toast } = useToast()
  const [selected, setSelected] = useState<string[]>(defaultKeys?.length ? defaultKeys : ['oil', 'registration', 'tyres'])
  const [busy, setBusy] = useState(false)
  const toggle = (k: string) => setSelected(s => s.includes(k) ? s.filter(x => x !== k) : [...s, k])
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true)
    try {
      const res = await api.post<{ count: number }>(`${V1}/vehicles/${vehicle.id}/reminders/pack`, { keys: selected })
      toast(res.count > 0 ? `Added ${res.count} reminder${res.count === 1 ? '' : 's'}` : 'Those reminders are already active')
      onSaved()
    } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Modal title="Maintenance starter pack" onClose={onClose}>
      <form onSubmit={submit} className="grid" style={{ gap: 12 }}>
        <p className="muted small">Pick the recurring reminders you want to add. Any reminder you already have for that category is skipped automatically.</p>
        <div className="grid" style={{ gap: 8 }}>
          {STARTER_PACK.map(item => (
            <label key={item.key} className="pack-row">
              <input type="checkbox" checked={selected.includes(item.key)} onChange={() => toggle(item.key)} style={{ width: 'auto' }} />
              <span><b>{item.title}</b><div className="muted small">{item.hint}</div></span>
            </label>
          ))}
        </div>
        <div className="form-actions">
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
          <button className="btn primary" disabled={busy || selected.length === 0}>{busy ? 'Adding…' : `Add ${selected.length} selected`}</button>
        </div>
      </form>
    </Modal>
  )
}

// ---------- Pocket Money Reconciliation Modal ----------

interface ReconcileResp {
  connected: boolean; error?: string; url?: string; tag?: string; query?: string; linked_count?: number
  suggested_matches: {
    garage_kind: 'fuel' | 'record'; garage_id: number; garage_date: string; garage_title: string; garage_cost: number; currency: string; confidence: string
    money_tx: { id: number; date: string; amount: number; currency: string; description: string; payee: string; notes: string; account_name: string }
  }[]
  unmatched_money: { id: number; date: string; amount: number; currency: string; description: string; payee: string; notes: string; account_name: string }[]
  unlinked_garage: { kind: 'fuel' | 'record'; id: number; date: string; title: string; cost: number; currency: string }[]
}

export function MoneyReconcileModal({ vehicle, onClose, onChanged }: { vehicle: Vehicle; onClose: () => void; onChanged: () => void }) {
  const { toast } = useToast()
  const [tag, setTag] = useState(vehicle.firefly_tag || '')
  const [q, setQ] = useState('')
  const [tab, setTab] = useState<'matches' | 'money' | 'garage'>('matches')
  const [data, setData] = useState<ReconcileResp | null>(null)
  const [loading, setLoading] = useState(true)
  const [busyKey, setBusyKey] = useState('')

  const load = async (t = tag, qq = q) => {
    setLoading(true)
    try {
      const p = new URLSearchParams()
      if (t) p.set('tag', t)
      if (qq) p.set('q', qq)
      const res = await api.get<ReconcileResp>(`${V1}/vehicles/${vehicle.id}/money/reconcile?${p.toString()}`)
      setData(res)
    } catch (e) { toast((e as Error).message, 'err') } finally { setLoading(false) }
  }
  useEffect(() => { load() }, [vehicle.id]) // eslint-disable-line react-hooks/exhaustive-deps

  const linkMatch = async (m: ReconcileResp['suggested_matches'][number]) => {
    const key = `link-${m.garage_kind}-${m.garage_id}`
    setBusyKey(key)
    try {
      await api.post(`${V1}/vehicles/${vehicle.id}/money/link`, { garage_kind: m.garage_kind, garage_id: m.garage_id, money_tx_id: m.money_tx.id })
      toast('Linked without duplicate')
      onChanged()
      load()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusyKey('') }
  }

  const importTx = async (tx: ReconcileResp['unmatched_money'][number], as: 'service' | 'expense') => {
    const key = `imp-${tx.id}`
    setBusyKey(key)
    try {
      await api.post(`${V1}/vehicles/${vehicle.id}/money/import`, {
        as, money_tx_id: tx.id, date: tx.date, amount: tx.amount, currency: tx.currency,
        description: tx.description, payee: tx.payee, notes: tx.notes,
      })
      toast(`Imported as ${as}`)
      onChanged()
      load()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusyKey('') }
  }

  const bookGarage = async (g: ReconcileResp['unlinked_garage'][number]) => {
    const key = `book-${g.kind}-${g.id}`
    setBusyKey(key)
    try {
      const path = g.kind === 'fuel' ? `${V1}/vehicles/${vehicle.id}/fuel/${g.id}/money` : `${V1}/vehicles/${vehicle.id}/records/${g.id}/money`
      await api.post(path, {})
      toast('Booked in Pocket Money')
      onChanged()
      load()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusyKey('') }
  }

  return (
    <Modal title="Reconcile with Pocket Money" onClose={onClose} size="lg">
      <div className="grid" style={{ gap: 12 }}>
        <div className="row" style={{ gap: 8, flexWrap: 'wrap' }}>
          <input value={tag} onChange={e => setTag(e.target.value)} placeholder="Money tag (e.g. skoda)" style={{ maxWidth: 180 }} />
          <input value={q} onChange={e => setQ(e.target.value)} placeholder="or search text…" style={{ flex: 1, minWidth: 160 }} />
          <button className="btn sm" onClick={() => load(tag, q)}>Refresh</button>
        </div>
        {loading ? <Loading /> : !data?.connected ? (
          <div className="callout warn"><Icon name="alert" size={15} /><span>{data?.error || 'Pocket Money read link is not active. Allow transactions:read in Pocket Core or set a token in Settings.'}</span></div>
        ) : (
          <>
            <Segmented value={tab} onChange={setTab} size="sm" options={[
              { value: 'matches', label: `Matches (${data.suggested_matches.length})` },
              { value: 'money', label: `In Money only (${data.unmatched_money.length})` },
              { value: 'garage', label: `In Garage only (${data.unlinked_garage.length})` },
            ]} />
            {tab === 'matches' && (data.suggested_matches.length === 0 ? <p className="muted small">No unlinked date/amount matches found.</p> : (
              <div className="grid" style={{ gap: 8 }}>
                {data.suggested_matches.map(m => (
                  <div key={`${m.garage_kind}-${m.garage_id}`} className="reconcile-row">
                    <div className="grow">
                      <div><b>{m.garage_title}</b> <span className="badge">{m.garage_kind}</span> <span className="muted small">{fmtDate(m.garage_date, false)}</span></div>
                      <div className="muted small">Money #{m.money_tx.id}: {m.money_tx.description || m.money_tx.payee} · {fmtDate(m.money_tx.date, false)}</div>
                    </div>
                    <Money minor={m.garage_cost} code={m.currency} />
                    <button className="btn primary sm" disabled={busyKey === `link-${m.garage_kind}-${m.garage_id}`} onClick={() => linkMatch(m)}>Link</button>
                  </div>
                ))}
              </div>
            ))}
            {tab === 'money' && (data.unmatched_money.length === 0 ? <p className="muted small">No unmatched Pocket Money expenses found for this tag/search.</p> : (
              <div className="grid" style={{ gap: 8 }}>
                {data.unmatched_money.slice(0, 30).map(tx => (
                  <div key={tx.id} className="reconcile-row">
                    <div className="grow">
                      <div><b>{tx.description || tx.payee || `Transaction #${tx.id}`}</b>{tx.payee && tx.description && <span className="muted small"> · {tx.payee}</span>}</div>
                      <div className="muted small">{fmtDate(tx.date, false)}{tx.account_name && ` · ${tx.account_name}`}</div>
                    </div>
                    <Money minor={tx.amount} code={tx.currency} />
                    <div className="row" style={{ gap: 4 }}>
                      <button className="btn sm" disabled={busyKey === `imp-${tx.id}`} onClick={() => importTx(tx, 'service')}>+ Service</button>
                      <button className="btn ghost sm" disabled={busyKey === `imp-${tx.id}`} onClick={() => importTx(tx, 'expense')}>+ Expense</button>
                    </div>
                  </div>
                ))}
              </div>
            ))}
            {tab === 'garage' && (data.unlinked_garage.length === 0 ? <p className="muted small">Every Garage cost is already linked to Pocket Money.</p> : (
              <div className="grid" style={{ gap: 8 }}>
                {data.unlinked_garage.slice(0, 30).map(g => (
                  <div key={`${g.kind}-${g.id}`} className="reconcile-row">
                    <div className="grow">
                      <div><b>{g.title}</b> <span className="badge">{g.kind}</span></div>
                      <div className="muted small">{fmtDate(g.date, false)}</div>
                    </div>
                    <Money minor={g.cost} code={g.currency} />
                    <button className="btn sm" disabled={busyKey === `book-${g.kind}-${g.id}`} onClick={() => bookGarage(g)}>Book in Money</button>
                  </div>
                ))}
              </div>
            ))}
          </>
        )}
        <div className="form-actions"><button className="btn" onClick={onClose}>Done</button></div>
      </div>
    </Modal>
  )
}

// ---------- Pocket Split Modal ----------

export function SplitModal({
  vehicle, kind, entryId, defaultTitle, amount, currency, onClose,
}: {
  vehicle: Vehicle; kind: 'fuel' | 'record'; entryId: number; defaultTitle: string; amount: number; currency: string; onClose: () => void
}) {
  const { toast } = useToast()
  const [groups, setGroups] = useState<SplitGroup[]>([])
  const [loading, setLoading] = useState(true)
  const [err, setErr] = useState('')
  const [groupId, setGroupId] = useState<number>(0)
  const [title, setTitle] = useState(defaultTitle)
  const [notes, setNotes] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    api.get<{ connected: boolean; error?: string; groups: SplitGroup[] }>(`${V1}/split/groups`)
      .then(r => {
        if (!r.connected) setErr(r.error || 'Pocket Split is not connected through Pocket Core.')
        else { setGroups(r.groups || []); if (r.groups?.[0]) setGroupId(r.groups[0].id) }
      })
      .catch(e => setErr((e as Error).message))
      .finally(() => setLoading(false))
  }, [])

  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); if (!groupId) return; setBusy(true)
    try {
      const res = await api.post<{ link: string }>(`${V1}/vehicles/${vehicle.id}/split`, { kind, id: entryId, group_id: groupId, title, notes })
      toast('Shared in Pocket Split')
      if (res.link) window.open(res.link, '_blank', 'noreferrer')
      onClose()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }

  return (
    <Modal title="Split cost in Pocket Split" onClose={onClose}>
      {loading ? <Loading /> : err ? <div className="callout warn"><Icon name="alert" size={15} /><span>{err}</span></div> : groups.length === 0 ? <p className="muted">No groups found in Pocket Split yet.</p> : (
        <form onSubmit={submit} className="grid" style={{ gap: 14 }}>
          <div className="hint-strip"><Icon name="split" size={14} /><span>Splitting <Money minor={amount} code={currency} /> equally across the selected group.</span></div>
          <Field label="Pocket Split group">
            <select value={groupId} onChange={e => setGroupId(Number(e.target.value))}>
              {groups.map(g => <option key={g.id} value={g.id}>{g.name} ({g.currency})</option>)}
            </select>
          </Field>
          <Field label="Title"><input value={title} onChange={e => setTitle(e.target.value)} required /></Field>
          <Field label="Notes (optional)"><input value={notes} onChange={e => setNotes(e.target.value)} placeholder="Road trip to coast" /></Field>
          <div className="form-actions"><button type="button" className="btn" onClick={onClose}>Cancel</button><button className="btn primary" disabled={busy}>{busy ? 'Sending…' : 'Split expense'}</button></div>
        </form>
      )}
    </Modal>
  )
}
