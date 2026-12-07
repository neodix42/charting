package screener

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAnalysisLegacyIchimokuMidpointCatalogEvaluationAndChart(t *testing.T) {
	m := analysisTestManager(t)
	name := "eurusd-d1-2024-01-01-2024-01-08.csv"
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	var source strings.Builder
	source.WriteString("timestamp,open,high,low,close,volume,senkou_a_3_2,senkou_b_4\n")
	for i, extra := range []string{",", "10,", "12,16", "14,18", "16,20"} {
		fmt.Fprintf(&source, "%d,15,20,10,15,1,%s\n", start+int64(i)*86400000, extra)
	}
	original := source.String()
	writeDataFile(t, m, name, original)
	catalog, err := m.AnalysisCatalog()
	if err != nil {
		t.Fatal(err)
	}
	field := "senkou_midpoint_3_2_4"
	if !containsAnalysisField(catalog.Fields, field) || !containsAnalysisField(catalog.Files[0].Fields, field) {
		t.Fatalf("legacy midpoint missing from field selectors: %+v", catalog)
	}
	info := startTestAnalysis(t, m, analysisCondition("above", analysisField(field), analysisNumber(15)))
	result := resultNamed(t, info, name)
	if result.Status != "completed" || result.Matches != 2 {
		t.Fatalf("midpoint evaluation: %+v", result)
	}
	chart, err := m.AnalysisChart(result.ID, 0, 10, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := chart.Bars[0].Values[field]; exists {
		t.Fatal("blank span warmup became a numeric midpoint")
	}
	if chart.Bars[2].Values[field] != 14 || chart.Bars[3].Values[field] != 16 || chart.Bars[4].Values[field] != 18 {
		t.Fatalf("midpoint values differ from same-row spans: %+v", chart.Bars)
	}
	contents, err := os.ReadFile(filepath.Join(m.Info().Directory, name))
	if err != nil || string(contents) != original {
		t.Fatal("virtual field modified the downloaded CSV", err)
	}
}

func containsAnalysisField(fields []string, wanted string) bool {
	for _, field := range fields {
		if field == wanted {
			return true
		}
	}
	return false
}

func TestAnalysisMidpointExplicitColumnWinsAndBoundsRemain(t *testing.T) {
	combinations := availableAnalysisFields([]string{"senkou_b_4", "senkou_a_3_2", "senkou_b_5", "senkou_a_9_6", "senkou_midpoint_3_2_4"})
	want := []string{"senkou_b_4", "senkou_a_3_2", "senkou_b_5", "senkou_a_9_6", "senkou_midpoint_3_2_4", "senkou_midpoint_3_2_5", "senkou_midpoint_9_6_4", "senkou_midpoint_9_6_5"}
	if !reflect.DeepEqual(combinations, want) {
		t.Fatalf("multi-cloud parameter combinations were lost or duplicated: %v", combinations)
	}
	headers := []string{"timestamp", "senkou_a_3_2", "senkou_b_4", "SENKOU_MIDPOINT_3_2_4"}
	if got := availableAnalysisFields(headers); !reflect.DeepEqual(got, headers) {
		t.Fatalf("explicit midpoint duplicated: %v", got)
	}
	for len(headers) < 511 {
		headers = append(headers, fmt.Sprintf("field_%d", len(headers)))
	}
	headers = append(headers, "senkou_b_5")
	if got := availableAnalysisFields(headers); len(got) != 512 {
		t.Fatalf("virtual midpoint exceeded field bound: %d", len(got))
	}
	if got := analysisMidpoints([]string{"senkou_a_0_2", "senkou_a_3_2", "senkou_b_10001", "senkou_b_4"}); len(got) != 1 || got[0].name != "senkou_midpoint_3_2_4" {
		t.Fatalf("invalid period field inferred: %+v", got)
	}
}

func TestAnalysisMidpointVirtualAndExplicitContentIdentity(t *testing.T) {
	directory := t.TempDir()
	legacy := "eurusd-d1-2024-01-01-2024-01-03.csv"
	explicit := "eurusd-d1-2024-01-01-2024-01-04.csv"
	first := "timestamp,close,senkou_a_3_2,senkou_b_4\n1704067200000,15,,\n1704153600000,15,12,16\n1704240000000,15,1.7e308,1.7e308\n"
	second := "timestamp,close,senkou_a_3_2,senkou_b_4,senkou_midpoint_3_2_4\n1704067200000,15,,,\n1704153600000,15,12,16,14\n1704240000000,15,1.7e308,1.7e308,1.7e308\n"
	for name, data := range map[string]string{legacy: first, explicit: second} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var series []*analysisSeries
	for index, name := range []string{legacy, explicit} {
		s, err := indexAnalysisCSV(context.Background(), directory, name, filepath.Join(directory, fmt.Sprintf("index-%d", index)), func(float64) {})
		if err != nil {
			t.Fatal(err)
		}
		series = append(series, s)
	}
	if series[0].contentHash != series[1].contentHash {
		t.Fatal("virtual and identically enriched midpoint rows have different content identities")
	}
	row, err := series[0].row(0)
	if err != nil || !math.IsNaN(row.values[len(row.values)-1]) {
		t.Fatal("blank boundaries must preserve midpoint warmup", err)
	}
	row, err = series[0].row(2)
	if err != nil || row.values[len(row.values)-1] != 1.7e308 {
		t.Fatal("finite boundaries overflowed their midpoint", err)
	}
}
