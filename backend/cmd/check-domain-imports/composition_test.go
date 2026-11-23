package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These fixtures run the production CLI. Removing a dependency rule must accept
// a forbidden fixture, while widening the rule must reject its legitimate peer.
func TestMeteringAndCompositionBoundaries(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "check-domain-imports")
	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build real checker: %v\n%s", err, output)
	}
	tests := []struct {
		name, file, source string
		reject             bool
	}{
		{"merchant workspace capability", "httpapi/merchant/workspace.go", `package merchant; import "dianying.local/backend/internal/workspace"`, false},
		{"merchant actor value", "httpapi/merchant/workspace.go", `package merchant; import "dianying.local/backend/internal/kernel"`, false},
		{"merchant workspace persistence", "httpapi/merchant/workspace.go", `package merchant; import "dianying.local/backend/internal/workspace/store"`, true},
		{"catalog metering", "catalog/quantity.go", `package catalog; import "dianying.local/backend/internal/billing/metering"`, false},
		{"catalog adapter metering", "catalog/store/quantity.go", `package store; import "dianying.local/backend/internal/billing/metering"`, false},
		{"catalog billing service", "catalog/quantity.go", `package catalog; import "dianying.local/backend/internal/billing"`, true},
		{"catalog billing store", "catalog/store/quantity.go", `package store; import "dianying.local/backend/internal/billing/store"`, true},
		{"catalog billing readmodel", "catalog/readmodel/quantity.go", `package readmodel; import "dianying.local/backend/internal/billing/readmodel"`, true},
		{"catalog metering descendant", "catalog/quantity.go", `package catalog; import "dianying.local/backend/internal/billing/metering/unsafe"`, true},
		{"catalog billing permissions bypass", "catalog/quantity.go", `package catalog; import "dianying.local/backend/internal/billing/permissions"`, true},
		{"pure arithmetic", "billing/metering/quantity.go", `package metering; import ("math/big"; "strconv"; "dianying.local/backend/internal/kernel")`, false},
		{"metering SQL", "billing/metering/quantity.go", `package metering; import "database/sql"`, true},
		{"metering adapter cannot escape", "billing/metering/store/quantity.go", `package store; import "database/sql"`, true},
		{"metering network", "billing/metering/quantity.go", `package metering; import client "net/http"`, true},
		{"metering filesystem", "billing/metering/quantity.go", `package metering; import "os"`, true},
		{"metering IO abstraction", "billing/metering/quantity.go", `package metering; import "io"`, true},
		{"metering process", "billing/metering/quantity.go", `package metering; import "os/exec"`, true},
		{"metering billing root", "billing/metering/quantity.go", `package metering; import "dianying.local/backend/internal/billing"`, true},
		{"metering business dependency", "billing/metering/quantity.go", `package metering; import "dianying.local/backend/internal/identity"`, true},
		{"metering tests may run CLI", "billing/metering/quantity_test.go", `package metering; import ("testing"; "os/exec")`, false},
		{"metering stdout", "billing/metering/quantity.go", `package metering; import "fmt"; func quantity() { fmt.Println("side effect") }`, true},
		{"metering stdin alias", "billing/metering/quantity.go", `package metering; import stream "fmt"; func quantity() { stream.Scan(&input) }`, true},
		{"metering output function value", "billing/metering/quantity.go", `package metering; import "fmt"; var write = fmt.Println`, true},
		{"metering dot output", "billing/metering/quantity.go", `package metering; import . "fmt"; func quantity() { Println("side effect") }`, true},
		{"metering wallclock", "billing/metering/quantity.go", `package metering; import "dianying.local/backend/internal/kernel"; func quantity() { kernel.NowUTC() }`, true},
		{"metering random alias", "billing/metering/quantity.go", `package metering; import shared "dianying.local/backend/internal/kernel"; func quantity() { shared.NewID() }`, true},
		{"metering clock function value", "billing/metering/quantity.go", `package metering; import shared "dianying.local/backend/internal/kernel"; var now = shared.NowUTC`, true},
		{"metering dot kernel", "billing/metering/quantity.go", `package metering; import . "dianying.local/backend/internal/kernel"; func quantity() { NewID() }`, true},
		{"metering kernel error alias", "billing/metering/quantity.go", `package metering; import shared "dianying.local/backend/internal/kernel"; var invalid = shared.ErrInvalid; var conflict = shared.ErrConflict`, false},
		{"assets billing", "assets/quantity.go", `package assets; import "dianying.local/backend/internal/billing"`, true},
		{"assets billing adapter", "assets/store/quantity.go", `package store; import "dianying.local/backend/internal/billing/store"`, true},
		{"assets legacy storage", "assets/store/quantity.go", `package store; import "dianying.local/backend/internal/storage"`, true},
		{"assets filevault", "assets/quantity.go", `package assets; import "dianying.local/backend/internal/filevault"`, false},
		{"application arithmetic", "application/quantity.go", `package application; import "math/big"`, true},
		{"application metering", "application/quantity.go", `package application; import "dianying.local/backend/internal/billing/metering"`, false},
		{"application test oracle", "application/quantity_test.go", `package application; import "math/big"`, false},
		{"merchant work appeal assembly", "application/work_review_actions.go", `package application; import ("dianying.local/backend/internal/ops"; "dianying.local/backend/internal/ops/store")`, false},
		{"authorized work appeal disposition assembly", "application/work_appeal_repairs.go", `package application; import ("dianying.local/backend/internal/ops"; "dianying.local/backend/internal/ops/store")`, false},
		{"work appeal disposition cannot own transactions", "application/work_appeal_repairs.go", `package application; import "dianying.local/backend/internal/database"`, true},
		{"generic work query cannot import ops store", "application/work_version_queries.go", `package application; import "dianying.local/backend/internal/ops/store"`, true},
		{"work appeals cannot import another ops adapter", "application/work_review_actions.go", `package application; import "dianying.local/backend/internal/ops/readmodel"`, true},
		{"task input assembly", "application/task_input_supplements.go", `package application; import ("dianying.local/backend/internal/ops"; "dianying.local/backend/internal/ops/store"; "dianying.local/backend/internal/ops/permissions")`, false},
		{"task input assembly cannot add another ops adapter", "application/task_input_supplements.go", `package application; import "dianying.local/backend/internal/ops/readmodel"`, true},
		{"generic assembly cannot access task input storage", "application/task_waits.go", `package application; import "dianying.local/backend/internal/ops/store"`, true},

		{"router store", "apiserver/router.go", `package apiserver; import "dianying.local/backend/internal/billing/store"`, true},
		{"router readmodel", "apiserver/router_extra.go", `package apiserver; import "dianying.local/backend/internal/monitoring/readmodel"`, true},
		{"router renamed helper store", "apiserver/merchant_handlers.go", `package apiserver; import "dianying.local/backend/internal/creation/store"`, true},
		{"router SQL", "apiserver/router.go", `package apiserver; import "database/sql"`, true},
		{"router constructor alias", "apiserver/router.go", `package apiserver; import money "dianying.local/backend/internal/billing"; func router() { money.New(nil,nil) }`, true},
		{"router constructor value", "apiserver/router.go", `package apiserver; import money "dianying.local/backend/internal/billing"; var construct = money.New`, true},
		{"router dot constructor", "apiserver/router.go", `package apiserver; import . "dianying.local/backend/internal/billing"; func router() { New(nil,nil) }`, true},
		{"router config mutation", "apiserver/router.go", `package apiserver; func router(s Service) { s.WithConfig(config) }`, true},
		{"router admission mutation", "apiserver/router.go", `package apiserver; func router(s Service) { s.WithAdmissionReferences(refs) }`, true},
		{"router builder fallback", "apiserver/router.go", `package apiserver; func router() { BuildMerchantDependencies(input) }`, true},
		{"HTTP domain construction", "httpapi/merchant/quantity.go", `package merchant; import money "dianying.local/backend/internal/billing"; var construct = money.New`, true},
		{"HTTP wrapper builder fallback", "httpapi/router.go", `package httpapi; import "dianying.local/backend/internal/apiserver"; func NewMerchantRouter() { apiserver.BuildMerchantDependencies(input) }`, true},
		{"router method service factory", "apiserver/router.go", `package apiserver; import "dianying.local/backend/internal/identity"; func route(s *identity.Service, session identity.Session) { s.NewWorkspaceService(session) }`, true},
		{"HTTP method service factory value", "httpapi/merchant/quantity.go", `package merchant; import auth "dianying.local/backend/internal/identity"; func route(s *auth.Service) { construct := s.NewWorkspaceService; _ = construct }`, true},
		{"router configured workspace factory", "apiserver/router.go", `package apiserver; import "dianying.local/backend/internal/identity"; func route(s *identity.Service, session identity.Session) { s.WorkspaceService(session) }`, true},
		{"HTTP configured workspace factory value", "httpapi/merchant/quantity.go", `package merchant; import auth "dianying.local/backend/internal/identity"; func route(s *auth.Service) { construct := s.WorkspaceService; _ = construct }`, true},
		{"router service pointer literal", "apiserver/router.go", `package apiserver; import "dianying.local/backend/internal/billing"; var service = &billing.Service{}`, true},
		{"HTTP service value literal alias", "httpapi/merchant/quantity.go", `package merchant; import money "dianying.local/backend/internal/billing"; var service = money.Service{}`, true},
		{"router service new", "apiserver/router.go", `package apiserver; import "dianying.local/backend/internal/billing"; var service = new(billing.Service)`, true},
		{"HTTP service new alias", "httpapi/merchant/quantity.go", `package merchant; import money "dianying.local/backend/internal/billing"; var service = new(money.Service)`, true},
		{"router domain DTO literal", "apiserver/router.go", `package apiserver; import "dianying.local/backend/internal/billing"; var input = &billing.QuoteInput{}`, false},
		{"HTTP domain DTO new", "httpapi/merchant/quantity.go", `package merchant; import money "dianying.local/backend/internal/billing"; var input = new(money.QuoteInput)`, false},
		{"router types and methods", "apiserver/router.go", `package apiserver; import "dianying.local/backend/internal/billing"; type Options struct { Billing *billing.Service }; func handle(s *billing.Service) { s.GetBalance(ctx,session,wid) }`, false},
		{"router infrastructure", "apiserver/router.go", `package apiserver; import ("github.com/gin-gonic/gin"; "dianying.local/backend/internal/telemetry"); func router() { gin.New(); telemetry.NewSlogLogger(output) }`, false},
		{"registered builder", "apiserver/dependencies.go", `package apiserver; import "dianying.local/backend/internal/billing/store"; func BuildMerchantDependencies() { store.NewService(auth,clock) }`, false},
		{"server starts builder", "apiserver/server.go", `package apiserver; func run() { BuildMerchantDependencies(input) }`, false},
		{"router test fixture", "apiserver/router_test.go", `package apiserver; import "dianying.local/backend/internal/billing/store"; func test() { store.NewService(auth,clock) }`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "backend", "internal", tt.file)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tt.source), 0o644); err != nil {
				t.Fatal(err)
			}
			output, err := exec.Command(binary, root).CombinedOutput()
			if tt.reject {
				if err == nil {
					t.Fatal("checker accepted forbidden boundary")
				}
				if !strings.Contains(string(output), "forbidden") {
					t.Fatalf("checker failed for an unrelated reason: %v\n%s", err, output)
				}
			} else if err != nil {
				t.Fatalf("approved boundary rejected: %v\n%s", err, output)
			}
		})
	}
	t.Run("router cannot hide a builder behind a renamed helper", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, "backend", "internal", "apiserver")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, source := range map[string]string{
			"dependencies.go": `package apiserver; func configuredServices() {}`,
			"router.go":       `package apiserver; func route() { configuredServices() }`,
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		output, err := exec.Command(binary, root).CombinedOutput()
		if err == nil || !strings.Contains(string(output), "forbidden service composition") {
			t.Fatalf("router delegated construction to dependency helper: %v\n%s", err, output)
		}
	})
}
