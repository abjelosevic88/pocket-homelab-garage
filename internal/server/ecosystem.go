package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-garage/internal/currency"
	"github.com/abjelosevic88/pocket-homelab-garage/internal/money"
	"github.com/abjelosevic88/pocket-homelab-garage/internal/store"
)

// ---- Pocket Money reconciliation (read + match + import) ----

var moneyReadScopes = []string{"accounts:read", "transactions:read"}

func (s *Server) moneyReadFor(ctx context.Context, u *store.User) (*moneyLink, error) {
	if u == nil {
		return nil, errors.New("nobody to read for")
	}
	st := s.settingsFor(ctx, u.ID)
	switch connMode(st.MoneyMode, st.MoneyToken) {
	case modeOff:
		return nil, errors.New("Pocket Money is switched off in Settings → Integrations")
	case modeDirect:
		if st.MoneyToken == "" {
			return nil, errors.New("Pocket Money is set to a direct connection but has no token")
		}
		base := st.MoneyURL
		if base == "" {
			base = s.resolveSibling(ctx, "money")
		}
		if base == "" {
			return nil, errors.New("set the Pocket Money URL in Settings → Integrations")
		}
		return &moneyLink{client: money.New(base, st.MoneyToken, 20*time.Second), via: modeDirect, public: base}, nil
	}
	if !s.core.Configured() {
		return nil, errors.New("Pocket Money through Pocket Core is unavailable")
	}
	tok, err := s.core.ActAs(ctx, u.Email, "money", moneyReadScopes...)
	if err != nil {
		return nil, err
	}
	return &moneyLink{client: money.New(tok.URL, tok.AccessToken, 20*time.Second), via: "core", public: firstNonEmpty(tok.PublicURL, tok.URL)}, nil
}

type reconcileMatch struct {
	GarageKind  string            `json:"garage_kind"` // fuel | record
	GarageID    int64             `json:"garage_id"`
	GarageDate  string            `json:"garage_date"`
	GarageTitle string            `json:"garage_title"`
	GarageCost  int64             `json:"garage_cost"`
	Currency    string            `json:"currency"`
	MoneyTx     money.Transaction `json:"money_tx"`
	Confidence  string            `json:"confidence"` // exact | near_date
}

func (s *Server) handleMoneyReconcile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := vehicleFrom(ctx).vehicle
	u := userFrom(ctx)
	ml, err := s.moneyReadFor(ctx, u)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"connected": false, "error": err.Error(), "tag": v.FireflyTag,
			"suggested_matches": []reconcileMatch{}, "unmatched_money": []money.Transaction{}, "unlinked_garage": []map[string]any{},
		})
		return
	}
	q := r.URL.Query()
	tag := strings.TrimSpace(q.Get("tag"))
	if tag == "" && q.Get("q") == "" {
		tag = v.FireflyTag
	}
	query := strings.TrimSpace(q.Get("q"))
	if tag == "" && query == "" {
		query = v.Model
	}
	txs, err := ml.client.ListTransactions(ctx, tag, query, q.Get("from"), q.Get("to"), 200)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"connected": false, "error": err.Error(), "tag": tag, "url": ml.public,
			"suggested_matches": []reconcileMatch{}, "unmatched_money": []money.Transaction{}, "unlinked_garage": []map[string]any{},
		})
		return
	}

	recs, _ := s.store.ListRecords(ctx, v.ID, store.RecordFilter{})
	fills, _ := s.store.ListFuel(ctx, v.ID)

	linkedTx := map[int64]bool{}
	type gEntry struct {
		kind, date, title, cur string
		id, cost               int64
	}
	var unlinked []gEntry
	for _, rc := range recs {
		if rc.MoneyTxID != nil && *rc.MoneyTxID > 0 {
			linkedTx[*rc.MoneyTxID] = true
		} else if rc.Cost > 0 {
			unlinked = append(unlinked, gEntry{kind: "record", id: rc.ID, date: rc.Date, title: rc.Description, cost: rc.Cost, cur: rc.Currency})
		}
	}
	for _, f := range fills {
		if f.MoneyTxID != nil && *f.MoneyTxID > 0 {
			linkedTx[*f.MoneyTxID] = true
		} else if f.Cost > 0 {
			title := "Fill-up"
			if f.Station != "" {
				title += " · " + f.Station
			}
			unlinked = append(unlinked, gEntry{kind: "fuel", id: f.ID, date: f.Date, title: title, cost: f.Cost, cur: f.Currency})
		}
	}

	matchedGarage := map[string]bool{}
	matches := []reconcileMatch{}
	unmatchedMoney := []money.Transaction{}

	for _, tx := range txs {
		if linkedTx[tx.ID] {
			continue
		}
		var bestIdx = -1
		var bestDiff = 999
		for i, g := range unlinked {
			gk := fmt.Sprintf("%s:%d", g.kind, g.id)
			if matchedGarage[gk] {
				continue
			}
			if g.cost != tx.Amount || !strings.EqualFold(g.cur, tx.Currency) {
				continue
			}
			diff := absDays(g.date, tx.Date)
			if diff <= 3 && diff < bestDiff {
				bestDiff = diff
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			g := unlinked[bestIdx]
			matchedGarage[fmt.Sprintf("%s:%d", g.kind, g.id)] = true
			conf := "exact"
			if bestDiff > 0 {
				conf = "near_date"
			}
			matches = append(matches, reconcileMatch{
				GarageKind: g.kind, GarageID: g.id, GarageDate: g.date, GarageTitle: g.title,
				GarageCost: g.cost, Currency: g.cur, MoneyTx: tx, Confidence: conf,
			})
		} else {
			unmatchedMoney = append(unmatchedMoney, tx)
		}
	}

	unlinkedOut := []map[string]any{}
	for _, g := range unlinked {
		if matchedGarage[fmt.Sprintf("%s:%d", g.kind, g.id)] {
			continue
		}
		unlinkedOut = append(unlinkedOut, map[string]any{
			"kind": g.kind, "id": g.id, "date": g.date, "title": g.title, "cost": g.cost, "currency": g.cur,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"connected":         true,
		"url":               ml.public,
		"tag":               tag,
		"query":             query,
		"linked_count":      len(linkedTx),
		"suggested_matches": matches,
		"unmatched_money":   unmatchedMoney,
		"unlinked_garage":   unlinkedOut,
	})
}

func absDays(a, b string) int {
	ta, err1 := store.ParseDate(a)
	tb, err2 := store.ParseDate(b)
	if err1 != nil || err2 != nil {
		return 999
	}
	d := int(math.Abs(tb.Sub(ta).Hours() / 24))
	return d
}

// handleMoneyLink links an existing Garage record or fill-up to an existing Money tx ID without creating a duplicate.
func (s *Server) handleMoneyLink(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	v := vehicleFrom(r.Context()).vehicle
	u := userFrom(r.Context())
	var in struct {
		GarageKind string `json:"garage_kind"` // record | fuel
		GarageID   int64  `json:"garage_id"`
		MoneyTxID  int64  `json:"money_tx_id"`
	}
	if err := decode(r, &in); err != nil || in.GarageID <= 0 || in.MoneyTxID <= 0 {
		writeErr(w, http.StatusBadRequest, "garage_kind, garage_id and money_tx_id are required")
		return
	}
	switch in.GarageKind {
	case "record":
		if _, err := s.store.GetRecord(r.Context(), v.ID, in.GarageID); err != nil {
			s.fail(w, err, "record")
			return
		}
		if err := s.store.SetRecordMoney(r.Context(), v.ID, in.GarageID, in.MoneyTxID, u.ID); err != nil {
			s.fail(w, err, "link record")
			return
		}
	case "fuel":
		if _, err := s.store.GetFuel(r.Context(), v.ID, in.GarageID); err != nil {
			s.fail(w, err, "fuel")
			return
		}
		if err := s.store.SetFuelMoney(r.Context(), v.ID, in.GarageID, in.MoneyTxID, u.ID); err != nil {
			s.fail(w, err, "link fuel")
			return
		}
	default:
		writeErr(w, http.StatusBadRequest, "garage_kind must be record or fuel")
		return
	}
	s.store.LogActivity(r.Context(), v.ID, u.ID, "linked Pocket Money tx", fmt.Sprintf("#%d", in.MoneyTxID))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleMoneyImport creates a Garage record or fuel entry from a Pocket Money transaction and links it immediately.
func (s *Server) handleMoneyImport(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	ctx := r.Context()
	v := vehicleFrom(ctx).vehicle
	u := userFrom(ctx)
	var in struct {
		As          string  `json:"as"` // service | repair | upgrade | expense | fuel
		MoneyTxID   int64   `json:"money_tx_id"`
		Date        string  `json:"date"`
		Amount      int64   `json:"amount"`
		Currency    string  `json:"currency"`
		Description string  `json:"description"`
		Payee       string  `json:"payee"`
		Notes       string  `json:"notes"`
		Odometer    float64 `json:"odometer"`
		Volume      float64 `json:"volume"`
	}
	if err := decode(r, &in); err != nil || in.MoneyTxID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid json or missing money_tx_id")
		return
	}
	if in.Date == "" || !validDate(in.Date) {
		in.Date = store.Today()
	}
	cur := strings.ToUpper(strings.TrimSpace(in.Currency))
	if cur == "" || !currency.Valid(cur) {
		cur = v.Currency
	}
	rate, _ := s.rate(ctx, cur, v.Currency, in.Date)
	costHome := currency.Convert(in.Amount, cur, v.Currency, rate)

	if in.As == "fuel" {
		if in.Volume <= 0 {
			writeErr(w, http.StatusBadRequest, "volume is required to import as fuel")
			return
		}
		odo := in.Odometer
		if odo <= 0 {
			odo, _ = s.store.LatestOdometer(ctx, v.ID)
		}
		f := &store.Fuel{
			VehicleID: v.ID, Date: in.Date, Odometer: odo, Volume: in.Volume,
			Cost: in.Amount, Currency: cur, CostHome: costHome, FXRate: rate,
			FullTank: true, Station: strings.TrimSpace(in.Payee), Notes: strings.TrimSpace(in.Notes),
			Source: "money", CreatedBy: &u.ID,
		}
		if err := s.store.CreateFuel(ctx, f); err != nil {
			s.fail(w, err, "import fuel")
			return
		}
		_ = s.store.SetFuelMoney(ctx, v.ID, f.ID, in.MoneyTxID, u.ID)
		s.store.LogActivity(ctx, v.ID, u.ID, "imported fill-up from Pocket Money", f.Station)
		writeJSON(w, http.StatusCreated, s.fuelWithStats(ctx, v.ID, f.ID))
		return
	}

	kind := in.As
	if !store.ValidRecordKind(kind) {
		kind = "expense"
	}
	desc := strings.TrimSpace(in.Description)
	if desc == "" {
		desc = firstNonEmpty(strings.TrimSpace(in.Payee), "Pocket Money expense")
	}
	rec := &store.Record{
		VehicleID: v.ID, Kind: kind, Category: guessCategorySmart(desc, in.Notes, kind),
		Date: in.Date, Description: desc, Vendor: strings.TrimSpace(in.Payee), Notes: strings.TrimSpace(in.Notes),
		Cost: in.Amount, Currency: cur, CostHome: costHome, FXRate: rate,
		Source: "money", CreatedBy: &u.ID, Parts: []store.Part{},
	}
	if in.Odometer > 0 && kind != "expense" {
		o := in.Odometer
		rec.Odometer = &o
	}
	if err := s.store.CreateRecord(ctx, rec); err != nil {
		s.fail(w, err, "import record")
		return
	}
	_ = s.store.SetRecordMoney(ctx, v.ID, rec.ID, in.MoneyTxID, u.ID)
	rec.MoneyTxID, rec.MoneyUserID = &in.MoneyTxID, &u.ID
	s.store.LogActivity(ctx, v.ID, u.ID, "imported from Pocket Money", rec.Description)
	writeJSON(w, http.StatusCreated, rec)
}

// ---- Pocket Contacts (mechanics & workshops) ----

var contactsScopes = []string{"contacts:read"}

type contactResult struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Company string `json:"company"`
	Phone   string `json:"phone"`
	Email   string `json:"email"`
	Address string `json:"address"`
}

func (s *Server) contactsVia(ctx context.Context, u *store.User) bool {
	if u == nil || !s.core.Configured() {
		return false
	}
	on, _ := s.core.LinkOn(ctx, u.Email, "contacts", contactsScopes...)
	return on
}

func (s *Server) searchContacts(ctx context.Context, u *store.User, q string, limit int) ([]contactResult, string, bool, error) {
	if u == nil || !s.core.Configured() {
		return []contactResult{}, "", false, nil
	}
	tok, err := s.core.ActAs(ctx, u.Email, "contacts", contactsScopes...)
	if err != nil {
		return []contactResult{}, "", false, err
	}
	if limit <= 0 {
		limit = 20
	}
	uPath := fmt.Sprintf("%s/api/v1/contacts?q=%s&limit=%d", strings.TrimRight(tok.URL, "/"), url.QueryEscape(q), limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, uPath, nil)
	if err != nil {
		return nil, "", true, err
	}
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return nil, "", true, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 300 {
		return nil, "", true, fmt.Errorf("contacts returned %d", resp.StatusCode)
	}
	var payload struct {
		Contacts []struct {
			ID          int64  `json:"id"`
			DisplayName string `json:"display_name"`
			Org         string `json:"org"`
			Phones      []struct {
				Value string `json:"value"`
			} `json:"phones"`
			Emails []struct {
				Value string `json:"value"`
			} `json:"emails"`
			Addresses []struct {
				Street string `json:"street"`
				City   string `json:"city"`
			} `json:"addresses"`
		} `json:"contacts"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return []contactResult{}, firstNonEmpty(tok.PublicURL, tok.URL), true, nil
	}
	out := make([]contactResult, 0, len(payload.Contacts))
	for _, c := range payload.Contacts {
		cr := contactResult{ID: c.ID, Name: c.DisplayName, Company: c.Org}
		if len(c.Phones) > 0 {
			cr.Phone = c.Phones[0].Value
		}
		if len(c.Emails) > 0 {
			cr.Email = c.Emails[0].Value
		}
		if len(c.Addresses) > 0 {
			cr.Address = strings.TrimSpace(strings.Trim(c.Addresses[0].Street+", "+c.Addresses[0].City, ", "))
		}
		out = append(out, cr)
	}
	return out, firstNonEmpty(tok.PublicURL, tok.URL), true, nil
}

func (s *Server) handleContactsSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	items, pub, connected, err := s.searchContacts(r.Context(), userFrom(r.Context()), q, 15)
	out := map[string]any{"connected": connected, "url": pub, "contacts": items}
	if err != nil {
		out["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- Pocket Split (shared road-trip fuel / repairs) ----

var splitScopes = []string{"groups:read", "expenses:write"}

func (s *Server) splitVia(ctx context.Context, u *store.User) bool {
	if u == nil || !s.core.Configured() {
		return false
	}
	on, _ := s.core.LinkOn(ctx, u.Email, "split", splitScopes...)
	return on
}

type splitMember struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type splitGroup struct {
	ID       int64         `json:"id"`
	Name     string        `json:"name"`
	Currency string        `json:"currency"`
	Members  []splitMember `json:"members"`
}

func (s *Server) handleSplitGroups(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	if u == nil || !s.core.Configured() {
		writeJSON(w, http.StatusOK, map[string]any{"connected": false, "groups": []splitGroup{}})
		return
	}
	tok, err := s.core.ActAs(r.Context(), u.Email, "split", "groups:read")
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"connected": false, "error": err.Error(), "groups": []splitGroup{}})
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, strings.TrimRight(tok.URL, "/")+"/api/v1/groups", nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"connected": false, "error": err.Error(), "groups": []splitGroup{}})
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 300 {
		writeJSON(w, http.StatusOK, map[string]any{"connected": false, "error": fmt.Sprintf("Pocket Split returned %d", resp.StatusCode), "groups": []splitGroup{}})
		return
	}
	var groups []splitGroup
	if err := json.Unmarshal(raw, &groups); err != nil {
		var wrapped struct {
			Groups []splitGroup `json:"groups"`
		}
		_ = json.Unmarshal(raw, &wrapped)
		groups = wrapped.Groups
	}
	if groups == nil {
		groups = []splitGroup{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"connected": true, "url": firstNonEmpty(tok.PublicURL, tok.URL), "groups": groups})
}

func (s *Server) handleSplitExpense(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	ctx := r.Context()
	v := vehicleFrom(ctx).vehicle
	u := userFrom(ctx)
	var in struct {
		Kind      string  `json:"kind"` // fuel | record
		ID        int64   `json:"id"`
		GroupID   int64   `json:"group_id"`
		Title     string  `json:"title"`
		Notes     string  `json:"notes"`
		MemberIDs []int64 `json:"member_ids"`
		PaidBy    int64   `json:"paid_by"`
	}
	if err := decode(r, &in); err != nil || in.GroupID <= 0 || in.ID <= 0 {
		writeErr(w, http.StatusBadRequest, "kind, id and group_id are required")
		return
	}
	var amount int64
	var cur, date, defTitle, cat string
	switch in.Kind {
	case "fuel":
		f, err := s.store.GetFuel(ctx, v.ID, in.ID)
		if err != nil {
			s.fail(w, err, "fuel")
			return
		}
		amount, cur, date = f.Cost, f.Currency, f.Date
		defTitle = v.Title() + " fuel"
		if f.Station != "" {
			defTitle += " · " + f.Station
		}
		cat = "Transport"
	case "record":
		rc, err := s.store.GetRecord(ctx, v.ID, in.ID)
		if err != nil {
			s.fail(w, err, "record")
			return
		}
		amount, cur, date = rc.Cost, rc.Currency, rc.Date
		defTitle = v.Title() + " · " + rc.Description
		cat = "Transport"
	default:
		writeErr(w, http.StatusBadRequest, "kind must be fuel or record")
		return
	}
	if amount <= 0 {
		writeErr(w, http.StatusBadRequest, "cannot split an entry with zero cost")
		return
	}
	if !s.core.Configured() {
		writeErr(w, http.StatusBadGateway, "Pocket Core is required for Pocket Split")
		return
	}
	tok, err := s.core.ActAs(ctx, u.Email, "split", splitScopes...)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	base := strings.TrimRight(tok.URL, "/")
	hc := &http.Client{Timeout: 12 * time.Second}

	// Fetch group details to resolve members & payer
	greq, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/groups/%d", base, in.GroupID), nil)
	greq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	gresp, err := hc.Do(greq)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	graw, _ := io.ReadAll(io.LimitReader(gresp.Body, 2<<20))
	gresp.Body.Close()
	if gresp.StatusCode >= 300 {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("could not read group (%d)", gresp.StatusCode))
		return
	}
	var grp splitGroup
	_ = json.Unmarshal(graw, &grp)
	if len(grp.Members) == 0 {
		writeErr(w, http.StatusBadRequest, "selected Pocket Split group has no members")
		return
	}
	paidBy := in.PaidBy
	if paidBy <= 0 {
		for _, m := range grp.Members {
			if strings.EqualFold(m.Email, u.Email) {
				paidBy = m.ID
				break
			}
		}
		if paidBy <= 0 {
			paidBy = grp.Members[0].ID
		}
	}
	mids := in.MemberIDs
	if len(mids) == 0 {
		for _, m := range grp.Members {
			mids = append(mids, m.ID)
		}
	}
	shares := make([]map[string]any, 0, len(mids))
	for _, mid := range mids {
		shares = append(shares, map[string]any{"member_id": mid, "weight": 1})
	}
	payload := map[string]any{
		"title":      firstNonEmpty(strings.TrimSpace(in.Title), defTitle),
		"amount":     amount,
		"currency":   cur,
		"paid_by":    paidBy,
		"date":       date,
		"category":   cat,
		"notes":      strings.TrimSpace("Pocket Garage · " + in.Notes),
		"split_mode": "equal",
		"shares":     shares,
	}
	body, _ := json.Marshal(payload)
	ereq, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/v1/groups/%d/expenses", base, in.GroupID), bytes.NewReader(body))
	ereq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	ereq.Header.Set("Content-Type", "application/json")
	ereq.Header.Set("Idempotency-Key", fmt.Sprintf("garage-%s-%d-g%d", in.Kind, in.ID, in.GroupID))
	eresp, err := hc.Do(ereq)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	eraw, _ := io.ReadAll(io.LimitReader(eresp.Body, 2<<20))
	eresp.Body.Close()
	if eresp.StatusCode >= 300 {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("Pocket Split rejected expense (%d): %s", eresp.StatusCode, strings.TrimSpace(string(eraw))))
		return
	}
	var created map[string]any
	_ = json.Unmarshal(eraw, &created)
	pub := firstNonEmpty(tok.PublicURL, tok.URL)
	link := fmt.Sprintf("%s/groups/%d", strings.TrimRight(pub, "/"), in.GroupID)
	s.store.LogActivity(ctx, v.ID, u.ID, "split expense", firstNonEmpty(in.Title, defTitle))
	writeJSON(w, http.StatusCreated, map[string]any{"expense": created, "link": link})
}

func haversineMeters(lat1, lng1, lat2, lng2 float64) float64 {
	const r = 6371000.0
	rad := func(d float64) float64 { return d * math.Pi / 180 }
	dLat := rad(lat2 - lat1)
	dLng := rad(lng2 - lng1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(rad(lat1))*math.Cos(rad(lat2))*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * r * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}
