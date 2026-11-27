package transport

import (
	"context"
	"database/sql"
	"errors"
	"laz/internal/common/diagnostics"
	"laz/internal/common/util"
	"laz/internal/server/common/notifications"
	"laz/internal/server/common/problems"
	"laz/internal/server/common/storageerrors"
	"time"
)

func (s *Store) ReportProblem(ctx context.Context, v problems.Observation) error {
	s.problemMu.Lock()
	defer s.problemMu.Unlock()
	delete(s.problemResolved, v.Key)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.reportProblemTx(ctx, tx, v); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) reportProblemTx(ctx context.Context, tx *sql.Tx, v problems.Observation) error {
	if v.Key == "" {
		return errors.New("problem correlation key is required")
	}
	condition, increment := 0, 1
	if v.Condition {
		condition, increment = 1, 0
	}
	now := nowMS()
	var oldID util.UUID
	var oldDetail, oldKind string
	err := s.queryRowTx(ctx, tx, s.bind(`select id,kind,detail from server_problems where correlation_key=? and state='active'`), v.Key).Scan(&oldID, &oldKind, &oldDetail)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	_, err = s.execTx(ctx, tx, s.bind(`insert into server_problems
(id,correlation_key,kind,subject,node_id,operation_id,detail,state,first_ms,last_ms,occurrences,is_condition,observation_token)
select ?,?,?,?,?,?,?,'active',?,?,1,?,? where not exists(select 1 from server_problem_suppressions where correlation_key=?)
on conflict(correlation_key) do update set kind=excluded.kind,subject=excluded.subject,detail=excluded.detail,
node_id=excluded.node_id,operation_id=excluded.operation_id,last_ms=excluded.last_ms,
occurrences=server_problems.occurrences+?,observation_token=excluded.observation_token
where server_problems.state='active' and (excluded.observation_token='' or excluded.observation_token<>server_problems.observation_token)`),
		util.New(), v.Key, v.Kind, diagnostics.Text(v.Subject), v.NodeID, v.OperationID, diagnostics.Text(v.Detail), now, now, condition, v.Token, v.Key, increment)
	if err != nil {
		return err
	}
	var id util.UUID
	if err = s.queryRowTx(ctx, tx, s.bind(`select id from server_problems where correlation_key=? and state='active'`), v.Key).Scan(&id); err == sql.ErrNoRows {
		return nil
	} else if err != nil {
		return err
	}
	key := "problem:" + id.String() + ":opened"
	changed := v.Kind == problems.Availability && oldDetail != diagnostics.Text(v.Detail)
	if oldID == id && oldKind == string(v.Kind) && !changed {
		return nil
	}
	if oldID == id {
		key += "change:" + util.New().String()
	}
	return s.notifyTx(ctx, tx, key, notifications.Item{Kind: v.Kind, Phase: notifications.Opened, Subject: v.Subject, ProblemID: id, NodeID: v.NodeID, OperationID: v.OperationID})
}

func (s *Store) ResolveProblem(ctx context.Context, key, resolution string) error {
	s.problemMu.Lock()
	defer s.problemMu.Unlock()
	if s.problemResolved[key] {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = s.resolveProblemTx(ctx, tx, key, resolution); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if s.problemResolved == nil {
		s.problemResolved = map[string]bool{}
	}
	s.problemResolved[key] = true
	return nil
}
func (s *Store) resolveProblemTx(ctx context.Context, tx *sql.Tx, key, resolution string) error {
	var n notifications.Item
	err := s.queryRowTx(ctx, tx, s.bind(`select id,kind,subject,node_id,operation_id from server_problems where correlation_key=?`), key).Scan(&n.ProblemID, &n.Kind, &n.Subject, &n.NodeID, &n.OperationID)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == nil && resolution != "monitoring_disabled" && resolution != "availability_disabled" {
		n.Phase = notifications.Resolved
		if err = s.notifyTx(ctx, tx, "problem:"+n.ProblemID.String()+":resolved", n); err != nil {
			return err
		}
	}
	if _, err := s.execTx(ctx, tx, s.bind(`update server_problems set state=case when state='active' then 'resolved' else state end,
closed_ms=case when state='active' then ? else closed_ms end,resolution=case when state='active' then ? else resolution end,
correlation_key=null where correlation_key=?`), nowMS(), diagnostics.Text(resolution), key); err != nil {
		return err
	}
	_, err = s.execTx(ctx, tx, s.bind(`delete from server_problem_suppressions where correlation_key=?`), key)
	return err
}

func (s *Store) CloseProblem(ctx context.Context, id util.UUID, actor string) error {
	s.problemMu.Lock()
	defer s.problemMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Claim the active row before reading the latch, also serializing PostgreSQL writers.
	res, err := s.execTx(ctx, tx, s.bind(`update server_problems set state='closed',closed_ms=?,closed_by=? where id=? and state='active'`), nowMS(), actor, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return storageerrors.ErrConflict
	}
	if _, err = s.execTx(ctx, tx, s.bind(`insert into server_problem_suppressions(correlation_key)
select correlation_key from server_problems where id=? and is_condition=1 and correlation_key is not null on conflict(correlation_key) do nothing`), id); err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind(`update server_problems set correlation_key=null where id=? and operation_id is null and is_condition=0`), id); err != nil {
		return err
	}
	return tx.Commit()
}

const problemColumns = `id,kind,subject,node_id,operation_id,detail,state,first_ms,last_ms,occurrences,coalesce(closed_ms,0),closed_by,resolution`

func (s *Store) GetProblem(ctx context.Context, id util.UUID) (problems.Problem, error) {
	var p problems.Problem
	err := s.queryRow(ctx, s.bind(`select `+problemColumns+` from server_problems where id=?`), id).Scan(&p.ID, &p.Kind, &p.Subject, &p.NodeID, &p.OperationID, &p.Detail, &p.State, &p.FirstMS, &p.LastMS, &p.Count, &p.ClosedMS, &p.ClosedBy, &p.Resolution)
	if err == sql.ErrNoRows {
		err = storageerrors.ErrNotFound
	}
	p.Detail = diagnostics.Text(p.Detail)
	return p, err
}

func (s *Store) ListProblems(ctx context.Context, state problems.State, offset int) ([]problems.Problem, bool, error) {
	query := `select ` + problemColumns + ` from server_problems`
	args := []any{}
	if state != "" {
		query += ` where state=?`
		args = append(args, state)
	}
	query += ` order by case when state='active' then 0 else 1 end,last_ms desc,id desc limit 51 offset ?`
	args = append(args, offset)
	rows, err := s.query(ctx, s.bind(query), args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := []problems.Problem{}
	for rows.Next() {
		var p problems.Problem
		if err := rows.Scan(&p.ID, &p.Kind, &p.Subject, &p.NodeID, &p.OperationID, &p.Detail, &p.State, &p.FirstMS, &p.LastMS, &p.Count, &p.ClosedMS, &p.ClosedBy, &p.Resolution); err != nil {
			return nil, false, err
		}
		p.Detail = diagnostics.Text(p.Detail)
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(items) > 50
	if more {
		items = items[:50]
	}
	return items, more, nil
}

func (s *Store) CleanupProblems(ctx context.Context, now time.Time) error {
	if err := s.cleanupNotifications(ctx, now); err != nil {
		return err
	}
	_, err := s.exec(ctx, `delete from server_problems where id in
(select id from server_problems where state<>'active' and closed_ms<? order by closed_ms limit 500)`, now.Add(-problems.Retention).UnixMilli())
	return err
}
