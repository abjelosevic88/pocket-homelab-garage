package store

import "context"

const shareCols = `id, vehicle_id, token, label, show_prices, show_notes, show_fuel, show_documents, expires_at, views, created_by, created_at`

func scanShare(row interface{ Scan(...any) error }) (*VehicleShare, error) {
	var sh VehicleShare
	var sp, sn, sf, sd int
	if err := row.Scan(&sh.ID, &sh.VehicleID, &sh.Token, &sh.Label, &sp, &sn, &sf, &sd, &sh.ExpiresAt, &sh.Views, &sh.CreatedBy, &sh.CreatedAt); err != nil {
		return nil, notFound(err)
	}
	sh.ShowPrices = sp == 1
	sh.ShowNotes = sn == 1
	sh.ShowFuel = sf == 1
	sh.ShowDocuments = sd == 1
	return &sh, nil
}

// CreateShare creates a revocable read-only share link for a vehicle.
func (s *Store) CreateShare(ctx context.Context, sh *VehicleShare) error {
	if sh.Token == "" {
		sh.Token = RandomToken(16)
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO vehicle_shares (vehicle_id, token, label, show_prices, show_notes, show_fuel, show_documents, expires_at, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sh.VehicleID, sh.Token, sh.Label, boolInt(sh.ShowPrices), boolInt(sh.ShowNotes), boolInt(sh.ShowFuel), boolInt(sh.ShowDocuments), sh.ExpiresAt, nullI(sh.CreatedBy))
	if err != nil {
		return conflict(err)
	}
	sh.ID, _ = res.LastInsertId()
	return nil
}

// ListShares returns all share links for a vehicle newest first.
func (s *Store) ListShares(ctx context.Context, vehicleID int64) ([]VehicleShare, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+shareCols+` FROM vehicle_shares WHERE vehicle_id = ? ORDER BY id DESC`, vehicleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VehicleShare{}
	for rows.Next() {
		sh, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sh)
	}
	return out, rows.Err()
}

// GetShareByToken finds a share link by its public token.
func (s *Store) GetShareByToken(ctx context.Context, token string) (*VehicleShare, error) {
	return scanShare(s.DB.QueryRowContext(ctx, `SELECT `+shareCols+` FROM vehicle_shares WHERE token = ?`, token))
}

// IncrementShareViews bumps the view counter for a share link.
func (s *Store) IncrementShareViews(ctx context.Context, id int64) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE vehicle_shares SET views = views + 1 WHERE id = ?`, id)
}

// DeleteShare revokes a share link.
func (s *Store) DeleteShare(ctx context.Context, vehicleID, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM vehicle_shares WHERE id = ? AND vehicle_id = ?`, id, vehicleID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
