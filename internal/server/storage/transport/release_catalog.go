package transport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/updates"
)

func (s *Store) LoadCatalog(ctx context.Context, base string) (updates.Catalog, error) {
	var cat updates.Catalog
	var raw, summary string
	err := s.queryRow(ctx, s.bind("select releases,checked_ms,last_error,panel_summary from release_catalog where source=?"), base).Scan(&raw, &cat.CheckedMS, &cat.Error, &summary)
	if errors.Is(err, sql.ErrNoRows) {
		return cat, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(raw), &cat.Releases)
	}
	if err == nil {
		err = json.Unmarshal([]byte(summary), &cat.Panel)
	}
	return cat, err
}

// A failed index read cannot authoritatively replace the list of releases.
func (s *Store) SaveCatalogError(ctx context.Context, base, reason string) error {
	_, err := s.exec(ctx, "insert into release_catalog(source,last_error) values(?,?) on conflict(source) do update set last_error=excluded.last_error", base, reason)
	return err
}
func (s *Store) SaveCatalog(ctx context.Context, base string, cat updates.Catalog) error {
	raw, err := json.Marshal(cat.Releases)
	if err != nil {
		return err
	}
	summary, err := json.Marshal(cat.Panel)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, "insert into release_catalog(source,releases,checked_ms,panel_summary,last_error) values(?,?,?,?,?) on conflict(source) do update set releases=excluded.releases,checked_ms=excluded.checked_ms,last_error=excluded.last_error,panel_summary=excluded.panel_summary", base, string(raw), cat.CheckedMS, string(summary), cat.Error)
	return err
}
func (s *Store) SetReleaseRecipients(recipients func() ([]util.UUID, error)) {
	s.releaseRecipients = recipients
}

func (s *Store) NotifyRelease(ctx context.Context, v string) error {
	if s.releaseRecipients == nil {
		return errors.New("release notification recipients unavailable")
	}
	recipients, err := s.releaseRecipients()
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var changed []util.UUID
	for _, admin := range recipients {
		res, err := s.execTx(ctx, tx, s.bind("insert into announced_panel_releases(admin_id,version) values(?,?) on conflict do nothing"), admin, v)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		key := "panel-release/" + admin.String() + "/" + v
		_, err = s.execTx(ctx, tx, s.bind(`insert into admin_notifications(id,source_key,kind,phase,subject,created_ms,recipient_id) values(?,?,'release','available',?,?,?)`), util.New(), key, v, nowMS(), admin)
		if err != nil {
			return err
		}
		changed = append(changed, admin)
	}
	if err = s.notificationChangedTx(ctx, tx, changed); err != nil {
		return err
	}
	return tx.Commit()
}

// No executor sees a batch until every host and related node has been reserved.
func (s *Store) StartReleaseOperations(ctx context.Context, items []operations.ReleaseOperation) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, item := range items {
		item.Op.ReleaseVersion = item.Update.Plan.Release.Version
		lock := "release-host:" + item.Update.Plan.Inventory.HostID.String()
		// The panel holds the host and node reservations for a co-located
		// VPS until its own operation finishes. Persist the dependent job now.
		if item.Update.CoLocated {
			if err = s.reserveOperationNodes(ctx, tx, operations.Operation{ID: item.Update.PanelOperation, LockNodeIDs: append([]util.UUID{item.Op.NodeID}, item.Op.LockNodeIDs...)}); err != nil {
				return err
			}
			lock = "release-after-panel:" + item.Update.PanelOperation.String()
		}
		if err = s.insertOperationTx(ctx, tx, item.Op, lock, item.Update.Message(operations.ReleaseAdmission), !item.Update.CoLocated); err != nil {
			return err
		}
	}
	return s.commitOutbox(tx)
}

func (s *Store) ReserveReleaseHost(ctx context.Context, p operations.ReleaseUpdate) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	lock := "release-host:" + p.Plan.Inventory.HostID.String()
	res, err := s.execTx(ctx, tx, s.bind(`update server_operations set lock_key=? where id=? and current_step=? and lock_key in (?,?)`), lock, p.OperationID, operations.ReleaseAdmission, "release-after-panel:"+p.PanelOperation.String(), lock)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return operations.ErrOperationBusy
	}
	if err = s.reserveOperationNodes(ctx, tx, operations.Operation{ID: p.OperationID, NodeID: p.NodeID, LockNodeIDs: p.Plan.NodeIDs}); err != nil {
		return err
	}
	return tx.Commit()
}
