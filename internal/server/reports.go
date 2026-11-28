package server

import (
	"math"
	"net/http"

	"github.com/abjelosevic88/pocket-homelab-garage/internal/currency"
	"github.com/abjelosevic88/pocket-homelab-garage/internal/store"
)

type tcoSummary struct {
	PurchasePrice   int64   `json:"purchase_price"`
	CurrentValue    int64   `json:"current_value"`
	IsSold          bool    `json:"is_sold"`
	Depreciation    int64   `json:"depreciation"`
	HasDepreciation bool    `json:"has_depreciation"`
	RunningTotal    int64   `json:"running_total"`
	TrueTotal       int64   `json:"true_total"`
	OwnedMonths     float64 `json:"owned_months"`
	RunningPerMonth int64   `json:"running_per_month"`
	TruePerMonth    int64   `json:"true_per_month"`
	SpanKm          float64 `json:"span_km"`
	RunningPerKm    float64 `json:"running_per_km"`
	TruePerKm       float64 `json:"true_per_km"`
}

func computeTCO(v *store.Vehicle, sum *store.VehicleSummary) tcoSummary {
	t := tcoSummary{
		PurchasePrice: v.PurchasePrice,
		RunningTotal:  sum.CostTotal,
		TrueTotal:     sum.CostTotal,
	}
	if v.Status == "sold" && v.SoldPrice > 0 {
		t.CurrentValue = v.SoldPrice
		t.IsSold = true
	} else if v.EstimatedValue > 0 {
		t.CurrentValue = v.EstimatedValue
	}
	if v.PurchasePrice > 0 && t.CurrentValue > 0 {
		t.Depreciation = v.PurchasePrice - t.CurrentValue
		t.HasDepreciation = true
		t.TrueTotal = sum.CostTotal + t.Depreciation
	}
	if sum.OwnedDays > 0 {
		t.OwnedMonths = math.Round(float64(sum.OwnedDays)/30.4375*10) / 10
		if t.OwnedMonths >= 0.5 {
			t.RunningPerMonth = int64(math.Round(float64(t.RunningTotal) / t.OwnedMonths))
			t.TruePerMonth = int64(math.Round(float64(t.TrueTotal) / t.OwnedMonths))
		}
	}
	if sum.CostPerKm > 0 && sum.CostTotal > 0 {
		t.SpanKm = float64(sum.CostTotal) / sum.CostPerKm
		t.RunningPerKm = sum.CostPerKm
		if t.SpanKm > 0 {
			t.TruePerKm = float64(t.TrueTotal) / t.SpanKm
		}
	}
	return t
}

// handleReports returns the series the Reports tab draws.
func (s *Server) handleReports(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := vehicleFrom(ctx).vehicle
	today := store.Today()
	monthsBack := queryInt(r, "months")
	if monthsBack <= 0 {
		monthsBack = 24
	}
	months, err := s.store.CostsByMonth(ctx, v.ID, addMonths(today[:7]+"-01", -(monthsBack-1)), today)
	if err != nil {
		s.fail(w, err, "months")
		return
	}
	years, err := s.store.CostsByYear(ctx, v.ID)
	if err != nil {
		s.fail(w, err, "years")
		return
	}
	stations, _ := s.store.Stations(ctx, v.ID)
	fills, _ := s.store.ListFuel(ctx, v.ID)
	// oldest first for the charts
	type pt struct {
		Date     string  `json:"date"`
		Odometer float64 `json:"odometer"`
		Economy  float64 `json:"economy"`
		PricePer float64 `json:"price_per"`
		Volume   float64 `json:"volume"`
		Cost     int64   `json:"cost_home"`
		Distance float64 `json:"distance"`
	}
	series := make([]pt, 0, len(fills))
	for i := len(fills) - 1; i >= 0; i-- {
		f := fills[i]
		pricePer := 0.0
		if f.Volume > 0 {
			pricePer = float64(f.CostHome) / f.Volume
		}
		series = append(series, pt{Date: f.Date, Odometer: f.Odometer, Economy: f.Economy, PricePer: pricePer, Volume: f.Volume, Cost: f.CostHome, Distance: f.Distance})
	}
	odo, _ := s.store.OdometerHistory(ctx, v.ID)
	type op struct {
		Date    string  `json:"date"`
		Reading float64 `json:"reading"`
	}
	odoSeries := make([]op, 0, len(odo))
	for i := len(odo) - 1; i >= 0; i-- {
		odoSeries = append(odoSeries, op{odo[i].Date, odo[i].Reading})
	}
	// category totals for the records
	cats := map[string]int64{}
	recs, _ := s.store.ListRecords(ctx, v.ID, store.RecordFilter{})
	for _, rc := range recs {
		k := rc.Category
		if k == "" {
			k = rc.Kind
		}
		cats[k] += rc.CostHome
	}
	days, _ := s.store.DawarichDays(ctx, v.ID, addDays(today, -365), today)
	sum, _ := s.store.Summary(ctx, v)
	var tco tcoSummary
	if sum != nil {
		tco = computeTCO(v, sum)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"months": months, "years": years, "stations": stations, "fuel": series,
		"odometer": odoSeries, "categories": cats, "dawarich_days": days,
		"currency": v.Currency, "tco": tco,
	})
}

// handleFleetReport compares every vehicle the caller can see, converted into their home currency.
func (s *Server) handleFleetReport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	st := s.settingsFor(ctx, u.ID)
	homeCur := st.HomeCurrency
	today := store.Today()

	vs, err := s.visibleVehicles(ctx, u, "")
	if err != nil {
		s.fail(w, err, "vehicles")
		return
	}
	type fleetRow struct {
		ID               int64   `json:"id"`
		Name             string  `json:"name"`
		Status           string  `json:"status"`
		Currency         string  `json:"currency"`
		OdometerUnit     string  `json:"odometer_unit"`
		Odometer         float64 `json:"odometer"`
		KmPerYear        float64 `json:"km_per_year"`
		Economy          float64 `json:"economy"`
		Fills            int     `json:"fills"`
		Records          int     `json:"records"`
		YearHome         int64   `json:"year_home"`
		RunningHome      int64   `json:"running_home"`
		DepreciationHome int64   `json:"depreciation_home"`
		TrueTotalHome    int64   `json:"true_total_home"`
		CostPerKmHome    float64 `json:"cost_per_km_home"`
		HasDepreciation  bool    `json:"has_depreciation"`
	}
	rows := make([]fleetRow, 0, len(vs))
	var totYear, totRunning, totDep, totTrue int64

	for i := range vs {
		v := &vs[i]
		sum, err := s.store.Summary(ctx, v)
		if err != nil {
			continue
		}
		tco := computeTCO(v, sum)
		rate, _ := s.rate(ctx, v.Currency, homeCur, today)
		conv := func(amt int64) int64 { return currency.Convert(amt, v.Currency, homeCur, rate) }
		row := fleetRow{
			ID: v.ID, Name: v.DisplayName, Status: v.Status, Currency: v.Currency,
			OdometerUnit: v.OdometerUnit, Odometer: sum.OdometerEst, KmPerYear: sum.KmPerYear,
			Economy: sum.Economy, Fills: sum.Fills, Records: sum.Records,
			YearHome: conv(sum.CostYear), RunningHome: conv(tco.RunningTotal),
			DepreciationHome: conv(tco.Depreciation), TrueTotalHome: conv(tco.TrueTotal),
			HasDepreciation: tco.HasDepreciation,
		}
		if tco.SpanKm > 0 {
			row.CostPerKmHome = float64(row.RunningHome) / tco.SpanKm
		}
		rows = append(rows, row)
		totYear += row.YearHome
		totRunning += row.RunningHome
		totDep += row.DepreciationHome
		totTrue += row.TrueTotalHome
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"currency": homeCur,
		"vehicles": rows,
		"totals": map[string]int64{
			"year": totYear, "running": totRunning, "depreciation": totDep, "true_total": totTrue,
		},
	})
}
