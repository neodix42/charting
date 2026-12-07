package screener

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAnalysisChartCompletesUsedIchimokuFromIndexedPrehistory(t *testing.T) {
	m := analysisTestManager(t)
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	var csv strings.Builder
	csv.WriteString("timestamp,open,high,low,close,kijun_3\n")
	for i := 0; i < 80; i++ {
		kijun := ""
		if i >= 2 {
			kijun = fmt.Sprint(i + 5)
		}
		fmt.Fprintf(&csv, "%d,%d,%d,%d,%d,%s\n", start+int64(i)*3_600_000, i+5, i+11, i+1, i+6, kijun)
	}
	name := "btcusd-h1-2024-01-01-2024-01-05.csv"
	writeDataFile(t, m, name, csv.String())
	info := startTestAnalysis(t, m, analysisCondition("above", analysisField("kijun_3"), analysisNumber(0)))
	chart, err := m.AnalysisChart(resultNamed(t, info, name).ID, 68, 0, 0)
	if err != nil {
		t.Fatal(err, info)
	}
	if len(chart.Ichimoku) != 1 || len(chart.Bars) != 1 || chart.Bars[0].Index != 70 {
		t.Fatal("missing complete cloud for the used Kijun", chart)
	}
	want := map[string]float64{"tenkan_9": 72, "kijun_3": 75, "senkou_a_9_3": 73.5, "senkou_b_52": 50.5, "senkou_midpoint_9_3_52": 62}
	for name, number := range want {
		if got, exists := chart.Bars[0].Values[name]; !exists || got != number {
			t.Errorf("%s = %g, present %t; want %g from source prehistory", name, got, exists, number)
		}
	}
	// A value at the beginning of the file remains unavailable until its real
	// warmup; the short inspection window must neither seed nor invent it.
	early, err := m.AnalysisChart(resultNamed(t, info, name).ID, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := early.Bars[0].Values["senkou_b_52"]; exists {
		t.Fatal("cloud inferred an unavailable span before warmup", early.Bars)
	}
}

func TestAnalysisChartCloudRecognizesEveryUsedComponentAndKeepsExactRecipe(t *testing.T) {
	headers := []string{"tenkan_2", "kijun_3", "senkou_a_2_3", "senkou_b_4", "senkou_midpoint_2_3_4"}
	for _, field := range headers {
		config, ok := analysisCloudParameters(field, headers)
		if !ok || config != (analysisCloudConfig{2, 3, 4}) {
			t.Fatalf("%s lost its complete recipe: %+v %t", field, config, ok)
		}
	}
	// Two distinct clouds with the same base cannot establish one missing
	// conversion/span-B pair. Preserve the explicit component plus defaults.
	c, ok := analysisCloudParameters("kijun_3", append(headers, "senkou_midpoint_5_3_8"))
	if !ok || c != (analysisCloudConfig{9, 3, 52}) {
		t.Fatal("arbitrarily paired unrelated recipes", c)
	}
	if _, ok := analysisCloudParameters("sma_20", headers); ok {
		t.Fatal("unrelated indicator enabled an Ichimoku cloud")
	}
	if c, ok := analysisCloudParameters(" KIJUN_3 ", headers); !ok || c != (analysisCloudConfig{2, 3, 4}) {
		t.Fatal("accepted operand whitespace changed recipe discovery", c)
	}
}

func TestAnalysisChartCloudPreservesUppercaseFieldsForEveryUsedComponent(t *testing.T) {
	m := analysisTestManager(t)
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	var csv strings.Builder
	csv.WriteString("timestamp,open,high,low,close,TENKAN_2,KIJUN_3,SENKOU_A_2_3,SENKOU_B_4,SENKOU_MIDPOINT_2_3_4\n")
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&csv, "%d,10,15,5,12,11,12,11.5,10,10.75\n", start+int64(i)*3_600_000)
	}
	name := "btcusd-h1-2024-01-01-2024-01-02.csv"
	writeDataFile(t, m, name, csv.String())
	for _, field := range []string{"tenkan_2", "kijun_3", "senkou_a_2_3", "senkou_b_4", "senkou_midpoint_2_3_4"} {
		info := startTestAnalysis(t, m, analysisCondition("above", analysisField(field), analysisNumber(0)))
		chart, err := m.AnalysisChart(resultNamed(t, info, name).ID, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := AnalysisIchimokuCloud{"TENKAN_2", "KIJUN_3", "SENKOU_A_2_3", "SENKOU_B_4", "SENKOU_MIDPOINT_2_3_4"}
		if len(chart.Ichimoku) != 1 || chart.Ichimoku[0] != want || len(chart.Fields) != 10 || len(chart.Bars[0].Values) != 10 {
			t.Fatalf("used %s lost casing or duplicated the cloud fields: %+v", field, chart)
		}
	}
	// The same enriched file does not turn on a filled cloud for an unrelated
	// condition merely because unused draft operands mention Ichimoku.
	condition := analysisCondition("above", analysisField("close"), analysisNumber(0))
	condition.Upper, condition.Distance = analysisField("kijun_3"), analysisField("senkou_b_4")
	info := startTestAnalysis(t, m, condition)
	chart, err := m.AnalysisChart(resultNamed(t, info, name).ID, 0, 0, 0)
	if err != nil || len(chart.Ichimoku) != 0 {
		t.Fatal("unused Ichimoku drafts activated a filled cloud", chart, err)
	}
	// Retain only the two requested native rows across a sparse companion
	// interval; intermediate rows are warmup input rather than chart output.
	s := m.analysis.series[resultNamed(t, info, name).ID]
	rows, err := analysisCloudRows(s, analysisCloudConfig{2, 3, 4}, map[int64]bool{0: true, 7: true})
	if err != nil || len(rows) != 2 || rows[7][4] != 10.75 {
		t.Fatal("sparse cloud lookup retained intermediate source rows", rows, err)
	}
}

func TestAnalysisChartCloudCompanionUsesOnlyCompletedNativeBars(t *testing.T) {
	m := analysisTestManager(t)
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	const day = int64(86_400_000)
	var daily strings.Builder
	daily.WriteString("timestamp,open,high,low,close,senkou_midpoint_2_3_4\n")
	for i := 0; i < 6; i++ {
		midpoint := ""
		if i >= 3 {
			midpoint = fmt.Sprint(float64(i) + 4.875)
		}
		fmt.Fprintf(&daily, "%d,%d,%d,%d,%d,%s\n", start+int64(i)*day, i+5, i+11, i+1, i+6, midpoint)
	}
	writeDataFile(t, m, "btcusd-d1-2024-01-01-2024-01-07.csv", daily.String())
	baseName := "btcusd-h1-2024-01-04-2024-01-06.csv"
	writeDataFile(t, m, baseName, fmt.Sprintf("timestamp,open,high,low,close\n%d,20,22,18,21\n%d,20,22,18,21\n", start+4*day+22*3_600_000, start+4*day+23*3_600_000))
	operand := analysisField("senkou_midpoint_2_3_4")
	operand.Timeframe = "d1"
	request := AnalysisRequest{Period: "h1", Conditions: []AnalysisCondition{analysisCondition("above", operand, analysisNumber(0))}}
	if _, err := m.StartAnalysis(request); err != nil {
		t.Fatal(err)
	}
	info := waitAnalysis(t, m)
	chart, err := m.AnalysisChart(resultNamed(t, info, baseName).ID, 1, 1, 0)
	if err != nil {
		t.Fatal(err, info)
	}
	if len(chart.Ichimoku) != 1 || chart.Ichimoku[0].SpanB != "d1:senkou_b_4" {
		t.Fatal("native companion arguments lost", chart)
	}
	for i, expected := range []float64{7.5, 8.5} {
		if chart.Bars[i].Values["d1:senkou_a_2_3"] != float64(i)+8.25 || chart.Bars[i].Values["d1:senkou_b_4"] != expected {
			t.Fatal("cloud included an unfinished native candle or counted base bars", chart.Bars)
		}
	}
}

func TestAnalysisChartIncludesSamePeriodOffsetAndWindowArguments(t *testing.T) {
	m := analysisTestManager(t)
	name := "btcusd-h1-2024-01-01-2024-01-02.csv"
	writeDataFile(t, m, name, analysisCSV([]float64{2, 7, 4, 9, 6}))
	operand := analysisField("close")
	operand.Offset, operand.Aggregate, operand.Window = 1, "highest", 2
	info := startTestAnalysis(t, m, analysisCondition("above", operand, analysisNumber(0)))
	chart, err := m.AnalysisChart(resultNamed(t, info, name).ID, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if chart.Bars[0].Values["close[offset 1][highest 2]"] != 7 || len(chart.Ichimoku) != 0 {
		t.Fatal("inspection omitted the actual offset/window argument", chart)
	}
}
