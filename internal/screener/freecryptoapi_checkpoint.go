package screener

import (
	"cryptodesk/internal/domain"
	"errors"
	"os"
	"path/filepath"
)

type freeCryptoAPICheckpoint struct {
	Version int            `json:"version"`
	Key     domain.FeedKey `json:"key"`
	AsOf    int64          `json:"asOf"`
	From    string         `json:"from"`
	To      string         `json:"to"`
	// Scanned ranges avoid purchasing the same successful empty response after
	// a restart. They never become authoritative candle coverage metadata.
	Scanned []dataRange     `json:"scanned"`
	Candles []domain.Candle `json:"candles"`
}

func readFreeCryptoAPICheckpoint(work string, job Job, key domain.FeedKey) (freeCryptoAPICheckpoint, error) {
	checkpoint := freeCryptoAPICheckpoint{Version: 1, Key: key, AsOf: job.AsOf, From: job.From, To: job.To, Scanned: []dataRange{}, Candles: []domain.Candle{}}
	var stored freeCryptoAPICheckpoint
	err := readState(filepath.Join(work, "freecryptoapi-checkpoint.json"), 32<<20, &stored)
	if errors.Is(err, os.ErrNotExist) {
		return checkpoint, nil
	}
	if err != nil {
		return checkpoint, err
	}
	if stored.Version != checkpoint.Version || stored.Key != key || stored.AsOf != job.AsOf || stored.From != job.From || stored.To != job.To || len(stored.Scanned) > 10000 || len(stored.Candles) > 500000 {
		return checkpoint, errors.New("FreeCryptoAPI checkpoint belongs to another request; original history kept")
	}
	for _, span := range stored.Scanned {
		if span.From < 0 || span.To <= span.From || span.To > job.AsOf+1000 {
			return checkpoint, errors.New("invalid FreeCryptoAPI checkpoint range")
		}
	}
	for i, bar := range stored.Candles {
		if err := bar.Validate(); err != nil || !domain.CandleTimeAligned(key, bar.Time) || !bar.Closed || bar.Quality != "authoritative" || !bar.VolumeUnavailable || bar.Volume != 0 || domain.CandleCloseTime(key, bar.Time) > job.AsOf/1000-2 || i > 0 && stored.Candles[i-1].Time >= bar.Time {
			return checkpoint, errors.New("invalid FreeCryptoAPI checkpoint candle")
		}
	}
	return stored, nil
}

func saveFreeCryptoAPICheckpoint(work string, checkpoint freeCryptoAPICheckpoint) error {
	return writeState(filepath.Join(work, "freecryptoapi-checkpoint.json"), checkpoint)
}
