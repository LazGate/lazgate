package store

import (
	"encoding/json"
	"laz/internal/server/common/model"
)

const clientProfileMetadataColumns = `id,group_id,client,slug,name,description,status,created_at,updated_at`

func scanClientProfile(row scanner, withConfig bool) (model.ClientProfile, error) {
	var p model.ClientProfile
	var created, updated, config string
	args := []any{&p.ID, &p.GroupID, &p.Client, &p.Slug, &p.Name, &p.Description, &p.Status, &created, &updated}
	if withConfig {
		args = append(args, &config)
	}
	if err := row.Scan(args...); err != nil {
		return p, convertErr(err)
	}
	p.CreatedAt, p.UpdatedAt = parseTS(created), parseTS(updated)
	if withConfig {
		if err := json.Unmarshal([]byte(config), &p.Config); err != nil {
			return p, err
		}
		normalized, err := p.Config.Normalized()
		if err != nil {
			return p, err
		}
		p.Config = normalized
	}
	return p, nil
}

// Metadata only: page discovery does not fetch universal configurations.
func (s *SQLStore) ListClientProfiles(client string) ([]model.ClientProfile, error) {
	query := `select ` + clientProfileMetadataColumns + ` from client_profiles`
	var args []any
	if client != "" {
		query += ` where client=?`
		args = append(args, client)
	}
	rows, err := s.query(query+` order by client,slug`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ClientProfile{}
	for rows.Next() {
		p, e := scanClientProfile(rows, false)
		if e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
func (s *SQLStore) GetClientProfile(client, slug string) (model.ClientProfile, error) {
	return scanClientProfile(s.queryRow(`select `+clientProfileMetadataColumns+`,config_json from client_profiles where client=? and slug=? and status=?`, client, slug, model.StatusActive), true)
}
func (s *SecureStore) ListClientProfiles(client string) ([]model.ClientProfile, error) {
	return s.inner.ListClientProfiles(client)
}
func (s *SecureStore) GetClientProfile(client, slug string) (model.ClientProfile, error) {
	return s.inner.GetClientProfile(client, slug)
}
