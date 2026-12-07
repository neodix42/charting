package screener

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// The inspector uses the causal enriched spans, exactly where the condition
// evaluates them. It does not shift rule values into future chart bars.
type AnalysisIchimokuCloud struct {
	Conversion string `json:"conversion"`
	Base       string `json:"base"`
	SpanA      string `json:"spanA"`
	SpanB      string `json:"spanB"`
	Midpoint   string `json:"midpoint"`
}

type analysisCloudConfig struct{ conversion, base, spanB int }

func analysisCloudField(field string) (string, []int) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(field)), "_")
	key, start := parts[0], 1
	if key == "senkou" && len(parts) > 1 {
		key, start = key+"_"+parts[1], 2
	}
	want := map[string]int{"tenkan": 1, "kijun": 1, "senkou_a": 2, "senkou_b": 1, "senkou_midpoint": 3}[key]
	if want == 0 || len(parts)-start != want {
		return "", nil
	}
	values := make([]int, want)
	for i := range values {
		value, err := strconv.Atoi(parts[start+i])
		if err != nil || value < 1 || value > 10000 {
			return "", nil
		}
		values[i] = value
	}
	return key, values
}

func analysisChartOperandName(operand AnalysisOperand, baseTimeframe string) string {
	name := strings.ToLower(strings.TrimSpace(operand.Field))
	if operand.Timeframe != "" && operand.Timeframe != "same" && operand.Timeframe != baseTimeframe {
		name = operand.Timeframe + ":" + name
	}
	if operand.Offset > 0 {
		name += fmt.Sprintf("[offset %d]", operand.Offset)
	}
	if operand.Aggregate == "highest" || operand.Aggregate == "lowest" {
		name += fmt.Sprintf("[%s %d]", operand.Aggregate, operand.Window)
	}
	return name
}

// Component-only recipes do not encode the other periods. Prefer a unique
// matching recipe in that exact source; otherwise keep conventional defaults.
// Never combine arbitrary periods from multiple independent clouds.
func analysisCloudParameters(field string, headers []string) (analysisCloudConfig, bool) {
	kind, values := analysisCloudField(field)
	if kind == "" {
		return analysisCloudConfig{}, false
	}
	c := analysisCloudConfig{9, 26, 52}
	switch kind {
	case "tenkan":
		c.conversion = values[0]
	case "kijun":
		c.base = values[0]
	case "senkou_a":
		c.conversion, c.base = values[0], values[1]
	case "senkou_b":
		c.spanB = values[0]
	case "senkou_midpoint":
		return analysisCloudConfig{values[0], values[1], values[2]}, true
	}
	matching := map[analysisCloudConfig]bool{}
	for _, header := range headers {
		key, p := analysisCloudField(header)
		if key != "senkou_midpoint" {
			continue
		}
		candidate := analysisCloudConfig{p[0], p[1], p[2]}
		if kind == "tenkan" && candidate.conversion == c.conversion || kind == "kijun" && candidate.base == c.base || kind == "senkou_a" && candidate.conversion == c.conversion && candidate.base == c.base || kind == "senkou_b" && candidate.spanB == c.spanB {
			matching[candidate] = true
		}
	}
	if len(matching) == 1 {
		for candidate := range matching {
			return candidate, true
		}
	}
	return c, true
}

func (c analysisCloudConfig) fields(prefix string) AnalysisIchimokuCloud {
	return AnalysisIchimokuCloud{
		Conversion: fmt.Sprintf("%stenkan_%d", prefix, c.conversion), Base: fmt.Sprintf("%skijun_%d", prefix, c.base),
		SpanA: fmt.Sprintf("%ssenkou_a_%d_%d", prefix, c.conversion, c.base), SpanB: fmt.Sprintf("%ssenkou_b_%d", prefix, c.spanB),
		Midpoint: fmt.Sprintf("%ssenkou_midpoint_%d_%d_%d", prefix, c.conversion, c.base, c.spanB),
	}
}

type analysisCloudSelection struct {
	series *analysisSeries
	index  int64
}

func selectAnalysisCloudRow(reader *analysisOperandReader, bar AnalysisBar, timeframe string) (analysisCloudSelection, error) {
	selected := analysisCloudSelection{index: -1}
	latest := int64(-1)
	for _, s := range reader.series {
		i := bar.Index
		if s != reader.base {
			var err error
			i, err = s.closedIndex(analysisClosedAt(bar.Time, timeframe))
			if err != nil {
				return selected, err
			}
		}
		if i < 0 {
			continue
		}
		row, err := s.row(i)
		if err != nil {
			return selected, err
		}
		if selected.series == nil || row.timestamp > latest {
			selected, latest = analysisCloudSelection{s, i}, row.timestamp
		}
	}
	return selected, nil
}

type analysisCloudExtrema struct {
	high, low []analysisWindowPoint
	invalid   []int64
}

func (w *analysisCloudExtrema) midpoint(index int64, high, low float64, period int) float64 {
	start := index - int64(period) + 1
	for len(w.high) > 0 && w.high[0].index < start {
		w.high = w.high[1:]
	}
	for len(w.low) > 0 && w.low[0].index < start {
		w.low = w.low[1:]
	}
	for len(w.invalid) > 0 && w.invalid[0] < start {
		w.invalid = w.invalid[1:]
	}
	if !analysisFinite(high) || !analysisFinite(low) {
		w.invalid = append(w.invalid, index)
	} else {
		for len(w.high) > 0 && w.high[len(w.high)-1].value <= high {
			w.high = w.high[:len(w.high)-1]
		}
		for len(w.low) > 0 && w.low[len(w.low)-1].value >= low {
			w.low = w.low[:len(w.low)-1]
		}
		w.high, w.low = append(w.high, analysisWindowPoint{index, high}), append(w.low, analysisWindowPoint{index, low})
	}
	if start < 0 || len(w.invalid) > 0 || len(w.high) == 0 || len(w.low) == 0 {
		return math.NaN()
	}
	return analysisCloudAverage(w.high[0].value, w.low[0].value)
}

func analysisCloudAverage(a, b float64) float64 {
	average := (a + b) / 2
	if math.IsInf(average, 0) && analysisFinite(a) && analysisFinite(b) {
		return a/2 + b/2
	}
	return average
}

func analysisCloudRows(s *analysisSeries, c analysisCloudConfig, selected map[int64]bool) (map[int64][5]float64, error) {
	result := map[int64][5]float64{}
	indices := make([]int64, 0, len(selected))
	for index := range selected {
		indices = append(indices, index)
	}
	sort.Slice(indices, func(i, j int) bool { return indices[i] < indices[j] })
	if len(indices) == 0 {
		return result, nil
	}
	highIndex, hasHigh := s.fieldIndex("high")
	lowIndex, hasLow := s.fieldIndex("low")
	fields := c.fields("")
	names := []string{fields.Conversion, fields.Base, fields.SpanA, fields.SpanB, fields.Midpoint}
	var windows [3]analysisCloudExtrema
	period := int64(max(c.conversion, c.base, c.spanB))
	next := int64(-1)
	for _, index := range indices {
		start := max(int64(0), index-period+1)
		if next < start {
			windows = [3]analysisCloudExtrema{}
			next = start
		}
		for i := next; i <= index; i++ {
			row, err := s.row(i)
			if err != nil {
				return nil, err
			}
			high, low := math.NaN(), math.NaN()
			if hasHigh && hasLow {
				high, low = row.values[highIndex], row.values[lowIndex]
			}
			t := windows[0].midpoint(i, high, low, c.conversion)
			k := windows[1].midpoint(i, high, low, c.base)
			b := windows[2].midpoint(i, high, low, c.spanB)
			values := [5]float64{t, k, math.NaN(), b, math.NaN()}
			// Existing CSV calculations remain authoritative, including their warmup
			// blanks; compute only components that the source never enriched.
			for j, name := range names {
				if position, exists := s.fieldIndex(name); exists {
					values[j] = row.values[position]
				} else if j == 2 {
					values[j] = analysisCloudAverage(values[0], values[1])
				} else if j == 4 {
					values[j] = analysisCloudAverage(values[2], values[3])
				}
			}
			if selected[i] {
				result[i] = values
			}
		}
		next = index + 1
	}
	return result, nil
}

func addAnalysisChartClouds(chart *AnalysisChart, conditions []*compiledAnalysisCondition, base *analysisSeries) error {
	seen := map[AnalysisIchimokuCloud]bool{}
	fields := map[string]string{}
	for _, field := range chart.Fields {
		fields[strings.ToLower(field)] = field
	}
	for _, condition := range conditions {
		for _, reader := range []*analysisOperandReader{condition.left, condition.right, condition.upper, condition.distance} {
			if reader == nil || reader.operand.Kind != "field" || len(reader.series) == 0 {
				continue
			}
			var headers []string
			for _, source := range reader.series {
				headers = append(headers, source.headers...)
			}
			config, ok := analysisCloudParameters(reader.operand.Field, headers)
			if !ok {
				continue
			}
			prefix := ""
			if reader.operand.Timeframe != "" && reader.operand.Timeframe != "same" && reader.operand.Timeframe != base.metadata.Timeframe {
				prefix = reader.operand.Timeframe + ":"
			}
			cloud := config.fields(prefix)
			if seen[cloud] {
				continue
			}
			seen[cloud] = true
			for _, name := range []*string{&cloud.Conversion, &cloud.Base, &cloud.SpanA, &cloud.SpanB, &cloud.Midpoint} {
				if original, exists := fields[*name]; exists {
					*name = original
				} else {
					fields[*name] = *name
					chart.Fields = append(chart.Fields, *name)
				}
			}
			chart.Ichimoku = append(chart.Ichimoku, cloud)
			names := []string{cloud.Conversion, cloud.Base, cloud.SpanA, cloud.SpanB, cloud.Midpoint}
			selections := make([]analysisCloudSelection, len(chart.Bars))
			needed := map[*analysisSeries]map[int64]bool{}
			for i, bar := range chart.Bars {
				selection, err := selectAnalysisCloudRow(reader, bar, base.metadata.Timeframe)
				if err != nil {
					return err
				}
				selections[i] = selection
				if selection.series == nil {
					continue
				}
				if needed[selection.series] == nil {
					needed[selection.series] = map[int64]bool{}
				}
				needed[selection.series][selection.index] = true
			}
			calculated := map[*analysisSeries]map[int64][5]float64{}
			for s, indices := range needed {
				rows, err := analysisCloudRows(s, config, indices)
				if err != nil {
					return err
				}
				calculated[s] = rows
			}
			for i, selection := range selections {
				if selection.series == nil {
					continue
				}
				for j, number := range calculated[selection.series][selection.index] {
					if analysisFinite(number) {
						if _, exists := chart.Bars[i].Values[names[j]]; !exists {
							chart.Bars[i].Values[names[j]] = number
						}
					}
				}
			}
		}
	}
	return nil
}
