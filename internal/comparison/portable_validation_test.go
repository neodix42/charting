package comparison

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPortableComparisonValidationRejectsInvalidSettingsBeforeImport(t *testing.T) {
	view := DefaultView()
	view.Strategies = &StrategySettings{Strategy: "B", StartMonth: "2024-06", UniverseSize: 50, StartingCapital: 15000, PortfolioMode: "reset", DailyDefense: true}
	data, err := json.Marshal(savedView{Version: 2, View: view})
	if err != nil {
		t.Fatal(err)
	}
	if err = ValidatePortableSettings("comparison-view.json", data); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		`{"version":2,"view":{"weeks":0,"assets":[]}}`,
		`{"version":3,"view":{"weeks":4,"assets":[]}}`,
		`{"version":2,"view":{"weeks":4,"assets":["BTC","BTC"]}}`,
		`{"version":1,"view":{"weeks":4,"assets":["coinbase|spot|BTC-USD"]}}`,
		`{"version":2,"view":{"weeks":4,"assets":[],"strategies":{"strategy":"B","startMonth":"bogus","universeSize":50,"startingCapital":10000,"portfolioMode":"compound","dailyDefense":false}}}`,
		`{"version":2,"view":{"weeks":4,"assets":[],"extra":true}}`,
		`{"version":2,"view":{"weeks":4,"assets":[]}} {}`,
	} {
		if ValidatePortableSettings("comparison-view.json", []byte(invalid)) == nil {
			t.Fatalf("accepted invalid Comparison settings: %s", invalid)
		}
	}
}

func TestPortableComparisonSnapshotValidationDoesNotCreateDirectory(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "not-created")
	data, err := json.Marshal(snapshotSettings{Version: 1, Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	if err = ValidatePortableSettings("comparison-snapshots.json", data); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("validation touched filesystem: %v", err)
	}
	for _, invalid := range []string{`{"version":1,"directory":"relative"}`, `{"version":2,"directory":"/tmp"}`, `{"version":1,"directory":"/tmp","unknown":true}`} {
		if ValidatePortableSettings("comparison-snapshots.json", []byte(invalid)) == nil {
			t.Fatal("accepted invalid snapshot settings")
		}
	}
	if ValidatePortableSettings("unknown.json", data) == nil {
		t.Fatal("accepted unknown settings file")
	}
}
