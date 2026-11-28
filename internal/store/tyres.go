package store

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"
)

const tyreCols = `id, vehicle_id, name, season, brand, model, size, dot, purchase_date, purchase_price, currency, tread_mm, storage_location, active, mounted_at, mounted_odo, accumulated_km, notes, created_at, updated_at`

func scanTyreSet(row interface{ Scan(...any) error }) (*TyreSet, error) {
	var t TyreSet
	var active int
	if err := row.Scan(&t.ID, &t.VehicleID, &t.Name, &t.Season, &t.Brand, &t.Model, &t.Size, &t.DOT, &t.PurchaseDate, &t.PurchasePrice, &t.Currency, &t.TreadMM, &t.StorageLocation, &active, &t.MountedAt, &t.MountedOdo, &t.AccumulatedKm, &t.Notes, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, notFound(err)
	}
	t.Active = active == 1
	return &t, nil
}

// computeTyreDerived fills TotalKm and AgeYears against current odometer and today.
func computeTyreDerived(t *TyreSet, currentOdo float64) {
	t.TotalKm = t.AccumulatedKm
	if t.Active && currentOdo > t.MountedOdo && t.MountedOdo > 0 {
		t.TotalKm += currentOdo - t.MountedOdo
	}
	t.AgeYears = tyreAgeYears(t.DOT, t.PurchaseDate)
}

func tyreAgeYears(dot, purchaseDate string) float64 {
	now := time.Now()
	d := strings.TrimSpace(dot)
	if len(d) == 4 {
		ww, err1 := strconv.Atoi(d[:2])
		yy, err2 := strconv.Atoi(d[2:])
		if err1 == nil && err2 == nil && ww >= 1 && ww <= 53 {
			year := 2000 + yy
			if year > now.Year()+1 {
				year -= 100
			}
			mfg := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, (ww-1)*7)
			if now.After(mfg) {
				return math.Round(now.Sub(mfg).Hours()/(24*365.25)*10) / 10
			}
		}
	}
	if purchaseDate != "" {
		if pd, err := ParseDate(purchaseDate); err == nil && now.After(pd) {
			return math.Round(now.Sub(pd).Hours()/(24*365.25)*10) / 10
		}
	}
	return 0
}

// CreateTyreSet inserts a tyre set. If Active is true, other sets on the vehicle are unmounted.
func (s *Store) CreateTyreSet(ctx context.Context, t *TyreSet) error {
	if t.Season == "" {
		t.Season = "summer"
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if t.Active {
		if _, err := tx.ExecContext(ctx, `UPDATE tyre_sets SET active = 0, updated_at = ? WHERE vehicle_id = ? AND active = 1`, Now(), t.VehicleID); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO tyre_sets (vehicle_id, name, season, brand, model, size, dot, purchase_date, purchase_price, currency, tread_mm, storage_location, active, mounted_at, mounted_odo, accumulated_km, notes)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.VehicleID, t.Name, t.Season, t.Brand, t.Model, t.Size, t.DOT, t.PurchaseDate, t.PurchasePrice, t.Currency, t.TreadMM, t.StorageLocation, boolInt(t.Active), t.MountedAt, t.MountedOdo, t.AccumulatedKm, t.Notes)
	if err != nil {
		return err
	}
	t.ID, _ = res.LastInsertId()
	return tx.Commit()
}

// UpdateTyreSet saves all editable columns on a tyre set.
func (s *Store) UpdateTyreSet(ctx context.Context, t *TyreSet) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if t.Active {
		if _, err := tx.ExecContext(ctx, `UPDATE tyre_sets SET active = 0, updated_at = ? WHERE vehicle_id = ? AND id <> ? AND active = 1`, Now(), t.VehicleID, t.ID); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE tyre_sets SET name=?, season=?, brand=?, model=?, size=?, dot=?, purchase_date=?, purchase_price=?, currency=?, tread_mm=?, storage_location=?, active=?, mounted_at=?, mounted_odo=?, accumulated_km=?, notes=?, updated_at=? WHERE id=? AND vehicle_id=?`,
		t.Name, t.Season, t.Brand, t.Model, t.Size, t.DOT, t.PurchaseDate, t.PurchasePrice, t.Currency, t.TreadMM, t.StorageLocation, boolInt(t.Active), t.MountedAt, t.MountedOdo, t.AccumulatedKm, t.Notes, Now(), t.ID, t.VehicleID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// GetTyreSet loads one tyre set with derived km/age.
func (s *Store) GetTyreSet(ctx context.Context, vehicleID, id int64) (*TyreSet, error) {
	t, err := scanTyreSet(s.DB.QueryRowContext(ctx, `SELECT `+tyreCols+` FROM tyre_sets WHERE id = ? AND vehicle_id = ?`, id, vehicleID))
	if err != nil {
		return nil, err
	}
	reading, date := s.LatestOdometer(ctx, vehicleID)
	computeTyreDerived(t, reading+s.DawarichKmSince(ctx, vehicleID, date))
	return t, nil
}

// ListTyreSets returns all tyre sets for a vehicle, active set first.
func (s *Store) ListTyreSets(ctx context.Context, vehicleID int64) ([]TyreSet, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+tyreCols+` FROM tyre_sets WHERE vehicle_id = ? ORDER BY active DESC, id ASC`, vehicleID)
	if err != nil {
		return nil, err
	}
	out := []TyreSet{}
	for rows.Next() {
		t, err := scanTyreSet(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, *t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	reading, date := s.LatestOdometer(ctx, vehicleID)
	curOdo := reading + s.DawarichKmSince(ctx, vehicleID, date)
	for i := range out {
		computeTyreDerived(&out[i], curOdo)
	}
	return out, nil
}

// DeleteTyreSet removes a tyre set and its swap entries.
func (s *Store) DeleteTyreSet(ctx context.Context, vehicleID, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM tyre_sets WHERE id = ? AND vehicle_id = ?`, id, vehicleID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MountTyreSet banks driven km on the previously active set, activates the
// target set at the given odometer/date, and records a swap history row.
func (s *Store) MountTyreSet(ctx context.Context, vehicleID, setID int64, date string, odo, treadMM float64, notes string) (*TyreSet, error) {
	if date == "" {
		date = Today()
	}
	sets, err := s.ListTyreSets(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	var target *TyreSet
	var prev *TyreSet
	for i := range sets {
		if sets[i].ID == setID {
			t := sets[i]
			target = &t
		}
		if sets[i].Active && sets[i].ID != setID {
			p := sets[i]
			prev = &p
		}
	}
	if target == nil {
		return nil, ErrNotFound
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := Now()
	if prev != nil {
		acc := prev.AccumulatedKm
		if odo > prev.MountedOdo && prev.MountedOdo > 0 {
			acc += odo - prev.MountedOdo
		}
		if _, err := tx.ExecContext(ctx, `UPDATE tyre_sets SET active = 0, accumulated_km = ?, updated_at = ? WHERE id = ? AND vehicle_id = ?`, acc, now, prev.ID, vehicleID); err != nil {
			return nil, err
		}
	}
	newTread := target.TreadMM
	if treadMM > 0 {
		newTread = treadMM
	}
	newAcc := target.AccumulatedKm
	if target.Active && odo > target.MountedOdo && target.MountedOdo > 0 {
		newAcc += odo - target.MountedOdo
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tyre_sets SET active = 1, mounted_at = ?, mounted_odo = ?, accumulated_km = ?, tread_mm = ?, updated_at = ? WHERE id = ? AND vehicle_id = ?`,
		date, odo, newAcc, newTread, now, target.ID, vehicleID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO tyre_swaps (vehicle_id, tyre_set_id, date, odometer, tread_mm, notes) VALUES (?, ?, ?, ?, ?, ?)`,
		vehicleID, target.ID, date, odo, newTread, strings.TrimSpace(notes)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetTyreSet(ctx, vehicleID, setID)
}

// ListTyreSwaps returns the swap/tread log for a vehicle newest first.
func (s *Store) ListTyreSwaps(ctx context.Context, vehicleID int64) ([]TyreSwap, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT sw.id, sw.vehicle_id, sw.tyre_set_id, COALESCE(ts.name, ''), COALESCE(ts.season, ''), sw.date, sw.odometer, sw.tread_mm, sw.notes, sw.created_at
		FROM tyre_swaps sw LEFT JOIN tyre_sets ts ON ts.id = sw.tyre_set_id
		WHERE sw.vehicle_id = ? ORDER BY sw.date DESC, sw.id DESC LIMIT 100`, vehicleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TyreSwap{}
	for rows.Next() {
		var sw TyreSwap
		if err := rows.Scan(&sw.ID, &sw.VehicleID, &sw.TyreSetID, &sw.SetName, &sw.Season, &sw.Date, &sw.Odometer, &sw.TreadMM, &sw.Notes, &sw.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sw)
	}
	return out, rows.Err()
}
