package screener

import (
	"sort"
	"strconv"
	"strings"
)

type analysisMidpoint struct {
	name string
	a, b int
}

// Older enriched files already contain the two causal cloud boundaries. Expose
// their midpoint without changing the CSV or requiring a second enrichment.
// Explicit midpoint columns always win, and the ordinary field bound still
// applies even when a file contains many independently configured clouds.
func analysisMidpoints(headers []string) []analysisMidpoint {
	positions := make(map[string]int, len(headers))
	var spansA, spansB []string
	periods := func(parts []string) bool {
		for _, part := range parts {
			period, err := strconv.Atoi(part)
			if err != nil || period < 1 || period > 10000 || strconv.Itoa(period) != part {
				return false
			}
		}
		return true
	}
	for index, field := range headers {
		name := strings.ToLower(strings.TrimSpace(field))
		positions[name] = index
		parts := strings.Split(name, "_")
		if len(parts) == 4 && parts[0] == "senkou" && parts[1] == "a" && periods(parts[2:]) {
			spansA = append(spansA, name)
		}
		if len(parts) == 3 && parts[0] == "senkou" && parts[1] == "b" && periods(parts[2:]) {
			spansB = append(spansB, name)
		}
	}
	sort.Strings(spansA)
	sort.Strings(spansB)
	var fields []analysisMidpoint
	for _, a := range spansA {
		for _, b := range spansB {
			name := "senkou_midpoint_" + strings.TrimPrefix(a, "senkou_a_") + "_" + strings.TrimPrefix(b, "senkou_b_")
			if _, exists := positions[name]; exists {
				continue
			}
			if len(headers)+len(fields) >= 512 {
				return fields
			}
			fields = append(fields, analysisMidpoint{name: name, a: positions[a], b: positions[b]})
		}
	}
	return fields
}

func availableAnalysisFields(headers []string) []string {
	fields := append([]string{}, headers...)
	for _, midpoint := range analysisMidpoints(headers) {
		fields = append(fields, midpoint.name)
	}
	return fields
}
