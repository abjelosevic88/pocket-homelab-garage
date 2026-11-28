package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
)

func TestReceiptParser(t *testing.T) {
	text := `
NESTRO PETROL a.d. Banja Luka
Datum: 04.11.2026 14:22
EURO DIZEL 5
37,67 L x 3,85 KM/L
UKUPNO ZA PLATITI: 145,03 BAM
`
	res := parseReceiptText(text, "BAM")
	if res.Station != "Nestro Petrol" {
		t.Errorf("station = %q, want Nestro Petrol", res.Station)
	}
	if res.Date != "2026-11-04" {
		t.Errorf("date = %q, want 2026-11-04", res.Date)
	}
	if res.Currency != "BAM" {
		t.Errorf("currency = %q, want BAM", res.Currency)
	}
	if res.Cost != 14503 {
		t.Errorf("cost = %d, want 14503", res.Cost)
	}
	if res.Volume < 37.6 || res.Volume > 37.7 {
		t.Errorf("volume = %v, want 37.67", res.Volume)
	}
	if !strings.Contains(strings.ToLower(res.Grade), "dizel") {
		t.Errorf("grade = %q", res.Grade)
	}
}

func TestVINLocalDecode(t *testing.T) {
	res := decodeVINLocal("TMBJJ65J1E3012345")
	if !res.Valid || res.Make != "Škoda" || res.Year != 2014 || res.Country != "Czech Republic" {
		t.Fatalf("unexpected VIN decode: %+v", res)
	}
}

func TestGarageUpgradesEndToEnd(t *testing.T) {
	p := newTwoPeople(t)
	g := p.seedOwner()
	base := fmt.Sprintf("/api/v1/vehicles/%d", g.vehicle)

	// 1. Update vehicle with specs, estimated_value, purchase details
	code, body := p.do(p.aTok, "PUT", base, map[string]any{
		"purchase_date":   "2022-01-15",
		"purchase_price":  1130000,
		"purchase_odo":    210000,
		"estimated_value": 750000,
		"specs": map[string]any{
			"tyre_size":           "205/45 R16",
			"tyre_pressure_front": "2.2 bar",
			"oil_viscosity":       "5W-30",
			"mechanic_name":       "Zeljo",
			"mechanic_phone":      "+38765111222",
		},
	})
	if code != 200 || !strings.Contains(body, `"estimated_value":750000`) || !strings.Contains(body, `"205/45 R16"`) {
		t.Fatalf("update vehicle specs: %d %s", code, body)
	}

	// 2. Tyre sets: create summer (active at 250000) and winter, then mount winter at 260000
	code, body = p.do(p.aTok, "POST", base+"/tyres", map[string]any{
		"name": "Sava Intensa Summer", "season": "summer", "size": "205/45 R16",
		"dot": "2422", "tread_mm": 6.5, "active": true, "mounted_at": "2026-04-01", "mounted_odo": 250000,
	})
	if code != 201 {
		t.Fatalf("create summer tyres: %d %s", code, body)
	}
	summerID := p.id(body, "id")
	code, body = p.do(p.aTok, "POST", base+"/tyres", map[string]any{
		"name": "Michelin Alpin Winter", "season": "winter", "size": "185/60 R15",
		"dot": "3823", "tread_mm": 7.5, "storage_location": "Basement rack",
	})
	if code != 201 {
		t.Fatalf("create winter tyres: %d %s", code, body)
	}
	winterID := p.id(body, "id")

	code, body = p.do(p.aTok, "POST", fmt.Sprintf("%s/tyres/%d/mount", base, winterID), map[string]any{
		"date": "2026-11-15", "odometer": 260000, "tread_mm": 7.2, "log_record": true, "cost": 4000, "vendor": "Vulkanizer",
	})
	if code != 200 || !strings.Contains(body, `"active":true`) {
		t.Fatalf("mount winter tyres: %d %s", code, body)
	}
	code, body = p.do(p.aTok, "GET", base+"/tyres", nil)
	if code != 200 || !strings.Contains(body, `"accumulated_km":10000`) {
		t.Fatalf("summer tyres should have banked 10000 km: %d %s", code, body)
	}
	_ = summerID

	// 3. Hygiene & auto-categorize & starter reminder pack
	code, _ = p.do(p.aTok, "POST", base+"/records", map[string]any{
		"kind": "repair", "description": "Zamjena pumpe ulja i kartera", "date": "2026-08-10", "cost": 40000,
	})
	if code != 201 {
		t.Fatalf("create uncategorized record: %d", code)
	}
	code, body = p.do(p.aTok, "GET", base+"/hygiene", nil)
	if code != 200 || !strings.Contains(body, "uncategorized_records") {
		t.Fatalf("hygiene report: %d %s", code, body)
	}
	code, body = p.do(p.aTok, "POST", base+"/hygiene/auto-categorize", map[string]any{})
	if code != 200 || !strings.Contains(body, `"updated":`) {
		t.Fatalf("auto-categorize: %d %s", code, body)
	}
	code, body = p.do(p.aTok, "POST", base+"/reminders/pack", map[string]any{"keys": []string{"oil", "tyres", "registration"}})
	if code != 201 || !strings.Contains(body, `"count":3`) {
		t.Fatalf("reminder pack: %d %s", code, body)
	}

	// 4. Reports TCO + Fleet report
	code, body = p.do(p.aTok, "GET", base+"/reports", nil)
	if code != 200 || !strings.Contains(body, `"depreciation":380000`) || !strings.Contains(body, `"has_depreciation":true`) {
		t.Fatalf("reports TCO: %d %s", code, body)
	}
	code, body = p.do(p.aTok, "GET", "/api/v1/reports/fleet", nil)
	if code != 200 || !strings.Contains(body, `"depreciation_home"`) {
		t.Fatalf("fleet report: %d %s", code, body)
	}

	// 5. Printable Service Book + Public Share link (unauthenticated)
	code, body = p.do(p.aTok, "GET", base+"/service-book", nil)
	if code != 200 || !strings.Contains(body, "Service &amp; maintenance history") || !strings.Contains(body, "205/45 R16") {
		t.Fatalf("service book: %d", code)
	}
	code, body = p.do(p.aTok, "POST", base+"/shares", map[string]any{
		"label": "Buyer link", "show_prices": false, "show_notes": false, "show_fuel": true,
	})
	if code != 201 {
		t.Fatalf("create share: %d %s", code, body)
	}
	var sh struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
	}
	_ = json.Unmarshal([]byte(body), &sh)
	if sh.Token == "" {
		t.Fatalf("empty share token: %s", body)
	}
	// Public JSON & HTML access without any auth token
	code, body = p.do("", "GET", "/api/v1/public/share/"+sh.Token, nil)
	if code != 200 || strings.Contains(body, `"cost_total"`) || !strings.Contains(body, `"fuel"`) {
		t.Fatalf("public share JSON: %d %s", code, body)
	}
	code, body = p.do("", "GET", "/share/"+sh.Token, nil)
	if code != 200 || !strings.Contains(body, "Buyer link") {
		t.Fatalf("public share HTML: %d", code)
	}
	// Revoke share
	code, _ = p.do(p.aTok, "DELETE", fmt.Sprintf("%s/shares/%d", base, sh.ID), nil)
	if code != 204 {
		t.Fatalf("delete share: %d", code)
	}
	code, _ = p.do("", "GET", "/api/v1/public/share/"+sh.Token, nil)
	if code != 404 {
		t.Fatalf("revoked share should 404, got %d", code)
	}

	// 6. Receipt upload linked to fuel + document count + GPS nearest station
	code, body = p.do(p.aTok, "POST", base+"/fuel", map[string]any{
		"date": "2026-11-20", "odometer": 261000, "volume": 35, "cost": 13500, "station": "Nestro Centar",
		"lat": 44.7722, "lng": 17.1910,
	})
	if code != 201 {
		t.Fatalf("create fuel with gps: %d %s", code, body)
	}
	fuelID := p.id(body, "id")
	// Upload linked receipt via multipart
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "receipt.txt")
	_, _ = fw.Write([]byte("Nestro Centar 35.00 L x 3.85 BAM"))
	_ = mw.WriteField("kind", "receipt")
	_ = mw.WriteField("link_kind", "fuel")
	_ = mw.WriteField("link_id", fmt.Sprintf("%d", fuelID))
	mw.Close()
	req := httptest.NewRequest("POST", base+"/documents", &buf)
	req.Header.Set("Authorization", "Bearer "+p.aTok)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	p.s.Router().ServeHTTP(rec, req)
	if rec.Code != 201 {
		t.Fatalf("upload linked receipt: %d %s", rec.Code, rec.Body.String())
	}
	code, body = p.do(p.aTok, "GET", fmt.Sprintf("%s/documents?link_kind=fuel&link_id=%d", base, fuelID), nil)
	if code != 200 || !strings.Contains(body, `"link_kind":"fuel"`) {
		t.Fatalf("filtered linked docs: %d %s", code, body)
	}
	code, body = p.do(p.aTok, "GET", base+"/fuel", nil)
	if code != 200 || !strings.Contains(body, `"documents":1`) {
		t.Fatalf("fuel should report documents:1: %d %s", code, body)
	}
	// Nearest station from GPS (~50m away)
	code, body = p.do(p.aTok, "GET", base+"/suggestions?lat=44.7724&lng=17.1911", nil)
	if code != 200 || !strings.Contains(body, `"Nestro Centar"`) || !strings.Contains(body, `"nearest_station"`) {
		t.Fatalf("nearest station: %d %s", code, body)
	}
}

func TestCoreLinkVehiclesWrite(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v1/auth/introspect" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"active": true, "kind": "delegated", "scope": "vehicles:read vehicles:write", "audience": "garage",
			"user": map[string]any{"id": 1, "sub": "owner@example.com", "email": "owner@example.com", "name": "Owner", "role": "admin"},
			"app":  map[string]any{"id": 9, "slug": "ai", "name": "Pocket AI"},
		})
	}))
	t.Cleanup(srv.Close)
	p := newTwoPeople(t, func(s *Server) { s.core = core.New(srv.URL, core.Options{DB: s.store.DB, Token: "pca_garage"}) })
	g := p.seedOwner()
	base := fmt.Sprintf("/api/v1/vehicles/%d", g.vehicle)

	if code, body := p.do("pcx_ai", "POST", base+"/fuel", map[string]any{"date": "2026-11-25", "odometer": 150000, "volume": 40, "cost": 14000, "station": "INA"}); code != 201 {
		t.Fatalf("vehicles:write fuel: %d %s", code, body)
	}
	if code, body := p.do("pcx_ai", "POST", base+"/records", map[string]any{"kind": "service", "description": "Oil change", "date": "2026-11-25"}); code != 201 {
		t.Fatalf("vehicles:write record: %d %s", code, body)
	}
	code, body := p.do("pcx_ai", "POST", base+"/reminders", map[string]any{"title": "Oil next", "due_date": "2027-11-25"})
	if code != 201 {
		t.Fatalf("vehicles:write reminder: %d %s", code, body)
	}
	remID := p.id(body, "id")
	if code, body := p.do("pcx_ai", "POST", fmt.Sprintf("%s/reminders/%d/done", base, remID), map[string]any{}); code != 200 {
		t.Fatalf("vehicles:write reminder done: %d %s", code, body)
	}
	// Still cannot delete vehicle or touch settings
	if code, _ := p.do("pcx_ai", "DELETE", base, nil); code != 403 {
		t.Fatalf("vehicles:write should not allow DELETE vehicle, got %d", code)
	}
	if code, _ := p.do("pcx_ai", "GET", "/api/v1/settings", nil); code != 403 {
		t.Fatalf("vehicles:write should not allow settings, got %d", code)
	}
}
