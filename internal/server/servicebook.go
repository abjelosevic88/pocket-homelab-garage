package server

import (
	"fmt"
	"html"
	"math"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/abjelosevic88/pocket-homelab-garage/internal/currency"
	"github.com/abjelosevic88/pocket-homelab-garage/internal/store"
)

func (s *Server) handleListShares(w http.ResponseWriter, r *http.Request) {
	v := vehicleFrom(r.Context()).vehicle
	shares, err := s.store.ListShares(r.Context(), v.ID)
	if err != nil {
		s.fail(w, err, "shares")
		return
	}
	writeJSON(w, http.StatusOK, shares)
}

func (s *Server) handleCreateShare(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	v := vehicleFrom(r.Context()).vehicle
	var in struct {
		Label         string `json:"label"`
		ShowPrices    *bool  `json:"show_prices"`
		ShowNotes     *bool  `json:"show_notes"`
		ShowFuel      *bool  `json:"show_fuel"`
		ShowDocuments *bool  `json:"show_documents"`
		ExpiresAt     string `json:"expires_at"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !validDate(in.ExpiresAt) {
		writeErr(w, http.StatusBadRequest, "expires_at must be YYYY-MM-DD")
		return
	}
	uid := userFrom(r.Context()).ID
	sh := &store.VehicleShare{
		VehicleID:     v.ID,
		Label:         strings.TrimSpace(in.Label),
		ShowPrices:    in.ShowPrices == nil || *in.ShowPrices,
		ShowNotes:     in.ShowNotes != nil && *in.ShowNotes,
		ShowFuel:      in.ShowFuel != nil && *in.ShowFuel,
		ShowDocuments: in.ShowDocuments != nil && *in.ShowDocuments,
		ExpiresAt:     strings.TrimSpace(in.ExpiresAt),
		CreatedBy:     &uid,
	}
	if sh.Label == "" {
		sh.Label = "Service book link"
	}
	if err := s.store.CreateShare(r.Context(), sh); err != nil {
		s.fail(w, err, "create share")
		return
	}
	s.store.LogActivity(r.Context(), v.ID, uid, "created share link", sh.Label)
	writeJSON(w, http.StatusCreated, sh)
}

func (s *Server) handleDeleteShare(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	v := vehicleFrom(r.Context()).vehicle
	if err := s.store.DeleteShare(r.Context(), v.ID, idParam(r, "id")); err != nil {
		s.fail(w, err, "delete share")
		return
	}
	s.store.LogActivity(r.Context(), v.ID, userFrom(r.Context()).ID, "revoked share link", "")
	w.WriteHeader(http.StatusNoContent)
}

type serviceBookOptions struct {
	ShowPrices bool
	ShowNotes  bool
	ShowFuel   bool
	ShowDocs   bool
	Label      string
	Public     bool
}

func (s *Server) handleServiceBook(w http.ResponseWriter, r *http.Request) {
	v := vehicleFrom(r.Context()).vehicle
	q := r.URL.Query()
	opts := serviceBookOptions{
		ShowPrices: q.Get("prices") != "0",
		ShowNotes:  q.Get("notes") != "0",
		ShowFuel:   q.Get("fuel") == "1",
		ShowDocs:   false,
		Public:     false,
	}
	s.renderServiceBookHTML(w, r, v, opts)
}

func (s *Server) loadPublicShare(r *http.Request) (*store.VehicleShare, *store.Vehicle, int, string) {
	tok := strings.TrimSpace(chi.URLParam(r, "token"))
	if tok == "" {
		return nil, nil, http.StatusNotFound, "link not found"
	}
	sh, err := s.store.GetShareByToken(r.Context(), tok)
	if err != nil {
		return nil, nil, http.StatusNotFound, "link not found or revoked"
	}
	if sh.ExpiresAt != "" && sh.ExpiresAt < store.Today() {
		return nil, nil, http.StatusGone, "this share link has expired"
	}
	v, err := s.store.GetVehicle(r.Context(), sh.VehicleID, 0)
	if err != nil {
		return nil, nil, http.StatusNotFound, "vehicle not found"
	}
	s.store.IncrementShareViews(r.Context(), sh.ID)
	return sh, v, http.StatusOK, ""
}

func (s *Server) handlePublicShareJSON(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	sh, v, status, msg := s.loadPublicShare(r)
	if status != http.StatusOK {
		writeErr(w, status, msg)
		return
	}
	ctx := r.Context()
	sum, _ := s.store.Summary(ctx, v)
	recs, _ := s.store.ListRecords(ctx, v.ID, store.RecordFilter{})
	tyres, _ := s.store.ListTyreSets(ctx, v.ID)

	cleanRecs := make([]map[string]any, 0, len(recs))
	for _, rc := range recs {
		m := map[string]any{
			"id": rc.ID, "kind": rc.Kind, "category": rc.Category, "date": rc.Date,
			"odometer": rc.Odometer, "description": rc.Description, "vendor": rc.Vendor, "parts": rc.Parts,
		}
		if sh.ShowPrices {
			m["cost"] = rc.Cost
			m["currency"] = rc.Currency
			m["cost_home"] = rc.CostHome
		}
		if sh.ShowNotes {
			m["notes"] = rc.Notes
		}
		cleanRecs = append(cleanRecs, m)
	}

	out := map[string]any{
		"label": sh.Label,
		"vehicle": map[string]any{
			"display_name": v.DisplayName, "year": v.Year, "make": v.Make, "model": v.Model,
			"trim": v.Trim, "plate": v.Plate, "vin": v.VIN, "kind": v.Kind, "fuel_type": v.FuelType,
			"odometer_unit": v.OdometerUnit, "tank_capacity": v.TankCapacity, "currency": v.Currency,
			"purchase_date": v.PurchaseDate, "specs": v.Specs,
		},
		"odometer": sum.Odometer, "odometer_date": sum.OdometerDate, "economy": sum.Economy,
		"records": cleanRecs, "tyres": tyres,
	}
	if sh.ShowPrices {
		out["cost_total"] = sum.CostTotal
		out["cost_by_kind"] = sum.CostByKind
	}
	if sh.ShowFuel {
		fills, _ := s.store.ListFuel(ctx, v.ID)
		cleanFills := make([]map[string]any, 0, len(fills))
		for _, f := range fills {
			fm := map[string]any{
				"date": f.Date, "odometer": f.Odometer, "volume": f.Volume, "station": f.Station,
				"economy": f.Economy, "full_tank": f.FullTank,
			}
			if sh.ShowPrices {
				fm["cost"] = f.Cost
				fm["currency"] = f.Currency
			}
			cleanFills = append(cleanFills, fm)
		}
		out["fuel"] = cleanFills
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePublicSharePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	sh, v, status, msg := s.loadPublicShare(r)
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Pocket Garage</title><style>body{font-family:system-ui,-apple-system,sans-serif;max-width:540px;margin:80px auto;padding:0 20px;color:#1c1917}h1{font-size:20px}p{color:#57534e}</style></head><body><h1>Service book unavailable</h1><p>%s</p></body></html>`, html.EscapeString(msg))
		return
	}
	opts := serviceBookOptions{
		ShowPrices: sh.ShowPrices,
		ShowNotes:  sh.ShowNotes,
		ShowFuel:   sh.ShowFuel,
		ShowDocs:   sh.ShowDocuments,
		Label:      sh.Label,
		Public:     true,
	}
	s.renderServiceBookHTML(w, r, v, opts)
}

func (s *Server) renderServiceBookHTML(w http.ResponseWriter, r *http.Request, v *store.Vehicle, opts serviceBookOptions) {
	ctx := r.Context()
	sum, _ := s.store.Summary(ctx, v)
	recs, _ := s.store.ListRecords(ctx, v.ID, store.RecordFilter{})
	tyres, _ := s.store.ListTyreSets(ctx, v.ID)
	var fills []store.Fuel
	if opts.ShowFuel {
		fills, _ = s.store.ListFuel(ctx, v.ID)
	}
	dec := currency.Decimals(v.Currency)
	fmtMoney := func(minor int64, cur string) string {
		if cur == "" {
			cur = v.Currency
		}
		d := currency.Decimals(cur)
		return fmt.Sprintf("%.*f %s", d, float64(minor)/math.Pow10(d), cur)
	}

	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">`)
	b.WriteString(`<title>` + html.EscapeString(v.Title()) + ` — Service Book</title><style>`)
	b.WriteString(`:root{--bg:#f8f7f5;--card:#fff;--ink:#1c1917;--muted:#57534e;--border:#e7e5e4;--accent:#c2410c}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--ink);font:14px/1.5 system-ui,-apple-system,Segoe UI,Roboto,sans-serif}
.wrap{max-width:920px;margin:0 auto;padding:24px 18px 48px}
.bar{display:flex;align-items:center;justify-content:space-between;gap:12px;margin-bottom:18px;flex-wrap:wrap}
.btn{display:inline-flex;align-items:center;gap:6px;background:var(--accent);color:#fff;border:0;border-radius:8px;padding:8px 14px;font:600 13px/1 system-ui,sans-serif;cursor:pointer;text-decoration:none}
.btn.sec{background:#fff;color:var(--ink);border:1px solid var(--border)}
.card{background:var(--card);border:1px solid var(--border);border-radius:12px;padding:18px 20px;margin-bottom:16px}
h1{margin:0;font-size:24px;letter-spacing:-.02em}h2{margin:0 0 12px;font-size:15px;text-transform:uppercase;letter-spacing:.05em;color:var(--muted)}
.sub{color:var(--muted);margin-top:4px;font-size:13.5px}
.kpis{display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:10px;margin-top:14px}
.kpi{background:var(--bg);border-radius:8px;padding:10px 12px}.kpi .n{font-size:18px;font-weight:700;font-variant-numeric:tabular-nums}.kpi .l{font-size:12px;color:var(--muted)}
.specs{display:grid;grid-template-columns:repeat(auto-fill,minmax(190px,1fr));gap:8px 16px;font-size:13px}
.specs div{display:flex;justify-content:space-between;gap:8px;border-bottom:1px dashed var(--border);padding:4px 0}.specs span{color:var(--muted)}
table{width:100%;border-collapse:collapse;font-size:13px}
th,td{text-align:left;padding:8px 8px;border-bottom:1px solid var(--border);vertical-align:top}
th{font-size:11.5px;text-transform:uppercase;letter-spacing:.04em;color:var(--muted)}
td.num,th.num{text-align:right;font-variant-numeric:tabular-nums;white-space:nowrap}
.badge{display:inline-block;font-size:11px;font-weight:600;padding:2px 7px;border-radius:999px;background:#f3f1ee;color:var(--ink);margin-right:4px}
.badge.act{background:#ffedd5;color:#9a3412}
.notes{color:var(--muted);font-size:12px;margin-top:3px;white-space:pre-wrap}
.parts{color:var(--muted);font-size:12px;margin-top:3px}
.foot{text-align:center;color:var(--muted);font-size:12px;margin-top:24px}
@media print{body{background:#fff}.wrap{padding:0;max-width:none}.bar{display:none}.card{border:1px solid #ddd;break-inside:avoid-page;box-shadow:none}tr{break-inside:avoid}}`)
	b.WriteString(`</style></head><body><div class="wrap">`)

	// Toolbar (hidden on print)
	b.WriteString(`<div class="bar"><div class="sub">`)
	if opts.Public {
		b.WriteString(`Shared service book · ` + html.EscapeString(opts.Label))
	} else {
		b.WriteString(`Printable Service Book · generated ` + store.Today())
	}
	b.WriteString(`</div><div><button class="btn" onclick="window.print()">Print / Save as PDF</button></div></div>`)

	// Header card
	metaParts := []string{}
	if v.Year > 0 {
		metaParts = append(metaParts, fmt.Sprintf("%d %s %s", v.Year, v.Make, v.Model))
	}
	if v.Trim != "" {
		metaParts = append(metaParts, v.Trim)
	}
	if v.FuelType != "" {
		metaParts = append(metaParts, strings.ReplaceAll(v.FuelType, "_", " "))
	}
	if v.Plate != "" {
		metaParts = append(metaParts, "Plate: "+v.Plate)
	}
	if v.VIN != "" {
		metaParts = append(metaParts, "VIN: "+v.VIN)
	}
	b.WriteString(`<div class="card"><h1>` + html.EscapeString(v.Title()) + `</h1>`)
	b.WriteString(`<div class="sub">` + html.EscapeString(strings.Join(metaParts, " · ")) + `</div>`)
	b.WriteString(`<div class="kpis">`)
	b.WriteString(fmt.Sprintf(`<div class="kpi"><div class="n">%.0f %s</div><div class="l">Odometer (%s)</div></div>`, sum.Odometer, html.EscapeString(v.OdometerUnit), html.EscapeString(firstNonEmpty(sum.OdometerDate, "n/a"))))
	b.WriteString(fmt.Sprintf(`<div class="kpi"><div class="n">%d</div><div class="l">Service &amp; repair records</div></div>`, len(recs)))
	if sum.Economy > 0 {
		b.WriteString(fmt.Sprintf(`<div class="kpi"><div class="n">%.2f L/100%s</div><div class="l">Average fuel economy</div></div>`, sum.Economy, html.EscapeString(v.OdometerUnit)))
	}
	if opts.ShowPrices {
		b.WriteString(fmt.Sprintf(`<div class="kpi"><div class="n">%s</div><div class="l">Recorded total (%s)</div></div>`, html.EscapeString(fmtMoney(sum.CostTotal, v.Currency)), html.EscapeString(v.Currency)))
	}
	if v.PurchaseDate != "" {
		b.WriteString(fmt.Sprintf(`<div class="kpi"><div class="n">%s</div><div class="l">Owned since</div></div>`, html.EscapeString(v.PurchaseDate)))
	}
	b.WriteString(`</div></div>`)

	// Specs card if any specs populated
	specPairs := collectPublicSpecs(v.Specs, opts.Public)
	if len(specPairs) > 0 {
		b.WriteString(`<div class="card"><h2>Technical specifications</h2><div class="specs">`)
		for _, sp := range specPairs {
			b.WriteString(`<div><span>` + html.EscapeString(sp.Label) + `</span><b>` + html.EscapeString(sp.Value) + `</b></div>`)
		}
		b.WriteString(`</div></div>`)
	}

	// Tyre sets
	if len(tyres) > 0 {
		b.WriteString(`<div class="card"><h2>Tyre sets</h2><table><thead><tr><th>Set</th><th>Season</th><th>Size</th><th>DOT</th><th class="num">Tread</th><th class="num">Distance</th></tr></thead><tbody>`)
		for _, t := range tyres {
			badge := ""
			if t.Active {
				badge = ` <span class="badge act">mounted</span>`
			}
			b.WriteString(fmt.Sprintf(`<tr><td><b>%s</b>%s</td><td>%s</td><td>%s</td><td>%s</td><td class="num">%s</td><td class="num">%.0f %s</td></tr>`,
				html.EscapeString(t.Name), badge, html.EscapeString(strings.ReplaceAll(t.Season, "_", " ")),
				html.EscapeString(t.Size), html.EscapeString(t.DOT),
				func() string {
					if t.TreadMM > 0 {
						return fmt.Sprintf("%.1f mm", t.TreadMM)
					}
					return "—"
				}(),
				t.TotalKm, html.EscapeString(v.OdometerUnit)))
		}
		b.WriteString(`</tbody></table></div>`)
	}

	// Service & Maintenance History
	b.WriteString(`<div class="card"><h2>Service &amp; maintenance history</h2>`)
	if len(recs) == 0 {
		b.WriteString(`<p class="sub">No records logged yet.</p>`)
	} else {
		b.WriteString(`<table><thead><tr><th>Date</th><th>Type</th><th>Work performed</th><th class="num">Odometer</th>`)
		if opts.ShowPrices {
			b.WriteString(`<th class="num">Cost</th>`)
		}
		b.WriteString(`</tr></thead><tbody>`)
		for _, rc := range recs {
			b.WriteString(`<tr><td style="white-space:nowrap">` + html.EscapeString(rc.Date) + `</td>`)
			cat := `<span class="badge">` + html.EscapeString(rc.Kind) + `</span>`
			if rc.Category != "" {
				cat += `<span class="badge">` + html.EscapeString(rc.Category) + `</span>`
			}
			b.WriteString(`<td>` + cat + `</td><td><b>` + html.EscapeString(rc.Description) + `</b>`)
			if rc.Vendor != "" {
				b.WriteString(` <span class="sub">· ` + html.EscapeString(rc.Vendor) + `</span>`)
			}
			if len(rc.Parts) > 0 {
				var ps []string
				for _, p := range rc.Parts {
					ps = append(ps, fmt.Sprintf("%s ×%g", p.Name, p.Qty))
				}
				b.WriteString(`<div class="parts">Parts: ` + html.EscapeString(strings.Join(ps, ", ")) + `</div>`)
			}
			if opts.ShowNotes && strings.TrimSpace(rc.Notes) != "" {
				b.WriteString(`<div class="notes">` + html.EscapeString(rc.Notes) + `</div>`)
			}
			b.WriteString(`</td><td class="num">`)
			if rc.Odometer != nil && *rc.Odometer > 0 {
				b.WriteString(fmt.Sprintf("%.0f %s", *rc.Odometer, html.EscapeString(v.OdometerUnit)))
			} else {
				b.WriteString(`—`)
			}
			b.WriteString(`</td>`)
			if opts.ShowPrices {
				b.WriteString(`<td class="num">`)
				if rc.Cost > 0 {
					b.WriteString(html.EscapeString(fmtMoney(rc.Cost, rc.Currency)))
				} else {
					b.WriteString(`—`)
				}
				b.WriteString(`</td>`)
			}
			b.WriteString(`</tr>`)
		}
		b.WriteString(`</tbody></table>`)
	}
	b.WriteString(`</div>`)

	// Optional Fuel History
	if opts.ShowFuel && len(fills) > 0 {
		b.WriteString(`<div class="card"><h2>Fuel history</h2><table><thead><tr><th>Date</th><th class="num">Odometer</th><th class="num">Volume</th><th class="num">Economy</th><th>Station</th>`)
		if opts.ShowPrices {
			b.WriteString(`<th class="num">Cost</th>`)
		}
		b.WriteString(`</tr></thead><tbody>`)
		for _, f := range fills {
			econ := "—"
			if f.Economy > 0 {
				econ = fmt.Sprintf("%.2f", f.Economy)
			}
			b.WriteString(fmt.Sprintf(`<tr><td>%s</td><td class="num">%.0f</td><td class="num">%.2f L</td><td class="num">%s</td><td>%s</td>`,
				html.EscapeString(f.Date), f.Odometer, f.Volume, econ, html.EscapeString(f.Station)))
			if opts.ShowPrices {
				b.WriteString(`<td class="num">` + html.EscapeString(fmtMoney(f.Cost, f.Currency)) + `</td>`)
			}
			b.WriteString(`</tr>`)
		}
		b.WriteString(`</tbody></table></div>`)
	}

	_ = dec
	b.WriteString(`<div class="foot">Generated by Pocket Garage · ` + store.Today() + `</div></div></body></html>`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func collectPublicSpecs(sp store.VehicleSpecs, public bool) []store.SpecPair {
	out := []store.SpecPair{}
	add := func(label, val string) {
		if strings.TrimSpace(val) != "" {
			out = append(out, store.SpecPair{Label: label, Value: val})
		}
	}
	add("Engine code", sp.EngineCode)
	add("Tyre size", sp.TyreSize)
	if sp.TyrePressureFront != "" || sp.TyrePressureRear != "" {
		add("Tyre pressure (F/R)", strings.TrimSpace(sp.TyrePressureFront+" / "+sp.TyrePressureRear))
	}
	add("Oil viscosity", sp.OilViscosity)
	add("Oil capacity", sp.OilCapacity)
	add("Oil spec", sp.OilSpec)
	add("Coolant spec", sp.CoolantSpec)
	add("Battery", sp.BatterySpec)
	if sp.WiperFront != "" || sp.WiperRear != "" {
		add("Wipers (F/R)", strings.TrimSpace(sp.WiperFront+" / "+sp.WiperRear))
	}
	add("Headlight bulb", sp.BulbHeadlight)
	add("Brake bulb", sp.BulbBrake)
	if !public {
		add("Insurance", strings.TrimSpace(sp.InsuranceCompany+" "+sp.InsurancePolicy))
		add("Roadside assistance", sp.RoadsidePhone)
		add("Mechanic", strings.TrimSpace(sp.MechanicName+" "+sp.MechanicPhone))
	}
	for _, c := range sp.Custom {
		add(c.Label, c.Value)
	}
	return out
}
