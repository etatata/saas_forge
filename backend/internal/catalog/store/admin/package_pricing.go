package catalogadminstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"errors"
	"strconv"
	"time"
)

type parameterScanner interface{ Scan(...any) error }

const packagePriceColumns = `id::text,version,base_version,state,package_code,currency,amount_minor::text,credits::text,cny_exchange_rate::text,channel_fee_ratio::text,financial_evidence_ref,created_at,published_at`

func scanPackagePrice(row parameterScanner) (PackagePrice, error) {
	var p PackagePrice
	var version, base int
	err := row.Scan(&p.ID, &version, &base, &p.State, &p.Draft.Code, &p.Draft.Currency, &p.Draft.AmountMinor, &p.Draft.Credits, &p.Draft.ExchangeRateCNY, &p.Draft.ChannelFeeRatio, &p.Draft.EvidenceRef, &p.CreatedAt, &p.PublishedAt)
	p.CreatedAt = p.CreatedAt.UTC()
	if p.PublishedAt != nil {
		at := p.PublishedAt.UTC()
		p.PublishedAt = &at
	}
	p.Version = strconv.Itoa(version)
	p.BaseVersion = strconv.Itoa(base)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return p, err
}
func (s *Store) ReadPackageVersions(ctx context.Context, code, currency string) (facts.PackageVersions, error) {
	var out facts.PackageVersions
	err := s.tx.QueryRowContext(ctx, `SELECT COALESCE(max(version) FILTER(WHERE state='published'),0),COALESCE(max(version),0) FROM platform_package_price_versions WHERE package_code=$1 AND currency=$2`, code, currency).Scan(&out.Base, &out.Latest)
	return out, err
}
func (s *Store) InsertPackageDraft(ctx context.Context, id string, next, base int, d PackagePriceDraft, actor string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO platform_package_price_versions(id,version,base_version,package_code,currency,amount_minor,credits,cny_exchange_rate,channel_fee_ratio,financial_evidence_ref,created_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, id, next, base, d.Code, d.Currency, d.AmountMinor, d.Credits, d.ExchangeRateCNY, d.ChannelFeeRatio, d.EvidenceRef, actor, at)
	return err
}
func (s *Store) ReadPackage(ctx context.Context, id string, lock bool) (PackagePrice, error) {
	q := `SELECT ` + packagePriceColumns + ` FROM platform_package_price_versions WHERE id=$1`
	if lock {
		q += " FOR UPDATE"
	}
	return scanPackagePrice(s.tx.QueryRowContext(ctx, q, id))
}
func (s *Store) ReadPackageVersion(ctx context.Context, code, currency string, version int) (PackagePrice, error) {
	return scanPackagePrice(s.tx.QueryRowContext(ctx, `SELECT `+packagePriceColumns+` FROM platform_package_price_versions WHERE package_code=$1 AND currency=$2 AND version=$3`, code, currency, version))
}
func (s *Store) ReadPackagePrices(ctx context.Context) ([]PackagePrice, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT `+packagePriceColumns+` FROM platform_package_price_versions ORDER BY package_code,currency,version DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PackagePrice{}
	for rows.Next() {
		p, err := scanPackagePrice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
func (s *Store) HasUnreleasedActiveTier(ctx context.Context) (bool, error) {
	var missing bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform_capability_tiers t WHERE t.status='active' AND t.published_version_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM platform_tier_releases r WHERE r.tier_id=t.id AND r.state='published' AND r.tier_version_id=t.published_version_id))`).Scan(&missing)
	return missing, err
}
func (s *Store) ReadActiveReleaseIDs(ctx context.Context) ([]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT r.id::text FROM platform_tier_releases r JOIN platform_capability_tiers t ON t.id=r.tier_id AND t.published_version_id=r.tier_version_id WHERE r.state='published' AND t.status='active' ORDER BY t.id`)
	if err != nil {
		return nil, err
	}
	return readIDs(rows)
}
func (s *Store) MarkPackagePublished(ctx context.Context, id, actor string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE platform_package_price_versions SET state='published',published_by=$2,published_at=$3 WHERE id=$1`, id, actor, at)
	return err
}
func (s *Store) ReadPublishedPackages(ctx context.Context, currencies []string) ([]PackagePriceDraft, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT DISTINCT ON(package_code,currency) package_code,currency,amount_minor::text,credits::text,cny_exchange_rate::text,channel_fee_ratio::text FROM platform_package_price_versions WHERE state='published' AND currency=ANY($1::text[]) ORDER BY package_code,currency,version DESC`, currencies)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PackagePriceDraft{}
	for rows.Next() {
		var p PackagePriceDraft
		if err := rows.Scan(&p.Code, &p.Currency, &p.AmountMinor, &p.Credits, &p.ExchangeRateCNY, &p.ChannelFeeRatio); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
