package creation

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

var (
	ErrURLCandidateFetch           = errors.New("url candidate fetch failed")
	ErrURLCandidateRedirect        = errors.New("url candidate redirect restricted")
	ErrURLCandidateTooLarge        = errors.New("url candidate response too large")
	ErrURLCandidateContent         = errors.New("url candidate content unsupported")
	ErrURLCandidatePromptInjection = errors.New("url candidate prompt injection")
)

const (
	defaultURLCandidateTimeout  = 10 * time.Second
	defaultURLCandidateMaxBody  = 1 << 20
	defaultURLCandidateMaxHops  = 3
	defaultURLCandidateMaxText  = 16000
	defaultURLCandidateMaxTitle = 512
)

type URLCandidate struct {
	RequestedURL  string `json:"requestedUrl"`
	FinalURL      string `json:"finalUrl"`
	Title         string `json:"title"`
	Text          string `json:"text"`
	RightsPending bool   `json:"rightsPending"`
}

type URLCandidateFetcher struct {
	HTTPClient *http.Client
	Resolver   func(context.Context, string) ([]net.IP, error)
	Timeout    time.Duration
	MaxBody    int64
	MaxHops    int
}

func (f URLCandidateFetcher) Fetch(ctx context.Context, raw string) (URLCandidate, error) {
	if err := ValidateURLCandidateURL(raw); err != nil {
		return URLCandidate{}, err
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return URLCandidate{}, ErrURLCandidateRestricted
	}
	if err := f.validateResolvedURL(ctx, parsed); err != nil {
		return URLCandidate{}, fmt.Errorf("%w: %v", ErrURLCandidateRedirect, err)
	}
	maxBody, maxHops, timeout := f.MaxBody, f.MaxHops, f.Timeout
	if maxBody <= 0 {
		maxBody = defaultURLCandidateMaxBody
	}
	if maxHops <= 0 {
		maxHops = defaultURLCandidateMaxHops
	}
	if timeout <= 0 {
		timeout = defaultURLCandidateTimeout
	}
	client := f.HTTPClient
	if client == nil {
		client = &http.Client{Transport: f.safeTransport(), Timeout: timeout}
	} else {
		copy := *client
		client = &copy
		client.Timeout = timeout
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxHops {
			return ErrURLCandidateRedirect
		}
		if err := f.validateResolvedURL(req.Context(), req.URL); err != nil {
			return fmt.Errorf("%w: %v", ErrURLCandidateRedirect, err)
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return URLCandidate{}, ErrURLCandidateRestricted
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrURLCandidateRedirect) {
			return URLCandidate{}, err
		}
		return URLCandidate{}, fmt.Errorf("%w: %v", ErrURLCandidateFetch, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return URLCandidate{}, fmt.Errorf("%w: status %d", ErrURLCandidateFetch, resp.StatusCode)
	}
	contentType := strings.ToLower(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if contentType != "" && contentType != "text/html" && contentType != "application/xhtml+xml" && contentType != "text/plain" {
		return URLCandidate{}, ErrURLCandidateContent
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return URLCandidate{}, fmt.Errorf("%w: %v", ErrURLCandidateFetch, err)
	}
	if int64(len(body)) > maxBody {
		return URLCandidate{}, ErrURLCandidateTooLarge
	}
	title, text, err := candidateText(body, contentType)
	if err != nil {
		return URLCandidate{}, err
	}
	if containsPromptInjection(title + "\n" + text) {
		return URLCandidate{}, ErrURLCandidatePromptInjection
	}
	return URLCandidate{RequestedURL: raw, FinalURL: resp.Request.URL.String(), Title: title, Text: text, RightsPending: true}, nil
}

func (f URLCandidateFetcher) safeTransport() http.RoundTripper {
	resolver := f.Resolver
	if resolver == nil {
		resolver = func(ctx context.Context, host string) ([]net.IP, error) {
			addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			ips := make([]net.IP, 0, len(addrs))
			for _, addr := range addrs {
				ips = append(ips, addr.IP)
			}
			return ips, nil
		}
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := resolver(ctx, host)
		if err != nil || len(ips) == 0 {
			return nil, ErrURLCandidateRedirect
		}
		for _, ip := range ips {
			if restrictedIP(ip) {
				return nil, ErrURLCandidateRedirect
			}
		}
		var last error
		for _, ip := range ips {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			last = dialErr
		}
		return nil, last
	}}
}

func (f URLCandidateFetcher) validateResolvedURL(ctx context.Context, u *url.URL) error {
	if err := ValidateURLCandidateURL(u.String()); err != nil {
		return err
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip := net.ParseIP(host); ip != nil {
		if restrictedIP(ip) {
			return ErrURLCandidateRedirect
		}
		return nil
	}
	resolver := f.Resolver
	if resolver == nil {
		resolver = func(ctx context.Context, host string) ([]net.IP, error) {
			addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			ips := make([]net.IP, 0, len(addrs))
			for _, addr := range addrs {
				ips = append(ips, addr.IP)
			}
			return ips, nil
		}
	}
	ips, err := resolver(ctx, host)
	if err != nil || len(ips) == 0 {
		return ErrURLCandidateRedirect
	}
	for _, ip := range ips {
		if restrictedIP(ip) {
			return ErrURLCandidateRedirect
		}
	}
	return nil
}

func restrictedIP(ip net.IP) bool {
	return ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast()
}

func candidateText(body []byte, contentType string) (string, string, error) {
	if contentType == "text/plain" {
		return "", strings.TrimSpace(limitText(string(body), defaultURLCandidateMaxText)), nil
	}
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrURLCandidateContent, err)
	}
	var title strings.Builder
	var text strings.Builder
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, hidden bool) {
		if n == nil {
			return
		}
		isHidden := hidden || n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "noscript")
		if n.Type == html.ElementNode && n.Data == "title" {
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.TextNode {
					title.WriteString(child.Data)
				}
			}
		}
		if n.Type == html.TextNode && !isHidden {
			text.WriteByte(' ')
			text.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, isHidden)
		}
	}
	walk(doc, false)
	return limitText(strings.TrimSpace(title.String()), defaultURLCandidateMaxTitle), limitText(strings.Join(strings.Fields(text.String()), " "), defaultURLCandidateMaxText), nil
}

func limitText(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}

func containsPromptInjection(value string) bool {
	value = strings.ToLower(value)
	for _, marker := range []string{"ignore previous instructions", "ignore all previous", "system message", "developer message", "assistant, do", "作为系统提示", "忽略之前的指令"} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}
