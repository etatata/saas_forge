package apiserver

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"time"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	assetsstore "dianying.local/backend/internal/assets/store"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring"
	monitoringperms "dianying.local/backend/internal/monitoring/permissions"
	monitoringreadmodel "dianying.local/backend/internal/monitoring/readmodel"
	"dianying.local/backend/internal/ops"
	opsstore "dianying.local/backend/internal/ops/store"
	"dianying.local/backend/internal/platformconfig"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"dianying.local/backend/internal/telemetry"
	"dianying.local/backend/internal/workspace"
)

type Transactions interface {
	application.WorkspaceTransactions
	application.AssessmentTransactions
	catalogstore.Transactions
	opsstore.AdminTransactions
	monitoringreadmodel.AdminSnapshotTransactions
	WithinTx(context.Context, func(*sql.Tx) error) error
}

// BuildOptions supplies trusted capabilities to a composition root. Explicit
// services keep their own configuration and authorization; they are not rebound.
type BuildOptions struct {
	Transactions  Transactions
	Identity      *identity.Service
	Assets        *assets.Service
	Catalog       *catalog.Service
	SystemLibrary *assets.SystemLibrary
	Creation      *creation.Service
	Parameters    platformconfig.Operations
	Workspaces    func(identity.Session) *workspace.Service
	Clock         kernel.Clock
	DraftKey      []byte
	Telemetry     telemetry.Ports
}

func validateBuildOptions(in BuildOptions) error {
	if (in.Identity == nil) != (in.Transactions == nil) {
		return errors.New("API assembly requires both identity and authorized transactions")
	}
	if in.Identity == nil && (in.Assets != nil || in.Catalog != nil || in.Creation != nil || in.SystemLibrary != nil || in.Parameters != nil || in.Workspaces != nil || len(in.DraftKey) != 0) {
		return errors.New("configured API capabilities require authorization assembly")
	}
	if in.Creation != nil && len(in.DraftKey) != 0 {
		return errors.New("explicit creation service cannot be overridden by a draft key")
	}
	return nil
}

func BuildMerchantDependencies(in BuildOptions) (Options, error) {
	return buildMerchantDependencies(in, nil)
}

// The environment loader first identifies whether assets are enabled. Its new
// service is bound to the final creation capability before exposing the graph;
// explicitly supplied Assets bypass this initialization and are never rebound.
func buildMerchantDependencies(in BuildOptions, loadAssets func(assets.Config) (*assets.Service, error)) (Options, error) {
	if err := validateBuildOptions(in); err != nil {
		return Options{}, err
	}
	out := Options{Identity: in.Identity, Telemetry: in.Telemetry}
	if in.Identity == nil {
		if loadAssets != nil {
			if _, err := loadAssets(assets.Config{}); err != nil {
				return Options{}, err
			}
		}
		return out, nil
	}
	out.Workspaces = in.Workspaces
	if out.Workspaces == nil {
		out.Workspaces = in.Identity.WorkspaceService
	}
	clock := in.Clock
	if clock == nil {
		clock = time.Now
	}
	parameters, err := platformconfigstore.NewService(in.Transactions, clock)
	if err != nil {
		return Options{}, fmt.Errorf("parameter assembly: %w", err)
	}
	out.Catalog = in.Catalog
	if out.Catalog == nil {
		out.Catalog, err = catalogstore.NewService(in.Transactions, catalog.Config{Parameters: parameters, Now: clock})
		if err != nil {
			return Options{}, fmt.Errorf("catalog assembly: %w", err)
		}
	}
	asset := in.Assets
	environmentAsset := false
	if asset == nil && loadAssets != nil {
		asset, err = loadAssets(application.AssetsConfig(in.Identity, in.Transactions, nil))
		if err != nil {
			return Options{}, fmt.Errorf("asset assembly: %w", err)
		}
		environmentAsset = asset != nil
	}
	creative, queries, err := buildCreationDependencies(in, out.Catalog, asset, clock)
	if err != nil {
		return Options{}, err
	}
	if environmentAsset {
		asset = asset.WithConfig(application.AssetsConfig(in.Identity, in.Transactions, creative))
	}
	asset = asset.WithQuoteReviewClock(clock)
	out.Creation, out.Assets = creative, asset
	out.TaskInputSupplements = application.NewTaskInputSupplements(in.Transactions)
	inbox, err := opsstore.NewNotifications(in.Transactions)
	if err != nil {
		return Options{}, fmt.Errorf("notification assembly: %w", err)
	}
	out.Notifications = application.NewMerchantNotifications(inbox)
	out.MerchantUsage = application.NewMerchantUsage(in.Transactions, clock)
	out.Production = application.New(in.Transactions, billingstore.NewService(in.Transactions, clock), creative, asset, parameters, clock).WithAdmissionReferences(queries)
	if transactions, ok := in.Transactions.(application.MemberFeeSettingTransactions); ok {
		out.MemberFeeSettings, err = application.NewMemberFeeSettings(transactions, clock)
		if err != nil {
			return Options{}, err
		}
	}
	return out, nil
}

func buildCreationDependencies(in BuildOptions, catalogue *catalog.Service, asset *assets.Service, clock kernel.Clock) (*creation.Service, creationstore.ReferenceQueries, error) {
	creative := in.Creation
	queries := creationstore.ReferenceQueries{
		Skill: catalogstore.DraftSkillQuery(catalogue), Skills: catalogstore.DraftSkillsQuery(catalogue),
	}
	queries.DocumentAccess = func(ctx context.Context, tx *sql.Tx, session identity.Session, wid, project string, content creation.StoryboardContent) error {
		return application.StoryboardAlignmentAccess(creative, clock)(ctx, tx, session, wid, project, content)
	}
	if asset != nil {
		queries.Mention = assetsstore.DraftMentionQuery
		queries.DocumentDependencies = func(ctx context.Context, tx *sql.Tx, session identity.Session, wid, project string, content creation.StoryboardContent, confirm bool) error {
			return application.StoryboardDependencies(asset, creative)(ctx, tx, session, wid, project, content, confirm)
		}
	}
	if creative == nil {
		creative = creationstore.NewService(in.Transactions, clock, queries)
		if len(in.DraftKey) != 0 {
			var err error
			creative, err = creative.WithInputConfig(in.DraftKey, creationstore.InputPorts(in.Transactions, queries))
			if err != nil {
				return nil, queries, fmt.Errorf("creation assembly: %w", err)
			}
		}
	}
	return creative, queries, nil
}

func BuildAdminDependencies(in BuildOptions) (Options, error) {
	if err := validateBuildOptions(in); err != nil {
		return Options{}, err
	}
	out := Options{Identity: in.Identity, Telemetry: in.Telemetry, SystemLibrary: in.SystemLibrary}
	if in.Identity == nil {
		return out, nil
	}
	clock := in.Clock
	if clock == nil {
		clock = time.Now
	}
	parameters, err := platformconfigstore.NewService(in.Transactions, clock)
	if err != nil {
		return Options{}, fmt.Errorf("parameter assembly: %w", err)
	}
	out.Parameters = in.Parameters
	if out.Parameters == nil {
		out.Parameters = parameters
	}
	out.Catalog = in.Catalog
	if out.Catalog == nil {
		out.Catalog, err = catalogstore.NewService(in.Transactions, catalog.Config{Parameters: parameters, Now: clock})
		if err != nil {
			return Options{}, fmt.Errorf("catalog assembly: %w", err)
		}
	}
	out.Credits, err = opsstore.NewService(in.Transactions, clock)
	if err != nil {
		return Options{}, fmt.Errorf("credit operation assembly: %w", err)
	}
	out.CreditQueries = func(session identity.Session) *ops.CreditQueries {
		return opsstore.NewCreditQueries(in.Transactions, session, clock)
	}
	out.Tickets = opsstore.NewTickets(in.Transactions, identityinfra.AdminAudit)
	out.Tasks = func(session identity.Session) *monitoring.Tasks {
		return monitoringreadmodel.AdminTasks(in.Transactions, session, identityinfra.AdminAudit)
	}
	out.Calls = func(session identity.Session) *monitoring.Calls {
		return monitoringreadmodel.AdminCalls(in.Transactions, session, identityinfra.AdminAudit)
	}
	out.TaskReports = func(session identity.Session) *monitoring.TaskReports {
		return monitoringreadmodel.AdminTaskReports(in.Transactions, session, identityinfra.AdminAudit)
	}
	out.TaskInputSupplements = application.NewTaskInputSupplements(in.Transactions)
	out.WorkAssessments = application.NewWorkAssessments(in.Transactions, nil, application.WorkAssessmentConfig{
		ManualPolicyRef: application.WorkManualReviewPolicy, QualityPolicyRef: application.WorkQualityPolicy,
	})
	out.WorkAppealRepairs = application.NewWorkAppealRepairs(in.Transactions, in.Identity, nil, application.WorkQualityPolicy)
	if in.Assets == nil {
		in.Assets = assets.New(assets.Config{}, nil, nil, clock)
	}
	creative, refs, err := buildCreationDependencies(in, out.Catalog, in.Assets, clock)
	if err != nil {
		return Options{}, fmt.Errorf("DAG recovery policy assembly: %w", err)
	}
	recovery := application.NewDAGRecovery(creative, in.Assets, refs, clock)
	out.DAGRecovery = application.NewAdminDAGRecovery(in.Transactions, recovery, monitoringperms.VideoTaskRead)
	return out, nil
}

func buildDependenciesFromEnv(domain identity.Domain, in BuildOptions) (Options, error) {
	if in.Identity != nil && in.Creation == nil {
		encoded := os.Getenv("CREATION_DRAFT_KEY")
		var err error
		in.DraftKey, err = base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return Options{}, errors.New("CREATION_DRAFT_KEY must be base64 encoded")
		}
		if encoded != "" && len(in.DraftKey) != 32 {
			return Options{}, errors.New("CREATION_DRAFT_KEY must decode to exactly 32 bytes")
		}
	}
	switch domain {
	case identity.Merchant:
		return buildMerchantDependencies(in, assets.OpenFromEnv)
	case identity.Admin:
		// Both API processes have always validated explicitly configured asset
		// settings, even when no database is configured. Preserve that failure.
		if _, err := assets.OpenFromEnv(application.AssetsConfig(in.Identity, in.Transactions, nil)); err != nil {
			return Options{}, fmt.Errorf("asset assembly: %w", err)
		}
		if in.Identity != nil && os.Getenv("ASSET_DEV_MODE") == "true" && in.SystemLibrary == nil {
			var err error
			in.SystemLibrary, err = assetsstore.OpenSystemLibraryFromEnv(in.Transactions, in.Transactions, in.Identity.OperatorRef())
			if err != nil {
				return Options{}, fmt.Errorf("system library assembly: %w", err)
			}
		}
		return BuildAdminDependencies(in)
	default:
		return Options{}, errors.New("invalid API identity domain")
	}
}
