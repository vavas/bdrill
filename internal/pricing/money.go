package pricing

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func parseAmount(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("amount is required")
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid amount %q", s)
	}
	if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid amount %q", s)
	}
	return v, nil
}

func formatAmount(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', 2, 64)
}

func formatMultiplier(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func normalizeRegion(region string) (string, error) {
	r := strings.ToLower(strings.TrimSpace(region))
	switch r {
	case RegionEU, RegionLatAm, RegionAsia:
		return r, nil
	default:
		return "", fmt.Errorf("region must be eu, latam, or asia")
	}
}
