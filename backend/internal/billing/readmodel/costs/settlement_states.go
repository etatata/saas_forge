package costs

import (
	"context"
	"encoding/json"
)

type TaskCostUnit struct {
	WorkspaceID, UnitID string
}

func (s *CostQueries) TaskUnitSettlementStates(ctx context.Context, units []TaskCostUnit) (map[string]string, error) {
	out := make(map[string]string, len(units))
	if len(units) == 0 {
		return out, nil
	}
	input, err := json.Marshal(units)
	if err != nil {
		return nil, err
	}
	rows, err := s.tx.QueryContext(ctx, `
WITH requested AS (
 SELECT DISTINCT "WorkspaceID","UnitID"
 FROM jsonb_to_recordset($1::jsonb) AS p("WorkspaceID" uuid,"UnitID" uuid)
)
SELECT r.billing_unit_id::text,
 CASE
  WHEN sum(a.amount-a.settled_amount-a.released_amount)>0 THEN 'open'
  WHEN sum(a.settled_amount)=0 THEN 'released'
  WHEN sum(a.settled_amount-a.returned_amount)=0 THEN 'refunded'
  ELSE 'settled'
 END
FROM requested p
JOIN billing_reservations r ON r.workspace_id=p."WorkspaceID" AND r.billing_unit_id=p."UnitID" AND r.kind='generation'
JOIN billing_credit_allocations a ON a.workspace_id=r.workspace_id AND a.reservation_id=r.id
GROUP BY r.billing_unit_id`, input)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, status string
		if err := rows.Scan(&id, &status); err != nil {
			return nil, err
		}
		out[id] = status
	}
	return out, rows.Err()
}
