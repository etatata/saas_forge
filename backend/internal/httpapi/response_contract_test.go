package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"dianying.local/backend/internal/testutil/httpcontract"
	"github.com/gin-gonic/gin"
)

type responseCoverage struct {
	Operation, Method, Path string
	Domains                 map[string]bool
	Statuses                map[string]int
	Invalid                 int
}

var responseContracts struct {
	once           sync.Once
	contract       *httpcontract.Contract
	err            error
	mu             sync.Mutex
	coverage       map[string]*responseCoverage
	routingRejects int
}

func TestMain(m *testing.M) {
	code := m.Run()
	responseContracts.mu.Lock()
	rows := make([]*responseCoverage, 0, len(responseContracts.coverage))
	for _, row := range responseContracts.coverage {
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Operation < rows[j].Operation })
	report := struct {
		Database       bool
		Operations     []*responseCoverage
		RoutingRejects int
	}{os.Getenv("TEST_DATABASE_URL") != "", rows, responseContracts.routingRejects}
	raw, e := json.Marshal(report)
	responseContracts.mu.Unlock()
	if e != nil {
		code = 1
	} else {
		fmt.Printf("HTTP_CONTRACT_COVERAGE %s\n", raw)
	}
	os.Exit(code)
}

func validateContractResponses(t *testing.T, handler http.Handler, domain string) http.Handler {
	t.Helper()
	responseContracts.once.Do(func() {
		root, e := filepath.Abs("../../../contracts/openapi/root.yaml")
		if e != nil {
			responseContracts.err = e
			return
		}
		responseContracts.contract, responseContracts.err = httpcontract.Open(root)
		responseContracts.coverage = map[string]*responseCoverage{}
	})
	if responseContracts.err != nil {
		t.Fatal("load source response contracts", responseContracts.err)
	}
	c := responseContracts.contract
	engine, ok := handler.(*gin.Engine)
	if !ok {
		t.Fatal("contract observer requires the real assembled router")
	}
	type boundRoute struct {
		method  string
		pattern *regexp.Regexp
		op      *httpcontract.Operation
	}
	routes := make([]boundRoute, 0, len(engine.Routes()))
	for _, route := range engine.Routes() {
		op, e := c.Operation(route.Method, route.Path)
		if e != nil {
			t.Errorf("registered %s route %s %s has no contract", domain, route.Method, route.Path)
			continue
		}
		parts := strings.Split(route.Path, "/")
		for i, p := range parts {
			switch {
			case strings.HasPrefix(p, ":"):
				parts[i] = "[^/]+"
			case strings.HasPrefix(p, "*"):
				parts[i] = ".*"
			default:
				parts[i] = regexp.QuoteMeta(p)
			}
		}
		routes = append(routes, boundRoute{route.Method, regexp.MustCompile("^" + strings.Join(parts, "/") + "$"), op})
		responseContracts.mu.Lock()
		row := responseContracts.coverage[op.ID]
		if row == nil {
			row = &responseCoverage{Operation: op.ID, Method: op.Method, Path: op.Path, Domains: map[string]bool{}, Statuses: map[string]int{}}
			responseContracts.coverage[op.ID] = row
		}
		row.Domains[domain] = true
		responseContracts.mu.Unlock()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, r)
		wire := out.Result()
		defer wire.Body.Close()
		var op *httpcontract.Operation
		for _, route := range routes {
			if route.method == r.Method && route.pattern.MatchString(r.URL.Path) {
				op = route.op
				break
			}
		}
		var invalid error
		if op != nil {
			invalid = c.Check(op, out.Code, wire.Header, out.Body.Bytes())
			responseContracts.mu.Lock()
			row := responseContracts.coverage[op.ID]
			row.Statuses[strconv.Itoa(out.Code)]++
			if invalid != nil {
				row.Invalid++
			}
			responseContracts.mu.Unlock()
			if invalid != nil {
				t.Errorf("HTTP contract %s status=%d: %v", op.ID, out.Code, invalid)
			}
		} else {
			// An absent/foreign route is a protocol rejection, not the other
			// domain's business operation or a new allowed business status.
			invalid = c.CheckRoutingError(out.Code, wire.Header, out.Body.Bytes())
			if invalid != nil {
				t.Errorf("routing error contract: %v", invalid)
			}
			responseContracts.mu.Lock()
			responseContracts.routingRejects++
			responseContracts.mu.Unlock()
		}
		for key, values := range wire.Header {
			for _, v := range values {
				w.Header().Add(key, v)
			}
		}
		w.WriteHeader(out.Code)
		_, _ = w.Write(out.Body.Bytes())
	})
}
