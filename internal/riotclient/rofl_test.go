package riotclient

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"riftsensei/internal/contracts"
)

func buildSyntheticRoflV1(gameLengthMs int64, version string, statsRows []map[string]any) []byte {
	statsBytes, _ := json.Marshal(statsRows)
	metaBytes, _ := json.Marshal(map[string]any{
		"gameLength":  gameLengthMs,
		"gameVersion": version,
		"statsJson":   string(statsBytes),
	})
	header := make([]byte, 288)
	copy(header[:6], []byte("RIOT\x00\x00"))
	binary.LittleEndian.PutUint32(header[270:274], 288)
	binary.LittleEndian.PutUint32(header[274:278], uint32(len(metaBytes)))

	var buf bytes.Buffer
	buf.Write(header)
	buf.Write(metaBytes)
	buf.Write(bytes.Repeat([]byte{0xAB}, 128))
	return buf.Bytes()
}

func buildSyntheticRofl2Tail(gameLengthMs int64, version string, statsRows []map[string]any) []byte {
	statsBytes, _ := json.Marshal(statsRows)
	metaBytes, _ := json.Marshal(map[string]any{
		"gameLength":  gameLengthMs,
		"gameVersion": version,
		"statsJson":   string(statsBytes),
	})
	var buf bytes.Buffer
	buf.Write([]byte("RIOT\x02\x00"))
	// Simulate 700 KiB of encrypted binary chunks in the middle so head window misses metadata
	// and tail window extraction is exercised.
	buf.Write(bytes.Repeat([]byte{0x42}, 700<<10))
	buf.Write(metaBytes)
	buf.Write([]byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08})
	return buf.Bytes()
}

func sampleRoflStatsRows() []map[string]any {
	return []map[string]any{
		{
			"SKIN":                  "Chogath",
			"RIOT_ID_GAME_NAME":     "深渊巨口",
			"RIOT_ID_TAG_LINE":      "CN1",
			"PUUID":                 "puuid-focal-1",
			"TEAM":                  "100",
			"INDIVIDUAL_POSITION":   "JUNGLE",
			"WIN":                   "Win",
			"CHAMPIONS_KILLED":      "8",
			"NUM_DEATHS":            "2",
			"ASSISTS":               "10",
			"GOLD_EARNED":           "14200",
			"ITEM0":                 "3068",
			"ITEM1":                 "3084",
		},
		{
			"SKIN":                  "LeeSin",
			"RIOT_ID_GAME_NAME":     "盲僧对手",
			"RIOT_ID_TAG_LINE":      "CN1",
			"PUUID":                 "puuid-enemy-1",
			"TEAM":                  "200",
			"INDIVIDUAL_POSITION":   "JUNGLE",
			"WIN":                   "Fail",
			"CHAMPIONS_KILLED":      "4",
			"NUM_DEATHS":            "6",
			"ASSISTS":               "5",
			"GOLD_EARNED":           "11200",
			"ITEM0":                 "6692",
		},
	}
}

func TestParseRoflV1AndRofl2Tail(t *testing.T) {
	v1 := buildSyntheticRoflV1(1860000, "16.24.612.345", sampleRoflStatsRows())
	d1, err := ParseRoflBytes(v1, "HN10-7788990011.rofl", "puuid-focal-1", "", "TENCENT_HN10")
	if err != nil {
		t.Fatalf("ParseRoflBytes v1 failed: %v", err)
	}
	if d1.Summary.MatchId != "HN10_7788990011" || d1.Summary.GameId != 7788990011 {
		t.Fatalf("unexpected v1 match identity: %+v", d1.Summary)
	}
	if !d1.Summary.Win || d1.Summary.FocalChampionKey != "Chogath" || d1.Summary.OpponentChampionKey != "LeeSin" {
		t.Fatalf("unexpected v1 focal/opponent summary: %+v", d1.Summary)
	}
	if !d1.Summary.RoflMetadataOnly || d1.Summary.Source != "rofl" || d1.Summary.DurationSec != 1860 {
		t.Fatalf("unexpected v1 rofl metadata flags: %+v", d1.Summary)
	}
	if len(d1.Participants) != 2 || len(d1.Participants[0].ItemEvents) != 2 {
		t.Fatalf("expected parsed items on focal participant, got %+v", d1.Participants)
	}

	// ROFL2 large binary with metadata at EOF + directory scan test
	dir := t.TempDir()
	rofl2Path := filepath.Join(dir, "KR-9900112233.rofl")
	if err := os.WriteFile(rofl2Path, buildSyntheticRofl2Tail(1620000, "16.24.1", sampleRoflStatsRows()), 0o644); err != nil {
		t.Fatalf("write rofl2: %v", err)
	}
	scanned := ScanReplayDirectory([]string{dir}, "", "深渊巨口#CN1", "KR", 10)
	if len(scanned) != 1 {
		t.Fatalf("expected 1 scanned rofl2 file, got %d", len(scanned))
	}
	if scanned[0].Summary.MatchId != "KR_9900112233" || scanned[0].Summary.RoflPath != rofl2Path {
		t.Fatalf("unexpected scanned rofl2 summary: %+v", scanned[0].Summary)
	}
}

func TestWatcherInitialMatchesCallback(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/lol-gameflow/v1/gameflow-phase", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`"None"`))
	})
	mux.HandleFunc("/lol-summoner/v1/current-summoner", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"summonerId":1,"puuid":"p-1","gameName":"Tester","tagLine":"CN1"}`))
	})
	mux.HandleFunc("/lol-rso-auth/v1/authorization", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"region":"TENCENT","currentPlatformId":"HN1"}`))
	})
	mux.HandleFunc("/lol-match-history/v1/products/lol/current-summoner/matches", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"games":{"games":[{"gameId":5001,"platformId":"HN1","queueId":420,"gameDuration":1500,"gameVersion":"16.24","participants":[{"participantId":1,"teamId":100,"puuid":"p-1","championId":31,"win":true,"kills":5,"deaths":1,"assists":9}]}]}}`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	var initialCount atomic.Int32
	w := NewWatcher(WatcherConfig{
		DiscoverFn: func() (*LCUAuth, error) {
			return &LCUAuth{BaseURL: srv.URL, Token: "tok", Protocol: "http"}, nil
		},
		ClientFactory: func(auth *LCUAuth) *Client {
			return NewClient(auth, WithLCUHTTPClient(srv.Client()), WithSGPBaseURL("http://127.0.0.1:1"))
		},
		OnInitialMatches: func(list []contracts.MatchSummary) {
			initialCount.Store(int32(len(list)))
		},
	})

	w.Step(context.Background())
	if got := initialCount.Load(); got != 1 {
		t.Fatalf("expected OnInitialMatches called with 1 match on first connect, got %d", got)
	}
}
