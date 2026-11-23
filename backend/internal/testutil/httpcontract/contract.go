// Package httpcontract validates integration responses against the source OpenAPI.
// It is test infrastructure and is never installed in the production HTTP chain.
package httpcontract

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/dlclark/regexp2"
	"github.com/goccy/go-yaml"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Contract struct {
	operations map[string]*Operation
	components map[string]*jsonschema.Schema
	routing    *Operation
}
type Operation struct {
	Method, Path, ID string
	Responses        map[string]*response
}
type response struct {
	media   map[string]*jsonschema.Schema
	headers map[string]header
}
type header struct {
	schema   *jsonschema.Schema
	required bool
}
type location struct {
	document, pointer string
	value             any
}
type source struct {
	directory string
	documents map[string]any
}

// Load accepts only source files beneath the source root, never the network or bundle.
func (s *source) Load(raw string) (any, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "file" || u.Host != "" || u.RawQuery != "" {
		return nil, errors.New("contract reference must be a local source file")
	}
	path, e := filepath.EvalSymlinks(u.Path)
	if e != nil {
		return nil, e
	}
	rel, e := filepath.Rel(s.directory, path)
	if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.Base(path) == "openapi.yaml" {
		return nil, errors.New("contract reference escaped source root")
	}
	if v, ok := s.documents[raw]; ok {
		return v, nil
	}
	data, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	data, e = yaml.YAMLToJSON(data)
	if e != nil {
		return nil, e
	}
	v, e := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if e != nil {
		return nil, e
	}
	s.documents[raw] = v
	return v, nil
}
func fileURL(path string) string { return (&url.URL{Scheme: "file", Path: path}).String() }
func pointerToken(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}
func (l location) child(key string) location {
	v, _ := l.value.(map[string]any)
	return location{l.document, l.pointer + "/" + pointerToken(key), v[key]}
}
func (l location) url() string {
	u, _ := url.Parse(l.document)
	u.Fragment = l.pointer
	return u.String()
}
func object(l location) (map[string]any, error) {
	v, ok := l.value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("contract object missing at %s", l.url())
	}
	return v, nil
}
func (s *source) dereference(l location) (location, error) {
	seen := map[string]bool{}
	for {
		v, ok := l.value.(map[string]any)
		if !ok {
			return l, nil
		}
		ref, ok := v["$ref"].(string)
		if !ok {
			return l, nil
		}
		base, e := url.Parse(l.document)
		if e != nil {
			return l, e
		}
		r, e := url.Parse(ref)
		if e != nil {
			return l, e
		}
		u := base.ResolveReference(r)
		if seen[u.String()] {
			return l, errors.New("cyclic OpenAPI reference")
		}
		seen[u.String()] = true
		pointer := u.Fragment
		u.Fragment = ""
		doc, e := s.Load(u.String())
		if e != nil {
			return l, e
		}
		value := doc
		if pointer != "" {
			if !strings.HasPrefix(pointer, "/") {
				return l, errors.New("unsupported OpenAPI reference anchor")
			}
			for _, part := range strings.Split(pointer[1:], "/") {
				part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
				m, ok := value.(map[string]any)
				if !ok {
					return l, errors.New("invalid OpenAPI reference pointer")
				}
				value = m[part]
			}
		}
		if value == nil {
			return l, errors.New("unresolved OpenAPI reference")
		}
		l = location{u.String(), pointer, value}
	}
}
func routeKey(method, path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if strings.HasPrefix(p, ":") || strings.HasPrefix(p, "*") || (strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}")) {
			parts[i] = "{}"
		}
	}
	return strings.ToUpper(method) + " " + strings.Join(parts, "/")
}
func Open(root string) (*Contract, error) {
	path, e := filepath.Abs(root)
	if e != nil {
		return nil, e
	}
	path, e = filepath.EvalSymlinks(path)
	if e != nil {
		return nil, e
	}
	s := &source{directory: filepath.Dir(path), documents: map[string]any{}}
	doc, e := s.Load(fileURL(path))
	if e != nil {
		return nil, e
	}
	l := location{document: fileURL(path), value: doc}
	top, e := object(l)
	if e != nil {
		return nil, e
	}
	if top["openapi"] != "3.1.0" {
		return nil, errors.New("expected OpenAPI 3.1 source")
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.AssertFormat()
	compiler.UseRegexpEngine(compileECMAExpression)
	compiler.UseLoader(s)
	c := &Contract{operations: map[string]*Operation{}, components: map[string]*jsonschema.Schema{}}
	servers, ok := top["servers"].([]any)
	if !ok || len(servers) != 1 {
		return nil, errors.New("expected one API server prefix")
	}
	server, _ := servers[0].(map[string]any)
	prefix, _ := server["url"].(string)
	if !strings.HasPrefix(prefix, "/") || strings.ContainsAny(prefix, "?#") {
		return nil, errors.New("expected local API server prefix")
	}
	paths, e := object(l.child("paths"))
	if e != nil {
		return nil, e
	}
	for _, path := range sortedKeys(paths) {
		item, e := s.dereference(l.child("paths").child(path))
		if e != nil {
			return nil, e
		}
		for _, method := range []string{"get", "post", "put", "patch", "delete", "head", "options", "trace"} {
			opLoc := item.child(method)
			if opLoc.value == nil {
				continue
			}
			opRaw, e := object(opLoc)
			if e != nil {
				return nil, e
			}
			id, _ := opRaw["operationId"].(string)
			if id == "" {
				return nil, errors.New("operationId missing")
			}
			op := &Operation{Method: strings.ToUpper(method), Path: strings.TrimRight(prefix, "/") + path, ID: id, Responses: map[string]*response{}}
			responses, e := object(opLoc.child("responses"))
			if e != nil {
				return nil, e
			}
			for _, status := range sortedKeys(responses) {
				compiled, e := compileResponse(s, compiler, opLoc.child("responses").child(status))
				if e != nil {
					return nil, e
				}
				op.Responses[status] = compiled
			}
			key := routeKey(op.Method, op.Path)
			if c.operations[key] != nil {
				return nil, errors.New("ambiguous contract path")
			}
			c.operations[key] = op
		}
	}
	// Compile named components now: concurrent validation is read-only.
	for name, file := range map[string]string{"Credits": "shared", "Decimal": "shared", "Timestamp": "shared", "PageInfo": "shared", "APIError": "shared", "BillingQuoteQuantity": "billing", "CatalogVerificationInput": "catalog", "CatalogVerification": "catalog"} {
		loc := fileURL(filepath.Join(s.directory, "components", file+".yaml")) + "#/schemas/" + name
		sch, e := compiler.Compile(loc)
		if e != nil {
			return nil, e
		}
		c.components[name] = sch
	}
	sharedDoc, e := s.Load(fileURL(filepath.Join(s.directory, "components", "shared.yaml")))
	if e != nil {
		return nil, e
	}
	sharedLoc := location{document: fileURL(filepath.Join(s.directory, "components", "shared.yaml")), value: sharedDoc}
	rejection, e := compileResponse(s, compiler, sharedLoc.child("responses").child("NotFound"))
	if e != nil {
		return nil, e
	}
	c.routing = &Operation{Responses: map[string]*response{"404": rejection, "405": rejection}}
	return c, nil
}

func compileResponse(s *source, compiler *jsonschema.Compiler, loc location) (*response, error) {
	r, e := s.dereference(loc)
	if e != nil {
		return nil, e
	}
	compiled := &response{media: map[string]*jsonschema.Schema{}, headers: map[string]header{}}
	if content, ok := r.child("content").value.(map[string]any); ok {
		for _, media := range sortedKeys(content) {
			schema, e := compiler.Compile(r.child("content").child(media).child("schema").url())
			if e != nil {
				return nil, e
			}
			compiled.media[media] = schema
		}
	}
	if heads, ok := r.child("headers").value.(map[string]any); ok {
		for _, name := range sortedKeys(heads) {
			h, e := s.dereference(r.child("headers").child(name))
			if e != nil {
				return nil, e
			}
			sch, e := compiler.Compile(h.child("schema").url())
			if e != nil {
				return nil, e
			}
			required, _ := h.child("required").value.(bool)
			compiled.headers[name] = header{sch, required}
		}
	}
	return compiled, nil
}

// OpenAPI uses ECMA-262 patterns; Go regexp cannot parse its lookaheads.
type ecmaExpression struct{ expression *regexp2.Regexp }

func (e ecmaExpression) String() string { return e.expression.String() }
func (e ecmaExpression) MatchString(value string) bool {
	matched, err := e.expression.MatchString(value)
	return err == nil && matched
}
func compileECMAExpression(pattern string) (jsonschema.Regexp, error) {
	expression, err := regexp2.Compile(pattern, regexp2.ECMAScript)
	if err != nil {
		return nil, err
	}
	expression.MatchTimeout = 100 * time.Millisecond
	return ecmaExpression{expression}, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
func (c *Contract) Operation(method, route string) (*Operation, error) {
	op := c.operations[routeKey(method, route)]
	if op == nil {
		return nil, errors.New("registered operation absent from source contract")
	}
	return op, nil
}
func (c *Contract) CheckSchema(component string, value any) error {
	s := c.components[component]
	if s == nil {
		return errors.New("component not loaded")
	}
	return privateValidation(s, value)
}
func privateValidation(s *jsonschema.Schema, value any) error {
	e := s.Validate(value)
	if e == nil {
		return nil
	}
	var v *jsonschema.ValidationError
	if errors.As(e, &v) {
		for len(v.Causes) > 0 {
			v = v.Causes[0]
		}
		// Never format ErrorKind or the instance: both can contain private values.
		u, _ := url.Parse(v.SchemaURL)
		return fmt.Errorf("schema=%s#%s rule=%T", filepath.Base(u.Path), u.Fragment, v.ErrorKind)
	}
	return errors.New("response schema validation failed")
}
func (c *Contract) Check(op *Operation, status int, headers http.Header, body []byte) error {
	if op == nil {
		return errors.New("operation missing")
	}
	r := op.Responses[strconv.Itoa(status)]
	if r == nil {
		r = op.Responses[fmt.Sprintf("%dXX", status/100)]
	}
	if r == nil {
		r = op.Responses["default"]
	}
	if r == nil {
		return errors.New("response status not declared")
	}
	for name, h := range r.headers {
		raw := headers.Get(name)
		if raw == "" && !h.required {
			continue
		}
		if raw == "" {
			return fmt.Errorf("declared response header missing: %s", name)
		}
		if e := privateValidation(h.schema, raw); e != nil {
			value, parse := jsonschema.UnmarshalJSON(strings.NewReader(raw))
			if parse != nil || privateValidation(h.schema, value) != nil {
				return fmt.Errorf("declared response header invalid: %s", name)
			}
		}
	}
	if status == 204 || status == 304 || len(r.media) == 0 {
		if len(body) != 0 {
			return errors.New("body returned for a no-content response")
		}
		return nil
	}
	media, _, e := mime.ParseMediaType(headers.Get("Content-Type"))
	if e != nil {
		return errors.New("missing or invalid response media type")
	}
	sch := r.media[media]
	if sch == nil {
		sch = r.media[strings.SplitN(media, "/", 2)[0]+"/*"]
	}
	if sch == nil {
		sch = r.media["*/*"]
	}
	if sch == nil {
		return errors.New("response media type not declared")
	}
	if media == "application/json" || strings.HasSuffix(media, "+json") {
		value, e := jsonschema.UnmarshalJSON(bytes.NewReader(body))
		if e != nil {
			return errors.New("response is not one valid JSON document")
		}
		if e = privateValidation(sch, value); e != nil {
			return e
		}
		if status >= 400 {
			return checkRequestIdentity(headers, value)
		}
		return nil
	}
	return privateValidation(sch, string(body))
}

// CheckRoutingError validates the shared protocol envelope for absent routes.
func (c *Contract) CheckRoutingError(status int, headers http.Header, body []byte) error {
	if status != 404 && status != 405 {
		return errors.New("unregistered route returned a non-routing status")
	}
	return c.Check(c.routing, status, headers, body)
}
func checkRequestIdentity(headers http.Header, value any) error {
	object, ok := value.(map[string]any)
	if !ok {
		return errors.New("public error is not an object")
	}
	id, ok := object["requestId"].(string)
	if !ok || id == "" || id != headers.Get("X-Request-ID") {
		return errors.New("public error request identity differs from response header")
	}
	return nil
}
