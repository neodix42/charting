package comparison

import (
	"bytes"
	"math"
	"os"
	"reflect"
	"testing"
)

func TestStrategySettingsPersistence(t *testing.T) {
	profile := t.TempDir()
	manager := New(profile, nil)
	defer manager.Close()
	want := DefaultView()
	want.Strategies = &StrategySettings{Strategy: "B", StartMonth: "2024-06", UniverseSize: 100, StartingCapital: 12345.67, PortfolioMode: "reset", DailyDefense: true}
	if _, err := manager.SaveView(want); err != nil {
		t.Fatal(err)
	}
	other := New(profile, nil)
	defer other.Close()
	got, err := other.View()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("strategy settings lost on restart: %+v, %v", got, err)
	}
	before, err := os.ReadFile(manager.viewPath())
	if err != nil {
		t.Fatal(err)
	}
	invalidSettings := []StrategySettings{}
	for _, month := range []string{"", "2024-6", "2024-00", "2024-13", "2008-12", "2024-06-01", "2024-06 "} {
		invalid := *want.Strategies
		invalid.StartMonth = month
		invalidSettings = append(invalidSettings, invalid)
	}
	for _, strategy := range []string{"", "C"} {
		invalid := *want.Strategies
		invalid.Strategy = strategy
		invalidSettings = append(invalidSettings, invalid)
	}
	for _, size := range []int{0, 20, 101} {
		invalid := *want.Strategies
		invalid.UniverseSize = size
		invalidSettings = append(invalidSettings, invalid)
	}
	for _, capital := range []float64{0, -1, 1e19, math.NaN(), math.Inf(1)} {
		invalid := *want.Strategies
		invalid.StartingCapital = capital
		invalidSettings = append(invalidSettings, invalid)
	}
	for _, mode := range []string{"", "invalid"} {
		invalid := *want.Strategies
		invalid.PortfolioMode = mode
		invalidSettings = append(invalidSettings, invalid)
	}
	for _, settings := range invalidSettings {
		invalid := want
		invalid.Strategies = &settings
		if _, err := manager.SaveView(invalid); err == nil {
			t.Fatalf("accepted invalid strategy settings %+v", settings)
		}
		after, err := os.ReadFile(manager.viewPath())
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("invalid settings changed saved view: %v", err)
		}
	}
}

func TestLegacyComparisonViewsKeepDefaultStrategyMonthWithoutRewriting(t *testing.T) {
	for _, legacy := range []string{
		`{"version":1,"view":{"weeks":4,"assets":["BTC"]}}`,
		`{"version":2,"view":{"weeks":4,"assets":["BTC"]}}`,
	} {
		manager := New(t.TempDir(), nil)
		defer manager.Close()
		if err := os.WriteFile(manager.viewPath(), []byte(legacy), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := manager.View()
		if err != nil || got.Strategies != nil || !reflect.DeepEqual(got.Assets, []string{"BTC"}) {
			t.Fatalf("legacy view changed: %+v, %v", got, err)
		}
		after, err := os.ReadFile(manager.viewPath())
		if err != nil || string(after) != legacy {
			t.Fatalf("reading legacy view rewrote it: %v", err)
		}
	}
}
