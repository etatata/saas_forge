package creation

import (
	"errors"
	"testing"
)

func TestValidateURLCandidateURLAllowsPublicHTTPSWithoutCredentials(t *testing.T) {
	for _, raw := range []string{"https://shop.example.test/product", "https://example.com:443/path?q=1"} {
		if err := ValidateURLCandidateURL(raw); err != nil {
			t.Fatalf("%s rejected: %v", raw, err)
		}
	}
}

func TestValidateURLCandidateURLRejectsRestrictedSources(t *testing.T) {
	for _, raw := range []string{
		"http://example.com/product",
		"https://user:secret@example.com/product",
		"https://localhost/product",
		"https://127.0.0.1/product",
		"https://10.0.0.4/product",
		"https://192.168.1.4/product",
		"https://[::1]/product",
		"https://example.local/product",
		"https://example.com/product#private",
		"not a url",
	} {
		if err := ValidateURLCandidateURL(raw); err == nil {
			t.Fatalf("restricted source accepted: %s", raw)
		}
	}
	if !errors.Is(ValidateURLCandidateURL("https://127.0.0.1/product"), ErrURLCandidateRestricted) {
		t.Fatal("restricted source lost stable error")
	}
}
