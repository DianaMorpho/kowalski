package model

import "errors"

var (
	// ErrBackendSwitchNotConfigured is returned when no backend_switch_cmd is configured.
	ErrBackendSwitchNotConfigured = errors.New("no backend switch command is set: backend_switch_cmd in config.json names one")
	// ErrBackendSwitchFailed is returned when the configured backend switch command exits with an error or bad output.
	ErrBackendSwitchFailed = errors.New("backend switch command failed")
	// ErrBadBackendProfile is returned when a switch request names no profile.
	ErrBadBackendProfile = errors.New("profile is required")
)

// BackendProfile describes one selectable LLM backend profile exposed by backend_switch_cmd.
type BackendProfile struct {
	ID          string
	Label       string
	Description string
}

// BackendStatus reports the currently active profile and all selectable profiles.
type BackendStatus struct {
	Active   string
	Daemon   string
	Deputy   string
	Note     string
	Profiles []*BackendProfile
}

// BackendSwitchResult reports the outcome of switching to a target profile.
type BackendSwitchResult struct {
	OK         bool
	Active     string
	Restarting bool
	Message    string
}
