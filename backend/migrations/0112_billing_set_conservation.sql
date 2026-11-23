-- Preserve the six row-level deferred triggers and every 0079 equality. Only
-- replace repeated per-source correlated scans with workspace-scoped aggregates.
-- No transaction memoization: SET CONSTRAINTS and subsequent writes still check.
CREATE OR REPLACE FUNCTION billing_check_source_conservation() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE wid uuid; w billing_wallets; ledger_totals record; reserved_totals record;
 available_lots numeric; source_mismatch boolean;
BEGIN
 wid:=NEW.workspace_id;
 SELECT * INTO w FROM billing_wallets WHERE workspace_id=wid;
 IF NOT FOUND THEN RAISE EXCEPTION 'BILLING_WALLET_REQUIRED'; END IF;

 SELECT COALESCE(sum(available_delta),0) AS available,
        COALESCE(sum(reserved_delta),0) AS reserved,
        COALESCE(sum(refund_reserved_delta),0) AS refund_reserved
 INTO ledger_totals FROM billing_ledger WHERE workspace_id=wid;
 SELECT COALESCE(sum(available_amount),0) INTO available_lots
 FROM billing_credit_grant_lots WHERE workspace_id=wid;
 SELECT COALESCE(sum(a.amount-a.settled_amount-a.released_amount) FILTER(WHERE r.kind='generation'),0) AS generation,
        COALESCE(sum(a.amount-a.settled_amount-a.released_amount) FILTER(WHERE r.kind='refund'),0) AS refund
 INTO reserved_totals
 FROM billing_credit_allocations a JOIN billing_reservations r ON r.id=a.reservation_id
 WHERE a.workspace_id=wid;
 IF w.available<>ledger_totals.available
 OR w.reserved<>ledger_totals.reserved
 OR w.refund_reserved<>ledger_totals.refund_reserved
 OR w.available<>available_lots
 OR w.reserved<>reserved_totals.generation
 OR w.refund_reserved<>reserved_totals.refund
 THEN RAISE EXCEPTION 'BILLING_WALLET_CONSERVATION'; END IF;

 WITH reservation_totals AS (
  SELECT reservation_id,sum(amount) AS amount FROM billing_credit_allocations
  WHERE workspace_id=wid GROUP BY reservation_id
 ), lot_allocations AS (
  SELECT grant_lot_id,sum(amount-released_amount-returned_amount) AS amount
  FROM billing_credit_allocations WHERE workspace_id=wid GROUP BY grant_lot_id
 ), lot_postings AS (
  SELECT grant_lot_id,
   sum(amount) FILTER(WHERE kind='adjustment_debit') AS debited,
   sum(amount) FILTER(WHERE kind IN ('grant','generation_refund') AND reservation_id IS NULL) AS granted
  FROM billing_ledger WHERE workspace_id=wid AND grant_lot_id IS NOT NULL GROUP BY grant_lot_id
 ), allocation_postings AS (
  SELECT p.allocation_id,
   sum(p.amount) FILTER(WHERE l.kind IN ('generation_reserve','refund_reserve')) AS reserved,
   sum(p.amount) FILTER(WHERE l.kind IN ('generation_settle','refund_commit')) AS settled,
   sum(p.amount) FILTER(WHERE l.kind IN ('generation_release','refund_release')) AS released,
   sum(p.amount) FILTER(WHERE l.kind='generation_refund') AS returned
  FROM billing_credit_allocations a
  JOIN billing_ledger_allocations p ON p.allocation_id=a.id
  JOIN billing_ledger l ON l.id=p.ledger_id
  WHERE a.workspace_id=wid GROUP BY p.allocation_id
 )
 -- Full-set boolean aggregates avoid EXISTS's early-exit row goal selecting
 -- repeated nested scans of the grouped sources when every row is valid.
 SELECT (
  SELECT COALESCE(bool_or(r.amount<>COALESCE(a.amount,0)),false)
  FROM billing_reservations r LEFT JOIN reservation_totals a ON a.reservation_id=r.id
  WHERE r.workspace_id=wid
 ) OR (
  SELECT COALESCE(bool_or(g.amount<>g.available_amount+COALESCE(a.amount,0)+COALESCE(p.debited,0)
   OR g.amount<>COALESCE(p.granted,0)),false)
  FROM billing_credit_grant_lots g
  LEFT JOIN lot_allocations a ON a.grant_lot_id=g.id
  LEFT JOIN lot_postings p ON p.grant_lot_id=g.id
  WHERE g.workspace_id=wid
 ) OR (
  SELECT COALESCE(bool_or(a.amount<>COALESCE(p.reserved,0)
   OR a.settled_amount<>COALESCE(p.settled,0)
   OR a.released_amount<>COALESCE(p.released,0)
   OR a.returned_amount<>COALESCE(p.returned,0)),false)
  FROM billing_credit_allocations a JOIN billing_reservations r ON r.id=a.reservation_id
  LEFT JOIN allocation_postings p ON p.allocation_id=a.id
  WHERE a.workspace_id=wid
 ) INTO source_mismatch;
 IF source_mismatch THEN RAISE EXCEPTION 'BILLING_SOURCE_CONSERVATION'; END IF;
 RETURN NULL;
END $$;
