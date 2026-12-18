package dal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// BotProfilesDao reads $KOWALSKI_HOME/bot_profiles.json: a list of bot profiles, or an object whose bot_profiles is
// that list, as config.json holds it.
type BotProfilesDao struct {
	Path string
}

type botProfilesFile struct {
	BotProfiles []*BotProfile `json:"bot_profiles"`
}

// Read returns nil when the file does not exist, and an error when a profile has a field kow does not know.
func (d *BotProfilesDao) Read() ([]*BotProfile, error) {
	data, err := os.ReadFile(d.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", d.Path, err)
	}
	data = bytes.TrimSpace(data)
	if bytes.HasPrefix(data, []byte("[")) {
		var list []*BotProfile
		if err := decodeStrict(data, &list); err != nil {
			return nil, fmt.Errorf("read %s: %w", d.Path, err)
		}
		return list, nil
	}
	var file botProfilesFile
	if err := decodeStrict(data, &file); err != nil {
		return nil, fmt.Errorf("read %s: %w", d.Path, err)
	}
	return file.BotProfiles, nil
}

func decodeStrict(data []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}
