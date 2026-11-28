package server

import (
	"net/http"
	"strings"

	"github.com/abjelosevic88/pocket-homelab-garage/internal/currency"
	"github.com/abjelosevic88/pocket-homelab-garage/internal/store"
)

var validTyreSeasons = map[string]bool{
	"summer": true, "winter": true, "all_season": true, "track": true, "other": true,
}

func (s *Server) handleListTyres(w http.ResponseWriter, r *http.Request) {
	v := vehicleFrom(r.Context()).vehicle
	sets, err := s.store.ListTyreSets(r.Context(), v.ID)
	if err != nil {
		s.fail(w, err, "tyres")
		return
	}
	swaps, err := s.store.ListTyreSwaps(r.Context(), v.ID)
	if err != nil {
		s.fail(w, err, "tyre swaps")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sets": sets, "swaps": swaps})
}

type tyreInput struct {
	Name            *string  `json:"name"`
	Season          *string  `json:"season"`
	Brand           *string  `json:"brand"`
	Model           *string  `json:"model"`
	Size            *string  `json:"size"`
	DOT             *string  `json:"dot"`
	PurchaseDate    *string  `json:"purchase_date"`
	PurchasePrice   *int64   `json:"purchase_price"`
	Currency        *string  `json:"currency"`
	TreadMM         *float64 `json:"tread_mm"`
	StorageLocation *string  `json:"storage_location"`
	Active          *bool    `json:"active"`
	MountedAt       *string  `json:"mounted_at"`
	MountedOdo      *float64 `json:"mounted_odo"`
	AccumulatedKm   *float64 `json:"accumulated_km"`
	Notes           *string  `json:"notes"`
}

func applyTyre(v *store.Vehicle, t *store.TyreSet, in tyreInput, keys map[string]bool) string {
	str := func(k string, dst *string, src *string) {
		if keys[k] && src != nil {
			*dst = strings.TrimSpace(*src)
		}
	}
	str("name", &t.Name, in.Name)
	str("season", &t.Season, in.Season)
	str("brand", &t.Brand, in.Brand)
	str("model", &t.Model, in.Model)
	str("size", &t.Size, in.Size)
	str("dot", &t.DOT, in.DOT)
	str("purchase_date", &t.PurchaseDate, in.PurchaseDate)
	str("storage_location", &t.StorageLocation, in.StorageLocation)
	str("mounted_at", &t.MountedAt, in.MountedAt)
	str("notes", &t.Notes, in.Notes)
	if keys["purchase_price"] && in.PurchasePrice != nil {
		t.PurchasePrice = *in.PurchasePrice
	}
	if keys["currency"] && in.Currency != nil {
		t.Currency = strings.ToUpper(strings.TrimSpace(*in.Currency))
	}
	if keys["tread_mm"] && in.TreadMM != nil {
		t.TreadMM = *in.TreadMM
	}
	if keys["active"] && in.Active != nil {
		t.Active = *in.Active
	}
	if keys["mounted_odo"] && in.MountedOdo != nil {
		t.MountedOdo = *in.MountedOdo
	}
	if keys["accumulated_km"] && in.AccumulatedKm != nil {
		t.AccumulatedKm = *in.AccumulatedKm
	}
	if t.Season == "" {
		t.Season = "summer"
	}
	if !validTyreSeasons[t.Season] {
		return "season must be summer, winter, all_season, track or other"
	}
	if t.Name == "" {
		parts := []string{}
		if t.Brand != "" {
			parts = append(parts, t.Brand)
		}
		if t.Model != "" {
			parts = append(parts, t.Model)
		}
		if len(parts) == 0 && t.Size != "" {
			parts = append(parts, t.Size)
		}
		if len(parts) == 0 {
			parts = append(parts, strings.ReplaceAll(t.Season, "_", " ")+" tyres")
		}
		t.Name = strings.Join(parts, " ")
	}
	if t.Currency == "" {
		t.Currency = v.Currency
	}
	if !currency.Valid(t.Currency) {
		return "unknown currency"
	}
	if !validDate(t.PurchaseDate) || !validDate(t.MountedAt) {
		return "dates must be YYYY-MM-DD"
	}
	return ""
}

func (s *Server) handleCreateTyre(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	v := vehicleFrom(r.Context()).vehicle
	var in tyreInput
	keys, err := decodeKeys(r, &in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	t := &store.TyreSet{VehicleID: v.ID, Currency: v.Currency, Season: "summer"}
	if msg := applyTyre(v, t, in, keys); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if t.Active {
		if t.MountedAt == "" {
			t.MountedAt = store.Today()
		}
		if t.MountedOdo == 0 {
			reading, date := s.store.LatestOdometer(r.Context(), v.ID)
			t.MountedOdo = reading + s.store.DawarichKmSince(r.Context(), v.ID, date)
		}
	}
	if err := s.store.CreateTyreSet(r.Context(), t); err != nil {
		s.fail(w, err, "create tyre set")
		return
	}
	s.store.LogActivity(r.Context(), v.ID, userFrom(r.Context()).ID, "added tyre set", t.Name)
	out, _ := s.store.GetTyreSet(r.Context(), v.ID, t.ID)
	if out == nil {
		out = t
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handleUpdateTyre(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	v := vehicleFrom(r.Context()).vehicle
	t, err := s.store.GetTyreSet(r.Context(), v.ID, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "tyre set")
		return
	}
	var in tyreInput
	keys, err := decodeKeys(r, &in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if msg := applyTyre(v, t, in, keys); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if err := s.store.UpdateTyreSet(r.Context(), t); err != nil {
		s.fail(w, err, "update tyre set")
		return
	}
	out, _ := s.store.GetTyreSet(r.Context(), v.ID, t.ID)
	if out == nil {
		out = t
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteTyre(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	v := vehicleFrom(r.Context()).vehicle
	if err := s.store.DeleteTyreSet(r.Context(), v.ID, idParam(r, "id")); err != nil {
		s.fail(w, err, "delete tyre set")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMountTyre(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	v := vehicleFrom(r.Context()).vehicle
	setID := idParam(r, "id")
	var in struct {
		Date      string  `json:"date"`
		Odometer  float64 `json:"odometer"`
		TreadMM   float64 `json:"tread_mm"`
		Notes     string  `json:"notes"`
		LogRecord bool    `json:"log_record"`
		Cost      int64   `json:"cost"`
		Currency  string  `json:"currency"`
		Vendor    string  `json:"vendor"`
		moneyChoice
	}
	_ = decode(r, &in)
	if in.Date == "" {
		in.Date = store.Today()
	}
	if !validDate(in.Date) {
		writeErr(w, http.StatusBadRequest, "date must be YYYY-MM-DD")
		return
	}
	if in.Odometer <= 0 {
		reading, date := s.store.LatestOdometer(r.Context(), v.ID)
		in.Odometer = reading + s.store.DawarichKmSince(r.Context(), v.ID, date)
	}
	mounted, err := s.store.MountTyreSet(r.Context(), v.ID, setID, in.Date, in.Odometer, in.TreadMM, in.Notes)
	if err != nil {
		s.fail(w, err, "mount tyre set")
		return
	}
	uid := userFrom(r.Context()).ID
	s.store.LogActivity(r.Context(), v.ID, uid, "mounted tyres", mounted.Name)
	var rec *store.Record
	if in.LogRecord {
		cur := strings.ToUpper(strings.TrimSpace(in.Currency))
		if cur == "" || !currency.Valid(cur) {
			cur = v.Currency
		}
		odo := in.Odometer
		rec = &store.Record{
			VehicleID:   v.ID,
			Kind:        "service",
			Category:    "tyres",
			Date:        in.Date,
			Odometer:    &odo,
			Description: "Mounted " + mounted.Name + " (" + strings.ReplaceAll(mounted.Season, "_", " ") + ")",
			Notes:       strings.TrimSpace(in.Notes),
			Vendor:      strings.TrimSpace(in.Vendor),
			Cost:        in.Cost,
			Currency:    cur,
			Source:      "manual",
			CreatedBy:   &uid,
			Parts:       []store.Part{},
		}
		rec.FXRate, _ = s.rate(r.Context(), rec.Currency, v.Currency, rec.Date)
		rec.CostHome = currency.Convert(rec.Cost, rec.Currency, v.Currency, rec.FXRate)
		if err := s.store.CreateRecord(r.Context(), rec); err == nil {
			s.afterRecordChange(r.Context(), v, rec)
			s.bookRecord(r.Context(), userFrom(r.Context()), v, rec, in.moneyChoice)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tyre_set": mounted, "record": rec})
}
