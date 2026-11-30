package storage

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

var (
	ErrConfig        = errors.New("invalid storage configuration")
	ErrWriteDisabled = errors.New("cloud writes disabled for this backend")
	ErrExists        = errors.New("immutable storage object already exists")
	ErrUnavailable   = errors.New("storage operation unavailable")
	ErrIntegrity     = errors.New("storage integrity verification failed")
)

const MaxBytes int64 = 32 * 1024 * 1024

type Backend struct {
	ID          string `json:"id"`
	Provider    string `json:"provider"`
	Bucket      string `json:"bucket"`
	Endpoint    string `json:"endpoint"`
	Region      string `json:"region"`
	UseCName    bool   `json:"use_cname"`
	PathStyle   bool   `json:"path_style"`
	Credentials struct {
		IDEnv     string `json:"access_key_id_env"`
		SecretEnv string `json:"access_key_secret_env"`
	} `json:"credentials"`
	OSSWriteMode string `json:"oss_write_mode,omitempty"`
}
type Configuration struct {
	DefaultID   string `json:"default_backend_id"`
	Replication struct {
		OSSID     string   `json:"oss_backend_id"`
		R2ID      string   `json:"r2_backend_id"`
		SystemIDs []string `json:"system_source_backend_ids"`
	} `json:"replication"`
	Backends []Backend `json:"backends"`
}

func LoadFile(path string) (Configuration, error) {
	var out Configuration
	file, err := os.Open(path)
	if err != nil {
		return out, ErrConfig
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() > 64*1024 {
		return Configuration{}, ErrConfig
	}
	decoder := json.NewDecoder(io.LimitReader(file, 64*1024))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&out); err != nil {
		return Configuration{}, ErrConfig
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return Configuration{}, ErrConfig
	}
	seen := map[string]bool{}
	for _, backend := range out.Backends {
		if backend.validate() != nil || seen[backend.ID] {
			return Configuration{}, ErrConfig
		}
		seen[backend.ID] = true
	}
	if !seen[out.DefaultID] {
		return Configuration{}, ErrConfig
	}
	for _, id := range append([]string{out.Replication.OSSID, out.Replication.R2ID}, out.Replication.SystemIDs...) {
		if id != "" && !seen[id] {
			return Configuration{}, ErrConfig
		}
	}
	if out.Replication.OSSID == "" && out.Replication.R2ID == "" {
		return out, nil
	}
	ossBackend, ossErr := out.Backend(out.Replication.OSSID)
	r2Backend, r2Err := out.Backend(out.Replication.R2ID)
	if ossErr != nil || r2Err != nil || ossBackend.ID == r2Backend.ID || ossBackend.Provider != "aliyun_oss" || r2Backend.Provider != "cloudflare_r2" {
		return Configuration{}, ErrConfig
	}
	return out, nil
}
func (c Configuration) Backend(id string) (Backend, error) {
	for _, b := range c.Backends {
		if b.ID == id {
			return b, nil
		}
	}
	return Backend{}, ErrConfig
}

var bucketPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
var prefixPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9/_-]{0,159}/$`)
var keyPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var purposeCode = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)
var r2Host = regexp.MustCompile(`^[a-z0-9]+\.r2\.cloudflarestorage\.com$`)

func (b Backend) validate() error {
	u, e := url.Parse(b.Endpoint)
	if e != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() != "" || (u.Path != "" && u.Path != "/") || b.UseCName || !bucketPattern.MatchString(b.Bucket) || b.ID == "" || b.Credentials.IDEnv == "" || b.Credentials.SecretEnv == "" {
		return ErrConfig
	}
	switch b.Provider {
	case "aliyun_oss":
		if b.Region == "" || u.Host != "oss-"+b.Region+".aliyuncs.com" || (b.OSSWriteMode != "local_test" && b.OSSWriteMode != "cloud_test") {
			return ErrConfig
		}
	case "cloudflare_r2":
		if b.Region != "auto" || !r2Host.MatchString(u.Host) {
			return ErrConfig
		}
	case "aws_s3":
		if b.Region == "" || !strings.HasSuffix(u.Host, ".amazonaws.com") || !strings.HasPrefix(u.Host, "s3") {
			return ErrConfig
		}
	default:
		return ErrConfig
	}
	return nil
}
func safeHTTP(client *http.Client) *http.Client {
	if client == nil {
		client = &http.Client{Transport: &http.Transport{Proxy: nil}}
	}
	copy := *client
	copy.Timeout = 30 * time.Second
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &copy
}
func validatePrefix(prefix string) bool {
	return prefixPattern.MatchString(prefix) && !strings.Contains(prefix, "//")
}
