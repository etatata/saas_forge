package httpapi

import (
	"regexp"
	"sort"
	"testing"

	"dianying.local/backend/internal/identity"
)

// Every implemented operation gets an actual protocol response, even when its
// successful business branch requires a separate capability-specific fixture.
func TestRegisteredHTTPContractsCoverAnonymousResponsesWithoutBusinessEffects(t *testing.T) {
	h := newAdminHarness(t)
	counts := func() [4]int {
		var out [4]int
		if e := h.db.QueryRow(`SELECT (SELECT count(*) FROM merchant_users),(SELECT count(*) FROM creation_video_tasks),(SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM billing_ledger)`).Scan(&out[0], &out[1], &out[2], &out[3]); e != nil {
			t.Fatal(e)
		}
		return out
	}
	before := counts()
	responseContracts.mu.Lock()
	rows := make([]responseCoverage, 0, len(responseContracts.coverage))
	for _, r := range responseContracts.coverage {
		rows = append(rows, *r)
	}
	responseContracts.mu.Unlock()
	sort.Slice(rows, func(i, j int) bool { return rows[i].Operation < rows[j].Operation })
	parameter := regexp.MustCompile(`\{[^}]+\}`)
	for _, row := range rows {
		domain := identity.Merchant
		if row.Domains["admin"] && !row.Domains["merchant"] {
			domain = identity.Admin
		}
		path := parameter.ReplaceAllString(row.Path, "00000000-0000-4000-8000-000000000001")
		responseContracts.mu.Lock()
		previous := 0
		for _, n := range responseContracts.coverage[row.Operation].Statuses {
			previous += n
		}
		responseContracts.mu.Unlock()
		h.call(domain, row.Method, path, "", nil)
		responseContracts.mu.Lock()
		actual := 0
		for _, n := range responseContracts.coverage[row.Operation].Statuses {
			actual += n
		}
		responseContracts.mu.Unlock()
		if actual != previous+1 {
			t.Errorf("implemented operation had no actual response: %s", row.Operation)
		}
	}
	if after := counts(); after != before {
		t.Fatal("anonymous contract traversal changed business facts", before, after)
	}
}
