-- Payment order snapshots are payment-owned facts. The catalog price version
-- remains the publication source, while these copied fields preserve the
-- amount and Credits shown to the buyer at order creation time.
CREATE TABLE payment_orders (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 account_id uuid NOT NULL REFERENCES merchant_users(id),
 package_code text NOT NULL CHECK(package_code ~ '^[a-z][a-z0-9_]{1,63}$'),
 price_version_id uuid NOT NULL REFERENCES platform_package_price_versions(id),
 price_version integer NOT NULL CHECK(price_version>0),
 currency text NOT NULL CHECK(currency IN ('CNY','USD')),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 credits bigint NOT NULL CHECK(credits>0),
 status text NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','paid','closed','canceled')),
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL,
 paid_at timestamptz,
 UNIQUE(workspace_id,id),
 CHECK((status='paid')=(paid_at IS NOT NULL)),
 CHECK(expires_at>created_at)
);
CREATE INDEX payment_orders_workspace_created ON payment_orders(workspace_id,created_at DESC,id);
CREATE INDEX payment_orders_status_expiry ON payment_orders(status,expires_at);

-- A price version cannot be silently substituted after order creation. The
-- copied snapshot is checked against the referenced catalog row at insertion.
CREATE FUNCTION payment_order_price_snapshot() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE p platform_package_price_versions;
BEGIN
 IF TG_OP='UPDATE' AND (NEW.price_version_id<>OLD.price_version_id OR NEW.price_version<>OLD.price_version OR NEW.currency<>OLD.currency OR NEW.amount_minor<>OLD.amount_minor OR NEW.credits<>OLD.credits OR NEW.package_code<>OLD.package_code) THEN
  RAISE EXCEPTION 'PAYMENT_ORDER_PRICE_IMMUTABLE';
 END IF;
 SELECT * INTO p FROM platform_package_price_versions WHERE id=NEW.price_version_id;
 IF NOT FOUND OR p.package_code<>NEW.package_code OR p.version<>NEW.price_version OR p.currency<>NEW.currency
 OR p.amount_minor<>NEW.amount_minor OR p.credits<>NEW.credits THEN
  RAISE EXCEPTION 'PAYMENT_ORDER_PRICE_SNAPSHOT_MISMATCH';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER payment_order_price_snapshot BEFORE INSERT OR UPDATE ON payment_orders FOR EACH ROW EXECUTE FUNCTION payment_order_price_snapshot();
