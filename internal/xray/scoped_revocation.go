package xray

import (
	"strconv"
	"strings"
)

func SupportsScopedRevocation(version string) bool {
	base, patch, ok := strings.Cut(strings.TrimPrefix(version, "v"), "-feat.")
	if !ok {
		return false
	}
	parts := strings.Split(base, ".")
	if len(parts) != 3 {
		return false
	}
	values := [4]int{}
	for i, v := range append(parts, patch) {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return false
		}
		values[i] = n
	}
	if values[3] == 0 {
		return false
	}
	for i, n := range []int{26, 11, 9, 6} {
		if values[i] != n {
			return values[i] > n
		}
	}
	return true
}
