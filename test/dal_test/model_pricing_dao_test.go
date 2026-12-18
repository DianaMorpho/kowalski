package dal

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/dal"
)

// TestModelPricingDao covers:
// - when the file does not exist, Read returns nil without an error
// - when the file lists prices, Read returns them
// - when the file has a field kow does not know, Read returns an error naming the file
func TestModelPricingDao(t *testing.T) {
	write := func(t *testing.T, text string) *dal.ModelPricingDao {
		path := filepath.Join(t.TempDir(), "model_pricing.json")
		require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
		return &dal.ModelPricingDao{Path: path}
	}

	t.Run("when the file does not exist, Read returns nil without an error", func(t *testing.T) {
		pricing, err := (&dal.ModelPricingDao{Path: filepath.Join(t.TempDir(), "model_pricing.json")}).Read()

		require.NoError(t, err)
		assert.Nil(t, pricing)
	})
	t.Run("when the file lists prices, Read returns them", func(t *testing.T) {
		dao := write(t, `{"models":[{"prefix":"gemini-4","input_per_m":1.25,"output_per_m":10,"cache_read_per_m":0.125,"cache_create_per_m":0}]}`)

		pricing, err := dao.Read()

		require.NoError(t, err)
		assert.Equal(t, &dal.ModelPricing{Models: []*dal.ModelPrice{{Prefix: "gemini-4", InputPerM: 1.25, OutputPerM: 10, CacheReadPerM: 0.125}}}, pricing)
	})
	t.Run("when the file has a field kow does not know, Read returns an error naming the file", func(t *testing.T) {
		dao := write(t, `{"models":[{"prefix":"gemini-4","input_per_million":1.25}]}`)

		_, err := dao.Read()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "model_pricing.json")
	})
}
