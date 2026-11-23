// Package readmodel is billing's transaction-scoped query port. It deliberately
// has no authorization dependency; the caller must supply an authorized tx.
package readmodel

import (
	"context"
	"database/sql"
	"time"
)

type Balance struct {
	Available      string
	Reserved       string
	RefundReserved string
}
type Usage struct {
	Kind    string
	Entries int
	Amount  string
}

func Workspace(ctx context.Context, tx *sql.Tx, wid string, since time.Time) (Balance, []Usage, error) {
	b := Balance{Available: "0", Reserved: "0", RefundReserved: "0"}
	usage := []Usage{}
	err := tx.QueryRowContext(ctx, `SELECT available::text,reserved::text,refund_reserved::text FROM billing_wallets WHERE workspace_id=$1`, wid).Scan(&b.Available, &b.Reserved, &b.RefundReserved)
	if err != nil && err != sql.ErrNoRows {
		return b, usage, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT kind,count(*),sum(amount)::text FROM billing_ledger WHERE workspace_id=$1 AND created_at>=$2 GROUP BY kind ORDER BY kind`, wid, since)
	if err != nil {
		return b, usage, err
	}
	defer rows.Close()
	for rows.Next() {
		var u Usage
		if err := rows.Scan(&u.Kind, &u.Entries, &u.Amount); err != nil {
			return b, usage, err
		}
		usage = append(usage, u)
	}
	return b, usage, rows.Err()
}
