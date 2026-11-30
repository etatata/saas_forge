package platformconfig

import (
	"errors"
	"fmt"
	"net/url"
	"saasforge.local/backend/internal/filevault/port"
	"strings"
)

var (
	ErrUnknownNamespace = errors.New("unknown configuration namespace")
	ErrUnknownField     = errors.New("unknown configuration field")
	ErrInvalidType      = errors.New("invalid configuration field type")
	ErrRequiredField    = errors.New("required configuration field is missing")
	ErrBootstrapOnly    = errors.New("configuration field is bootstrap-only")
)

const RedactedSecret = "••••••••"

type fieldKind uint8

const (
	kindString fieldKind = iota + 1
	kindBool
	kindInt
	kindStringList
)

type field struct {
	kind      fieldKind
	required  bool
	secret    bool
	bootstrap bool
}

type namespaceSchema struct {
	version int
	fields  map[string]field
}

// Registry is the single schema boundary for platform configuration. Values
// crossing persistence or HTTP boundaries must pass through Validate first.
type Registry struct{ schemas map[string]namespaceSchema }

func NewRegistry() *Registry {
	r := &Registry{schemas: map[string]namespaceSchema{
		"storage": {version: 1, fields: map[string]field{
			"provider": {kind: kindString, required: true}, "bucket": {kind: kindString, required: true},
			"region": {kind: kindString, required: true}, "endpoint": {kind: kindString, required: true},
			"prefix": {kind: kindString}, "path_style": {kind: kindBool}, "access_key": {kind: kindString, secret: true},
			"secret_key": {kind: kindString, secret: true},
		}},
		"mail": {version: 1, fields: map[string]field{
			"provider": {kind: kindString, required: true}, "from": {kind: kindString, required: true},
			"reply_to": {kind: kindString}, "api_key": {kind: kindString, secret: true},
			"smtp_host": {kind: kindString}, "smtp_port": {kind: kindInt}, "starttls": {kind: kindBool},
			"username": {kind: kindString}, "password": {kind: kindString, secret: true},
		}},
		"oauth": {version: 1, fields: map[string]field{
			"provider": {kind: kindString, required: true}, "enabled": {kind: kindBool},
			"client_id": {kind: kindString, required: true}, "client_secret_ref": {kind: kindString, secret: true},
			"issuer": {kind: kindString, required: true}, "authorization_endpoint": {kind: kindString},
			"token_endpoint": {kind: kindString}, "userinfo_endpoint": {kind: kindString},
			"scope": {kind: kindString}, "redirect_allowlist": {kind: kindStringList},
		}},
		"platform": {version: 1, fields: map[string]field{
			"feature_flags": {kind: kindString}, "database_url": {kind: kindString, bootstrap: true},
			"root_encryption_key": {kind: kindString, bootstrap: true, secret: true},
			"session_signing_key": {kind: kindString, bootstrap: true, secret: true},
			"service_address":     {kind: kindString, bootstrap: true}, "frontend_origin": {kind: kindString, bootstrap: true},
		}},
	}}
	for _, ns := range []string{"ai-openrouter", "ai-replicate", "ai-falai"} {
		r.schemas[ns] = namespaceSchema{version: 1, fields: map[string]field{"api_key": {kind: kindString, secret: true}}}
	}
	return r
}

func AIProvider(ns string) string {
	switch ns {
	case "ai-openrouter":
		return "openrouter"
	case "ai-replicate":
		return "replicate"
	case "ai-falai":
		return "fal.ai"
	}
	return ""
}

func (r *Registry) Defaults(namespace string) (map[string]any, error) {
	if _, err := r.schema(namespace); err != nil {
		return nil, err
	}
	defaults := map[string]any{}
	switch namespace {
	case "mail":
		defaults["provider"], defaults["reply_to"] = "resend", ""
	case "storage":
		defaults["provider"], defaults["region"], defaults["prefix"], defaults["path_style"] = "r2", "auto", "", true
	case "oauth":
		defaults["provider"], defaults["enabled"], defaults["scope"] = "google", true, "openid email profile"
	case "platform":
		defaults["feature_flags"] = ""
	}
	return defaults, nil
}

func (r *Registry) schema(namespace string) (namespaceSchema, error) {
	if r == nil {
		return namespaceSchema{}, ErrUnknownNamespace
	}
	schema, ok := r.schemas[strings.TrimSpace(namespace)]
	if !ok {
		return namespaceSchema{}, fmt.Errorf("%w: %s", ErrUnknownNamespace, namespace)
	}
	return schema, nil
}

func (r *Registry) SchemaVersion(namespace string) (int, error) {
	schema, err := r.schema(namespace)
	return schema.version, err
}

func (r *Registry) Validate(namespace string, values map[string]any) error {
	schema, err := r.schema(namespace)
	if err != nil {
		return err
	}
	for name, value := range values {
		definition, ok := schema.fields[name]
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownField, name)
		}
		if definition.bootstrap {
			return fmt.Errorf("%w: %s", ErrBootstrapOnly, name)
		}
		if !matchesKind(value, definition.kind) {
			return fmt.Errorf("%w: %s", ErrInvalidType, name)
		}
		if err := validateValue(name, value); err != nil {
			return err
		}
	}
	for name, definition := range schema.fields {
		if definition.required {
			if _, ok := values[name]; !ok {
				return fmt.Errorf("%w: %s", ErrRequiredField, name)
			}
		}
	}
	return validateCombination(namespace, values)
}

func (r *Registry) Redact(namespace string, values map[string]any) (map[string]any, error) {
	schema, err := r.schema(namespace)
	if err != nil {
		return nil, err
	}
	if err := r.Validate(namespace, values); err != nil {
		return nil, err
	}
	result := make(map[string]any, len(values))
	for name, value := range values {
		if schema.fields[name].secret && fmt.Sprint(value) != "" {
			result[name] = RedactedSecret
			continue
		}
		if list, ok := value.([]string); ok {
			result[name] = append([]string(nil), list...)
		} else {
			result[name] = value
		}
	}
	return result, nil
}

func matchesKind(value any, kind fieldKind) bool {
	switch kind {
	case kindString:
		_, ok := value.(string)
		return ok
	case kindBool:
		_, ok := value.(bool)
		return ok
	case kindInt:
		switch value.(type) {
		case int, int32, int64, float64:
			return true
		}
	case kindStringList:
		if list, ok := value.([]string); ok {
			return list != nil
		}
		if list, ok := value.([]any); ok {
			for _, item := range list {
				if _, ok := item.(string); !ok {
					return false
				}
			}
			return true
		}
	}
	return false
}

func validateValue(name string, value any) error {
	if strings.HasSuffix(name, "endpoint") || name == "issuer" {
		s, ok := value.(string)
		if !ok {
			return fmt.Errorf("%w: %s", ErrInvalidType, name)
		}
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("invalid secure endpoint: %s", name)
		}
	}
	return nil
}

func validateCombination(namespace string, values map[string]any) error {
	switch namespace {
	case "mail":
		provider, _ := values["provider"].(string)
		if provider == "resend" {
			if _, ok := values["api_key"]; !ok {
				return fmt.Errorf("%w: api_key", ErrRequiredField)
			}
		} else if provider == "smtp" {
			for _, name := range []string{"smtp_host", "smtp_port", "username", "password"} {
				if _, ok := values[name]; !ok {
					return fmt.Errorf("%w: %s", ErrRequiredField, name)
				}
			}
			if starttls, ok := values["starttls"].(bool); !ok || !starttls {
				return errors.New("smtp STARTTLS is required")
			}
		} else {
			return errors.New("unsupported mail provider")
		}
	case "storage":
		field := func(name string) string { s, _ := values[name].(string); return s }
		pathStyle, _ := values["path_style"].(bool)
		return port.ValidateProjectTarget(field("provider"), field("bucket"), field("region"), field("endpoint"), field("prefix"), pathStyle)
	case "oauth":
		provider, _ := values["provider"].(string)
		if provider != "google" {
			return errors.New("unsupported OAuth provider")
		}
	}
	return nil
}
