package creation

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// ErrURLCandidateRestricted is returned before any fetch when a candidate is
// not an eligible public HTTPS origin. DNS resolution and redirect handling
// remain the responsibility of the future bounded fetcher.
var ErrURLCandidateRestricted = errors.New("url candidate restricted")

// ValidateURLCandidateURL validates the origin supplied to a future URL
// candidate fetch. It does not perform a network request or interpret page
// content as an instruction.
func ValidateURLCandidateURL(raw string) error {
	if len(raw) == 0 || len(raw) > 8192 || strings.TrimSpace(raw) != raw || strings.Contains(raw, "#") {
		return ErrURLCandidateRestricted
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return ErrURLCandidateRestricted
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return ErrURLCandidateRestricted
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast()) {
		return ErrURLCandidateRestricted
	}
	return nil
}
