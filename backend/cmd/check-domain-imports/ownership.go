package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Module classes make every Go source subtree an explicit boundary. Empty
// directories left by a checkout are not modules. Domain dependency directions
// remain in main.go; the other classes still obey global table ownership.
var moduleClasses = map[string]string{
	"accesspolicy": "composition", "apiserver": "composition", "application": "composition",
	"httpapi": "transport", "identityruntime": "composition", "bootstrap": "composition",
	"database": "infrastructure", "kernel": "infrastructure", "telemetry": "infrastructure",
	"testutil": "test-support",
	"ai":       "domain", "assets": "domain", "billing": "domain", "catalog": "domain",
	"creation": "domain", "filevault": "domain", "identity": "domain", "media": "domain",
	"monitoring": "domain", "ops": "domain", "payment": "domain", "platformconfig": "domain",
	"workflow": "domain", "workspace": "domain",
	"admin": "domain", "content": "domain", "credits": "domain", "notification": "domain", "subscription": "domain",
	"dbgen": "infrastructure", "i18n": "infrastructure", "queue": "infrastructure",
	"platformruntime": "composition",
}

type relationOwner struct {
	owner    string
	kind     string
	readOnly bool
}

// Explicit names are deliberate: adding a migration must add an owner, rather
// than silently granting writes based on a prefix. This executable inventory
// follows ADR-14; it does not redefine the domain responsibilities.
var tableOwners = registeredTableOwners()

func registeredTableOwners() map[string]relationOwner {
	out := map[string]relationOwner{}
	// SaaSForge canonical schema. Every relation has one owning module so a
	// migration or store cannot silently claim another module's table.
	canonical := map[string]string{
		"users": "identity", "sessions": "identity", "auth_tokens": "identity", "oauth_identities": "identity", "identity_audit": "identity", "admin_users": "identity", "admin_sessions": "identity",
		"registration_receipts": "identity", "admin_auth_budgets": "identity", "admin_auth_challenges": "identity", "admin_auth_mail": "identity",
		"workspaces": "workspace", "workspace_members": "workspace", "workspace_invitations": "workspace", "workspace_creation_receipts": "workspace", "workspace_invitation_accept_receipts": "workspace",
		"plans": "subscription", "subscriptions": "subscription",
		"payment_orders": "payment", "payment_webhook_events": "payment",
		"credit_accounts": "credits", "credit_ledger": "credits", "credit_reservations": "credits",
		"ai_providers": "ai", "ai_capabilities": "ai", "ai_models": "ai", "ai_prices": "ai", "ai_routes": "ai", "ai_runs": "ai", "ai_attempts": "ai",
		"notification_outbox": "notification", "content_entries": "content", "storage_objects": "filevault", "project_file_uploads": "filevault", "storage_object_placements": "filevault", "audit_events": "admin", "admin_operations": "admin", "platform_config_versions": "platformconfig", "platform_config_current": "platformconfig", "platform_config_probes": "platformconfig", "platform_config_audit_events": "platformconfig", "legacy_conversion_snapshots": "admin", "legacy_conversion_runs": "admin", "legacy_conversion_issues": "admin", "legacy_identity_cutover_snapshots": "identity", "legacy_identity_cutover_runs": "identity", "site_design_configs": "content", "site_design_audit_events": "content",
		"project_storage_cutover": "platformconfig", "project_storage_operations": "platformconfig",
		"river_migration": "queue", "river_job": "queue", "river_leader": "queue", "river_queue": "queue", "river_job_tag": "queue", "river_notification": "queue",
	}
	for name, owner := range canonical {
		out[name] = relationOwner{owner: owner, kind: "table"}
	}
	groups := map[string]string{
		"ai": `
 ai_attempt_evidence
 ai_attempt_external_ids
 ai_attempts
 ai_evidence_captures
 ai_evidence_objects
 ai_execution_accounts
 ai_execution_budget_amendments
 ai_execution_budgets
 ai_execution_control_accounts
 ai_execution_control_consumptions
 ai_execution_control_entries
 ai_execution_control_events
 ai_execution_control_outbox
 ai_execution_control_policies
 ai_execution_reservations
 ai_native_usage
 ai_repair_execution_authorities
 ai_repair_execution_consumptions
 ai_revalidation_artifacts
 ai_revalidation_reviews
 ai_submission_observations
`,
		"assets": `
 asset_character_versions
 asset_characters
 asset_folders
 asset_license_derivations
 asset_licenses
 asset_organizations
 asset_profile_files
 asset_profile_versions
 asset_profile_write_receipts
 asset_profiles
 asset_project_selections
 asset_project_snapshots
 asset_purpose_selections
 asset_tags
 asset_work_materials
 project_license_checks
 project_license_confirmations
 project_license_requirements
 project_system_asset_refs
 system_asset_versions
 system_assets
`,
		"billing": `
 billing_consumption_returns
 billing_control_frontier_closures
 billing_cost_actions
 billing_cost_adjustments
 billing_cost_allocation_actions
 billing_cost_allocation_heads
 billing_cost_allocation_shares
 billing_cost_allocations
 billing_cost_events
 billing_cost_external_ids
 billing_cost_heads
 billing_cost_revisions
 billing_cost_unit_links
 billing_credit_allocations
 billing_credit_grant_lots
 billing_delivery_closures
 billing_delivery_protections
 billing_delivery_resource_bindings
 billing_dispatch_outbox
 billing_ledger
 billing_ledger_allocations
 billing_marketing_budgets
 billing_marketing_preview_regenerations
 billing_marketing_grants
 billing_member_fee_limit_heads
 billing_member_fee_limit_versions
 billing_member_fee_confirmations
 billing_member_fee_periods
 billing_outbox
 billing_pending_delivery_allocations
 billing_pending_delivery_units
 billing_platform_repair_stages
 billing_protected_deliveries
 billing_quotes
 billing_reservations
 billing_settlement_action_identities
 billing_settlement_actions
 billing_task_wait_releases
 billing_task_wait_release_progress
 billing_settlement_grant_postings
 billing_transaction_groups
 billing_units
 billing_wallets
 credits_ledger
 credits_wallets
`,
		"catalog": `
 user_explore_actions
 user_skill_favorites
 user_template_favorites
 platform_capabilities
 platform_capability_tier_versions
 platform_capability_tiers
 platform_capability_versions
 platform_catalog_publications
 platform_catalog_verifications
 platform_model_tier_assignment_versions
 platform_model_tier_assignments
 platform_package_price_versions
 platform_route_versions
 platform_routes
 platform_skill_version_capabilities
 platform_skill_versions
 platform_skills
 platform_template_versions
 platform_templates
 platform_tier_price_versions
 platform_tier_prices
 platform_tier_release_models
 platform_tier_releases
`,
		"creation": `
 asset_project_create_receipts
 creation_confirmation_actions
 creation_confirmations
 creation_generated_document_origins
 creation_repair_frame_materializations
 creation_request_bodies
 creation_requests
 creation_stage_consumptions
 creation_stage_outputs
 creation_stage_publications
 creation_stages
 creation_storyboard_documents
 creation_storyboard_versions
 creation_task_control_receipts
 creation_task_events
 creation_task_execution_scopes
 creation_task_final_outputs
 creation_task_outcome_events
 creation_task_outcome_inbox
 creation_task_outcome_outbox
 creation_task_waits
 creation_task_wait_reminders
 creation_task_repair_origins
 creation_variant_actions
 creation_variant_members
 creation_variant_sets
 creation_video_tasks
 creative_draft_bodies
 creative_drafts
 creative_storyboard_revisions
 creative_storyboards
 projects
`,
		"database": `
 schema_migrations
`,
		"filevault": `
 file_replicas
 file_versions
 files
 system_asset_files
 upload_sessions
`,
		"identity": `
 admin_challenges
 admin_sessions
 admin_users
 identity_audit
 identity_login_limits
 identity_mail_outbox
 user_avatar_versions
 auth_tokens
 sessions
 users
 onboarding_eligibility_events
 registration_invitations
`,
		"media": `
 media_composition_bindings
 work_version_assessment_events
 work_version_assessment_outbox
 work_version_axis_heads
 work_version_inspection_assessments
 work_version_inspections
 work_version_outputs
 work_versions
 works
`,
		"monitoring": `
 monitoring_task_report_exports
 monitoring_task_reports
`,
		"ops": `
 ops_credit_receipts
 ops_credit_requests
 ops_notification_reads
 ops_notification_receipts
 ops_notification_sweeps
 ops_platform_repair_receipts
 ops_platform_repair_requests
 ops_work_appeal_repair_authorizations
 ops_work_appeal_repair_receipts
 ops_work_quality_appeals
 ops_tickets
 ops_ticket_attributions
 ops_task_input_actions
`,
		"payment": `
 payment_orders
 payment_attempts
`,
		"platformconfig": `
 platform_operation_parameter_versions
`,
		"workflow": `
 workflow_dag_checkpoints
 workflow_dag_cycle_nodes
 workflow_dag_cycles
 workflow_dag_dependency_closures
 workflow_dag_edges
 workflow_dag_inbox
 workflow_dag_nodes
 workflow_dag_outbox
 workflow_dag_recoveries
 workflow_dags
 workflow_job_deferrals
 workflow_job_timing_events
 workflow_job_results
 workflow_jobs
 workflow_outbox
 workflow_platform_repair_commands
 workflow_runs
 workflow_storyboard_actions
 workflow_storyboard_releases
 workflow_sample_continuation_actions
 workflow_task_wait_recovery_commands
 workflow_sample_continuations
 workflow_submission_receipts
 workflow_submissions
`,
		"workspace": `
 workspace_create_requests
 workspace_invite_requests
 workspace_membership_versions
 workspace_memberships
 workspaces
`,
	}
	for owner, names := range groups {
		for _, name := range strings.Fields(names) {
			out[name] = relationOwner{owner: owner, kind: "table"}
		}
	}
	// ADR-14 / 2.19 retained these prototypes only as historical migration
	// evidence. Even the current billing owner cannot resume business writes.
	for _, name := range []string{"credits_wallets", "credits_ledger", "billing_quotes", "billing_outbox", "billing_protected_deliveries"} {
		r := out[name]
		r.readOnly = true
		out[name] = r
	}
	// 0114 retains this name for historical migrations only. The precise
	// adjustment source now belongs to billing_cost_revisions itself.
	retiredCostAdjustment := out["billing_cost_adjustments"]
	retiredCostAdjustment.readOnly = true
	out["billing_cost_adjustments"] = retiredCostAdjustment
	// Package pricing remains catalog-owned until task 11.1 performs the
	// authorized migration. Project creation receipts and platform file bytes
	// already belong to creation and filevault despite their historical names.
	views := map[string]string{
		"ai_execution_control_status":        "ai",
		"billing_operational_credit_facts":   "billing",
		"billing_operational_grant_facts":    "billing",
		"billing_task_wait_release_sources":  "billing",
		"billing_notification_source_facts":  "billing",
		"creation_cost_task_facts":           "creation",
		"creation_notification_source_facts": "creation",
		"creation_ticket_failure_sources":    "creation",
		"creation_ticket_task_sources":       "creation",
		"filevault_files":                    "filevault",
		"filevault_platform_files":           "filevault",
		"filevault_replicas":                 "filevault",
		"filevault_uploads":                  "filevault",
		"filevault_versions":                 "filevault",
		"identity_workspace_accounts":        "identity",
		"identity_workspace_admins":          "identity",
		"ai_task_submission_sources":         "ai",
		"media_task_assessment_sources":      "media",
		"ops_credit_posting_facts":           "ops",
		"ops_nonpurchase_grant_facts":        "ops",
		"ops_task_attribution_sources":       "ops",
		"workflow_ai_control_job_sources":    "workflow",
		"workflow_ai_control_run_sources":    "workflow",
		"workflow_cost_target_facts":         "workflow",
		"workflow_task_job_sources":          "workflow",
		"workflow_task_result_times":         "workflow",
		"workflow_task_run_sources":          "workflow",
		"workflow_task_storyboard_sources":   "workflow",
		"workflow_task_wait_recovery_inputs": "workflow",
		"workspace_invitations":              "workspace",
		"workspace_membership_directory":     "workspace",
		"workspace_public_spaces":            "workspace",
	}
	for name, owner := range views {
		if _, canonical := out[name]; canonical {
			continue
		}
		out[name] = relationOwner{owner: owner, kind: "view", readOnly: name != "workspace_invitations"}
	}
	// workspace_invitations is the ADR-14 / 2.5 write-through view constrained by
	// invitation_kind and WITH CHECK OPTION; registration_invitations stays identity-owned.
	return out
}

func checkModuleAndTableOwnership(repo string, domains map[string]map[string]bool) bool {
	root := filepath.Join(repo, "backend", "internal")
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return false
	}
	failed := false
	report := func(path, message string) {
		fmt.Fprintf(os.Stderr, "%s: forbidden %s\n", path, message)
		failed = true
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			report(path, "symlink cannot bypass module registration")
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) < 2 {
			report(path, "Go source requires a registered module")
			return nil
		}
		module := parts[0]
		class, registered := moduleClasses[module]
		if !registered {
			report(path, "unregistered module "+module)
			return nil
		}
		if class == "domain" && domains[module] == nil {
			report(path, "registered domain lacks dependency rules "+module)
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		readmodel := len(parts) > 2 && parts[1] == "readmodel"
		reported := map[string]bool{}
		for _, query := range staticStrings(file) {
			for _, access := range sqlRelations(query) {
				owner, known := tableOwners[access.table]
				if !known || !access.write || reported[access.table] {
					continue
				}
				if module != "dbgen" && (owner.owner != module || owner.readOnly || readmodel) {
					report(path, "table write "+access.table+" (owner "+owner.owner+")")
					reported[access.table] = true
				}
			}
		}
		return nil
	})
	if err != nil {
		report(root, err.Error())
	}
	return failed
}

// checkMigrationOwnership follows only explicit top-level relation DDL in the
// ordered immutable migrations. Function bodies, comments and SQL strings are
// not new schema definitions; dynamic DDL requires separate review.
func checkMigrationOwnership(repo string) bool {
	paths, err := filepath.Glob(filepath.Join(repo, "backend", "migrations-saasforge", "*.sql"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return true
	}
	sort.Strings(paths)
	type declaration struct{ kind, path string }
	live := map[string]declaration{}
	failed := false
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true
		}
		tokens := sqlTokens(withoutDollarBodies(string(raw)))
		for i := 0; i < len(tokens); i++ {
			operation := tokens[i]
			if operation != "create" && operation != "drop" && operation != "alter" {
				continue
			}
			// Relation DDL must start a statement; e.g. trigger AFTER UPDATE is
			// not a table change, and CREATE inside a function is not inspected.
			if i > 0 && tokens[i-1] != ";" {
				continue
			}
			j := i + 1
			if operation == "create" && j+1 < len(tokens) && tokens[j] == "or" && tokens[j+1] == "replace" {
				j += 2
			}
			for j < len(tokens) && (tokens[j] == "unlogged" || tokens[j] == "temporary" || tokens[j] == "temp" || tokens[j] == "materialized" || tokens[j] == "global" || tokens[j] == "local") {
				j++
			}
			if j >= len(tokens) || (tokens[j] != "table" && tokens[j] != "view") {
				continue
			}
			kind := tokens[j]
			j++
			conditional := operation == "create" && j+2 < len(tokens) && tokens[j] == "if" && tokens[j+1] == "not" && tokens[j+2] == "exists"
			for j < len(tokens) && (tokens[j] == "if" || tokens[j] == "not" || tokens[j] == "exists" || tokens[j] == "only") {
				j++
			}
			name, next := migrationRelationName(tokens, j)
			if name == "" {
				fmt.Fprintf(os.Stderr, "%s: forbidden unrecognized migration relation after %s %s\n", path, operation, kind)
				failed = true
				continue
			}
			switch operation {
			case "create":
				if _, exists := live[name]; conditional && exists {
					continue
				}
				live[name] = declaration{kind: kind, path: path}
			case "drop":
				delete(live, name)
				for next < len(tokens) && tokens[next] == "," {
					name, next = migrationRelationName(tokens, next+1)
					if name == "" {
						break
					}
					delete(live, name)
				}
			case "alter":
				existing, exists := live[name]
				if !exists {
					continue
				}
				if next+2 < len(tokens) && tokens[next] == "rename" && tokens[next+1] == "to" {
					renamed, _ := migrationRelationName(tokens, next+2)
					if renamed != "" {
						if dot := strings.IndexByte(name, '.'); dot >= 0 && !strings.Contains(renamed, ".") {
							renamed = name[:dot+1] + renamed
						}
						delete(live, name)
						live[renamed] = declaration{kind: existing.kind, path: path}
					}
				} else if next+2 < len(tokens) && tokens[next] == "set" && tokens[next+1] == "schema" {
					schema := strings.TrimPrefix(tokens[next+2], "\"")
					base := name[strings.LastIndexByte(name, '.')+1:]
					if schema != "public" {
						base = schema + "." + base
					}
					delete(live, name)
					live[base] = declaration{kind: existing.kind, path: path}
				}
			}
		}
	}
	names := make([]string, 0, len(live))
	for name := range live {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		decl := live[name]
		owner, registered := tableOwners[name]
		if !registered {
			fmt.Fprintf(os.Stderr, "%s: forbidden unregistered migration relation %s\n", decl.path, name)
			failed = true
		} else if owner.kind != decl.kind {
			fmt.Fprintf(os.Stderr, "%s: forbidden migration relation kind %s: registered %s, declared %s\n", decl.path, name, owner.kind, decl.kind)
			failed = true
		}
	}
	return failed
}

func migrationRelationName(tokens []string, index int) (string, int) {
	if index >= len(tokens) {
		return "", index
	}
	name := strings.TrimPrefix(tokens[index], "\"")
	if name == "" || (!strings.HasPrefix(tokens[index], "\"") && !sqlIdentifier(name[0])) {
		return "", index
	}
	index++
	if index+1 < len(tokens) && tokens[index] == "." {
		part := strings.TrimPrefix(tokens[index+1], "\"")
		if name == "public" {
			name = part
		} else {
			name += "." + part
		}
		index += 2
	}
	return name, index
}

func withoutDollarBodies(sql string) string {
	var out strings.Builder
	for i := 0; i < len(sql); {
		// A dollar marker inside a comment or quoted token must not swallow
		// subsequent top-level DDL. Preserve these tokens for sqlTokens.
		start := i
		if strings.HasPrefix(sql[i:], "--") {
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
			out.WriteString(sql[start:i])
			continue
		}
		if strings.HasPrefix(sql[i:], "/*") {
			i += 2
			depth := 1
			for i < len(sql) && depth > 0 {
				switch {
				case strings.HasPrefix(sql[i:], "/*"):
					depth++
					i += 2
				case strings.HasPrefix(sql[i:], "*/"):
					depth--
					i += 2
				default:
					i++
				}
			}
			out.WriteString(sql[start:i])
			continue
		}
		if sql[i] == '\'' || sql[i] == '"' {
			quote := sql[i]
			escaped := sqlEscapeString(sql, i)
			i++
			for i < len(sql) {
				if escaped && sql[i] == '\\' {
					i = min(i+2, len(sql))
					continue
				}
				if sql[i] == quote {
					i++
					if i >= len(sql) || sql[i] != quote {
						break
					}
				}
				i++
			}
			out.WriteString(sql[start:i])
			continue
		}
		if sql[i] != '$' {
			out.WriteByte(sql[i])
			i++
			continue
		}
		end := i + 1
		for end < len(sql) && (sqlIdentifier(sql[end]) || sql[end] >= '0' && sql[end] <= '9') {
			end++
		}
		if end >= len(sql) || sql[end] != '$' || (end > i+1 && !sqlIdentifier(sql[i+1])) {
			out.WriteByte(sql[i])
			i++
			continue
		}
		delimiter := sql[i : end+1]
		close := strings.Index(sql[end+1:], delimiter)
		if close < 0 {
			out.WriteString(sql[i:])
			break
		}
		out.WriteByte(' ')
		i = end + 1 + close + len(delimiter)
	}
	return out.String()
}
