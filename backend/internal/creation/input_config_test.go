package creation

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestInputKeyConfigurationHasNoImplicitFallback(t *testing.T) {
	s := New(nil, nil)
	t.Setenv("CREATION_DRAFT_KEY", "")
	got, err := s.InputConfigFromEnv(InputPorts{})
	if err != nil || got != s || got.inputsEnabled() {
		t.Fatal("unset key enabled inputs", err)
	}
	for _, value := range []string{"not-base64", base64.StdEncoding.EncodeToString([]byte("too short"))} {
		t.Setenv("CREATION_DRAFT_KEY", value)
		if _, err := s.InputConfigFromEnv(InputPorts{}); err == nil {
			t.Fatal("invalid key accepted")
		}
	}
	t.Setenv("CREATION_DRAFT_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("K", 32))))
	got, err = s.InputConfigFromEnv(InputPorts{})
	if err != nil || got.inputs == nil || s.inputs != nil {
		t.Fatal("configuration mutated structural service", err)
	}
	if got.inputsEnabled() {
		t.Fatal("configured key replaced authentication")
	}
}

func TestPrivateInputCipherBindsEveryScopeAndUsesFreshNonce(t *testing.T) {
	s, err := New(nil, nil).WithInputConfig([]byte(strings.Repeat("K", 32)), InputPorts{})
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"prompt":"synthetic private input"}`)
	one, err := s.sealInput("workspace", "user", "draft", "1", raw)
	if err != nil {
		t.Fatal(err)
	}
	two, err := s.sealInput("workspace", "user", "draft", "1", raw)
	if err != nil || bytes.Equal(one, two) {
		t.Fatal("nonce reused", err)
	}
	decoded, err := s.openInput("workspace", "user", "draft", "1", one)
	if err != nil || !bytes.Equal(decoded, raw) {
		t.Fatal(err)
	}
	for _, scope := range [][4]string{{"other", "user", "draft", "1"}, {"workspace", "other", "draft", "1"}, {"workspace", "user", "other", "1"}, {"workspace", "user", "draft", "2"}} {
		if _, err := s.openInput(scope[0], scope[1], scope[2], scope[3], one); !errors.Is(err, ErrUnavailable) {
			t.Fatal("cipher accepted changed scope", scope, err)
		}
	}
	one[len(one)-1] ^= 1
	if _, err := s.openInput("workspace", "user", "draft", "1", one); !errors.Is(err, ErrUnavailable) {
		t.Fatal("tampered body accepted", err)
	}
}
