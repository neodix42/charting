package screener

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortableScreenerValidationUsesRealSettingsWithoutStartingServices(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "not-created")
	job := Job{ID: strings.Repeat("a", 32), Symbol: "eurusd", Timeframe: "d1", From: "2024-01-01", To: "2024-01-04", Status: "completed", Progress: 100, OutputPath: filepath.Join(directory, "eurusd-d1-2024-01-01-2024-01-04.csv")}
	cases := map[string]any{
		"screener.json":      map[string]any{"directory": directory, "concurrency": 5, "overnightDownloads": true},
		"screener-view.json": savedView{Version: 1, View: defaultView()},
		"screener-analysis.json": struct {
			Version int             `json:"version"`
			Request AnalysisRequest `json:"request"`
		}{1, defaultAnalysisRequest()},
		"screener-saved-conditions.json": savedAnalysisConditions{Version: 1, Conditions: []SavedAnalysisCondition{{ID: strings.Repeat("b", 32), Name: "Saved rule", Request: positiveAnalysisRequest()}}},
		"screener-live-alerts.json":      liveAlertsState{Version: 7, Config: LiveAlertsConfig{ConditionIDs: []string{}}, Watermarks: map[string]int64{}, Recent: []LiveAlertOutcome{}},
		"screener-downloads.json":        savedDownloads{Version: 1, Directory: directory, Concurrency: 1, Jobs: []Job{job}},
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			before := append([]byte(nil), data...)
			if err = ValidatePortableSettings(name, data); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(data, before) {
				t.Fatal("validator changed the imported bytes")
			}
			if ValidatePortableSettings(name, []byte("{}")) == nil {
				t.Fatal("accepted missing required settings")
			}
			unknown := append(append([]byte(nil), data[:len(data)-1]...), []byte(`,"unexpected":true}`)...)
			if ValidatePortableSettings(name, unknown) == nil {
				t.Fatal("accepted unrecognized settings field")
			}
			if ValidatePortableSettings(name, append(append([]byte(nil), data...), []byte(" {}")...)) == nil {
				t.Fatal("accepted trailing document")
			}
		})
	}
	if _, err := os.Stat(directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("validation created the download folder: %v", err)
	}
	if ValidatePortableSettings("unknown.json", []byte("{}")) == nil {
		t.Fatal("accepted unknown settings file")
	}
}

func TestPortableScreenerValidationRejectsBrokenNestedState(t *testing.T) {
	for name, data := range map[string]string{
		"screener.json":                  `{"directory":"/tmp","concurrency":null}`,
		"screener-view.json":             `{"version":1,"view":{"symbols":[],"timeframe":"invalid","from":"2024-01-01","to":"2024-02-01","concurrency":1,"collapsedCategories":[]}}`,
		"screener-analysis.json":         `{"version":1,"request":{"period":"invalid"}}`,
		"screener-saved-conditions.json": `{"version":1,"conditions":[{"id":"bad","name":"Rule","request":{}}]}`,
		"screener-live-alerts.json":      `{"version":7,"config":{"enabled":true,"conditionIds":[]},"watermarks":{},"sent":0,"recent":[]}`,
		"screener-downloads.json":        `{"version":1,"directory":"/tmp","concurrency":1,"jobs":[]}`,
	} {
		if ValidatePortableSettings(name, []byte(data)) == nil {
			t.Fatalf("accepted malformed %s", name)
		}
	}
}

func TestPortableScreenerQueueChecksOutputOwnershipWithoutReadingAliases(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "not-created")
	job := Job{DataSource: freeCryptoAPISource, ID: strings.Repeat("a", 32), Symbol: freeCryptoAPIID("BTC"), Market: "spot", NativeID: "BTC", Timeframe: "d1", From: "2024-01-01", To: "2024-01-04", Status: "completed", Progress: 100, OutputPath: filepath.Join(directory, "freecryptoapi_btc-d1-2024-01-01-2024-01-04.csv")}
	queue := savedDownloads{Version: 1, Directory: directory, Concurrency: 1, Jobs: []Job{job}}
	check := func(value savedDownloads) error {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return ValidatePortableSettings("screener-downloads.json", data)
	}
	if err := check(queue); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(filepath.Dir(directory), "outside.csv"), filepath.Join(directory, "hyperliquid_btc-d1-2024-01-01-2024-01-04.csv"), filepath.Join(directory, "freecryptoapi_btc-h1-2024-01-01-2024-01-04.csv"), filepath.Join(directory, "unexpected.exe")} {
		queue.Jobs[0].OutputPath = path
		if check(queue) == nil {
			t.Fatalf("accepted mismatched output %s", path)
		}
	}
	if _, err := os.Stat(directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("validation touched alias files: %v", err)
	}
}
