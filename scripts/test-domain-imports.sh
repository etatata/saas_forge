#!/usr/bin/env bash
set -euo pipefail
repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
fixture_root=$(mktemp -d)
trap 'rm -rf "$fixture_root"' EXIT
mkdir -p "$fixture_root/scripts" "$fixture_root/backend/internal/"{application,kernel,ai,workspace,platformconfig,identity,assets,filevault,creation,catalog,billing,workflow,media,payment,ops,monitoring} "$fixture_root/backend/cmd/worker"
cp "$repo_root/scripts/check-domain-imports.sh" "$fixture_root/scripts/check-domain-imports.sh"
mkdir -p "$fixture_root/backend/cmd/check-domain-imports"
cp "$repo_root/backend/cmd/check-domain-imports/main.go" "$repo_root/backend/cmd/check-domain-imports/ownership.go" "$fixture_root/backend/cmd/check-domain-imports/"
# Canonical admin authentication state is writable only by identity.
mkdir -p "$fixture_root/backend/internal/identity/infra" "$fixture_root/backend/internal/workspace/store"
for table in admin_auth_budgets admin_auth_challenges admin_auth_mail; do
  for owner in identity/infra workspace/store; do
    fixture="$fixture_root/backend/internal/$owner/admin_auth.go"
    printf 'package fixture\nconst write = "DELETE FROM %s"\n' "$table" > "$fixture"
    if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
      [[ "$owner" == identity/infra ]] || { echo "guard accepted $owner write to $table" >&2; exit 1; }
    else
      [[ "$owner" == workspace/store ]] || { echo "guard denied $owner write to $table" >&2; exit 1; }
    fi
    rm "$fixture"
  done
done
for pair in identity:billing identity:billing/private application:httpapi application:ai application:ai/store application:ai/readmodel billing:application workflow:application kernel:ai kernel:database kernel:platformconfig workspace:ai workspace:identity platformconfig:catalog filevault:assets filevault:identity assets:creation assets:workflow catalog:assets catalog:creation billing:workflow payment:workflow workflow:creation media:workflow ai:billing ai:ai/store monitoring:identity monitoring:ai/store; do
  subject=${pair%%:*}
  dependency=${pair##*:}
  printf 'package %s\nimport "saasforge.local/backend/internal/%s"\n' "$subject" "$dependency" > "$fixture_root/backend/internal/$subject/fixture.go"
  if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
    echo "guard accepted forbidden dependency $pair" >&2
    exit 1
  fi
  rm "$fixture_root/backend/internal/$subject/fixture.go"
done
printf 'package kernel\nimport "database/sql"\n' > "$fixture_root/backend/internal/kernel/fixture.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
  echo 'guard accepted kernel database/sql access' >&2
  exit 1
fi
rm "$fixture_root/backend/internal/kernel/fixture.go"
for import_statement in 'import `saasforge.local/backend/internal/ai`' 'import /* comment */ "saasforge.local/backend/internal/ai"'; do
  printf 'package kernel\n%s\n' "$import_statement" > "$fixture_root/backend/internal/kernel/fixture.go"
  if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
    echo 'guard accepted raw-string or commented import' >&2
    exit 1
  fi
  rm "$fixture_root/backend/internal/kernel/fixture.go"
done
printf 'package workspace\nimport "saasforge.local/backend/internal/kernel"\n' > "$fixture_root/backend/internal/workspace/fixture.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
echo 'import guard rejects forbidden dependencies and accepts workspace/kernel'

# Metering is the sole narrow billing policy exposed to catalog. Persistence
# adapters and permission-package names do not broaden that capability.
for pair in assets:billing assets:storage catalog:billing catalog:billing/store catalog:billing/readmodel catalog:billing/permissions catalog:billing/metering/private; do
 subject=${pair%%:*}; dependency=${pair#*:}
 mkdir -p "$fixture_root/backend/internal/$subject/store"
 printf 'package store\nimport "saasforge.local/backend/internal/%s"\n' "$dependency" > "$fixture_root/backend/internal/$subject/store/metering.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "guard accepted broadened metering dependency $pair" >&2; exit 1
 fi
 rm "$fixture_root/backend/internal/$subject/store/metering.go"
done
printf 'package catalog\nimport "saasforge.local/backend/internal/billing/metering"\n' > "$fixture_root/backend/internal/catalog/metering.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
rm "$fixture_root/backend/internal/catalog/metering.go"
mkdir -p "$fixture_root/backend/internal/billing/metering"
for dependency in database/sql net/http os os/exec saasforge.local/backend/internal/billing; do
 printf 'package metering\nimport "%s"\n' "$dependency" > "$fixture_root/backend/internal/billing/metering/quantity.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "pure metering accepted dependency $dependency" >&2; exit 1
 fi
done
printf 'package metering\nimport "math/big"\n' > "$fixture_root/backend/internal/billing/metering/quantity.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
rm "$fixture_root/backend/internal/billing/metering/quantity.go"
printf 'package application\nimport "math/big"\n' > "$fixture_root/backend/internal/application/metering.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
 echo 'application reintroduced independent financial arithmetic' >&2; exit 1
fi
rm "$fixture_root/backend/internal/application/metering.go"
echo 'metering policy remains pure and narrowly exposed; obsolete asset dependencies are rejected'

mkdir -p "$fixture_root/backend/internal/apiserver"
printf 'package apiserver\nimport "saasforge.local/backend/internal/billing/store"\n' > "$fixture_root/backend/internal/apiserver/dependencies.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
for source in 'import "saasforge.local/backend/internal/billing/store"' 'import money "saasforge.local/backend/internal/billing"; var factory = money.New' 'func route(s Service) { s.WithConfig(config) }' 'func route() { BuildUserDependencies(input) }'; do
 printf 'package apiserver\n%s\n' "$source" > "$fixture_root/backend/internal/apiserver/router.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo 'router accepted implicit service construction' >&2; exit 1
 fi
done
rm "$fixture_root/backend/internal/apiserver/router.go" "$fixture_root/backend/internal/apiserver/dependencies.go"
echo 'dependency builders may construct services; route adapters may only consume them'

for pair in application:billing_units application:billing_settlement_grant_postings identity:workspaces identity:workspace_memberships workspace:users workspace:credits_wallets assets:file_versions assets:system_asset_files filevault:asset_licenses filevault:sessions filevault:system_assets assets:projects assets:creative_drafts assets:explore_actions creation:asset_project_snapshots catalog:projects monitoring:creation_video_tasks; do
 subject=${pair%%:*};table=${pair##*:}
 printf 'package %s\nconst query = "UPDATE %s SET id=id"\n' "$subject" "$table" > "$fixture_root/backend/internal/$subject/ownership.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
  echo "guard accepted cross-domain table write $pair" >&2;exit 1
 fi
 rm "$fixture_root/backend/internal/$subject/ownership.go"
done
echo 'table ownership guard rejects cross-domain writes'

mkdir -p "$fixture_root/backend/internal/workflow/store"
for table in workflow_sample_continuations workflow_sample_continuation_actions workflow_task_wait_recovery_commands; do
 printf 'package workflowstore\nconst query = "INSERT INTO %s DEFAULT VALUES"\n' "$table" > "$fixture_root/backend/internal/workflow/store/continuation.go"
 bash "$fixture_root/scripts/check-domain-imports.sh"
 mv "$fixture_root/backend/internal/workflow/store/continuation.go" "$fixture_root/backend/internal/application/continuation.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "guard accepted application writing workflow continuation table: $table" >&2;exit 1
 fi
 rm "$fixture_root/backend/internal/application/continuation.go"
done
echo 'workflow owns continuation receipts and action keys'
printf 'package workflowstore\nconst query = "SELECT expiry_event_id FROM workflow_task_wait_recovery_inputs"\n' > "$fixture_root/backend/internal/workflow/store/continuation.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
printf 'package workflowstore\nconst query = "DELETE FROM workflow_task_wait_recovery_inputs"\n' > "$fixture_root/backend/internal/workflow/store/continuation.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
 echo 'guard accepted a write to leased wait recovery input facts' >&2;exit 1
fi
rm "$fixture_root/backend/internal/workflow/store/continuation.go"

mkdir -p "$fixture_root/backend/internal/creation/store"
for table in creation_task_waits creation_task_wait_reminders; do
 printf 'package creationstore\nconst query = "INSERT INTO %s DEFAULT VALUES"\n' "$table" > "$fixture_root/backend/internal/creation/store/task_waits.go"
 bash "$fixture_root/scripts/check-domain-imports.sh"
 mv "$fixture_root/backend/internal/creation/store/task_waits.go" "$fixture_root/backend/internal/application/task_waits.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "guard accepted application writing $table" >&2;exit 1
 fi
 rm "$fixture_root/backend/internal/application/task_waits.go"
done
echo 'creation owns immutable task waits and reminder sources'

mkdir -p "$fixture_root/backend/internal/billing/store"
for table in billing_task_wait_releases billing_task_wait_release_progress; do
 printf 'package billingstore\nconst query = "INSERT INTO %s DEFAULT VALUES"\n' "$table" > "$fixture_root/backend/internal/billing/store/task_wait_releases.go"
 bash "$fixture_root/scripts/check-domain-imports.sh"
 mv "$fixture_root/backend/internal/billing/store/task_wait_releases.go" "$fixture_root/backend/internal/application/task_wait_releases.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "guard accepted application writing $table" >&2;exit 1
 fi
 rm "$fixture_root/backend/internal/application/task_wait_releases.go"
done
printf 'package billingstore\nconst query = "SELECT expiry_event_id FROM billing_task_wait_release_sources"\n' > "$fixture_root/backend/internal/billing/store/task_wait_releases.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
printf 'package billingstore\nconst query = "DELETE FROM billing_task_wait_release_sources"\n' > "$fixture_root/backend/internal/billing/store/task_wait_releases.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
 echo 'guard accepted writes to the task wait release source view' >&2;exit 1
fi
rm "$fixture_root/backend/internal/billing/store/task_wait_releases.go"
echo 'billing owns task wait release proof and progress; committed sources are read-only'

# Persistence adapters still obey source-table ownership. These three paths
# previously passed because they did not create a forbidden Go import.
for pair in assets:identity_audit:INSERT catalog:admin_users:SELECT catalog:system_assets:SELECT ai:workflow_runs:SELECT ai:workflow_jobs:SELECT; do
 subject=${pair%%:*}; rest=${pair#*:}; table=${rest%%:*}; operation=${rest##*:}
 mkdir -p "$fixture_root/backend/internal/$subject/store"
 if [[ "$operation" == INSERT ]]; then
  printf 'package store\nconst query = `INSERT INTO public."%s"(id) VALUES($1)`\n' "$table" > "$fixture_root/backend/internal/$subject/store/source.go"
 else
  printf 'package store\nconst query = `SELECT id FROM public."%s"`\n' "$table" > "$fixture_root/backend/internal/$subject/store/source.go"
 fi
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "guard accepted adapter bypassing source owner: $subject:$table" >&2; exit 1
 fi
 rm "$fixture_root/backend/internal/$subject/store/source.go"
done
echo 'source-table guard rejects asset audit writes, catalog source reads and AI workflow reads'

printf 'package store\nimport "saasforge.local/backend/internal/assets/readmodel"\n' > "$fixture_root/backend/internal/catalog/store/source.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
rm "$fixture_root/backend/internal/catalog/store/source.go"
printf 'package store\nconst query = `SELECT id FROM workflow_ai_control_run_sources`\n' > "$fixture_root/backend/internal/ai/store/source.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
rm "$fixture_root/backend/internal/ai/store/source.go"
echo 'registered catalog owner-read adapter and AI workflow source view remain allowed'

mkdir -p "$fixture_root/backend/internal/media/store"
for table in files file_versions file_replicas creation_video_tasks workflow_job_results billing_units; do
 printf 'package mediastore\nconst query = "UPDATE %s SET id=id"\n' "$table" > "$fixture_root/backend/internal/media/store/ownership.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
  echo "guard accepted media writing another domain table: $table" >&2;exit 1
 fi
 rm "$fixture_root/backend/internal/media/store/ownership.go"
done
printf 'package application\nimport "saasforge.local/backend/internal/media/store"\nimport "saasforge.local/backend/internal/filevault/store"\n' > "$fixture_root/backend/internal/application/media_assembly.go"
printf 'package mediastore\nconst query = "INSERT INTO work_versions(id) VALUES($1)"\n' > "$fixture_root/backend/internal/media/store/ownership.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
rm "$fixture_root/backend/internal/application/media_assembly.go" "$fixture_root/backend/internal/media/store/ownership.go"
echo 'media owns work tables; application composes media and filevault adapters without cross-domain writes'

mkdir -p "$fixture_root/backend/internal/identity/store"
printf 'package identitystore\nimport "saasforge.local/backend/internal/billing/readmodel"\n' > "$fixture_root/backend/internal/identity/store/billing_query.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
rm "$fixture_root/backend/internal/identity/store/billing_query.go"
for table in billing_wallets billing_ledger credits_wallets credits_ledger; do
 printf 'package identity\nconst query = "SELECT * FROM %s"\n' "$table" > "$fixture_root/backend/internal/identity/billing_query.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
  echo "guard accepted identity bypassing billing query interface: $table" >&2;exit 1
 fi
 rm "$fixture_root/backend/internal/identity/billing_query.go"
done
echo 'billing query guard accepts only the read port and rejects raw identity SQL'


printf 'package assets\nconst query = "SELECT revision FROM projects WHERE id=$1 FOR UPDATE"\n' > "$fixture_root/backend/internal/assets/ownership.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
  echo 'guard accepted assets bypassing project query interface' >&2
  exit 1
fi
rm "$fixture_root/backend/internal/assets/ownership.go"
echo 'project read guard requires the injected domain interface'

mkdir -p "$fixture_root/backend/internal/httpapi/"{user,admin,callbacks,protocol,auth}
for pair in user:httpapi/admin user:monitoring admin:httpapi/user callbacks:httpapi/auth protocol:assets root:catalog; do
  area=${pair%%:*};dependency=${pair##*:}
  directory="$fixture_root/backend/internal/httpapi/$area"
  if [[ "$area" == root ]]; then directory="$fixture_root/backend/internal/httpapi"; fi
  printf 'package fixture\nimport "saasforge.local/backend/internal/%s"\n' "$dependency" > "$directory/boundary.go"
  if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
    echo "guard accepted HTTP dependency $pair" >&2;exit 1
  fi
  rm "$directory/boundary.go"
done
printf 'package protocol\nconst query = "SELECT balance FROM credits_wallets"\n' > "$fixture_root/backend/internal/httpapi/protocol/boundary.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
  echo 'guard accepted SQL in protocol adapter' >&2;exit 1
fi
printf 'package protocol\nfunc QuoteCredits() int { return 10 }\n' > "$fixture_root/backend/internal/httpapi/protocol/boundary.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
  echo 'guard accepted business helper in protocol adapter' >&2;exit 1
fi
rm "$fixture_root/backend/internal/httpapi/protocol/boundary.go"
printf 'package callbacks\nimport "saasforge.local/backend/internal/httpapi/protocol"\nfunc register() { protocol.IdentitySite(nil, "user") }\n' > "$fixture_root/backend/internal/httpapi/callbacks/boundary.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
  echo 'guard accepted browser authentication in callback adapter' >&2;exit 1
fi
rm "$fixture_root/backend/internal/httpapi/callbacks/boundary.go"
printf 'package user\nimport "saasforge.local/backend/internal/httpapi/protocol"\n' > "$fixture_root/backend/internal/httpapi/user/boundary.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
echo 'HTTP guard rejects cross-service dependencies, SQL, business helpers and browser callback auth'

mkdir -p "$fixture_root/backend/internal/monitoring/readmodel"
printf 'package monitoringreadmodel\nimport "saasforge.local/backend/internal/identity"\n' > "$fixture_root/backend/internal/monitoring/readmodel/auth.go"
printf 'package monitoringreadmodel\nimport "saasforge.local/backend/internal/creation/readmodel"\nimport "saasforge.local/backend/internal/workspace/store"\nimport "saasforge.local/backend/internal/ai/readmodel"\n' > "$fixture_root/backend/internal/monitoring/readmodel/queries.go"
printf 'package admin\nimport "saasforge.local/backend/internal/monitoring"\n' > "$fixture_root/backend/internal/httpapi/admin/monitoring.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
for table in creation_video_tasks creation_requests workspaces ai_attempts ai_attempt_evidence; do
 printf 'package monitoringreadmodel\nconst query = "SELECT id FROM %s"\n' "$table" > "$fixture_root/backend/internal/monitoring/readmodel/source.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
  echo "guard accepted monitoring bypassing domain read interface: $table" >&2;exit 1
 fi
 rm "$fixture_root/backend/internal/monitoring/readmodel/source.go"
done
rm "$fixture_root/backend/internal/monitoring/readmodel/auth.go" "$fixture_root/backend/internal/monitoring/readmodel/queries.go" "$fixture_root/backend/internal/httpapi/admin/monitoring.go"
echo 'monitoring auth is confined to its adapter; only admin HTTP consumes task queries'

printf 'package identity\nimport "github.com/gin-gonic/gin"\nvar _ *gin.Context\n' > "$fixture_root/backend/internal/identity/gin_boundary.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
  echo 'guard accepted Gin dependency in domain package' >&2; exit 1
fi
rm "$fixture_root/backend/internal/identity/gin_boundary.go"
printf 'package main\nimport "github.com/gin-gonic/gin"\nvar _ *gin.Context\n' > "$fixture_root/backend/cmd/worker/gin_boundary.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" > /dev/null 2>&1; then
  echo 'guard accepted Gin dependency in worker package' >&2; exit 1
fi
rm "$fixture_root/backend/cmd/worker/gin_boundary.go"
echo 'guard rejects Gin in domains and worker'

# 领域不得直接导入 SQL 或反向引用具体适配器。
for dependency in database identity/store identity/infra workspace/store billing/readmodel; do
 printf 'package identity\nimport "saasforge.local/backend/internal/%s"\n' "$dependency" > "$fixture_root/backend/internal/identity/reverse_adapter.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "guard accepted domain concrete persistence dependency: $dependency" >&2; exit 1
 fi
 rm "$fixture_root/backend/internal/identity/reverse_adapter.go"
done
for domain in identity workspace catalog assets creation filevault billing platformconfig workflow ai media payment ops monitoring; do
 printf 'package %s\nimport db "database/sql"\ntype Public = db.Tx\n' "$domain" > "$fixture_root/backend/internal/$domain/sql_leak.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "guard accepted new domain SQL leak: $domain" >&2; exit 1
 fi
 rm "$fixture_root/backend/internal/$domain/sql_leak.go"
done
printf 'package identity\nimport "database/sql"\n' > "$fixture_root/backend/internal/identity/service.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
 echo 'guard accepted former identity legacy SQL exception' >&2; exit 1
fi
rm "$fixture_root/backend/internal/identity/service.go"
mkdir -p "$fixture_root/backend/internal/identity/infra"
printf 'package infra\nimport "database/sql"\ntype Transactions struct { DB *sql.DB }\n' > "$fixture_root/backend/internal/identity/infra/transactions.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
mkdir -p "$fixture_root/backend/internal/creation/business" "$fixture_root/backend/internal/creation/store"
printf 'package business\nimport db "database/sql"\ntype Port struct { Run func(*db.Tx) error }\n' > "$fixture_root/backend/internal/creation/business/sql_leak.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
 echo 'guard accepted SQL callback in business subpackage' >&2; exit 1
fi
rm "$fixture_root/backend/internal/creation/business/sql_leak.go"
printf 'package creationstore\nimport "database/sql"\ntype Adapter struct { Tx *sql.Tx }\n' > "$fixture_root/backend/internal/creation/store/adapter.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
echo 'SQL guard rejects new domain imports including aliases and callbacks; accepts store adapters'

# AI identity fixtures and the explicitly scoped capture transaction assembly.
printf 'package application\nimport "saasforge.local/backend/internal/ai"\nimport "saasforge.local/backend/internal/ai/store"\n' > "$fixture_root/backend/internal/application/attempts_test.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
rm "$fixture_root/backend/internal/application/attempts_test.go"
echo 'AI integration fixtures are allowed in application test files'

printf 'package application\nimport "saasforge.local/backend/internal/ai"\nimport "saasforge.local/backend/internal/ai/store"\n' > "$fixture_root/backend/internal/application/ai_capture.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
rm "$fixture_root/backend/internal/application/ai_capture.go"
for stage_file in m1_generation.go m1_generation_context.go m1_generation_media.go m1_generation_video.go m1_execution_control.go m1_control_consumption.go m1_task_control.go; do
 printf 'package application\nimport "saasforge.local/backend/internal/ai"\nimport "saasforge.local/backend/internal/ai/store"\n' > "$fixture_root/backend/internal/application/$stage_file"
 bash "$fixture_root/scripts/check-domain-imports.sh"
 rm "$fixture_root/backend/internal/application/$stage_file"
done
echo 'only explicit AI capture and M1 execution transaction assemblies may bind AI persistence'

# The shared profile parser may use AI configuration DTOs, never persistence.
printf 'package application\nimport "saasforge.local/backend/internal/ai"\n' > "$fixture_root/backend/internal/application/m1_execution_control_profile.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
printf 'package application\nimport "saasforge.local/backend/internal/ai/store"\n' > "$fixture_root/backend/internal/application/m1_execution_control_profile.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
 echo 'M1 control profile accepted persistence dependency' >&2;exit 1
fi
rm "$fixture_root/backend/internal/application/m1_execution_control_profile.go"

# Cost ingestion binds only the narrow AI read model in its explicit assembly.
printf 'package application\nimport "saasforge.local/backend/internal/ai/readmodel"\n' > "$fixture_root/backend/internal/application/cost_accounting.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
for dependency in ai ai/store; do
 printf 'package application\nimport "saasforge.local/backend/internal/%s"\n' "$dependency" > "$fixture_root/backend/internal/application/cost_accounting.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "cost assembly accepted mutable AI dependency: $dependency" >&2; exit 1
 fi
done
rm "$fixture_root/backend/internal/application/cost_accounting.go"
for domain in ai media monitoring catalog filevault assets creation workflow payment ops; do
 mkdir -p "$fixture_root/backend/internal/$domain/readmodel"
 for sql in 'SELECT document FROM billing_cost_events' 'INSERT INTO billing_cost_revisions VALUES(1)' 'UPDATE billing_cost_heads SET revision=9' 'DELETE FROM billing_cost_actions' 'SELECT document FROM billing_member_fee_limit_versions' 'UPDATE billing_member_fee_limit_heads SET revision=9'; do
  printf 'package readmodel\nconst query = `%s`\n' "$sql" > "$fixture_root/backend/internal/$domain/readmodel/cost_leak.go"
  if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
   echo "cost owner guard accepted $domain access: $sql" >&2; exit 1
  fi
 done
 rm "$fixture_root/backend/internal/$domain/readmodel/cost_leak.go"
done
mkdir -p "$fixture_root/backend/internal/billing/store"
printf 'package billingstore\nconst query = `SELECT document FROM billing_cost_events`\n' > "$fixture_root/backend/internal/billing/store/costs.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
echo 'cost assembly permits only AI reads; independent cost facts remain billing-owned'

mkdir -p "$fixture_root/backend/internal/ops/store"
for sql in 'UPDATE billing_wallets SET available=999' 'INSERT INTO billing_ledger VALUES(1)' 'DELETE FROM billing_credit_grant_lots' 'SELECT available FROM billing_wallets' 'UPDATE workflow_jobs SET status=1' 'DELETE FROM creation_video_tasks'; do
 printf 'package opsstore\nconst query = `%s`\n' "$sql" > "$fixture_root/backend/internal/ops/store/foreign_write.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "ops bypassed owner ports: $sql" >&2; exit 1
 fi
done
rm "$fixture_root/backend/internal/ops/store/foreign_write.go"
for domain in billing workflow media monitoring workspace identity; do
 mkdir -p "$fixture_root/backend/internal/$domain/store"
 printf 'package store\nconst query = `SELECT document FROM ops_credit_requests`\n' > "$fixture_root/backend/internal/$domain/store/ops_leak.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "raw operational credit audit leaked to $domain" >&2; exit 1
 fi
 rm "$fixture_root/backend/internal/$domain/store/ops_leak.go"
done
printf 'package opsstore\nconst query = `SELECT document FROM ops_credit_requests`\n' > "$fixture_root/backend/internal/ops/store/owned.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
echo 'operational requests remain ops-owned; wallet/task actions require owner ports'
printf 'package store\nconst query = `SELECT lot_id FROM ops_nonpurchase_grant_facts`\n' > "$fixture_root/backend/internal/billing/store/ops_origin_leak.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
 echo 'raw operational nonpurchase origin leaked to billing' >&2; exit 1
fi
rm "$fixture_root/backend/internal/billing/store/ops_origin_leak.go"
for dependency in ops ops/store; do
 printf 'package application\nimport "saasforge.local/backend/internal/%s"\n' "$dependency" > "$fixture_root/backend/internal/application/fixture.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo "unregistered application assembly imports $dependency" >&2; exit 1
 fi
 rm "$fixture_root/backend/internal/application/fixture.go"
 for assembly in notifications.go marketing_repairs.go marketing_repairs_test.go; do
  printf 'package application\nimport "saasforge.local/backend/internal/%s"\n' "$dependency" > "$fixture_root/backend/internal/application/$assembly"
  bash "$fixture_root/scripts/check-domain-imports.sh"
  rm "$fixture_root/backend/internal/application/$assembly"
 done
done
printf 'package store\nconst query = `SELECT document FROM ops_notification_receipts`\n' > "$fixture_root/backend/internal/creation/store/ops_notice_leak.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
 echo 'creation bypassed ops notification owner query' >&2; exit 1
fi
rm "$fixture_root/backend/internal/creation/store/ops_notice_leak.go"
echo 'notification composition is explicit; receipt and read facts remain ops-owned'

printf 'package store\nconst query = `SELECT document FROM ops_platform_repair_requests`\n' > "$fixture_root/backend/internal/creation/store/ops_repair_leak.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
 echo 'creation bypassed ops repair owner port' >&2; exit 1
fi
rm "$fixture_root/backend/internal/creation/store/ops_repair_leak.go"
printf 'package application\nimport "saasforge.local/backend/internal/ai/store"\n' > "$fixture_root/backend/internal/application/marketing_repairs.go"
if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
 echo 'repair authorization gained native persistence authority' >&2; exit 1
fi
rm "$fixture_root/backend/internal/application/marketing_repairs.go"
echo 'repair preparation composes ops explicitly and cannot bypass its facts or gain native authority'

printf 'package application\nimport "saasforge.local/backend/internal/ops"\n' > "$fixture_root/backend/internal/application/marketing_repair_runs.go"
bash "$fixture_root/scripts/check-domain-imports.sh"
for dependency in ops/store ai/store; do
 printf 'package application\nimport "saasforge.local/backend/internal/%s"\n' "$dependency" > "$fixture_root/backend/internal/application/marketing_repair_runs.go"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo 'repair run assembly gained unrelated persistence authority' >&2; exit 1
 fi
done
rm "$fixture_root/backend/internal/application/marketing_repair_runs.go"
echo 'repair run composes ops types without ops or AI persistence authority'

for assembly in m1_repair_authority.go m1_repair_runtime.go; do
for dependency in ai ai/store; do
 printf 'package application\nimport "saasforge.local/backend/internal/%s"\n' "$dependency" > "$fixture_root/backend/internal/application/$assembly"
 bash "$fixture_root/scripts/check-domain-imports.sh"
done
for dependency in ops/store database; do
 printf 'package application\nimport "saasforge.local/backend/internal/%s"\n' "$dependency" > "$fixture_root/backend/internal/application/$assembly"
 if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
  echo 'native repair assembly gained unrelated persistence authority' >&2; exit 1
 fi
done
printf 'package application\nconst query = `SELECT document FROM ai_repair_execution_authorities`\n' > "$fixture_root/backend/internal/application/$assembly"
if bash "$fixture_root/scripts/check-domain-imports.sh" >/dev/null 2>&1; then
 echo 'native repair assembly bypassed AI persistence adapter' >&2; exit 1
fi
rm "$fixture_root/backend/internal/application/$assembly"
echo 'native repair assembly composes AI ports without direct SQL or ops persistence'
done
