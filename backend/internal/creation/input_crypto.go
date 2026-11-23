package creation

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
)

func (s *Service) WithInputConfig(key []byte, ports InputPorts) (*Service, error) {
	if len(key) != 32 {
		return nil, errors.New("CREATION_DRAFT_KEY must decode to exactly 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	copy := *s
	copy.inputs = &privateInputs{cipher: aead, ports: ports}
	return &copy, nil
}

// InputConfigFromEnv does not invent a key or fall back to plaintext storage.
func (s *Service) InputConfigFromEnv(ports InputPorts) (*Service, error) {
	encoded := os.Getenv("CREATION_DRAFT_KEY")
	if encoded == "" {
		return s, nil
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.New("CREATION_DRAFT_KEY must be base64 encoded")
	}
	return s.WithInputConfig(key, ports)
}

func (s *Service) inputsEnabled() bool {
	return s != nil && s.inputs != nil && s.inputs.cipher != nil && s.inputs.ports.Within != nil
}
func inputAAD(wid, uid, id, revision string) []byte {
	raw, _ := json.Marshal([]string{"creation-draft-v1", "merchant", wid, uid, id, revision})
	return raw
}
func (s *Service) sealInput(wid, uid, id, revision string, raw []byte) ([]byte, error) {
	nonce := make([]byte, s.inputs.cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, ErrUnavailable
	}
	return s.inputs.cipher.Seal(nonce, nonce, raw, inputAAD(wid, uid, id, revision)), nil
}
func (s *Service) openInput(wid, uid, id, revision string, encrypted []byte) ([]byte, error) {
	n := s.inputs.cipher.NonceSize()
	if len(encrypted) < n {
		return nil, ErrUnavailable
	}
	raw, err := s.inputs.cipher.Open(nil, encrypted[:n], encrypted[n:], inputAAD(wid, uid, id, revision))
	if err != nil {
		return nil, ErrUnavailable
	}
	return raw, nil
}
