package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
)

// Only what changed (docs/changes.md in pocket-homelab-core): GET
// /api/v1/pocket/changes lists the vehicles, records and fill-ups of
// GET /export.json that changed since a cursor, deletions included, each
// exactly as the export writes it. Pocket Insights reads it nightly instead
// of the whole export. Same scope as the export: the vehicles the person
// owns, reached by a link with move:export.
//
// Kinds: vehicle = vehicles[].vehicle, record = vehicles[].records[],
// fuel = vehicles[].fuel[]; ids are the row ids. The owner is the vehicle's
// owner_id (the person's user id as text).
var changeFeed = &core.ChangeFeed{Sources: []core.ChangeSource{
	{Kind: "vehicle", Table: "vehicles", ID: "{row}.id", Owner: "{row}.owner_id"},
	{Kind: "record", Table: "records", ID: "{row}.id", Owner: "(SELECT owner_id FROM vehicles WHERE id = {row}.vehicle_id)"},
	{Kind: "fuel", Table: "fuel", ID: "{row}.id", Owner: "(SELECT owner_id FROM vehicles WHERE id = {row}.vehicle_id)"},
	// A vehicle deleted (its records and fill-ups go by cascade, when their
	// owner can no longer be found) or given to another owner: its records
	// and fill-ups are named for the old owner (and the new one).
	{Kind: "record", Table: "vehicles", Columns: []string{"owner_id"},
		Rows: "SELECT {row}.owner_id AS owner, r.id AS id FROM records r WHERE r.vehicle_id = {row}.id"},
	{Kind: "fuel", Table: "vehicles", Columns: []string{"owner_id"},
		Rows: "SELECT {row}.owner_id AS owner, f.id AS id FROM fuel f WHERE f.vehicle_id = {row}.id"},
}}

// changeReader is the Garage side of the feed, as the person the request
// acts for.
func (s *Server) changeReader() core.ChangeReader {
	return core.ChangeReader{
		Owner: func(r *http.Request) (string, error) {
			u := userFrom(r.Context())
			if u == nil {
				return "", errors.New("no person")
			}
			return strconv.FormatInt(u.ID, 10), nil
		},
		Meta: func(r *http.Request) (map[string]any, error) {
			h := newGarageBackup()
			return map[string]any{"format": h.Format, "version": h.Version, "exported_at": h.Exported}, nil
		},
		Load: s.feedLoad,
		IDs:  s.feedIDs,
	}
}

// feedLoad returns the records of one kind among ids that the export
// carries for the person, each as the export writes it (the same calls:
// exportVehicles, exportRecords, exportFuel). An id left out is a deletion.
func (s *Server) feedLoad(r *http.Request, kind string, ids []string) (map[string]any, error) {
	ctx := r.Context()
	u := userFrom(ctx)
	if u == nil {
		return nil, errors.New("no person")
	}
	want := map[int64]bool{}
	for _, id := range ids {
		if n, err := strconv.ParseInt(id, 10, 64); err == nil {
			want[n] = true
		}
	}
	vs, err := s.exportVehicles(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if kind == "vehicle" {
		for i := range vs {
			if want[vs[i].ID] {
				out[strconv.FormatInt(vs[i].ID, 10)] = &vs[i]
			}
		}
		return out, nil
	}
	// Only the person's vehicles that hold one of ids are read.
	holds, err := s.vehiclesHolding(ctx, kind, want)
	if err != nil {
		return nil, err
	}
	for i := range vs {
		if !holds[vs[i].ID] {
			continue
		}
		if err := s.eachExported(ctx, kind, vs[i].ID, func(id int64, rec any) {
			if want[id] {
				out[strconv.FormatInt(id, 10)] = rec
			}
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// feedIDs lists every record of one kind the export carries for the person.
func (s *Server) feedIDs(r *http.Request, kind string) ([]string, error) {
	ctx := r.Context()
	u := userFrom(ctx)
	if u == nil {
		return nil, errors.New("no person")
	}
	vs, err := s.exportVehicles(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for i := range vs {
		if kind == "vehicle" {
			out = append(out, strconv.FormatInt(vs[i].ID, 10))
			continue
		}
		if err := s.eachExported(ctx, kind, vs[i].ID, func(id int64, _ any) {
			out = append(out, strconv.FormatInt(id, 10))
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// eachExported calls fn with every record or fill-up of a vehicle, each the
// element its backup carries.
func (s *Server) eachExported(ctx context.Context, kind string, vehicleID int64, fn func(id int64, rec any)) error {
	switch kind {
	case "record":
		recs, err := s.exportRecords(ctx, vehicleID)
		if err != nil {
			return err
		}
		for _, rc := range recs {
			fn(rc.ID, rc)
		}
	case "fuel":
		fs, err := s.exportFuel(ctx, vehicleID)
		if err != nil {
			return err
		}
		for _, f := range fs {
			fn(f.ID, f)
		}
	default:
		return errors.New("unknown kind " + kind)
	}
	return nil
}

// vehiclesHolding are the vehicles that hold any of these records or
// fill-ups.
func (s *Server) vehiclesHolding(ctx context.Context, kind string, ids map[int64]bool) (map[int64]bool, error) {
	table := map[string]string{"record": "records", "fuel": "fuel"}[kind]
	if table == "" {
		return nil, errors.New("unknown kind " + kind)
	}
	out := map[int64]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(ids))
	for id := range ids {
		args = append(args, id)
	}
	rows, err := s.store.DB.QueryContext(ctx, `SELECT DISTINCT vehicle_id FROM `+table+` WHERE id IN (?`+strings.Repeat(",?", len(args)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out[v] = true
	}
	return out, rows.Err()
}
