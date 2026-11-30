// check-domain-imports enforces the migrated package boundaries using Go's
// parser, including imports with comments, aliases and raw string literals.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: check-domain-imports <repository-root>")
		os.Exit(2)
	}
	repo := os.Args[len(os.Args)-1]
	if repo == "" {
		fmt.Fprintln(os.Stderr, "repository root is required")
		os.Exit(2)
	}
	allowed := map[string]map[string]bool{
		"kernel":         {},
		"application":    {"kernel": true, "identity": true, "workspace": true, "creation": true, "assets": true, "catalog": true, "platformconfig": true, "billing": true, "workflow": true, "media": true, "filevault": true},
		"ai":             {"kernel": true, "database": true, "ai": true},
		"creation":       {"kernel": true, "database": true, "identity": true, "workspace": true, "catalog": true, "platformconfig": true, "filevault": true, "creation": true},
		"catalog":        {"kernel": true, "database": true, "identity": true, "platformconfig": true, "catalog": true},
		"workflow":       {"kernel": true, "database": true, "identity": true, "workspace": true, "ai": true, "filevault": true, "billing": true, "workflow": true},
		"media":          {"kernel": true, "database": true, "identity": true, "filevault": true, "assets": true, "billing": true, "media": true},
		"payment":        {"kernel": true, "database": true, "identity": true, "billing": true, "payment": true},
		"ops":            {"kernel": true, "database": true, "identity": true, "workspace": true, "billing": true, "workflow": true, "payment": true, "ops": true},
		"monitoring":     {"kernel": true, "database": true, "creation": true, "workspace": true, "billing": true, "workflow": true, "media": true, "payment": true, "ops": true, "monitoring": true, "ai": true},
		"filevault":      {"kernel": true, "database": true, "filevault": true},
		"assets":         {"kernel": true, "database": true, "identity": true, "workspace": true, "catalog": true, "platformconfig": true, "filevault": true, "assets": true},
		"billing":        {"kernel": true, "database": true, "identity": true, "billing": true},
		"identity":       {"kernel": true, "database": true, "workspace": true, "identity": true, "filevault": true},
		"workspace":      {"kernel": true, "database": true, "workspace": true},
		"platformconfig": {"kernel": true, "database": true, "identity": true, "platformconfig": true},
		// SaaSForge canonical modules. These entries deliberately keep the
		// dependency surface small while the legacy migration-only modules above
		// remain registered for historical fixture coverage.
		"admin":           {"admin": true},
		"content":         {"content": true},
		"credits":         {"credits": true},
		"notification":    {"notification": true},
		"subscription":    {"subscription": true},
		"dbgen":           {},
		"i18n":            {},
		"queue":           {},
		"bootstrap":       {"admin": true, "ai": true, "content": true, "credits": true, "identity": true, "notification": true, "payment": true, "queue": true, "subscription": true, "filevault": true, "bootstrap": true, "database": true},
		"platformruntime": {"admin": true, "ai": true, "content": true, "credits": true, "identity": true, "notification": true, "payment": true, "queue": true, "subscription": true, "filevault": true, "platformruntime": true, "bootstrap": true, "database": true, "httpapi": true, "workspace": true},
		"httpapi":         {"admin": true, "identity": true, "identity/usecase": true, "monitoring": true, "payment": true, "httpapi": true, "workspace": true},
	}
	failed := checkModuleAndTableOwnership(repo, allowed)
	failed = checkMigrationOwnership(repo) || failed
	for domain, dependencies := range allowed {
		root := filepath.Join(repo, "backend", "internal", domain)
		if _, err := os.Stat(root); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(filepath.Join(repo, "backend", "internal"), path)
			parts := strings.Split(filepath.ToSlash(rel), "/")
			canonicalWorkspaceRepo := len(parts) == 3 && domain == "workspace" && parts[1] == "repository"
			adapter := canonicalWorkspaceRepo || len(parts) > 2 && (parts[1] == "store" || parts[1] == "readmodel" || parts[1] == "catalogtest" || parts[1] == "catalog" && parts[2] == "store" || parts[1] == "execution" && parts[2] == "store")
			infrastructure := moduleClasses[domain] == "infrastructure" || domain == "identity" && len(parts) > 2 && parts[1] == "infra"
			test := strings.HasSuffix(path, "_test.go")
			business := moduleClasses[domain] == "domain" && !adapter && !infrastructure && !test
			for _, spec := range file.Imports {
				dependency, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				if business && (dependency == "database/sql" || strings.HasPrefix(dependency, "database/sql/") || strings.HasPrefix(dependency, "github.com/jackc/pgx")) {
					fmt.Fprintf(os.Stderr, "%s: domain SQL dependency %s requires persistence adapter\n", path, dependency)
					failed = true
				}
				const prefix = "saasforge.local/backend/internal/"
				forbidden := domain == "kernel" && strings.HasPrefix(dependency, "database/")
				if !test && domain == "billing" && len(parts) > 2 && parts[1] == "metering" && !pureMeteringDependency(dependency) {
					forbidden = true
				}
				if !test && domain == "application" && dependency == "math/big" {
					forbidden = true
				}
				if strings.HasPrefix(dependency, prefix) {
					targetParts := strings.Split(strings.TrimPrefix(dependency, prefix), "/")
					target := targetParts[0]
					concrete := target == "database" || len(targetParts) > 1 && (targetParts[1] == "store" || targetParts[1] == "readmodel" || targetParts[1] == "catalogtest" || target == "identity" && targetParts[1] == "infra")
					if business && concrete {
						fmt.Fprintf(os.Stderr, "%s: domain cannot depend on persistence implementation %s\n", path, dependency)
						failed = true
					}
					billingQuery := domain == "identity" && dependency == "saasforge.local/backend/internal/billing/readmodel"
					monitoringAuth := domain == "monitoring" && adapter && dependency == "saasforge.local/backend/internal/identity"
					catalogAssetRead := domain == "catalog" && len(parts) > 2 && (parts[1] == "store" || parts[1] == "readmodel") && dependency == "saasforge.local/backend/internal/assets/readmodel"
					catalogMetering := domain == "catalog" && dependency == prefix+"billing/metering"
					if domain == "catalog" && target == "billing" && !catalogMetering {
						forbidden = true
					}
					captureAssembly := domain == "application" && len(parts) == 2 && (parts[1] == "ai_capture.go" || parts[1] == "m1_generation.go" || parts[1] == "m1_generation_context.go" || parts[1] == "m1_generation_media.go" || parts[1] == "m1_generation_video.go" || parts[1] == "m1_execution_control.go" || parts[1] == "m1_control_consumption.go" || parts[1] == "m1_task_control.go" || parts[1] == "m1_revalidation.go" || parts[1] == "generation_references.go") &&
						(dependency == "saasforge.local/backend/internal/ai" || dependency == "saasforge.local/backend/internal/ai/store")
					controlProfile := domain == "application" && len(parts) == 2 && parts[1] == "m1_execution_control_profile.go" && dependency == "saasforge.local/backend/internal/ai"
					repairNativeAssembly := domain == "application" && len(parts) == 2 && (parts[1] == "m1_repair_authority.go" || parts[1] == "m1_repair_runtime.go" || parts[1] == "m1_repair_accounting.go") && (dependency == "saasforge.local/backend/internal/ai" || dependency == "saasforge.local/backend/internal/ai/store")
					repairGenerationAssembly := domain == "application" && len(parts) == 2 && parts[1] == "m1_repair_generation.go" && dependency == "saasforge.local/backend/internal/ai"
					costAssembly := domain == "application" && len(parts) == 2 && parts[1] == "cost_accounting.go" && dependency == "saasforge.local/backend/internal/ai/readmodel"
					notificationAssembly := domain == "application" && len(parts) == 2 && (parts[1] == "notifications.go" || parts[1] == "notifications_test.go") && (dependency == "saasforge.local/backend/internal/ops" || dependency == "saasforge.local/backend/internal/ops/store")
					repairAssembly := domain == "application" && len(parts) == 2 && (((parts[1] == "marketing_repairs.go" || parts[1] == "marketing_repairs_test.go") && (dependency == "saasforge.local/backend/internal/ops" || dependency == "saasforge.local/backend/internal/ops/store")) || (parts[1] == "marketing_repair_runs.go" && dependency == "saasforge.local/backend/internal/ops"))
					workAppealAssembly := domain == "application" && len(parts) == 2 && (parts[1] == "work_review_actions.go" || parts[1] == "work_appeal_repairs.go") && (dependency == prefix+"ops" || dependency == prefix+"ops/store")
					taskInputAssembly := domain == "application" && len(parts) == 2 && parts[1] == "task_input_supplements.go" && (dependency == prefix+"ops" || dependency == prefix+"ops/store" || dependency == prefix+"ops/permissions")
					metadata := (domain == "identity" || domain == "catalog") && strings.HasSuffix(dependency, "/permissions")
					testAssembly := strings.HasSuffix(path, "_test.go") && (target == "accesspolicy" || target == "testutil" || (domain == "assets" && target == "creation") || (domain == "credits" && target == "database") || (domain == "application" && (target == "database" || target == "ai")))
					persistenceTest := test && ((domain == "content" && (dependency == prefix+"admin/store" || dependency == prefix+"database")) || domain == "subscription" && dependency == prefix+"subscription/usecase")
					projectComposition := filepath.ToSlash(rel) == "platformruntime/modules.go" && dependency == prefix+"platformconfig/store"
					projectPort := domain == "platformconfig" && dependency == prefix+"filevault/port" &&
						(filepath.ToSlash(rel) == "platformconfig/registry.go" || len(parts) == 3 && parts[1] == "store")
					projectHTTP := domain == "httpapi" && len(parts) > 2 && projectStorageHTTPDependency(parts[1], strings.TrimPrefix(dependency, prefix))
					forbidden = forbidden || (!dependencies[target] && !projectComposition && !projectPort && !projectHTTP && !metadata && !billingQuery && !monitoringAuth && !catalogAssetRead && !catalogMetering && !captureAssembly && !controlProfile && !repairNativeAssembly && !repairGenerationAssembly && !costAssembly && !notificationAssembly && !repairAssembly && !workAppealAssembly && !taskInputAssembly && !testAssembly && !persistenceTest)
				}
				if forbidden {
					fmt.Fprintf(os.Stderr, "%s: forbidden %s dependency %s\n", path, domain, dependency)
					failed = true
				}
			}
			if !test && domain == "billing" && len(parts) > 2 && parts[1] == "metering" {
				failed = checkMeteringKernel(file, path) || failed
			}

			if !strings.HasSuffix(path, "_test.go") {
				forbiddenTables := map[string]string{
					"application": `(?i)\b(?:select.+from|insert\s+into|update.+set|delete\s+from)\b`,
					"creation":    `(?i)\b(?:insert\s+into|update|delete\s+from)\s+(?:public\.)?(asset_project_snapshots|asset_project_selections|asset_profile_versions|asset_profile_files|asset_licenses)\b`,
					"media":       `(?i)\b(?:insert\s+into|update|delete\s+from)\s+(?:public\.)?(files|file_versions|file_replicas|upload_sessions|creation_[a-z_]+|workflow_[a-z_]+|billing_[a-z_]+|projects|workspaces)\b`,
					"catalog":     `(?i)\b(?:insert\s+into|update|delete\s+from)\s+(?:public\.)?(projects|creative_drafts|creative_storyboards|asset_project_snapshots)\b`,
					"filevault":   `(?i)\b(?:insert\s+into|update|delete\s+from)\s+(?:public\.)?(asset_[a-z_]+|system_assets|system_asset_versions|project_system_asset_refs|user_[a-z_]+|admin_[a-z_]+|identity_[a-z_]+|workspace[a-z_]*|credits_[a-z_]+|projects)\b`,
					"assets":      `(?i)\b(?:insert\s+into|update|delete\s+from)\s+(?:public\.)?(files|file_versions|file_replicas|upload_sessions|system_asset_files|projects|creative_drafts|creative_storyboards|asset_project_create_receipts|user_template_favorites|user_skill_favorites|user_explore_actions|billing_wallets|billing_ledger|billing_reservations|billing_units|billing_quotes|billing_outbox|billing_protected_deliveries|billing_dispatch_outbox|billing_delivery_protections|billing_settlement_actions|billing_consumption_returns|billing_pending_delivery_units|billing_pending_delivery_allocations|billing_delivery_resource_bindings|billing_delivery_closures|billing_settlement_action_identities)\b|(?i)\b(?:from|join)\s+(?:public\.)?(projects|creative_storyboards)\b`,
					"identity":    `(?i)\b(?:insert\s+into|update|delete\s+from)\s+(?:public\.)?(workspaces|workspace_memberships|workspace_create_requests|workspace_invite_requests)\b|(?i)\b(?:from|join|insert\s+into|update|delete\s+from)\s+(?:public\.)?(billing_[a-z_]+|credits_wallets|credits_ledger)\b`,
					"workspace":   `(?i)\b(?:insert\s+into|update|delete\s+from)\s+(?:public\.)?(users|sessions|admin_users|admin_sessions|identity_mail_outbox|credits_wallets|credits_ledger|identity_audit|registration_invitations)\b`,
					"monitoring":  `(?i)\b(?:from|join|insert\s+into|update|delete\s+from)\s+(?:public\.)?(creation_[a-z_]+|workspaces|ai_[a-z_]+)\b`,
					"ops":         `(?i)\b(?:from|join|insert\s+into|update|delete\s+from)\s+(?:public\.)?(billing_[a-z_]+|credits_wallets|credits_ledger|workflow_[a-z_]+)\b`,
				}
				pattern := forbiddenTables[domain]
				if domain != "billing" {
					costSQL := `(?i)\b(?:from|join|insert\s+into|update|delete\s+from)\s+(?:public\.)?billing_(?:cost_[a-z_]+|member_fee_[a-z_]+)\b`
					if pattern != "" {
						pattern += "|"
					}
					pattern += costSQL
				}
				if domain != "ops" {
					if pattern != "" {
						pattern += "|"
					}
					pattern += `(?i)\b(?:from|join|insert\s+into|update|delete\s+from)\s+(?:public\.)?ops_(?:credit_[a-z_]+|nonpurchase_grant_facts|notification_[a-z_]+|platform_repair_[a-z_]+|task_input_actions)\b`
				}
				if pattern != "" {
					sqlPattern := regexp.MustCompile(pattern)
					ast.Inspect(file, func(node ast.Node) bool {
						lit, ok := node.(*ast.BasicLit)
						if !ok || lit.Kind != token.STRING {
							return true
						}
						value, err := strconv.Unquote(lit.Value)
						if domain == "ops" {
							value = strings.ReplaceAll(value, "billing_lock_notification_source", "notification_source_function")
						}
						if err == nil && sqlPattern.MatchString(value) {
							fmt.Fprintf(os.Stderr, "%s: forbidden %s table access %s\n", path, domain, sqlPattern.FindString(value))
							failed = true
						}
						return true
					})
				}
				persistence := canonicalWorkspaceRepo || len(parts) > 2 && (parts[1] == "store" || parts[1] == "readmodel")
				failed = checkSourceTables(file, path, domain, persistence) || failed
			}
			return nil
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			failed = true
		}
	}
	failed = checkNoGinDependencies(repo) || failed
	failed = checkHTTPBoundaries(repo) || failed
	failed = checkCompositionBoundaries(repo) || failed
	if failed {
		os.Exit(1)
	}
}

// Metering is a pure policy package, not a path around the domain SQL rule.
// Keep even its descendants free of persistence, environment and I/O adapters.
func pureMeteringDependency(path string) bool {
	switch path {
	case "saasforge.local/backend/internal/kernel", "bytes", "cmp", "encoding/json", "errors", "maps", "math", "math/big", "regexp", "slices", "sort", "strconv", "strings", "unicode", "unicode/utf8":
		return true
	}
	return false
}

// Importing kernel does not make its clock and random-ID helpers pure. Metering
// only consumes its shared error values; reject other symbols even as values.
func checkMeteringKernel(file *ast.File, path string) bool {
	aliases := map[string]bool{}
	failed := false
	report := func(symbol string) {
		fmt.Fprintf(os.Stderr, "%s: forbidden metering kernel reference %s\n", path, symbol)
		failed = true
	}
	for _, spec := range file.Imports {
		dependency, _ := strconv.Unquote(spec.Path.Value)
		if dependency != "saasforge.local/backend/internal/kernel" {
			continue
		}
		name := "kernel"
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "." {
			report("dot import")
		}
		aliases[name] = true
	}
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := selector.X.(*ast.Ident)
		if !ok || id.Obj != nil || !aliases[id.Name] {
			return true
		}
		switch selector.Sel.Name {
		case "ErrUnauthenticated", "ErrForbidden", "ErrNotFound", "ErrConflict", "ErrInvalid", "ErrRateLimited":
		default:
			report(id.Name + "." + selector.Sel.Name)
		}
		return true
	})
	return failed
}

// Route adapters consume constructed capabilities. Only the registered API
// builders and process bootstrap may bind domain services. This checks syntax
// and imports, not arbitrary interprocedural data flow or handwritten arithmetic.
func checkCompositionBoundaries(repo string) bool {
	const prefix = "saasforge.local/backend/internal/"
	domains := map[string]bool{"application": true, "assets": true, "billing": true, "catalog": true, "creation": true, "filevault": true, "identity": true, "workspace": true, "workflow": true, "ai": true, "media": true, "ops": true, "monitoring": true, "payment": true, "platformconfig": true}
	builders := map[string]bool{"BuildUserDependencies": true, "BuildAdminDependencies": true}
	if f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(repo, "backend/internal/apiserver/dependencies.go"), nil, 0); err == nil {
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
				builders[fn.Name.Name] = true
			}
		}
	}
	failed := false
	report := func(path, message string) {
		fmt.Fprintf(os.Stderr, "%s: forbidden service composition %s\n", path, message)
		failed = true
	}
	for _, area := range []string{"apiserver", "httpapi"} {
		root := filepath.Join(repo, "backend", "internal", area)
		if _, err := os.Stat(root); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if area == "apiserver" && (rel == "dependencies.go" || rel == "server.go") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			imports := map[string]string{}
			for _, spec := range f.Imports {
				dependency, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				if dependency == "database/sql" || strings.HasPrefix(dependency, "github.com/jackc/pgx") {
					report(path, "database import "+dependency)
				}
				if !strings.HasPrefix(dependency, prefix) {
					continue
				}
				target := strings.TrimPrefix(dependency, prefix)
				parts := strings.Split(target, "/")
				if parts[0] == "database" || len(parts) > 1 && (parts[1] == "store" || parts[1] == "readmodel" || parts[1] == "infra") {
					report(path, "persistence import "+target)
				}
				name := parts[len(parts)-1]
				if spec.Name != nil {
					name = spec.Name.Name
				}
				if name == "." && (domains[parts[0]] || parts[0] == "apiserver") {
					report(path, "dot import conceals service construction "+target)
				}
				imports[name] = parts[0]
			}
			serviceType := func(expr ast.Expr) bool {
				for {
					paren, ok := expr.(*ast.ParenExpr)
					if !ok {
						break
					}
					expr = paren.X
				}
				selector, ok := expr.(*ast.SelectorExpr)
				if !ok || !strings.HasSuffix(selector.Sel.Name, "Service") {
					return false
				}
				id, ok := selector.X.(*ast.Ident)
				return ok && id.Obj == nil && domains[imports[id.Name]]
			}
			ast.Inspect(f, func(node ast.Node) bool {
				switch n := node.(type) {
				case *ast.CompositeLit:
					if serviceType(n.Type) {
						report(path, "domain service literal")
					}
				case *ast.CallExpr:
					if id, ok := n.Fun.(*ast.Ident); ok && id.Obj == nil && id.Name == "new" && len(n.Args) == 1 && serviceType(n.Args[0]) {
						report(path, "domain service allocation")
					}
				case *ast.Ident:
					if area == "apiserver" && n.Obj == nil && builders[n.Name] {
						report(path, "dependency builder reference "+n.Name)
					}
				case *ast.SelectorExpr:
					name := n.Sel.Name
					if name == "WithConfig" || name == "WithBilling" || name == "InputConfigFromEnv" || name == "WithAdmissionReferences" {
						report(path, "service configuration "+name)
					}
					// Service factories also exist as instance methods, for example
					// identity.Service.NewWorkspaceService. Check method values too.
					if name == "WorkspaceService" || strings.HasSuffix(name, "Service") && (strings.HasPrefix(name, "New") || strings.HasPrefix(name, "Open")) {
						report(path, "service method factory reference "+name)
					}
					if id, ok := n.X.(*ast.Ident); ok && id.Obj == nil {
						domain := imports[id.Name]
						if domains[domain] && (strings.HasPrefix(name, "New") || strings.HasPrefix(name, "Open") || name == "Configure") || domain == "apiserver" && builders[name] {
							report(path, "domain factory reference "+id.Name+"."+name)
						}
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			report(root, err.Error())
		}
	}
	return failed
}

// checkSourceTables covers the reviewed owner boundaries, including persistence
// adapters. A Go import exemption is never an exemption to source-table rules.
// This is intentionally not a full SQL parser or an all-table ownership manifest.
func checkSourceTables(file *ast.File, path, domain string, adapter bool) bool {
	failed := false
	reported := map[string]bool{}
	for _, query := range staticStrings(file) {
		for _, access := range sqlRelations(query) {
			forbidden := false
			switch {
			case access.table == "workflow_ai_control_run_sources" || access.table == "workflow_ai_control_job_sources":
				// These owner views expose immutable workflow identities only.
				// Their owner and the registered AI adapter may read, never write.
				forbidden = access.write || (domain != "workflow" && !(domain == "ai" && adapter))
			case access.table == "workflow_task_job_sources" || access.table == "workflow_task_result_times" ||
				access.table == "workflow_task_storyboard_sources" || access.table == "workflow_task_run_sources":
				forbidden = access.write || (domain != "workflow" && !(domain == "creation" && adapter))
			case access.table == "ai_task_submission_sources":
				forbidden = access.write || (domain != "ai" && !(domain == "creation" && adapter))
			case access.table == "media_task_assessment_sources":
				forbidden = access.write || (domain != "media" && !(domain == "creation" && adapter))
			case access.table == "ops_task_attribution_sources":
				forbidden = access.write || (domain != "ops" && !(domain == "creation" && adapter))
			case access.table == "creation_ticket_failure_sources" || access.table == "creation_ticket_task_sources":
				forbidden = access.write || (domain != "creation" && !(domain == "ops" && adapter))
			case domain == "ops" && strings.HasPrefix(access.table, "creation_"):
				forbidden = true
			case access.table == "ops_tickets" || access.table == "ops_ticket_attributions":
				forbidden = domain != "ops" || !adapter
			case access.table == "billing_lock_notification_source":
				forbidden = domain != "ops" || !adapter || access.write
			case domain == "assets" && access.table == "identity_audit":
				forbidden = access.write
			case domain == "catalog" && (access.table == "admin_users" || access.table == "system_assets"):
				forbidden = true
			case domain == "ai" && strings.HasPrefix(access.table, "workflow_"):
				forbidden = true
			}
			if forbidden && !reported[access.table] {
				fmt.Fprintf(os.Stderr, "%s: forbidden %s source table access %s\n", path, domain, access.table)
				reported[access.table] = true
				failed = true
			}
		}
	}
	return failed
}

// staticStrings includes complete constant concatenations as well as literal
// fragments. Identifiers resolve only to Go constants, not mutable variables.
// Arbitrary runtime SQL construction remains outside this bounded check.
func staticStrings(file *ast.File) []string {
	var out []string
	seen := map[string]bool{}
	initializers := map[*ast.ValueSpec][]ast.Expr{}
	ast.Inspect(file, func(node ast.Node) bool {
		if group, ok := node.(*ast.GenDecl); ok && group.Tok == token.CONST {
			var previous []ast.Expr
			for _, declaration := range group.Specs {
				spec := declaration.(*ast.ValueSpec)
				if len(spec.Values) > 0 {
					previous = spec.Values
				}
				// A const declaration without an expression repeats the previous
				// initializer list, including references to string constants.
				initializers[spec] = previous
			}
		}
		return true
	})
	var evaluate func(ast.Expr, map[ast.Expr]bool) (string, bool)
	evaluate = func(expr ast.Expr, visiting map[ast.Expr]bool) (string, bool) {
		if visiting[expr] {
			return "", false
		}
		visiting[expr] = true
		defer delete(visiting, expr)
		switch e := expr.(type) {
		case *ast.BasicLit:
			if e.Kind == token.STRING {
				value, err := strconv.Unquote(e.Value)
				return value, err == nil
			}
		case *ast.ParenExpr:
			return evaluate(e.X, visiting)
		case *ast.BinaryExpr:
			if e.Op == token.ADD {
				left, a := evaluate(e.X, visiting)
				right, b := evaluate(e.Y, visiting)
				return left + right, a && b
			}
		case *ast.Ident:
			if e.Obj != nil && e.Obj.Kind == ast.Con {
				if spec, ok := e.Obj.Decl.(*ast.ValueSpec); ok && len(spec.Names) == len(initializers[spec]) {
					for i, name := range spec.Names {
						if name.Name == e.Name {
							return evaluate(initializers[spec][i], visiting)
						}
					}
				}
			}
		}
		return "", false
	}
	ast.Inspect(file, func(node ast.Node) bool {
		if expr, ok := node.(ast.Expr); ok {
			if value, known := evaluate(expr, map[ast.Expr]bool{}); known && !seen[value] {
				seen[value] = true
				out = append(out, value)
			}
		}
		return true
	})
	return out
}

type sqlRelation struct {
	table string
	write bool
}

// sqlRelations reads relation positions, not every occurrence of a table name.
// Quoted/schema-qualified names, comments and whitespace do not hide a source;
// strings and comments that merely mention a table are not treated as access.
func sqlRelations(query string) []sqlRelation {
	tokens := sqlTokens(query)
	var out []sqlRelation
	depth := 0
	fromLists := map[int]bool{}
	appendRelation := func(index int, write bool) {
		// PostgreSQL permits parenthesized joined tables as well as ONLY
		// (relation). The first relation still belongs to its source owner.
		for index < len(tokens) && (tokens[index] == "(" || tokens[index] == "only" || tokens[index] == "lateral" || tokens[index] == "table") {
			index++
		}
		if index >= len(tokens) {
			return
		}
		name := strings.TrimPrefix(tokens[index], "\"")
		if len(name) == 0 || (!strings.HasPrefix(tokens[index], "\"") && !sqlIdentifier(name[0])) {
			return
		}
		for index+2 < len(tokens) && tokens[index+1] == "." {
			part := strings.TrimPrefix(tokens[index+2], "\"")
			if len(part) == 0 || (!strings.HasPrefix(tokens[index+2], "\"") && !sqlIdentifier(part[0])) {
				break
			}
			index += 2
			name = part
		}
		out = append(out, sqlRelation{table: name, write: write})
	}
	for i, word := range tokens {
		switch word {
		case "(":
			depth++
		case ")":
			delete(fromLists, depth)
			depth--
		case "from":
			write := i > 0 && tokens[i-1] == "delete"
			appendRelation(i+1, write)
			fromLists[depth] = write
		case "join":
			appendRelation(i+1, false)
		case "using":
			// DELETE/MERGE write only their target; USING sources are reads.
			// JOIN ... USING (columns) does not introduce a relation list.
			wasWriteList := fromLists[depth]
			fromLists[depth] = false
			if i+1 < len(tokens) && (wasWriteList || tokens[i+1] != "(") {
				appendRelation(i+1, false)
			}
		case "table":
			// TABLE relation is PostgreSQL's SELECT * FROM relation shorthand.
			// Restrict it to query positions rather than diagnostic prose.
			if i == 0 || strings.Contains(" ( ; ) union intersect except all distinct ", " "+tokens[i-1]+" ") {
				appendRelation(i+1, false)
			}
		case "into":
			if i > 0 && (tokens[i-1] == "insert" || tokens[i-1] == "merge") {
				appendRelation(i+1, true)
			}
		case "update":
			appendRelation(i+1, true)
		case "truncate":
			appendRelation(i+1, true)
			fromLists[depth] = true
		case "copy":
			// COPY relation [(columns)] FROM writes; COPY TO only reads.
			// Parenthesized COPY queries expose their sources through FROM/JOIN.
			if i+1 >= len(tokens) || tokens[i+1] == "(" {
				continue
			}
			columns := 0
			for j := i + 1; j < len(tokens) && tokens[j] != ";"; j++ {
				if tokens[j] == "(" {
					columns++
				} else if tokens[j] == ")" {
					columns--
				} else if columns == 0 && (tokens[j] == "from" || tokens[j] == "to") {
					appendRelation(i+1, tokens[j] == "from")
					break
				}
			}
		case ",":
			if write, exists := fromLists[depth]; exists {
				appendRelation(i+1, write)
			}
		case "where", "group", "order", "having", "limit", "offset", "returning", "union", "except", "intersect", "set", ";":
			delete(fromLists, depth)
		}
	}
	return out
}

func sqlIdentifier(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func sqlEscapeString(query string, quote int) bool {
	return quote > 0 && query[quote] == '\'' && (query[quote-1] == 'E' || query[quote-1] == 'e') &&
		(quote < 2 || !(sqlIdentifier(query[quote-2]) || query[quote-2] >= '0' && query[quote-2] <= '9' || query[quote-2] == '$'))
}

func sqlTokens(query string) []string {
	var tokens []string
	for i := 0; i < len(query); {
		switch {
		case strings.HasPrefix(query[i:], "--"):
			for i < len(query) && query[i] != '\n' {
				i++
			}
		case strings.HasPrefix(query[i:], "/*"):
			i += 2
			level := 1
			for i < len(query) && level > 0 {
				switch {
				case strings.HasPrefix(query[i:], "/*"):
					level++
					i += 2
				case strings.HasPrefix(query[i:], "*/"):
					level--
					i += 2
				default:
					i++
				}
			}
		case query[i] == '\'' || query[i] == '"':
			quote := query[i]
			escaped := sqlEscapeString(query, i)
			i++
			var value strings.Builder
			for i < len(query) {
				if escaped && query[i] == '\\' {
					i = min(i+2, len(query))
					continue
				}
				if query[i] == quote {
					i++
					if i >= len(query) || query[i] != quote {
						break
					}
				}
				value.WriteByte(query[i])
				i++
			}
			if quote == '"' {
				// Preserve that this is an identifier; a column named "from"
				// must not be mistaken for a relation-introducing keyword.
				tokens = append(tokens, "\""+value.String())
			}
		case sqlIdentifier(query[i]):
			start := i
			for i < len(query) && (sqlIdentifier(query[i]) || query[i] >= '0' && query[i] <= '9' || query[i] == '$') {
				i++
			}
			tokens = append(tokens, strings.ToLower(query[start:i]))
		case strings.ContainsRune(".(),;", rune(query[i])):
			tokens = append(tokens, query[i:i+1])
			i++
		default:
			i++
		}
	}
	return tokens
}

func checkNoGinDependencies(repo string) bool {
	failed := false
	checkRoot := func(root string) {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || strings.Contains(filepath.ToSlash(path), "/backend/internal/httpapi/") || strings.Contains(filepath.ToSlash(path), "/backend/internal/apiserver/") || strings.Contains(filepath.ToSlash(path), "/backend/internal/platformruntime/") || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			for _, spec := range file.Imports {
				dependency, err := strconv.Unquote(spec.Path.Value)
				if err == nil && dependency == "github.com/gin-gonic/gin" {
					fmt.Fprintf(os.Stderr, "%s: Gin is forbidden outside HTTP adapters\n", path)
					failed = true
				}
			}
			return nil
		})
	}
	checkRoot(filepath.Join(repo, "backend", "internal"))
	checkRoot(filepath.Join(repo, "backend", "cmd", "worker"))
	return failed
}

// Project configuration and user-file requests only depend on these public contracts.
func projectStorageHTTPDependency(area, target string) bool {
	return area == "admin" && target == "platformconfig" || area == "user" && (target == "filevault/usecase" || target == "filevault/port")
}

// HTTP handlers may call domain services, never own SQL or assemble another API.
func checkHTTPBoundaries(repo string) bool {
	root := filepath.Join(repo, "backend", "internal", "httpapi")
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return false
	}
	allowed := map[string]map[string]bool{
		"root":       {"apiserver": true},
		"user":       {"application": true, "billing": true, "creation": true, "assets": true, "catalog": true, "identity": true, "identity/usecase": true, "workspace": true, "kernel": true, "httpapi/protocol": true, "httpapi/auth": true, "httpapi/middleware": true},
		"admin":      {"admin/usecase": true, "assets": true, "assets/permissions": true, "catalog": true, "identity": true, "platformconfig": true, "monitoring": true, "ops": true, "billing": true, "payment": true, "payment/permissions": true, "httpapi/protocol": true, "httpapi/auth": true, "httpapi/middleware": true},
		"auth":       {"identity": true, "httpapi/protocol": true},
		"callbacks":  {"kernel": true, "httpapi/protocol": true},
		"protocol":   {"identity": true, "catalog": true},
		"middleware": {"identity": true, "httpapi/protocol": true, "telemetry": true},
	}
	failed := false
	report := func(path, message string) {
		fmt.Fprintf(os.Stderr, "%s: forbidden HTTP boundary %s\n", path, message)
		failed = true
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		area := "root"
		if len(parts) > 1 {
			area = parts[0]
		}
		dependencies, known := allowed[area]
		if !known {
			report(path, "unknown adapter package "+area)
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		for _, spec := range f.Imports {
			dependency, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			if dependency == "database/sql" || strings.Contains(dependency, "pgx") {
				report(path, "database import "+dependency)
			}
			const prefix = "saasforge.local/backend/internal/"
			if strings.HasPrefix(dependency, prefix) {
				target := strings.TrimPrefix(dependency, prefix)
				if !dependencies[target] && !projectStorageHTTPDependency(area, target) {
					report(path, "dependency "+target)
				}
			}
		}
		protocolFunctions := map[string]bool{"CurrentSession": true, "Decode": true, "DecodeLimited": true, "IdentityError": true, "IdentitySite": true, "PublicError": true, "SetErrorCode": true, "CatalogError": true}
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok {
				if area == "root" && fn.Name.Name != "NewUserRouter" && fn.Name.Name != "NewAdminRouter" {
					report(path, "root handler "+fn.Name.Name)
				}
				if area == "protocol" && !protocolFunctions[fn.Name.Name] {
					report(path, "non-protocol helper "+fn.Name.Name)
				}
			}
		}
		sqlPattern := regexp.MustCompile(`(?i)\b(?:select.+from|insert\s+into|update.+set|delete\s+from)\b`)
		ast.Inspect(f, func(node ast.Node) bool {
			if lit, ok := node.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				value, err := strconv.Unquote(lit.Value)
				if err == nil && sqlPattern.MatchString(value) {
					report(path, "SQL in adapter")
				}
			}
			if call, ok := node.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
					if sel.Sel.Name == "ExecContext" || sel.Sel.Name == "QueryContext" || sel.Sel.Name == "QueryRowContext" {
						report(path, "database call in adapter")
					}
					if area == "callbacks" && (sel.Sel.Name == "IdentitySite" || sel.Sel.Name == "CurrentSession") {
						report(path, "browser authentication in callback")
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		report(root, err.Error())
	}
	return failed
}
