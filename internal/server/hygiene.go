package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/abjelosevic88/pocket-homelab-garage/internal/store"
)

// HygieneIssue is one actionable data quality finding on a vehicle.
type HygieneIssue struct {
	Code    string `json:"code"`
	Level   string `json:"level"` // warn | info
	Title   string `json:"title"`
	Detail  string `json:"detail"`
	Count   int    `json:"count,omitempty"`
	Action  string `json:"action"` // edit_vehicle | auto_categorize | reminders_pack | reconcile_money | open_fuel | open_service
}

// HygieneReport summarises data hygiene gaps for a vehicle.
type HygieneReport struct {
	Score                  int            `json:"score"` // 0..100
	Issues                 []HygieneIssue `json:"issues"`
	UncategorizedIDs       []int64        `json:"uncategorized_ids"`
	MissingVendorCount     int            `json:"missing_vendor_count"`
	MissingStationCount    int            `json:"missing_station_count"`
	UnlinkedMoneyCount     int            `json:"unlinked_money_count"`
	MissingCoreReminders   []string       `json:"missing_core_reminders"`
}

func (s *Server) computeHygiene(ctx context.Context, v *store.Vehicle) HygieneReport {
	rep := HygieneReport{
		Score:                100,
		Issues:               []HygieneIssue{},
		UncategorizedIDs:     []int64{},
		MissingCoreReminders: []string{},
	}
	recs, _ := s.store.ListRecords(ctx, v.ID, store.RecordFilter{})
	fills, _ := s.store.ListFuel(ctx, v.ID)
	rems, _ := s.store.ListReminders(ctx, v.ID, "active")

	if strings.TrimSpace(v.VIN) == "" {
		rep.Score -= 10
		rep.Issues = append(rep.Issues, HygieneIssue{
			Code:   "missing_vin",
			Level:  "info",
			Title:  "VIN not recorded",
			Detail: "Add your 17-character VIN for parts lookup, service book & instant decode.",
			Action: "edit_vehicle",
		})
	}
	if (v.PurchaseDate != "" || v.PurchasePrice > 0) && v.PurchaseOdo <= 0 {
		rep.Score -= 12
		rep.Issues = append(rep.Issues, HygieneIssue{
			Code:   "missing_purchase_odo",
			Level:  "warn",
			Title:  "Purchase odometer is 0",
			Detail: "Setting the odometer when you bought the vehicle keeps lifetime cost/km accurate.",
			Action: "edit_vehicle",
		})
	}
	if v.Status == "active" && v.PurchasePrice > 0 && v.EstimatedValue <= 0 {
		rep.Score -= 6
		rep.Issues = append(rep.Issues, HygieneIssue{
			Code:   "missing_estimated_value",
			Level:  "info",
			Title:  "Estimated current value not set",
			Detail: "Add a resale estimate to unlock true Total Cost of Ownership (TCO) with depreciation.",
			Action: "edit_vehicle",
		})
	}

	guessable := 0
	for _, r := range recs {
		if strings.TrimSpace(r.Category) == "" {
			rep.UncategorizedIDs = append(rep.UncategorizedIDs, r.ID)
			if guessCategorySmart(r.Description, r.Notes, r.Kind) != "" {
				guessable++
			}
		}
		if strings.TrimSpace(r.Vendor) == "" && r.Kind != "expense" {
			rep.MissingVendorCount++
		}
		if r.Cost > 0 && r.MoneyTxID == nil {
			rep.UnlinkedMoneyCount++
		}
	}
	if len(rep.UncategorizedIDs) > 0 {
		rep.Score -= 15
		detail := "Categorized records make reports and auto-completed reminders accurate."
		if guessable > 0 {
			detail = "We can automatically categorize most of these in one click."
		}
		rep.Issues = append(rep.Issues, HygieneIssue{
			Code:   "uncategorized_records",
			Level:  "warn",
			Title:  "Uncategorized records",
			Detail: detail,
			Count:  len(rep.UncategorizedIDs),
			Action: "auto_categorize",
		})
	}

	for _, f := range fills {
		if strings.TrimSpace(f.Station) == "" {
			rep.MissingStationCount++
		}
		if f.Cost > 0 && f.MoneyTxID == nil {
			rep.UnlinkedMoneyCount++
		}
	}
	if rep.MissingStationCount > 0 {
		rep.Score -= 8
		rep.Issues = append(rep.Issues, HygieneIssue{
			Code:   "missing_stations",
			Level:  "info",
			Title:  "Fill-ups missing station name",
			Detail: "Add station names (or scan receipts / enable GPS) so the Stations report compares prices.",
			Count:  rep.MissingStationCount,
			Action: "open_fuel",
		})
	}
	if rep.MissingVendorCount > 0 {
		rep.Score -= 6
		rep.Issues = append(rep.Issues, HygieneIssue{
			Code:   "missing_vendors",
			Level:  "info",
			Title:  "Work records missing workshop / vendor",
			Detail: "Tagging mechanics (including from Pocket Contacts) keeps your service book complete.",
			Count:  rep.MissingVendorCount,
			Action: "open_service",
		})
	}
	if rep.UnlinkedMoneyCount > 0 {
		rep.Score -= 8
		rep.Issues = append(rep.Issues, HygieneIssue{
			Code:   "unlinked_money",
			Level:  "info",
			Title:  "Costs not linked to Pocket Money",
			Detail: "Reconcile to match existing Pocket Money transactions or push missing ones without duplicates.",
			Count:  rep.UnlinkedMoneyCount,
			Action: "reconcile_money",
		})
	}

	hasCat := map[string]bool{}
	for _, rm := range rems {
		c := strings.ToLower(strings.TrimSpace(rm.Category))
		t := strings.ToLower(rm.Title)
		if c != "" {
			hasCat[c] = true
		}
		if strings.Contains(t, "oil") || strings.Contains(t, "ulje") || strings.Contains(t, "mali servis") {
			hasCat["oil"] = true
		}
		if strings.Contains(t, "reg") || strings.Contains(t, "tehni") || strings.Contains(t, "inspect") {
			hasCat["registration"] = true
		}
		if strings.Contains(t, "tyre") || strings.Contains(t, "tire") || strings.Contains(t, "gum") {
			hasCat["tyres"] = true
		}
	}
	if v.FuelType != "electric" && !hasCat["oil"] {
		rep.MissingCoreReminders = append(rep.MissingCoreReminders, "oil")
	}
	if !hasCat["registration"] && !hasCat["inspection"] {
		rep.MissingCoreReminders = append(rep.MissingCoreReminders, "registration")
	}
	if !hasCat["tyres"] {
		rep.MissingCoreReminders = append(rep.MissingCoreReminders, "tyres")
	}
	if len(rep.MissingCoreReminders) > 0 {
		rep.Score -= 12
		rep.Issues = append(rep.Issues, HygieneIssue{
			Code:   "missing_reminders",
			Level:  "warn",
			Title:  "Missing core maintenance reminders",
			Detail: "Use the starter reminder pack to add " + strings.Join(rep.MissingCoreReminders, ", ") + " in one click.",
			Count:  len(rep.MissingCoreReminders),
			Action: "reminders_pack",
		})
	}

	if rep.Score < 0 {
		rep.Score = 0
	}
	return rep
}

func (s *Server) handleVehicleHygiene(w http.ResponseWriter, r *http.Request) {
	v := vehicleFrom(r.Context()).vehicle
	writeJSON(w, http.StatusOK, s.computeHygiene(r.Context(), v))
}

func (s *Server) handleAutoCategorize(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	v := vehicleFrom(r.Context()).vehicle
	recs, err := s.store.ListRecords(r.Context(), v.ID, store.RecordFilter{})
	if err != nil {
		s.fail(w, err, "records")
		return
	}
	updated := 0
	for i := range recs {
		rc := &recs[i]
		if strings.TrimSpace(rc.Category) != "" {
			continue
		}
		cat := guessCategorySmart(rc.Description, rc.Notes, rc.Kind)
		if cat == "" {
			continue
		}
		rc.Category = cat
		if err := s.store.UpdateRecord(r.Context(), rc); err == nil {
			updated++
		}
	}
	if updated > 0 {
		s.store.LogActivity(r.Context(), v.ID, userFrom(r.Context()).ID, "auto-categorized records", "")
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated})
}

// guessCategorySmart classifies service/repair/expense records in English and Bosnian/Croatian/Serbian.
func guessCategorySmart(desc, notes, kind string) string {
	s := strings.ToLower(desc + " " + notes)
	rules := []struct {
		cat string
		kws []string
	}{
		{"oil", []string{"mali servis", "oil", "ulje", "ulja", "podizac", "podizač", "karter", "pumpa ulja"}},
		{"timing belt", []string{"veliki servis", "zupcast", "zupčast", "timing", "remen", "vodena pumpa", "lanac"}},
		{"tyres", []string{"tyre", "tire", "gume", "guma", "felg", "balansir", "vulkaniz", "intensa", "michelin", "continental", "hankook", "sava"}},
		{"brakes", []string{"brake", "kocnic", "kočnic", "disk", "plocic", "pločic", "pakne"}},
		{"battery", []string{"battery", "akumulator", "baterij"}},
		{"suspension", []string{"suspension", "trap", "krajnic", "krajnik", "selen", "stabilizator", "spone", "spona", "amortizer", "oprug", "volan", "letva", "servo", "viljusk", "viljušk", "kugla", "lezaj", "ležaj"}},
		{"filters", []string{"filter", "kabin", "zraka", "vazduh", "goriva"}},
		{"clutch", []string{"clutch", "kvacil", "kvačil", "lamel", "zamajac", "korpa"}},
		{"transmission", []string{"mjenjac", "mjenjač", "menjac", "menjač", "gearbox", "transmission"}},
		{"coolant", []string{"antifriz", "coolant", "hladnjak", "termostat", "hladjenj"}},
		{"ac", []string{"klima", "freon", "air con", "a/c"}},
		{"exhaust", []string{"auspuh", "exhaust", "dpf", "egr", "katalizator", "lambda"}},
		{"spark plugs", []string{"svjecic", "svjećic", "svecic", "svećic", "grijac", "grijač", "spark", "glow plug"}},
		{"electrics", []string{"alternator", "anlaser", "sijalic", "far", "elektr", "senzor", "osigurac", "osigurač", "ecu"}},
		{"glass", []string{"sofersajb", "šoferšajb", "stakl", "brisac", "brisač", "wiper", "windshield"}},
		{"body", []string{"limarij", "farbanj", "branik", "blatobran", "poliranj", "vrata", "paint", "dent"}},
		{"registration", []string{"registrac", "registration", "saobracajn", "saobraćajn", "tablic"}},
		{"insurance", []string{"osiguranj", "kasko", "polisa", "insurance", "zeleni karton"}},
		{"inspection", []string{"tehnick", "tehničk", "inspection", "mot", "tuv", "tüv"}},
		{"wash", []string{"pranj", "praonic", "wash", "detailing", "dubinsko"}},
		{"toll", []string{"putarin", "vinjet", "vignette", "toll", "tag"}},
		{"parking", []string{"parking"}},
		{"fine", []string{"kazna", "fine", "ticket"}},
	}
	for _, r := range rules {
		for _, kw := range r.kws {
			if strings.Contains(s, kw) {
				return r.cat
			}
		}
	}
	if kind == "expense" {
		return "other"
	}
	return ""
}

type starterReminderDef struct {
	Key          string  `json:"key"`
	Title        string  `json:"title"`
	Kind         string  `json:"kind"`
	Category     string  `json:"category"`
	IntervalDays int     `json:"interval_days"`
	IntervalKm   float64 `json:"interval_km"`
	SoonDays     int     `json:"soon_days"`
	SoonKm       float64 `json:"soon_km"`
}

var starterReminderPack = []starterReminderDef{
	{Key: "oil", Title: "Oil & filter change", Kind: "service", Category: "oil", IntervalDays: 365, IntervalKm: 10000, SoonDays: 21, SoonKm: 1000},
	{Key: "registration", Title: "Registration & inspection", Kind: "expense", Category: "registration", IntervalDays: 365, SoonDays: 30},
	{Key: "tyres", Title: "Seasonal tyre swap", Kind: "service", Category: "tyres", IntervalDays: 180, SoonDays: 14},
	{Key: "timing_belt", Title: "Timing belt & water pump", Kind: "service", Category: "timing belt", IntervalDays: 1825, IntervalKm: 90000, SoonDays: 60, SoonKm: 5000},
	{Key: "brake_fluid", Title: "Brake fluid flush", Kind: "service", Category: "brakes", IntervalDays: 730, IntervalKm: 40000, SoonDays: 30, SoonKm: 2000},
	{Key: "filters", Title: "Air & cabin filters", Kind: "service", Category: "filters", IntervalDays: 365, IntervalKm: 15000, SoonDays: 21, SoonKm: 1000},
	{Key: "insurance", Title: "Insurance renewal", Kind: "expense", Category: "insurance", IntervalDays: 365, SoonDays: 30},
}

func (s *Server) handleCreateReminderPack(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	v := vehicleFrom(r.Context()).vehicle
	var in struct {
		Keys []string `json:"keys"`
	}
	_ = decode(r, &in)
	want := map[string]bool{}
	for _, k := range in.Keys {
		want[strings.ToLower(strings.TrimSpace(k))] = true
	}
	if len(want) == 0 {
		want["oil"] = true
		want["registration"] = true
		want["tyres"] = true
	}

	existing, _ := s.store.ListReminders(r.Context(), v.ID, "active")
	hasCat := map[string]bool{}
	for _, rm := range existing {
		if rm.Category != "" {
			hasCat[strings.ToLower(rm.Category)] = true
		}
		hasCat[strings.ToLower(rm.Title)] = true
	}

	reading, date := s.store.LatestOdometer(r.Context(), v.ID)
	estOdo := reading + s.store.DawarichKmSince(r.Context(), v.ID, date)
	today := store.Today()
	created := []store.Reminder{}

	for _, def := range starterReminderPack {
		if !want[def.Key] {
			continue
		}
		if hasCat[strings.ToLower(def.Category)] || hasCat[strings.ToLower(def.Title)] {
			continue
		}
		rm := &store.Reminder{
			VehicleID:    v.ID,
			Title:        def.Title,
			Kind:         def.Kind,
			Category:     def.Category,
			IntervalDays: def.IntervalDays,
			IntervalKm:   def.IntervalKm,
			SoonDays:     def.SoonDays,
			SoonKm:       def.SoonKm,
			Status:       "active",
		}
		if def.IntervalDays > 0 {
			rm.DueDate = addDays(today, def.IntervalDays)
		}
		if def.IntervalKm > 0 && estOdo > 0 {
			due := float64(int64(estOdo + def.IntervalKm))
			rm.DueOdometer = &due
		}
		if err := s.store.CreateReminder(r.Context(), rm, s.reminderEvent(r.Context(), v, rm)); err == nil {
			s.finishReminder(r, v, rm)
			created = append(created, *rm)
		}
	}
	if len(created) > 0 {
		s.store.LogActivity(r.Context(), v.ID, userFrom(r.Context()).ID, "added reminder pack", "")
	}
	writeJSON(w, http.StatusCreated, map[string]any{"created": created, "count": len(created)})
}
