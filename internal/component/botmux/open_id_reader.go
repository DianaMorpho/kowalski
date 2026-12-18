package botmux

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	identityTypeUser = "user"
	identityTypeBot  = "bot"
)

type botInfo struct {
	BotOpenID string `json:"botOpenId"`
}

// allowedUsers maps each allowed user of one bot app, by email or union id, to the open id the app gives that user.
type allowedUsers struct {
	OpenIDMap map[string]string `json:"map"`
}

// identity is someone one bot app has seen; only the app's allowed users come with an email.
type identity struct {
	OpenID string `json:"openId"`
	Type   string `json:"type"`
	Email  string `json:"email"`
}

// userLink ties a key botmux knows a user by, an email or a union id, to the open id one bot app gives that user.
type userLink struct {
	key    string
	openID string
}

type OpenIDReader struct {
	DataDir string
}

func NewOpenIDReader() (*OpenIDReader, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home dir: %w", err)
	}
	return &OpenIDReader{DataDir: filepath.Join(home, ".botmux", "data")}, nil
}

// ReadBotOpenIDs returns the open ids the bot app gives the other bots it has seen in its chats, by bot name; a mention
// the app's bot posts needs these, not the ids the bots' own apps give them.
func (r *OpenIDReader) ReadBotOpenIDs(appID string) (map[string]string, error) {
	openIDMap := map[string]string{}
	if err := readJSON(filepath.Join(r.DataDir, "bot-openids-"+filepath.Base(appID)+".json"), &openIDMap); err != nil {
		return nil, err
	}
	return openIDMap, nil
}

func (r *OpenIDReader) Read(userOpenID string) (*model.KnownOpenIDs, error) {
	appIdentities, err := readJSONFiles[[]identity](filepath.Join(r.DataDir, "identities-*.json"))
	if err != nil {
		return nil, err
	}
	identities := slices.Concat(appIdentities...)
	botOpenIDs, err := r.readBotOpenIDs(identities)
	if err != nil {
		return nil, err
	}
	userOpenIDs, err := r.readUserOpenIDs(userOpenID, identities)
	if err != nil {
		return nil, err
	}
	return &model.KnownOpenIDs{UserOpenIDs: userOpenIDs, BotOpenIDs: botOpenIDs}, nil
}

// ReadAppUserOpenID returns the open id the bot app gives the user of userOpenID, which is the open id another app gives
// the user, by the email or union id botmux recorded for both; empty when botmux recorded none. Without userOpenID, the
// user is the app's only allowed user.
func (r *OpenIDReader) ReadAppUserOpenID(appID, userOpenID string) (string, error) {
	var appUsers allowedUsers
	if err := readJSON(filepath.Join(r.DataDir, "allowed-users-cache-"+filepath.Base(appID)+".json"), &appUsers); err != nil {
		return "", err
	}
	appOpenIDs := compactOpenIDs(slices.Collect(maps.Values(appUsers.OpenIDMap)))
	if userOpenID == "" {
		if len(appOpenIDs) == 1 {
			return appOpenIDs[0], nil
		}
		return "", nil
	}
	known, err := r.Read(userOpenID)
	if err != nil {
		return "", err
	}
	openID, _ := xslices.Find(appOpenIDs, known.IsUser)
	return openID, nil
}

func (r *OpenIDReader) readBotOpenIDs(identities []identity) ([]string, error) {
	var infos []botInfo
	if err := readJSON(filepath.Join(r.DataDir, "bots-info.json"), &infos); err != nil {
		return nil, err
	}
	openIDs := xslices.Map(infos, func(info botInfo) string { return info.BotOpenID })
	nameMaps, err := readJSONFiles[map[string]string](filepath.Join(r.DataDir, "bot-openids-*.json"))
	if err != nil {
		return nil, err
	}
	for _, nameMap := range nameMaps {
		openIDs = append(openIDs, slices.Collect(maps.Values(nameMap))...)
	}
	for _, seen := range identities {
		if seen.Type == identityTypeBot {
			openIDs = append(openIDs, seen.OpenID)
		}
	}
	return compactOpenIDs(openIDs), nil
}

func (r *OpenIDReader) readUserOpenIDs(userOpenID string, identities []identity) ([]string, error) {
	appUsers, err := readJSONFiles[allowedUsers](filepath.Join(r.DataDir, "allowed-users-cache-*.json"))
	if err != nil {
		return nil, err
	}
	var links []userLink
	for _, users := range appUsers {
		for key, openID := range users.OpenIDMap {
			links = append(links, userLink{key: key, openID: openID})
		}
	}
	for _, seen := range identities {
		if seen.Type == identityTypeUser && seen.Email != "" {
			links = append(links, userLink{key: seen.Email, openID: seen.OpenID})
		}
	}
	links = xslices.Filter(links, func(link userLink) bool { return link.key != "" && link.openID != "" })
	if userOpenID == "" {
		return compactOpenIDs(xslices.Map(links, func(link userLink) string { return link.openID })), nil
	}
	return compactOpenIDs(followUserLinks(links, userOpenID)), nil
}

// followUserLinks collects the open ids reachable from userOpenID, since a link sharing an open id or a key with
// a reached one belongs to the same user.
func followUserLinks(links []userLink, userOpenID string) []string {
	openIDMap := map[string]bool{userOpenID: true}
	keyMap := map[string]bool{}
	for grown := true; grown; {
		grown = false
		for _, link := range links {
			if openIDMap[link.openID] == keyMap[link.key] {
				continue
			}
			openIDMap[link.openID], keyMap[link.key], grown = true, true, true
		}
	}
	return slices.Collect(maps.Keys(openIDMap))
}

func compactOpenIDs(openIDs []string) []string {
	openIDs = xslices.Uniq(xslices.Filter(openIDs, func(openID string) bool { return openID != "" }))
	slices.Sort(openIDs)
	return openIDs
}

func readJSONFiles[T any](pattern string) ([]T, error) {
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", pattern, err)
	}
	list := make([]T, 0, len(paths))
	for _, path := range paths {
		var value T
		if err := readJSON(path, &value); err != nil {
			return nil, err
		}
		list = append(list, value)
	}
	return list, nil
}

func readJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}
