package dashboardauth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/google/renameio/v2"
)

const (
	TokenFileName = ".dashboard-token"
	PortFileName  = ".dashboard-port"

	tokenBytes = 32
	fileMode   = 0o600
	dirMode    = 0o700
)

// ErrNoPort says the dashboard of this Kowalski home never started.
var ErrNoPort = errors.New("the dashboard has not started yet")

// Store keeps the dashboard's login token and the port it last listened on in the Kowalski home, readable only by the
// user, so that the login link stays the same across restarts of kow run until the token is rotated.
type Store struct {
	Dir string
}

func (s Store) TokenPath() string {
	return filepath.Join(s.Dir, TokenFileName)
}

func (s Store) PortPath() string {
	return filepath.Join(s.Dir, PortFileName)
}

// Token returns the stored token, and stores a new one when there is none or the file does not hold one.
func (s Store) Token() (string, error) {
	token, err := s.ReadToken()
	if errors.Is(err, fs.ErrNotExist) || (err == nil && token == "") {
		return s.Rotate()
	}
	return token, err
}

// ReadToken returns the stored token, empty when the file holds none, or fs.ErrNotExist when there is no file.
func (s Store) ReadToken() (string, error) {
	data, err := os.ReadFile(s.TokenPath())
	if err != nil {
		return "", fmt.Errorf("read dashboard token: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if len(token) < tokenBytes {
		return "", nil
	}
	return token, nil
}

// Rotate stores a new random token, which logs out every browser that used the old one.
func (s Store) Rotate() (string, error) {
	data := make([]byte, tokenBytes)
	if _, err := rand.Read(data); err != nil {
		return "", fmt.Errorf("make dashboard token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(data)
	if err := s.write(s.TokenPath(), token); err != nil {
		return "", fmt.Errorf("store dashboard token: %w", err)
	}
	return token, nil
}

// Port returns the port the dashboard last listened on, or ErrNoPort.
func (s Store) Port() (int, error) {
	data, err := os.ReadFile(s.PortPath())
	if errors.Is(err, fs.ErrNotExist) {
		return 0, ErrNoPort
	}
	if err != nil {
		return 0, fmt.Errorf("read dashboard port: %w", err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || port <= 0 || port > 65535 {
		return 0, fmt.Errorf("%w: %s holds %q", ErrNoPort, s.PortPath(), strings.TrimSpace(string(data)))
	}
	return port, nil
}

func (s Store) SavePort(port int) error {
	if err := s.write(s.PortPath(), strconv.Itoa(port)); err != nil {
		return fmt.Errorf("store dashboard port: %w", err)
	}
	return nil
}

func (s Store) write(path, text string) error {
	if err := os.MkdirAll(s.Dir, dirMode); err != nil {
		return err
	}
	return renameio.WriteFile(path, []byte(text+"\n"), fileMode)
}

// SameToken compares tokens in constant time, so how long a wrong guess takes does not tell how much of it was right.
func SameToken(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
