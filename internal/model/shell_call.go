package model

type ShellCall struct {
	ID               string
	Command          string
	Output           string
	WorkingDirectory string
}
