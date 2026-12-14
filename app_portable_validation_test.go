package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"cryptodesk/internal/freecryptoapi"
	"cryptodesk/internal/hyperliquid"
	"cryptodesk/internal/jforex"
	"cryptodesk/internal/predictions"
	"cryptodesk/internal/telegram"
	"cryptodesk/internal/trading"
)

func TestPortableSettingsSchemasRejectUnusableProfilesWithoutLeakingSecrets(t *testing.T) {
	modelPath, _ := json.Marshal(filepath.Join(t.TempDir(), "models"))
	cases := []struct {
		name     string
		validate func([]byte) error
		valid    string
		invalid  []string
	}{
		{"freecryptoapi", freecryptoapi.ValidatePortableSettings,
			`{"version":1,"apiKey":"private-value-for-test"}`,
			[]string{`{"version":2,"apiKey":"private-value-for-test"}`, `{"version":1,"apiKey":"invalid key"}`, `{"version":1,"apiKey":7}`}},
		{"hyperliquid", hyperliquid.ValidatePortableSettings,
			`{"network":"testnet","accountAddress":"0x1111111111111111111111111111111111111111","privateKey":"0x0000000000000000000000000000000000000000000000000000000000000001","clearPrivateKey":false}`,
			[]string{`{"network":"unsupported","privateKey":"private-value-for-test"}`, `{"network":"mainnet","accountAddress":"not-an-address"}`, `{"network":"mainnet","clearPrivateKey":true}`}},
		{"jforex", jforex.ValidatePortableSettings,
			`{"version":1,"username":"offline-user","password":"private-value-for-test","environment":"demo"}`,
			[]string{`{"version":1,"username":"","password":"private-value-for-test","environment":"demo"}`, `{"version":1,"username":"offline-user","password":"test","environment":"invalid"}`, `{"version":2,"environment":"demo"}`}},
		{"telegram", telegram.ValidatePortableSettings,
			`{"apiToken":"private-value-for-test","recipient":"@alice","resolvedRecipients":[{"recipient":"@alice","chatId":42,"botId":10}]}`,
			[]string{`{"apiToken":"private-value-for-test","recipient":"not a username"}`, `{"apiToken":"test","recipient":"@alice","resolvedRecipients":[{"recipient":"@other","chatId":42,"botId":10}]}`, `{"apiToken":"test","recipient":"@alice","resolvedRecipients":[{"recipient":"@alice","chatId":-1,"botId":10}]}`}},
		{"predictions", predictions.ValidatePortableSettings,
			`{"version":1,"settings":{"model":"` + predictions.DefaultModel + `","modelDirectory":` + string(modelPath) + `},"selection":{"period":"d1","contextLength":512,"horizon":20}}`,
			[]string{`{"version":1,"settings":{"model":"unsupported","modelDirectory":` + string(modelPath) + `},"selection":{"period":"d1","contextLength":512,"horizon":20}}`, `{"version":1,"settings":{"model":"` + predictions.DefaultModel + `","modelDirectory":` + string(modelPath) + `},"selection":{"period":"d1","contextLength":1,"horizon":20}}`}},
		{"trading", trading.ValidatePortableSettings,
			`{"version":2,"trades":{"hyperliquid:11111111111111111111111111111111":{"entryCondition":"Three completed higher closes"}}}`,
			[]string{`{"version":3,"trades":{}}`, `{"version":2,"trades":{"unknown:11111111111111111111111111111111":{"entryCondition":"invalid"}}}`, `{"version":2,"trades":null}`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.validate([]byte(tc.valid)); err != nil {
				t.Fatal("valid saved settings were rejected", err)
			}
			invalid := append(tc.invalid, "null", "[]", tc.valid+"{}", `{"private-value-for-test":true}`)
			for _, data := range invalid {
				err := tc.validate([]byte(data))
				if err == nil {
					t.Fatal("invalid setting document was accepted")
				}
				if strings.Contains(err.Error(), "private-value-for-test") {
					t.Fatal("validation error exposed private content")
				}
			}
		})
	}
}
