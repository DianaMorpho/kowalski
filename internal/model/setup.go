package model

import "slices"

type SetupStatus string

const (
	// SetupOK is in place.
	SetupOK SetupStatus = "ok"
	// SetupPending is what kow setup install does.
	SetupPending SetupStatus = "pending"
	// SetupBlocked needs the user to do something first; Fix says what.
	SetupBlocked SetupStatus = "blocked"
	// SetupSkipped is not needed on this host.
	SetupSkipped SetupStatus = "skipped"
)

// SetupStep is one stage of kow setup install, in the order install runs them.
type SetupStep string

const (
	SetupStepCLI     SetupStep = "cli"
	SetupStepConfig  SetupStep = "config"
	SetupStepData    SetupStep = "data"
	SetupStepNotes   SetupStep = "notes"
	SetupStepHooks   SetupStep = "hooks"
	SetupStepService SetupStep = "service"
	SetupStepRunLog  SetupStep = "run-log"
)

type SetupItem struct {
	Step   SetupStep
	Name   string
	Status SetupStatus
	Detail string
	Fix    string
}

// SetupRequest is what kow setup works toward: the config to store, and whether to run kow run as a service.
type SetupRequest struct {
	Config  *Config
	Service bool
}

type SetupReport struct {
	Items []*SetupItem
	// Changes lists what kow setup install or reset changed, in order.
	Changes []string
	// StoppedBefore is the step install did not run because an item of an earlier step is blocked; empty when install
	// ran every step.
	StoppedBefore SetupStep
}

func (r *SetupReport) Add(step SetupStep, name string, status SetupStatus, detail, fix string) {
	r.Items = append(r.Items, &SetupItem{Step: step, Name: name, Status: status, Detail: detail, Fix: fix})
}

func (r *SetupReport) Blocked(steps ...SetupStep) bool {
	return slices.ContainsFunc(r.Items, func(item *SetupItem) bool {
		return item.Status == SetupBlocked && slices.Contains(steps, item.Step)
	})
}

func (r *SetupReport) Pending(step SetupStep, name string) bool {
	return r.Has(step, name, SetupPending)
}

func (r *SetupReport) Has(step SetupStep, name string, status SetupStatus) bool {
	return slices.ContainsFunc(r.Items, func(item *SetupItem) bool {
		return item.Status == status && item.Step == step && item.Name == name
	})
}
