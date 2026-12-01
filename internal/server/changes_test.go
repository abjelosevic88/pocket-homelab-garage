package server

import (
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"testing"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
)

// feedAnswer is one answer of GET /api/v1/pocket/changes, records kept raw.
type feedAnswer struct {
	Format  string         `json:"format"`
	Cursor  string         `json:"cursor"`
	Reset   bool           `json:"reset"`
	Full    bool           `json:"full"`
	More    bool           `json:"more"`
	Meta    map[string]any `json:"meta"`
	Changes []struct {
		Kind   string          `json:"kind"`
		ID     string          `json:"id"`
		Op     string          `json:"op"`
		Record json.RawMessage `json:"record"`
	} `json:"changes"`
}

func (p *twoPeople) feed(tok, query string) feedAnswer {
	p.t.Helper()
	code, body := p.do(tok, "GET", core.ChangesPath+query, nil)
	if code != 200 {
		p.t.Fatalf("feed %s → %d %s", query, code, body)
	}
	var a feedAnswer
	if err := json.Unmarshal([]byte(body), &a); err != nil || a.Format != core.ChangesFormat {
		p.t.Fatalf("feed %s: %v %s", query, err, body)
	}
	return a
}

// exported is GET /export.json cut into the feed's units: kind:id → the
// element as decoded JSON, and the top level without the vehicles.
func (p *twoPeople) exported(tok string) (map[string]any, map[string]any) {
	p.t.Helper()
	code, body := p.do(tok, "GET", "/api/v1/export.json", nil)
	if code != 200 {
		p.t.Fatalf("export → %d %s", code, body)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		p.t.Fatal(err)
	}
	units := map[string]any{}
	add := func(kind string, el any) {
		id := strconv.FormatInt(int64(el.(map[string]any)["id"].(float64)), 10)
		if _, dup := units[kind+":"+id]; dup {
			p.t.Fatalf("export holds %s:%s twice", kind, id)
		}
		units[kind+":"+id] = el
	}
	for _, v := range doc["vehicles"].([]any) {
		vb := v.(map[string]any)
		add("vehicle", vb["vehicle"])
		for _, rc := range vb["records"].([]any) {
			add("record", rc)
		}
		for _, f := range vb["fuel"].([]any) {
			add("fuel", f)
		}
	}
	delete(doc, "vehicles")
	return units, doc
}

// changeGarage is a box with two people: the owner (a) has three vehicles
// with records and fill-ups and shares one with the member (b), who has a
// vehicle of their own.
type changeGarage struct {
	p                *twoPeople
	fabia, bike, van int64 // a's
	timing, tyres    int64 // records of the Fabia
	bikeRec, bikeF   int64
	vanRec           int64
	mine, mineRec    int64 // b's vehicle and its record
}

func newChangeGarage(t *testing.T) *changeGarage {
	p := moveGarage(t)
	g := &changeGarage{p: p}
	mk := func(tok, path string, in any) int64 {
		t.Helper()
		code, body := p.do(tok, "POST", path, in)
		if code != 201 {
			t.Fatalf("POST %s: %d %s", path, code, body)
		}
		return p.id(body, "id")
	}
	v := func(id int64) string { return fmt.Sprintf("/api/v1/vehicles/%d", id) }
	g.fabia = mk(p.aTok, "/api/v1/vehicles", map[string]any{"make": "Skoda", "model": "Fabia", "year": 2015, "currency": "EUR", "plate": "ZG-1"})
	g.bike = mk(p.aTok, "/api/v1/vehicles", map[string]any{"name": "Commuter", "make": "Honda", "model": "CB500", "year": 2019, "kind": "motorcycle", "currency": "EUR"})
	g.van = mk(p.aTok, "/api/v1/vehicles", map[string]any{"make": "VW", "model": "Caddy", "year": 2012, "currency": "CHF"})
	g.timing = mk(p.aTok, v(g.fabia)+"/records", map[string]any{"kind": "service", "description": "Timing belt", "date": "2026-03-01", "cost": 45000, "odometer": 120000, "vendor": "Garage Ivo"})
	g.tyres = mk(p.aTok, v(g.fabia)+"/records", map[string]any{"kind": "repair", "description": "Tyres", "date": "2026-04-11", "cost": 32000,
		"parts": []map[string]any{{"name": "Tyre 185/60 R15", "qty": 4, "cost": 30000}}})
	mk(p.aTok, v(g.fabia)+"/records", map[string]any{"kind": "expense", "category": "insurance", "description": "Insurance", "date": "2026-01-05", "cost": 52000})
	for i, f := range []map[string]any{
		{"date": "2026-02-01", "odometer": 119000, "volume": 40, "cost": 6400, "station": "INA"},
		{"date": "2026-02-20", "odometer": 119650, "volume": 38.5, "cost": 6200, "station": "INA"},
		{"date": "2026-03-10", "odometer": 120300, "volume": 20, "cost": 3300, "full_tank": false},
	} {
		if id := mk(p.aTok, v(g.fabia)+"/fuel", f); id == 0 {
			t.Fatalf("fill-up %d", i)
		}
	}
	g.bikeRec = mk(p.aTok, v(g.bike)+"/records", map[string]any{"kind": "service", "description": "Chain", "date": "2026-05-02", "cost": 9000})
	g.bikeF = mk(p.aTok, v(g.bike)+"/fuel", map[string]any{"date": "2026-05-03", "odometer": 8000, "volume": 12, "cost": 2000})
	g.vanRec = mk(p.aTok, v(g.van)+"/records", map[string]any{"kind": "upgrade", "description": "Roof rack", "date": "2026-06-01", "cost": 15000, "currency": "CHF"})
	// the member sees the Fabia, but it is not theirs to export
	if code, body := p.do(p.aTok, "PUT", v(g.fabia)+"/members", map[string]any{"members": []map[string]any{{"user_id": p.b.ID, "role": "editor"}}}); code != 200 {
		t.Fatalf("share: %d %s", code, body)
	}
	g.mine = mk(p.bTok, "/api/v1/vehicles", map[string]any{"make": "Fiat", "model": "Panda", "year": 2010, "currency": "EUR"})
	g.mineRec = mk(p.bTok, v(g.mine)+"/records", map[string]any{"kind": "service", "description": "Member oil", "date": "2026-07-01", "cost": 8000})
	mk(p.bTok, v(g.mine)+"/fuel", map[string]any{"date": "2026-07-02", "odometer": 150000, "volume": 30, "cost": 4800})
	return g
}

// The full listing is the export, element by element, for each person.
func TestChangeFeedFullIsTheExport(t *testing.T) {
	g := newChangeGarage(t)
	p := g.p
	for _, tok := range []string{p.aTok, p.bTok, "pcx_owner_export", "pcx_member_export"} {
		units, top := p.exported(tok)
		a := p.feed(tok, "?full=1")
		if !a.Full || a.Reset || a.More || a.Cursor == "" {
			t.Fatalf("%s: full answer %+v", tok, a)
		}
		got := map[string]any{}
		for _, c := range a.Changes {
			if c.Op != "upsert" {
				t.Fatalf("%s: full listing has %s %s:%s", tok, c.Op, c.Kind, c.ID)
			}
			var rec any
			if err := json.Unmarshal(c.Record, &rec); err != nil {
				t.Fatal(err)
			}
			if _, dup := got[c.Kind+":"+c.ID]; dup {
				t.Fatalf("%s: %s:%s listed twice", tok, c.Kind, c.ID)
			}
			got[c.Kind+":"+c.ID] = rec
		}
		if len(got) != len(units) {
			t.Errorf("%s: feed lists %d units, export has %d\nfeed: %v\nexport: %v", tok, len(got), len(units), keysOf(got), keysOf(units))
		}
		for k, want := range units {
			if !reflect.DeepEqual(got[k], want) {
				g, _ := json.Marshal(got[k])
				w, _ := json.Marshal(want)
				t.Errorf("%s: %s differs\nfeed:   %s\nexport: %s", tok, k, g, w)
			}
		}
		// meta: the export's top-level scalars (exported_at is "now" on both)
		if a.Meta["exported_at"] == nil || a.Meta["exported_at"] == "" {
			t.Errorf("%s: meta has no exported_at: %v", tok, a.Meta)
		}
		delete(top, "exported_at")
		meta := map[string]any{}
		for k, v := range a.Meta {
			meta[k] = v
		}
		delete(meta, "exported_at")
		if !reflect.DeepEqual(meta, top) {
			t.Errorf("%s: meta %v, export's top level %v", tok, meta, top)
		}
	}
	// the owner has 3 vehicles, 5 records and 4 fill-ups; the member 1, 1, 1
	units, _ := p.exported(p.aTok)
	if n := len(units); n != 12 {
		t.Errorf("owner's export: %d units (%v)", n, keysOf(units))
	}
	units, _ = p.exported(p.bTok)
	if n := len(units); n != 3 {
		t.Errorf("member's export: %d units (%v)", n, keysOf(units))
	}
}

// From a cursor: an update, an insert, a delete, a vehicle deleted (its
// records and fill-ups go with it) and a vehicle given to another person
// are listed; another person's change is not.
func TestChangeFeedSinceCursor(t *testing.T) {
	g := newChangeGarage(t)
	p := g.p
	v := func(id int64) string { return fmt.Sprintf("/api/v1/vehicles/%d", id) }

	first := p.feed(p.aTok, "")
	if !first.Reset || first.Cursor == "" || len(first.Changes) != 0 {
		t.Fatalf("no cursor must reset: %+v", first)
	}
	cur := first.Cursor
	memberCur := p.feed(p.bTok, "?full=1").Cursor

	if code, body := p.do(p.aTok, "PUT", fmt.Sprintf("%s/records/%d", v(g.fabia), g.timing), map[string]any{"description": "Timing belt and water pump", "cost": 61000}); code != 200 {
		t.Fatalf("update: %d %s", code, body)
	}
	code, body := p.do(p.aTok, "POST", v(g.fabia)+"/fuel", map[string]any{"date": "2026-04-01", "odometer": 121000, "volume": 41, "cost": 6600})
	if code != 201 {
		t.Fatalf("insert: %d %s", code, body)
	}
	newFuel := p.id(body, "id")
	if code, body := p.do(p.aTok, "DELETE", fmt.Sprintf("%s/records/%d", v(g.fabia), g.tyres), nil); code/100 != 2 {
		t.Fatalf("delete: %d %s", code, body)
	}
	if code, body := p.do(p.aTok, "DELETE", v(g.bike), nil); code/100 != 2 {
		t.Fatalf("delete vehicle: %d %s", code, body)
	}
	// the van changes hands (no route does this today; the journal must still see it)
	if _, err := p.st.DB.Exec(`UPDATE vehicles SET owner_id = ? WHERE id = ?`, p.b.ID, g.van); err != nil {
		t.Fatal(err)
	}
	if _, err := p.st.DB.Exec(`INSERT INTO vehicle_members (vehicle_id, user_id, role) VALUES (?, ?, 'owner')`, g.van, p.b.ID); err != nil {
		t.Fatal(err)
	}
	// another person's change
	if code, body := p.do(p.bTok, "PUT", fmt.Sprintf("%s/records/%d", v(g.mine), g.mineRec), map[string]any{"description": "Member oil and filter"}); code != 200 {
		t.Fatalf("member update: %d %s", code, body)
	}

	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	check := func(tok, cursor string, want map[string]string) string {
		t.Helper()
		a := p.feed(tok, "?since="+url.QueryEscape(cursor))
		if a.Reset || a.Full || a.More {
			t.Fatalf("%s: %+v", tok, a)
		}
		units, _ := p.exported(tok)
		got := map[string]string{}
		for _, c := range a.Changes {
			k := c.Kind + ":" + c.ID
			got[k] = c.Op
			if c.Op == "upsert" {
				var rec any
				_ = json.Unmarshal(c.Record, &rec)
				if !reflect.DeepEqual(rec, units[k]) {
					t.Errorf("%s: %s is not the export's element: %s", tok, k, c.Record)
				}
			} else if _, ok := units[k]; ok {
				t.Errorf("%s: %s listed as deleted but the export has it", tok, k)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s since cursor:\n got  %v\n want %v", tok, got, want)
		}
		return a.Cursor
	}
	cur = check(p.aTok, cur, map[string]string{
		"record:" + id(g.timing):  "upsert",
		"fuel:" + id(newFuel):     "upsert",
		"record:" + id(g.tyres):   "delete",
		"vehicle:" + id(g.bike):   "delete",
		"record:" + id(g.bikeRec): "delete",
		"fuel:" + id(g.bikeF):     "delete",
		"vehicle:" + id(g.van):    "delete",
		"record:" + id(g.vanRec):  "delete",
	})
	check(p.bTok, memberCur, map[string]string{
		"vehicle:" + id(g.van):    "upsert",
		"record:" + id(g.vanRec):  "upsert",
		"record:" + id(g.mineRec): "upsert",
	})
	a := p.feed(p.aTok, "?since="+url.QueryEscape(cur))
	if len(a.Changes) != 0 || a.Cursor != cur {
		t.Fatalf("nothing changed since: %+v", a)
	}
	_, body = p.do(p.aTok, "GET", fmt.Sprintf("%s/records/%d", v(g.fabia), g.timing), nil)
	var rec map[string]any
	_ = json.Unmarshal([]byte(body), &rec)
	if rec["description"] != "Timing belt and water pump" {
		t.Fatalf("the update did not land: %s", body)
	}
}

// A link with move:export reaches the feed (GET only); other scopes do not.
func TestChangeFeedLinkScope(t *testing.T) {
	g := newChangeGarage(t)
	p := g.p
	for _, c := range []struct {
		tok, method string
		want        int
	}{
		{"pcx_owner_export", "GET", 200},
		{"pcx_owner_export", "POST", 405}, // GET only: no other method is routed
		{"pcx_owner_import", "GET", 403},
		{"pcx_owner_day", "GET", 403},
		{p.aTok, "GET", 200},
		{"", "GET", 401},
	} {
		if code, body := p.do(c.tok, c.method, core.ChangesPath+"?full=1", nil); code != c.want {
			t.Errorf("%q %s → %d, want %d (%s)", c.tok, c.method, code, c.want, body)
		}
	}
	// the link reaches nothing else with that scope
	if code, _ := p.do("pcx_owner_export", "GET", "/api/v1/pocket/changes/x", nil); code != 403 && code != 404 {
		t.Errorf("a path under the feed → %d", code)
	}
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
