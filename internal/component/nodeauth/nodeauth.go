package nodeauth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/renameio/v2"
)

const (
	TokenFileName = "node.token"

	tokenBytes = 32
	fileMode   = 0o600
	dirMode    = 0o700
)

// ErrNoToken says the file holds no token.
var ErrNoToken = errors.New("the token file holds no token")

// Store keeps the token the kow nodes on other machines show the node API, in the Kowalski home of the hub, readable
// only by the user. It is not the dashboard's token: a node never gets into the dashboard.
type Store struct {
	Dir string
}

func (s Store) TokenPath() string {
	return filepath.Join(s.Dir, TokenFileName)
}

// Token returns the stored token, and stores a new one when there is none.
func (s Store) Token() (string, error) {
	token, err := s.ReadToken()
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrNoToken) {
		return s.Rotate()
	}
	return token, err
}

// ReadToken returns the stored token, fs.ErrNotExist when there is no file, or ErrNoToken.
func (s Store) ReadToken() (string, error) {
	return ReadTokenFile(s.TokenPath())
}

// Rotate stores a new random token; the nodes with the old one are refused from the next request on.
func (s Store) Rotate() (string, error) {
	data := make([]byte, tokenBytes)
	if _, err := rand.Read(data); err != nil {
		return "", fmt.Errorf("make node token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(data)
	if err := os.MkdirAll(s.Dir, dirMode); err != nil {
		return "", fmt.Errorf("store node token: %w", err)
	}
	if err := renameio.WriteFile(s.TokenPath(), []byte(token+"\n"), fileMode); err != nil {
		return "", fmt.Errorf("store node token: %w", err)
	}
	return token, nil
}

// ReadTokenFile reads a token file, as a node reads the copy of the hub's token it was given.
func ReadTokenFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read node token: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if len(token) < tokenBytes {
		return "", fmt.Errorf("%w: %s", ErrNoToken, path)
	}
	return token, nil
}

// SameToken compares tokens in constant time, so how long a wrong guess takes does not tell how much of it was right.
func SameToken(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
