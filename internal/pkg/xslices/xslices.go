// Package xslices holds the slice helpers the standard slices package lacks.
package xslices

type Number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 |
		~float32 | ~float64
}

func Map[F, T any](s []F, f func(F) T) []T {
	out := make([]T, len(s))
	for i, v := range s {
		out[i] = f(v)
	}
	return out
}

func TryMap[F, T any](s []F, f func(F) (T, error)) ([]T, error) {
	out := make([]T, 0, len(s))
	for _, v := range s {
		mapped, err := f(v)
		if err != nil {
			return nil, err
		}
		out = append(out, mapped)
	}
	return out, nil
}

func FilterMap[F, T any](s []F, f func(F) (T, bool)) []T {
	out := make([]T, 0, len(s))
	for _, v := range s {
		if mapped, ok := f(v); ok {
			out = append(out, mapped)
		}
	}
	return out
}

func FlatMap[F, T any](s []F, f func(F) []T) []T {
	var out []T
	for _, v := range s {
		out = append(out, f(v)...)
	}
	return out
}

func Filter[T any](s []T, f func(T) bool) []T {
	out := make([]T, 0, len(s))
	for _, v := range s {
		if f(v) {
			out = append(out, v)
		}
	}
	return out
}

func Reject[T any](s []T, f func(T) bool) []T {
	return Filter(s, func(v T) bool { return !f(v) })
}

// Partition returns the elements f keeps, then the rest, each in their order.
func Partition[T any](s []T, f func(T) bool) ([]T, []T) {
	return Filter(s, f), Reject(s, f)
}

func All[T any](s []T, f func(T) bool) bool {
	for _, v := range s {
		if !f(v) {
			return false
		}
	}
	return true
}

func CountBy[T any](s []T, f func(T) bool) int {
	n := 0
	for _, v := range s {
		if f(v) {
			n++
		}
	}
	return n
}

func CountValuesBy[T any, K comparable](s []T, f func(T) K) map[K]int {
	out := map[K]int{}
	for _, v := range s {
		out[f(v)]++
	}
	return out
}

func SumBy[T any, N Number](s []T, f func(T) N) N {
	var sum N
	for _, v := range s {
		sum += f(v)
	}
	return sum
}

// ToMap keeps the last value when two elements give the same key.
func ToMap[T any, K comparable, V any](s []T, f func(T) (K, V)) map[K]V {
	out := make(map[K]V, len(s))
	for _, v := range s {
		key, value := f(v)
		out[key] = value
	}
	return out
}

func GroupBy[T any, K comparable](s []T, f func(T) K) map[K][]T {
	out := map[K][]T{}
	for _, v := range s {
		key := f(v)
		out[key] = append(out[key], v)
	}
	return out
}

// Uniq keeps the first of equal elements, in their order.
func Uniq[T comparable](s []T) []T {
	seen := make(map[T]struct{}, len(s))
	out := make([]T, 0, len(s))
	for _, v := range s {
		if _, found := seen[v]; found {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// Intersect returns the elements of a that b also has, without repeats, in the order of a.
func Intersect[T comparable](a, b []T) []T {
	inB := make(map[T]struct{}, len(b))
	for _, v := range b {
		inB[v] = struct{}{}
	}
	return Uniq(Filter(a, func(v T) bool {
		_, found := inB[v]
		return found
	}))
}

// Take returns the first n elements, or all of them when there are fewer.
func Take[T any](s []T, n int) []T {
	return s[:min(max(n, 0), len(s))]
}

func Find[T any](s []T, f func(T) bool) (T, bool) {
	for _, v := range s {
		if f(v) {
			return v, true
		}
	}
	var zero T
	return zero, false
}

func Last[T any](s []T) (T, bool) {
	if len(s) == 0 {
		var zero T
		return zero, false
	}
	return s[len(s)-1], true
}

// MaxBy returns the first of the largest elements by less, and false when s is empty.
func MaxBy[T any](s []T, less func(a, b T) bool) (T, bool) {
	return bestBy(s, less)
}

// MinBy returns the first of the smallest elements by less, and false when s is empty.
func MinBy[T any](s []T, less func(a, b T) bool) (T, bool) {
	return bestBy(s, func(a, b T) bool { return less(b, a) })
}

func bestBy[T any](s []T, worse func(a, b T) bool) (T, bool) {
	if len(s) == 0 {
		var zero T
		return zero, false
	}
	best := s[0]
	for _, v := range s[1:] {
		if worse(best, v) {
			best = v
		}
	}
	return best, true
}
