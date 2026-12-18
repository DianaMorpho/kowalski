package dal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// ModelPricing is $KOWALSKI_HOME/model_pricing.json: the prices the user gives models, in USD per million tokens.
type ModelPricing struct {
	Models []*ModelPrice `json:"models"`
}

type ModelPrice struct {
	Prefix          string  `json:"prefix"`
	InputPerM       float64 `json:"input_per_m"`
	OutputPerM      float64 `json:"output_per_m"`
	CacheReadPerM   float64 `json:"cache_read_per_m"`
	CacheCreatePerM float64 `json:"cache_create_per_m"`
}

type ModelPricingDao struct {
	Path string
}

// Read returns nil when the file does not exist, and an error when it has a field kow does not know, so a misspelled
// key does not go unnoticed.
func (d *ModelPricingDao) Read() (*ModelPricing, error) {
	data, err := os.ReadFile(d.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", d.Path, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var pricing ModelPricing
	if err := decoder.Decode(&pricing); err != nil {
		return nil, fmt.Errorf("read %s: %w", d.Path, err)
	}
	return &pricing, nil
}
