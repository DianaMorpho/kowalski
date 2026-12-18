package xslices

import (
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

func isEven(n int) bool { return n%2 == 0 }

// TestMapAndFilter covers:
// - when mapping, keeps the order and the length
// - when filtering, keeps the matching elements in order and Reject keeps the rest
// - when partitioning, returns the kept elements then the rest
// - when FilterMap is given, keeps only the mapped elements the function accepts
// - when FlatMap is given, concatenates the slices in order
func TestMapAndFilter(t *testing.T) {
	t.Run("when mapping, keeps the order and the length", func(t *testing.T) {
		assert.Equal(t, []string{"1", "2", "3"}, xslices.Map([]int{1, 2, 3}, strconv.Itoa))
	})
	t.Run("when filtering, keeps the matching elements in order and Reject keeps the rest", func(t *testing.T) {
		assert.Equal(t, []int{2, 4}, xslices.Filter([]int{1, 2, 3, 4}, isEven))
		assert.Equal(t, []int{1, 3}, xslices.Reject([]int{1, 2, 3, 4}, isEven))
	})
	t.Run("when partitioning, returns the kept elements then the rest", func(t *testing.T) {
		kept, rest := xslices.Partition([]int{1, 2, 3, 4}, isEven)

		assert.Equal(t, []int{2, 4}, kept)
		assert.Equal(t, []int{1, 3}, rest)
	})
	t.Run("when FilterMap is given, keeps only the mapped elements the function accepts", func(t *testing.T) {
		got := xslices.FilterMap([]int{1, 2, 3}, func(n int) (string, bool) { return strconv.Itoa(n * 10), n != 2 })

		assert.Equal(t, []string{"10", "30"}, got)
	})
	t.Run("when FlatMap is given, concatenates the slices in order", func(t *testing.T) {
		got := xslices.FlatMap([]int{1, 2}, func(n int) []int { return []int{n, n} })

		assert.Equal(t, []int{1, 1, 2, 2}, got)
	})
}

// TestTryMap covers:
// - when every call succeeds, returns all mapped elements
// - when a call fails, returns its error and no elements
func TestTryMap(t *testing.T) {
	t.Run("when every call succeeds, returns all mapped elements", func(t *testing.T) {
		got, err := xslices.TryMap([]string{"1", "2"}, strconv.Atoi)

		require.NoError(t, err)
		assert.Equal(t, []int{1, 2}, got)
	})
	t.Run("when a call fails, returns its error and no elements", func(t *testing.T) {
		boom := errors.New("boom")

		got, err := xslices.TryMap([]int{1, 2}, func(n int) (int, error) {
			if n == 2 {
				return 0, boom
			}
			return n, nil
		})

		assert.ErrorIs(t, err, boom)
		assert.Nil(t, got)
	})
}

// TestAggregates covers:
// - when counting and summing, uses the function on each element
// - when CountValuesBy is given, counts the elements per key
// - when All is given an empty slice, returns true
func TestAggregates(t *testing.T) {
	t.Run("when counting and summing, uses the function on each element", func(t *testing.T) {
		assert.Equal(t, 2, xslices.CountBy([]int{1, 2, 3, 4}, isEven))
		assert.Equal(t, 20, xslices.SumBy([]int{1, 2, 3, 4}, func(n int) int { return n * 2 }))
	})
	t.Run("when CountValuesBy is given, counts the elements per key", func(t *testing.T) {
		assert.Equal(t, map[bool]int{true: 2, false: 1}, xslices.CountValuesBy([]int{1, 2, 4}, isEven))
	})
	t.Run("when All is given an empty slice, returns true", func(t *testing.T) {
		assert.True(t, xslices.All([]int{}, isEven))
		assert.False(t, xslices.All([]int{2, 3}, isEven))
	})
}

// TestMaps covers:
// - when ToMap meets a repeated key, keeps the last value
// - when GroupBy is given, keeps the order inside each group
func TestMaps(t *testing.T) {
	t.Run("when ToMap meets a repeated key, keeps the last value", func(t *testing.T) {
		got := xslices.ToMap([]string{"a1", "b1", "a2"}, func(s string) (byte, string) { return s[0], s })

		assert.Equal(t, map[byte]string{'a': "a2", 'b': "b1"}, got)
	})
	t.Run("when GroupBy is given, keeps the order inside each group", func(t *testing.T) {
		got := xslices.GroupBy([]int{1, 2, 3, 4}, isEven)

		assert.Equal(t, map[bool][]int{true: {2, 4}, false: {1, 3}}, got)
	})
}

// TestSets covers:
// - when Uniq is given repeats, keeps the first of each in order
// - when Intersect is given, keeps the elements of the first slice the second has, without repeats
func TestSets(t *testing.T) {
	t.Run("when Uniq is given repeats, keeps the first of each in order", func(t *testing.T) {
		assert.Equal(t, []string{"b", "a"}, xslices.Uniq([]string{"b", "a", "b"}))
	})
	t.Run("when Intersect is given, keeps the elements of the first slice the second has, without repeats", func(t *testing.T) {
		assert.Equal(t, []int{3, 1}, xslices.Intersect([]int{3, 1, 3, 2}, []int{1, 3}))
	})
}

// TestPick covers:
// - when Take asks for more than there are, returns them all, and a negative count returns none
// - when Find, Last, MaxBy or MinBy get an empty slice, report not found
// - when MaxBy and MinBy meet ties, return the first of them
// - when Find matches, returns the first match
func TestPick(t *testing.T) {
	t.Run("when Take asks for more than there are, returns them all, and a negative count returns none", func(t *testing.T) {
		assert.Equal(t, []int{1, 2}, xslices.Take([]int{1, 2}, 5))
		assert.Equal(t, []int{1}, xslices.Take([]int{1, 2}, 1))
		assert.Empty(t, xslices.Take([]int{1, 2}, -1))
	})
	t.Run("when Find, Last, MaxBy or MinBy get an empty slice, report not found", func(t *testing.T) {
		less := func(a, b int) bool { return a < b }
		_, found := xslices.Find([]int{}, isEven)
		assert.False(t, found)
		_, found = xslices.Last([]int{})
		assert.False(t, found)
		_, found = xslices.MaxBy([]int{}, less)
		assert.False(t, found)
		_, found = xslices.MinBy([]int{}, less)
		assert.False(t, found)
	})
	t.Run("when MaxBy and MinBy meet ties, return the first of them", func(t *testing.T) {
		type pair struct{ key, n int }
		s := []pair{{1, 5}, {2, 9}, {3, 9}, {4, 1}, {5, 1}}
		less := func(a, b pair) bool { return a.n < b.n }

		maximum, _ := xslices.MaxBy(s, less)
		minimum, _ := xslices.MinBy(s, less)

		assert.Equal(t, 2, maximum.key)
		assert.Equal(t, 4, minimum.key)
	})
	t.Run("when Find matches, returns the first match", func(t *testing.T) {
		got, found := xslices.Find([]int{1, 4, 6}, isEven)

		assert.True(t, found)
		assert.Equal(t, 4, got)
	})
}
