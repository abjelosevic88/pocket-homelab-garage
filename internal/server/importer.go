package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-garage/internal/currency"
	"github.com/abjelosevic88/pocket-homelab-garage/internal/lubelogger"
	"github.com/abjelosevic88/pocket-homelab-garage/internal/store"
)

// ---- LubeLogger ----

type llImportResult struct {
	Vehicles []llVehicleResult `json:"vehicles"`
	Error    string            `json:"error,omitempty"`
}

type llVehicleResult struct {
	Source   string         `json:"source"`
	ID       int64          `json:"vehicle_id,omitempty"`
	Name     string         `json:"name,omitempty"`
	Counts   map[string]int `json:"counts,omitempty"`
	Skipped  int            `json:"skipped"`
	Error    string         `json:"error,omitempty"`
	Existing bool           `json:"existing"`
}

type llInput struct {
	URL      string  `json:"url"`
	Username string  `json:"username"`
	Password string  `json:"password"`
	Currency string  `json:"currency"`
	Vehicles []int64 `json:"vehicles"`
	Image    bool    `json:"image"`
}

// handleLLVehicles lists a LubeLogger's vehicles; "imported" means the caller
// already brought that one into their own garage.
func (s *Server) handleLLVehicles(w http.ResponseWriter, r *http.Request) {
	var in llInput
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	c := lubelogger.New(in.URL, in.Username, in.Password, 30*time.Second)
	vs, err := c.Vehicles(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	out := []map[string]any{}
	for _, v := range vs {
		ext := "lubelogger:" + strconv.FormatInt(v.ID, 10)
		_, existsErr := s.store.VehicleByExternalID(r.Context(), userFrom(r.Context()).ID, ext)
		out = append(out, map[string]any{"id": v.ID, "name": strings.TrimSpace(fmt.Sprintf("%d %s %s", v.Year, v.Make, v.Model)), "plate": v.LicensePlate, "imported": existsErr == nil})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleLLImport imports LubeLogger vehicles into the caller's own garage.
func (s *Server) handleLLImport(w http.ResponseWriter, r *http.Request) {
	var in llInput
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	st := s.settingsFor(r.Context(), userFrom(r.Context()).ID)
	cur := strings.ToUpper(in.Currency)
	if !currency.Valid(cur) {
		cur = st.HomeCurrency
	}
	c := lubelogger.New(in.URL, in.Username, in.Password, 60*time.Second)
	res := s.importLubeLoggerSel(r.Context(), c, userFrom(r.Context()).ID, cur, in.Vehicles)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) importLubeLogger(ctx context.Context, c *lubelogger.Client, ownerID int64, cur string) llImportResult {
	return s.importLubeLoggerSel(ctx, c, ownerID, cur, nil)
}

// importLubeLoggerSel imports the chosen vehicles (all when sel is empty).
// Re-running is safe: every row is keyed by its LubeLogger id.
func (s *Server) importLubeLoggerSel(ctx context.Context, c *lubelogger.Client, ownerID int64, cur string, sel []int64) llImportResult {
	var res llImportResult
	vs, err := c.Vehicles(ctx)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	want := map[int64]bool{}
	for _, id := range sel {
		want[id] = true
	}
	for _, lv := range vs {
		if len(want) > 0 && !want[lv.ID] {
			continue
		}
		res.Vehicles = append(res.Vehicles, s.importOneLL(ctx, c, ownerID, cur, lv))
	}
	if res.Vehicles == nil {
		res.Vehicles = []llVehicleResult{}
	}
	return res
}

func (s *Server) importOneLL(ctx context.Context, c *lubelogger.Client, ownerID int64, cur string, lv lubelogger.Vehicle) llVehicleResult {
	out := llVehicleResult{Source: strings.TrimSpace(fmt.Sprintf("%d %s %s", lv.Year, lv.Make, lv.Model)), Counts: map[string]int{}}
	ext := "lubelogger:" + strconv.FormatInt(lv.ID, 10)
	v, err := s.store.VehicleByExternalID(ctx, ownerID, ext)
	if err != nil {
		fuel := "petrol"
		if lv.IsDiesel {
			fuel = "diesel"
		}
		if lv.IsElectric {
			fuel = "electric"
		}
		unit := "km"
		if lv.UseHours {
			unit = "h"
		}
		st := s.settingsFor(ctx, ownerID)
		if st.DistanceUnit == "mi" && unit == "km" {
			unit = "mi"
		}
		dec := currency.Decimals(cur)
		v = &store.Vehicle{OwnerID: ownerID, Year: lv.Year, Make: lv.Make, Model: lv.Model, Plate: lv.LicensePlate, FuelType: fuel, OdometerUnit: unit, Currency: cur, Kind: "car",
			PurchaseDate: lubelogger.ParseDate(lv.PurchaseDate), SoldDate: lubelogger.ParseDate(lv.SoldDate), PurchasePrice: int64(math.Round(float64(lv.PurchasePrice) * math.Pow10(dec))), SoldPrice: int64(math.Round(float64(lv.SoldPrice) * math.Pow10(dec))),
			Status: "active", Tags: strings.Join(lv.Tags, " "), ExternalID: ext}
		if v.SoldDate != "" {
			v.Status = "sold"
		}
		var extra []string
		for _, f := range lv.ExtraFields {
			if f.Value != "" {
				extra = append(extra, f.Name+": "+f.Value)
			}
		}
		v.Notes = strings.Join(extra, "\n")
		if err := s.store.CreateVehicle(ctx, v); err != nil {
			out.Error = err.Error()
			return out
		}
		if lv.ImageLocation != "" && !strings.HasPrefix(lv.ImageLocation, "/defaults/") {
			if b, ct, err := c.GetBytes(ctx, lv.ImageLocation); err == nil && strings.HasPrefix(ct, "image/") {
				if rel, err := s.saveFile(v.ID, path.Ext(lv.ImageLocation), b); err == nil {
					v.ImagePath = rel
					_ = s.store.UpdateVehicle(ctx, v)
				}
			}
		}
		s.store.LogActivity(ctx, v.ID, ownerID, "imported from LubeLogger", v.Title())
	} else {
		out.Existing = true
	}
	out.ID, out.Name = v.ID, v.Title()
	dec := currency.Decimals(cur)
	minor := func(n lubelogger.Number, code string) int64 {
		return int64(math.Round(float64(n) * math.Pow10(currency.Decimals(code))))
	}
	_ = dec
	for _, kind := range []string{"servicerecords", "repairrecords", "upgraderecords", "taxrecords"} {
		rows, err := c.Records(ctx, kind, lv.ID)
		if err != nil {
			out.Error = kind + ": " + err.Error()
			continue
		}
		rk := map[string]string{"servicerecords": "service", "repairrecords": "repair", "upgraderecords": "upgrade", "taxrecords": "expense"}[kind]
		for _, row := range rows {
			rcur, notes := lubelogger.Currency(row.Notes)
			if rcur == "" || !currency.Valid(rcur) {
				rcur = cur
			}
			rec := &store.Record{VehicleID: v.ID, Kind: rk, Date: lubelogger.ParseDate(row.Date), Description: strings.TrimSpace(row.Description), Notes: notes, Cost: minor(row.Cost, rcur), Currency: rcur, Tags: row.Tags, Source: "lubelogger", ExternalID: fmt.Sprintf("%s:%d", kind, row.ID), Parts: []store.Part{}}
			if rec.Date == "" {
				rec.Date = store.Today()
			}
			if o := float64(row.Odometer); o > 0 && rk != "expense" {
				rec.Odometer = &o
			}
			for _, f := range row.ExtraFields {
				if f.Value != "" {
					rec.Notes = strings.TrimSpace(rec.Notes + "\n" + f.Name + ": " + f.Value)
				}
			}
			rec.Category = guessCategoryText(rec.Description, rk)
			rec.FXRate, _ = s.rate(ctx, rec.Currency, v.Currency, rec.Date)
			rec.CostHome = convert(rec.Cost, rec.Currency, v.Currency, rec.FXRate)
			if err := s.store.CreateRecord(ctx, rec); err != nil {
				out.Skipped++
				continue
			}
			out.Counts[rk]++
		}
	}
	if rows, err := c.Records(ctx, "gasrecords", lv.ID); err == nil {
		for _, row := range rows {
			rcur, notes := lubelogger.Currency(row.Notes)
			if rcur == "" || !currency.Valid(rcur) {
				rcur = cur
			}
			f := &store.Fuel{VehicleID: v.ID, Date: lubelogger.ParseDate(row.Date), Odometer: float64(row.Odometer), Volume: float64(row.FuelConsumed), Cost: minor(row.Cost, rcur), Currency: rcur, FullTank: bool(row.IsFillToFull), Missed: bool(row.MissedFuelUp), Notes: notes, Tags: row.Tags, Source: "lubelogger", ExternalID: fmt.Sprintf("gasrecords:%d", row.ID)}
			if f.Date == "" {
				f.Date = store.Today()
			}
			f.FXRate, _ = s.rate(ctx, f.Currency, v.Currency, f.Date)
			f.CostHome = convert(f.Cost, f.Currency, v.Currency, f.FXRate)
			if err := s.store.CreateFuel(ctx, f); err != nil {
				out.Skipped++
				continue
			}
			out.Counts["fuel"]++
		}
	} else {
		out.Error = "gasrecords: " + err.Error()
	}
	if rows, err := c.Records(ctx, "odometerrecords", lv.ID); err == nil {
		for _, row := range rows {
			// LubeLogger mirrors every record's odometer into this list; those rows are derived here, so skip them.
			if strings.HasPrefix(row.Notes, "Auto Insert From") {
				continue
			}
			if float64(row.Odometer) <= 0 {
				continue
			}
			o := &store.OdometerReading{VehicleID: v.ID, Date: lubelogger.ParseDate(row.Date), Reading: float64(row.Odometer), Notes: strings.TrimSpace(row.Notes), Source: "lubelogger", ExternalID: fmt.Sprintf("odometerrecords:%d", row.ID)}
			if o.Date == "" {
				o.Date = store.Today()
			}
			if err := s.store.CreateOdometer(ctx, o); err != nil {
				out.Skipped++
				continue
			}
			out.Counts["odometer"]++
		}
	}
	if rows, err := c.Reminders(ctx, lv.ID); err == nil {
		for _, row := range rows {
			rm := &store.Reminder{VehicleID: v.ID, Title: strings.TrimSpace(row.Description), Notes: row.Notes, Kind: "service", DueDate: lubelogger.ParseDate(row.DueDate), ExternalID: fmt.Sprintf("reminders:%d", row.ID)}
			if o := float64(row.DueOdometer); o > 0 {
				rm.DueOdometer = &o
			}
			if strings.EqualFold(row.Metric, "Odometer") {
				rm.DueDate = ""
			}
			if rm.DueDate == "" && rm.DueOdometer == nil {
				continue
			}
			var exists int
			_ = s.store.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM reminders WHERE vehicle_id = ? AND external_id = ?`, v.ID, rm.ExternalID).Scan(&exists)
			if exists > 0 {
				out.Skipped++
				continue
			}
			if err := s.store.CreateReminder(ctx, rm); err == nil {
				out.Counts["reminders"]++
			}
		}
	}
	if rows, err := c.Plans(ctx, lv.ID); err == nil {
		stage := map[string]string{"Backlog": "backlog", "InProgress": "in_progress", "Testing": "testing", "Done": "done"}
		prio := map[string]string{"Low": "low", "Normal": "normal", "Critical": "critical"}
		kind := map[string]string{"ServiceRecord": "service", "RepairRecord": "repair", "UpgradeRecord": "upgrade", "TaxRecord": "expense"}
		for _, row := range rows {
			ext := fmt.Sprintf("planrecords:%d", row.ID)
			var exists int
			_ = s.store.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM plans WHERE vehicle_id = ? AND external_id = ?`, v.ID, ext).Scan(&exists)
			if exists > 0 {
				out.Skipped++
				continue
			}
			p := &store.Plan{VehicleID: v.ID, Title: strings.TrimSpace(row.Description), Notes: row.Notes, Kind: orDefault(kind[row.Type], "service"), Priority: orDefault(prio[row.Priority], "normal"), Stage: orDefault(stage[row.Progress], "backlog"), Estimate: minor(row.Cost, cur), ExternalID: ext}
			if err := s.store.CreatePlan(ctx, p); err == nil {
				out.Counts["plans"]++
			}
		}
	}
	if rows, err := c.Notes(ctx, lv.ID); err == nil {
		for _, row := range rows {
			ext := fmt.Sprintf("notes:%d", row.ID)
			var exists int
			_ = s.store.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM notes WHERE vehicle_id = ? AND external_id = ?`, v.ID, ext).Scan(&exists)
			if exists > 0 {
				out.Skipped++
				continue
			}
			n := &store.Note{VehicleID: v.ID, Title: strings.TrimSpace(row.Description), Body: row.NoteText, Pinned: row.Pinned, ExternalID: ext}
			if err := s.store.CreateNote(ctx, n); err == nil {
				out.Counts["notes"]++
			}
		}
	}
	return out
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// guessCategoryText picks a category from a free-text description (Bosnian/Serbian/Croatian and English words).
func guessCategoryText(desc, kind string) string {
	d := strings.ToLower(desc)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(d, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("gum", "tyre", "tire", "pneu"):
		return "tyres"
	case has("ulje", "oil", "mali servis", "veliki servis"):
		return "oil"
	case has("filter", "filtr"):
		return "filters"
	case has("kočn", "kocn", "brake", "disk", "pločic", "plocic"):
		return "brakes"
	case has("akumulator", "battery", "baterij"):
		return "battery"
	case has("zupčast", "zupcast", "remen", "timing", "belt"):
		return "timing belt"
	case has("svjećic", "svjecic", "spark"):
		return "spark plugs"
	case has("amortizer", "stabilizator", "selen", "ležaj", "lezar", "lezaj", "suspension", "shock", "ramen"):
		return "suspension"
	case has("auspuh", "exhaust", "lambda", "dpf", "katalizator"):
		return "exhaust"
	case has("kvačil", "kvacil", "clutch"):
		return "clutch"
	case has("klima", "a/c", "air con"):
		return "ac"
	case has("staklo", "glass", "windshield", "brisač", "brisac"):
		return "glass"
	case has("registrac", "registration"):
		return "registration"
	case has("osigur", "insur", "kasko"):
		return "insurance"
	case has("pranje", "wash"):
		return "wash"
	case has("tehnič", "tehnic", "inspection", "mot"):
		return "inspection"
	case has("parking"):
		return "parking"
	case has("putarin", "toll"):
		return "toll"
	case has("crijev", "hose", "ventil", "valve", "pump", "pumpa", "hladnjak", "coolant", "antifriz"):
		return "coolant"
	}
	if kind == "expense" {
		return "other"
	}
	return ""
}

// ---- JSON backup of one vehicle ----

type vehicleBackup struct {
	Format    string                  `json:"format"`
	Version   string                  `json:"version"`
	Exported  string                  `json:"exported_at"`
	Vehicle   *store.Vehicle          `json:"vehicle"`
	Records   []store.Record          `json:"records"`
	Fuel      []store.Fuel            `json:"fuel"`
	Odometer  []store.OdometerReading `json:"odometer"`
	Reminders []store.Reminder        `json:"reminders"`
	Plans     []store.Plan            `json:"plans"`
	Notes     []store.Note            `json:"notes"`
	Tyres     []store.TyreSet         `json:"tyre_sets,omitempty"`
	Days      []store.DawarichDay     `json:"dawarich_days"`
}

func (s *Server) handleExportJSON(w http.ResponseWriter, r *http.Request) {
	v := vehicleFrom(r.Context()).vehicle
	b := s.vehicleBackup(r.Context(), v)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+safeName(v.Title())+`.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(b)
}

func (s *Server) vehicleBackup(ctx context.Context, v *store.Vehicle) vehicleBackup {
	b := vehicleBackup{Format: "pocket-garage/vehicle", Version: Version, Exported: store.Now(), Vehicle: v}
	b.Records, _ = s.exportRecords(ctx, v.ID)
	b.Fuel, _ = s.exportFuel(ctx, v.ID)
	hist, _ := s.store.OdometerHistory(ctx, v.ID)
	for _, o := range hist {
		if o.Source != "fuel" && o.Source != "record" {
			b.Odometer = append(b.Odometer, o)
		}
	}
	b.Reminders, _ = s.store.ListReminders(ctx, v.ID, "")
	b.Plans, _ = s.store.ListPlans(ctx, v.ID)
	b.Notes, _ = s.store.ListNotes(ctx, v.ID)
	b.Tyres, _ = s.store.ListTyreSets(ctx, v.ID)
	b.Days, _ = s.store.DawarichDays(ctx, v.ID, "2000-01-01", "2100-01-01")
	return b
}

func (s *Server) handleImportJSON(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	var b vehicleBackup
	if err := decode(r, &b); err != nil || b.Vehicle == nil {
		writeErr(w, http.StatusBadRequest, "not a Pocket Garage vehicle backup")
		return
	}
	v, _, err := s.importVehicle(ctx, u.ID, &b)
	if err != nil {
		s.fail(w, err, "create vehicle")
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

// importVehicle adds a vehicle backup as a new vehicle of uid, with its
// records, fuel, readings, reminders, plans, notes and driven days.
func (s *Server) importVehicle(ctx context.Context, uid int64, b *vehicleBackup) (*store.Vehicle, map[string]int, error) {
	v := *b.Vehicle
	v.ID, v.OwnerID, v.ImagePath, v.HasImage, v.ExternalID = 0, uid, "", false, ""
	v.Members, v.Summary, v.Role = nil, nil, ""
	if err := s.store.CreateVehicle(ctx, &v); err != nil {
		return nil, nil, err
	}
	n := map[string]int{}
	add := func(kind string, err error) {
		if err == nil {
			n[kind]++
		}
	}
	for _, rc := range b.Records {
		rc.ID, rc.VehicleID, rc.ExternalID, rc.FireflyID, rc.CreatedBy = 0, v.ID, "", "", &uid
		if rc.Parts == nil {
			rc.Parts = []store.Part{}
		}
		add("records", s.store.CreateRecord(ctx, &rc))
	}
	for _, f := range b.Fuel {
		f.ID, f.VehicleID, f.ExternalID, f.FireflyID, f.CreatedBy = 0, v.ID, "", "", &uid
		add("fuel", s.store.CreateFuel(ctx, &f))
	}
	for _, o := range b.Odometer {
		o.ID, o.VehicleID, o.ExternalID = 0, v.ID, ""
		add("odometer", s.store.CreateOdometer(ctx, &o))
	}
	for _, rm := range b.Reminders {
		rm.ID, rm.VehicleID, rm.ExternalID = 0, v.ID, ""
		add("reminders", s.store.CreateReminder(ctx, &rm))
	}
	for _, p := range b.Plans {
		p.ID, p.VehicleID, p.RecordID, p.ExternalID = 0, v.ID, nil, ""
		add("plans", s.store.CreatePlan(ctx, &p))
	}
	for _, nt := range b.Notes {
		nt.ID, nt.VehicleID, nt.ExternalID = 0, v.ID, ""
		add("notes", s.store.CreateNote(ctx, &nt))
	}
	for _, ts := range b.Tyres {
		ts.ID, ts.VehicleID = 0, v.ID
		add("tyres", s.store.CreateTyreSet(ctx, &ts))
	}
	for _, d := range b.Days {
		_ = s.store.PutDawarichDay(ctx, v.ID, d.Date, d.Km, d.TotalKm)
	}
	s.store.LogActivity(ctx, v.ID, uid, "imported from backup", v.Title())
	return &v, n, nil
}

// ---- every vehicle of a person (Pocket Move) ----

type garageBackup struct {
	Format   string          `json:"format"`
	Version  string          `json:"version"`
	Exported string          `json:"exported_at"`
	Vehicles []vehicleBackup `json:"vehicles"`
}

// The export and the change feed (changes.go) are built from the same
// pieces, so an element of one is the element of the other.

// garageFormat names the export of every vehicle of a person.
const garageFormat = "pocket-garage/vehicles"

// newGarageBackup is the export's top level, without the vehicles.
func newGarageBackup() garageBackup {
	return garageBackup{Format: garageFormat, Version: Version, Exported: store.Now(), Vehicles: []vehicleBackup{}}
}

// exportVehicles are the vehicles the export carries for a person: the ones
// they own.
func (s *Server) exportVehicles(ctx context.Context, uid int64) ([]store.Vehicle, error) {
	return s.store.ListVehicles(ctx, store.VehicleFilter{UserID: uid, OwnerID: uid})
}

// exportRecords are a vehicle's records as its backup carries them.
func (s *Server) exportRecords(ctx context.Context, vehicleID int64) ([]store.Record, error) {
	return s.store.ListRecords(ctx, vehicleID, store.RecordFilter{})
}

// exportFuel are a vehicle's fill-ups as its backup carries them (with the
// figures derived over the whole list).
func (s *Server) exportFuel(ctx context.Context, vehicleID int64) ([]store.Fuel, error) {
	return s.store.ListFuel(ctx, vehicleID)
}

// handleExportAll is every vehicle the person owns, each as its vehicle
// backup; POST /import takes it back.
func (s *Server) handleExportAll(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	vs, err := s.exportVehicles(ctx, u.ID)
	if err != nil {
		s.fail(w, err, "export")
		return
	}
	out := newGarageBackup()
	for i := range vs {
		out.Vehicles = append(out.Vehicles, s.vehicleBackup(ctx, &vs[i]))
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="pocket-garage-%s.json"`, time.Now().Format("2006-01-02")))
	_ = json.NewEncoder(w).Encode(out)
}

// handleImportAll takes every vehicle of a POST /export.json (or one vehicle
// backup). It only adds: a vehicle the person already has (same VIN, else
// the same plate, else the same name, year, make and model) is skipped with
// everything in it, so the same file twice adds nothing.
func (s *Server) handleImportAll(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(ctx)
	var in struct {
		garageBackup
		Vehicle *store.Vehicle `json:"vehicle"`
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	if err != nil || json.Unmarshal(raw, &in) != nil {
		writeErr(w, http.StatusBadRequest, "not a Pocket Garage export")
		return
	}
	list := in.Vehicles
	if in.Vehicle != nil {
		var one vehicleBackup
		_ = json.Unmarshal(raw, &one)
		list = append(list, one)
	}
	if len(list) == 0 && in.Format != garageFormat {
		writeErr(w, http.StatusBadRequest, "not a Pocket Garage export")
		return
	}
	have, err := s.store.ListVehicles(ctx, store.VehicleFilter{UserID: u.ID, OwnerID: u.ID})
	if err != nil {
		s.fail(w, err, "import")
		return
	}
	res := map[string]int{"vehicles": 0, "skipped": 0, "records": 0, "fuel": 0, "odometer": 0, "reminders": 0, "plans": 0, "notes": 0}
	for i := range list {
		b := &list[i]
		if b.Vehicle == nil {
			continue
		}
		if sameVehicle(have, b.Vehicle) {
			res["skipped"]++
			continue
		}
		v, n, err := s.importVehicle(ctx, u.ID, b)
		if err != nil {
			s.fail(w, err, "import")
			return
		}
		have = append(have, *v)
		res["vehicles"]++
		for k, c := range n {
			res[k] += c
		}
	}
	writeJSON(w, http.StatusOK, res)
}

// sameVehicle reports whether v is already among have: by VIN when both
// have one, else by plate when both have one, else by name, year, make and
// model.
func sameVehicle(have []store.Vehicle, v *store.Vehicle) bool {
	norm := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }
	for _, h := range have {
		switch {
		case norm(v.VIN) != "" && norm(h.VIN) != "":
			if norm(v.VIN) == norm(h.VIN) {
				return true
			}
		case norm(v.Plate) != "" && norm(h.Plate) != "":
			if norm(v.Plate) == norm(h.Plate) {
				return true
			}
		default:
			if norm(v.Name) == norm(h.Name) && v.Year == h.Year && norm(v.Make) == norm(h.Make) && norm(v.Model) == norm(h.Model) {
				return true
			}
		}
	}
	return false
}
