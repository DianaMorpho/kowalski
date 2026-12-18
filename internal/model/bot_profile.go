package model

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// BotProfile is a bot Kowalski can hand a task to: who it is and what it is good at.
type BotProfile struct {
	BotAppID string
	Name     string
	// OpenID is the bot's open id in the app of the Kowalski bot: a mention the Kowalski bot posts needs that one, not
	// the id the bot's own app gives it.
	OpenID            string
	Harness           string
	Provider          string
	Strengths         []string
	Description       string
	DefaultWorkingDir string
	// SkipGrant is set for a bot whose botmux daemon runs on another host, where kow can not let the Kowalski bot talk
	// to it; that host must allow the Kowalski bot itself.
	SkipGrant bool
}

// DisplayName is the name, or the app id of a bot without one.
func (p *BotProfile) DisplayName() string {
	return cmp.Or(p.Name, p.BotAppID)
}

// Matches says whether ref names the bot, by its app id or, ignoring case, its name.
func (p *BotProfile) Matches(ref string) bool {
	ref = strings.TrimSpace(ref)
	return ref != "" && (ref == p.BotAppID || strings.EqualFold(ref, p.Name))
}

func (p *BotProfile) Equal(other *BotProfile) bool {
	return p.BotAppID == other.BotAppID && p.Name == other.Name && p.OpenID == other.OpenID && p.Harness == other.Harness &&
		p.Provider == other.Provider && slices.Equal(p.Strengths, other.Strengths) && p.Description == other.Description &&
		p.DefaultWorkingDir == other.DefaultWorkingDir && p.SkipGrant == other.SkipGrant
}

// FindBotProfile returns the profile ref names, or ErrUnknownBot listing the bots there are.
func FindBotProfile(profiles []*BotProfile, ref string) (*BotProfile, error) {
	if profile, found := findProfile(profiles, ref); found {
		return profile, nil
	}
	names := make([]string, 0, len(profiles))
	for _, profile := range profiles {
		names = append(names, profile.DisplayName())
	}
	return nil, fmt.Errorf("%w: %q, use one of %s", ErrUnknownBot, strings.TrimSpace(ref), strings.Join(names, ", "))
}

func findProfile(profiles []*BotProfile, ref string) (*BotProfile, bool) {
	for _, profile := range profiles {
		if profile.Matches(ref) {
			return profile, true
		}
	}
	return nil, false
}

// ValidateBotProfiles checks that each profile has an app id, that no two share an app id or a name, and that a default
// working directory is absolute.
func ValidateBotProfiles(profiles []*BotProfile) error {
	appIDs, names := map[string]bool{}, map[string]bool{}
	for _, profile := range profiles {
		name := strings.ToLower(profile.Name)
		switch {
		case profile.BotAppID == "":
			return fmt.Errorf("%w: bot %q has no bot_app_id", ErrBadBotProfile, profile.Name)
		case appIDs[profile.BotAppID]:
			return fmt.Errorf("%w: bot_app_id %s is listed twice", ErrBadBotProfile, profile.BotAppID)
		case name != "" && names[name]:
			return fmt.Errorf("%w: name %q is listed twice", ErrBadBotProfile, profile.Name)
		case profile.DefaultWorkingDir != "" && !filepath.IsAbs(profile.DefaultWorkingDir):
			return fmt.Errorf("%w: default_working_dir of %s must be an absolute path", ErrBadBotProfile, profile.DisplayName())
		}
		appIDs[profile.BotAppID], names[name] = true, name != ""
	}
	return nil
}

// TakeOpenID gives a profile without an open id the one the Kowalski bot's app gives the bot of that name, as botmux
// records it by bot name, and returns ErrNoOpenID when there is none.
func (p *BotProfile) TakeOpenID(openIDMap map[string]string) error {
	if p.OpenID != "" {
		return nil
	}
	for name, openID := range openIDMap {
		if p.Name != "" && strings.EqualFold(strings.TrimSpace(name), p.Name) {
			p.OpenID = openID
			return nil
		}
	}
	return fmt.Errorf("%w: %s", ErrNoOpenID, p.DisplayName())
}
