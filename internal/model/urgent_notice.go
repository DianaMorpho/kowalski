package model

import "strings"

// UrgentNotice tells the user about an urgent decision: on the desktop, and through botmux when the user turned it on.
type UrgentNotice struct {
	Headline     string
	SessionTitle string
	Description  string
	Link         string
	// RequestID is the same for every notice of one decision item, so a channel that sees it twice sends once.
	RequestID string
}

// Text is the whole notice as one message.
func (n *UrgentNotice) Text() string {
	heading := n.Headline
	if n.SessionTitle != "" {
		heading += "\n" + sessionTitleLabel + n.SessionTitle
	}
	parts := []string{heading, n.Description}
	if n.Link != "" {
		parts = append(parts, messageLinkLabel+n.Link)
	}
	var kept []string
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, "\n\n")
}
