import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api, V1 } from '../../lib/api'
import { useApp } from '../../lib/app-context'
import type { FleetReport, MonthlyCost, TCOSummary, YearlyCost } from '../../lib/types'
import { KIND_LABEL, SERIES_ORDER } from '../../lib/types'
import { fmtDate } from '../../lib/format'
import { fmtEcon, fmtNum, fmtPricePer, fmtVol } from '../../lib/units'
import { Card, Field, Loading, Modal, Segmented, useAsync, useToast } from '../../components/ui'
import { Money, MoneyInput } from '../../components/Money'
import { CostBars, HBars, Line } from '../../components/Charts'
import { useVehicle } from './ctx'
import { Icon } from '../../components/icons'

interface Report {
  months: MonthlyCost[]; years: YearlyCost[]; stations: { station: string; fills: number; volume: number; cost: number; price_per: number }[]
  fuel: { date: string; odometer: number; economy: number; price_per: number; volume: number; cost_home: number; distance: number }[]
  odometer: { date: string; reading: number }[]; categories: Record<string, number>; dawarich_days: { date: string; km: number }[]; currency: string
  tco?: TCOSummary
}

export default function Reports() {
  const { vehicle: v, reload: reloadOv, canEdit } = useVehicle()
  const { settings, currencies, vehicles } = useApp()
  const { toast } = useToast()
  const [scope, setScope] = useState<'vehicle' | 'fleet'>('vehicle')
  const [months, setMonths] = useState(24)
  const [valModal, setValModal] = useState(false)
  const [estVal, setEstVal] = useState(v.estimated_value || 0)
  const [savingVal, setSavingVal] = useState(false)

  const { data, loading, reload } = useAsync(() => api.get<Report>(`${V1}/vehicles/${v.id}/reports?months=${months}`), [v.id, months])
  const { data: fleet, loading: fleetLoading } = useAsync(
    () => scope === 'fleet' ? api.get<FleetReport>(`${V1}/reports/fleet`) : Promise.resolve(null),
    [scope],
  )
  const u = settings!
  const dec = currencies.find(c => c.code === v.currency)?.decimals ?? 2

  const saveValue = async (e: React.FormEvent) => {
    e.preventDefault(); setSavingVal(true)
    try {
      await api.put(`${V1}/vehicles/${v.id}`, { estimated_value: estVal })
      toast('Estimated value saved')
      setValModal(false); reload(); reloadOv()
    } catch (err) { toast((err as Error).message, 'err') } finally { setSavingVal(false) }
  }

  if (scope === 'fleet') {
    const fDec = currencies.find(c => c.code === (fleet?.currency || u.home_currency))?.decimals ?? 2
    return (
      <>
        <div className="toolbar">
          <Segmented value={scope} onChange={setScope} size="sm" options={[{ value: 'vehicle', label: v.display_name }, { value: 'fleet', label: `All vehicles (${vehicles.length})` }]} />
          <span className="spacer" />
          <span className="muted small">Converted to {fleet?.currency || u.home_currency}</span>
        </div>
        {fleetLoading && !fleet ? <Loading /> : fleet && (
          <>
            <div className="stats">
              <div className="stat"><div className="n"><Money minor={fleet.totals.year} code={fleet.currency} compact /></div><div className="l">fleet spend this year</div></div>
              <div className="stat"><div className="n"><Money minor={fleet.totals.running} code={fleet.currency} compact /></div><div className="l">lifetime running costs</div></div>
              <div className="stat"><div className="n"><Money minor={fleet.totals.depreciation} code={fleet.currency} compact /></div><div className="l">tracked depreciation</div></div>
              <div className="stat"><div className="n"><Money minor={fleet.totals.true_total} code={fleet.currency} compact /></div><div className="l">true total TCO</div></div>
            </div>
            <Card title="Cross-vehicle comparison" flush>
              <table className="table compact">
                <thead><tr><th>Vehicle</th><th className="num">Odometer</th><th className="num">Economy</th><th className="num">This year</th><th className="num">Running</th><th className="num">Depreciation</th><th className="num">True TCO</th><th className="num">per km</th></tr></thead>
                <tbody>
                  {fleet.vehicles.map(row => (
                    <tr key={row.id}>
                      <td><Link to={`/vehicles/${row.id}/reports`}><b>{row.name}</b></Link>{row.status !== 'active' && <span className="badge" style={{ marginLeft: 6 }}>{row.status}</span>}</td>
                      <td className="num">{fmtNum(row.odometer)} {row.odometer_unit}</td>
                      <td className="num">{row.economy > 0 ? fmtEcon(row.economy, u, row.odometer_unit) : '—'}</td>
                      <td className="num"><Money minor={row.year_home} code={fleet.currency} compact /></td>
                      <td className="num"><Money minor={row.running_home} code={fleet.currency} compact /></td>
                      <td className="num">{row.has_depreciation ? <Money minor={row.depreciation_home} code={fleet.currency} compact /> : <span className="muted">—</span>}</td>
                      <td className="num"><b><Money minor={row.true_total_home} code={fleet.currency} compact /></b></td>
                      <td className="num muted">{row.cost_per_km_home > 0 ? `${(row.cost_per_km_home / Math.pow(10, fDec)).toFixed(2)}` : '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </Card>
          </>
        )}
      </>
    )
  }

  if (loading && !data) return <Loading />
  if (!data) return null
  const kinds = SERIES_ORDER.filter(k => data.years.some(y => (y.by_kind[k] || 0) > 0))
  const econ = data.fuel.filter(f => f.economy > 0).map(f => ({ x: fmtDate(f.date, false), y: f.economy, label: `${fmtNum(f.distance)} ${v.odometer_unit}` }))
  const price = data.fuel.filter(f => f.volume > 0).map(f => ({ x: fmtDate(f.date, false), y: f.price_per }))
  const totalDays = data.dawarich_days.reduce((a, d) => a + d.km, 0)
  const tco = data.tco

  return (
    <>
      <div className="toolbar">
        <Segmented value={scope} onChange={setScope} size="sm" options={[{ value: 'vehicle', label: v.display_name }, { value: 'fleet', label: `All vehicles (${vehicles.length})` }]} />
        <span className="spacer" />
        <a className="btn sm" href={`${V1}/vehicles/${v.id}/service-book`} target="_blank" rel="noreferrer"><Icon name="printer" size={14} />PDF Service Book</a>
      </div>

      {tco && (
        <Card title="Total Cost of Ownership (TCO)" className="mb" actions={canEdit && v.status !== 'sold' && <button className="btn ghost sm" onClick={() => { setEstVal(v.estimated_value || 0); setValModal(true) }}><Icon name="edit" size={14} />{v.estimated_value > 0 ? 'Update resale value' : 'Set resale value'}</button>}>
          <div className="stats" style={{ marginBottom: 0 }}>
            <div className="stat">
              <div className="n"><Money minor={tco.running_total} code={v.currency} compact /></div>
              <div className="l">running costs{tco.running_per_month > 0 && <> · <Money minor={tco.running_per_month} code={v.currency} compact />/mo</>}</div>
            </div>
            <div className="stat">
              <div className="n">{tco.has_depreciation ? <Money minor={tco.depreciation} code={v.currency} compact /> : '—'}</div>
              <div className="l">{tco.has_depreciation ? <>depreciation (<Money minor={tco.purchase_price} code={v.currency} compact /> → <Money minor={tco.current_value} code={v.currency} compact />)</> : 'set purchase & current value'}</div>
            </div>
            <div className="stat">
              <div className="n"><Money minor={tco.true_total} code={v.currency} compact /></div>
              <div className="l">true TCO{tco.true_per_month > 0 && <> · <Money minor={tco.true_per_month} code={v.currency} compact />/mo{tco.owned_months > 0 ? ` (${tco.owned_months} mo)` : ''}</>}</div>
            </div>
            <div className="stat">
              <div className="n">{tco.true_per_km > 0 ? `${(tco.true_per_km / Math.pow(10, dec)).toFixed(2)}` : '—'}<span className="muted" style={{ fontSize: 13 }}> {v.currency}/{v.odometer_unit}</span></div>
              <div className="l">true per {v.odometer_unit}{tco.running_per_km > 0 && tco.has_depreciation ? ` · running ${(tco.running_per_km / Math.pow(10, dec)).toFixed(2)}` : ''}</div>
            </div>
          </div>
        </Card>
      )}

      <Card title="Costs per month" actions={<Segmented value={months} onChange={setMonths} options={[{ value: 12, label: '12 m' }, { value: 24, label: '24 m' }, { value: 60, label: '5 y' }]} size="sm" />} className="mb">
        <CostBars data={data.months} currency={v.currency} decimals={dec} height={200} />
      </Card>
      <Card title="Per year" className="mb" flush>
        <table className="table compact">
          <thead><tr><th>Year</th>{kinds.map(k => <th key={k} className="num">{KIND_LABEL[k]}</th>)}<th className="num">Total</th><th className="num">{v.odometer_unit}</th><th className="num">per {v.odometer_unit}</th><th className="num">Fills</th><th className="num">Volume</th></tr></thead>
          <tbody>{[...data.years].reverse().map(y => <tr key={y.year}><td><b>{y.year}</b></td>{kinds.map(k => <td key={k} className="num">{y.by_kind[k] ? <Money minor={y.by_kind[k]} code={v.currency} compact /> : <span className="muted">—</span>}</td>)}<td className="num"><b><Money minor={y.total} code={v.currency} compact /></b></td><td className="num">{y.km > 0 ? fmtNum(y.km) : '—'}</td><td className="num muted">{y.km > 0 ? (y.total / y.km / Math.pow(10, dec)).toFixed(2) : '—'}</td><td className="num">{y.fills || '—'}</td><td className="num">{y.volume > 0 ? fmtVol(y.volume, u, 0) : '—'}</td></tr>)}</tbody>
        </table>
      </Card>
      <div className="two-col mb">
        <Card title="Where the money went"><HBars rows={Object.entries(data.categories).map(([label, value]) => ({ label, value }))} currency={v.currency} decimals={dec} /></Card>
        <Card title="Stations"><table className="table compact"><thead><tr><th>Station</th><th className="num">Fills</th><th className="num">Volume</th><th className="num">Avg price</th><th className="num">Spent</th></tr></thead><tbody>{data.stations.map(s => <tr key={s.station}><td>{s.station}</td><td className="num">{s.fills}</td><td className="num">{fmtVol(s.volume, u, 0)}</td><td className="num muted">{s.volume > 0 ? fmtPricePer(s.price_per, v.currency, dec, u) : ''}</td><td className="num"><Money minor={s.cost} code={v.currency} compact /></td></tr>)}</tbody></table></Card>
      </div>
      <div className="two-col mb">
        <Card title="Economy per tank"><Line points={econ} fmt={y => fmtEcon(y, u, v.odometer_unit)} height={170} /></Card>
        <Card title="Price per unit"><Line points={price} fmt={y => fmtPricePer(y, v.currency, dec, u)} height={170} /></Card>
      </div>
      <div className="two-col">
        <Card title="Odometer"><Line points={data.odometer.map(o => ({ x: fmtDate(o.date, false), y: o.reading }))} fmt={y => `${fmtNum(y)} ${v.odometer_unit}`} height={170} /></Card>
        <Card title="Driven per day (location history, last year)">{data.dawarich_days.length === 0 ? <p className="muted small">No recorded days yet. Turn on location history for this vehicle under Settings.</p> : <><Line points={data.dawarich_days.map(d => ({ x: fmtDate(d.date, false), y: d.km }))} fmt={y => `${fmtNum(y, 1)} ${v.odometer_unit}`} height={170} /><p className="muted small">{fmtNum(totalDays)} {v.odometer_unit} recorded over {data.dawarich_days.length} days · {fmtNum(totalDays / Math.max(1, data.dawarich_days.length), 1)} a day</p></>}</Card>
      </div>

      {valModal && (
        <Modal title="Estimated current value" onClose={() => setValModal(false)}>
          <form onSubmit={saveValue} className="grid" style={{ gap: 14 }}>
            <Field label={`Current market / resale value (${v.currency})`} help={v.purchase_price > 0 ? `Bought for ${(v.purchase_price / Math.pow(10, dec)).toFixed(dec)} ${v.currency}` : undefined}>
              <MoneyInput value={estVal} code={v.currency} onChange={m => setEstVal(m || 0)} />
            </Field>
            <div className="form-actions"><button type="button" className="btn" onClick={() => setValModal(false)}>Cancel</button><button className="btn primary" disabled={savingVal}>Save</button></div>
          </form>
        </Modal>
      )}
    </>
  )
}
