package sxiva

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSquaresFromMinutes(t *testing.T) {
	cases := map[int64]int{0: 0, 4: 0, 5: 1, 6: 1, 14: 1, 15: 2, 100: 10, -3: 0}
	for m, want := range cases {
		if got := squaresFromMinutes(m, minutesPerSquare); got != want {
			t.Errorf("%d minutes → %d squares, want %d", m, got, want)
		}
	}
	thirds := map[int64]int{0: 0, 1: 0, 2: 1, 3: 1, 4: 1, 5: 2, 30: 10}
	for m, want := range thirds {
		if got := squaresFromMinutes(m, 3); got != want {
			t.Errorf("%d minutes at 3 per square → %d, want %d", m, got, want)
		}
	}
}

func TestHealthSquares(t *testing.T) {
	cases := []struct {
		date     string
		exe, alc *float64
		want     int
		why      string
	}{
		{"2026-10-01", nil, nil, 0, "nothing logged"},
		{"2026-10-01", f64(1.5), nil, 3, "every 0.5 [exe] is a square; blank [alc] earns nothing"},
		{"2026-10-01", f64(0), f64(0), 2, "no drinks → 2"},
		{"2026-10-01", nil, f64(0.5), 1, "half a drink rounds to one → 1"},
		{"2026-10-01", nil, f64(1), 1, "one drink → 1"},
		{"2026-10-01", nil, f64(1.5), 0, "1.5 rounds to 2 → 0"},
		{"2026-10-01", nil, f64(3.5), 0, "never below zero"},
		{"2026-10-01", f64(1), f64(0), 4, "both parts add"},
		{"2026-10-01", f64(0.4), nil, 0, "less than half an [exe] earns nothing"},
		{"2026-12-16", nil, f64(0), 2, "the day before the second scale: still 2"},
		{"2026-12-17", nil, f64(0), 4, "second scale: no drinks → 4"},
		{"2026-12-17", nil, f64(0.5), 3, "second scale: half a drink → 3"},
		{"2026-12-17", nil, f64(1), 2, "second scale: one drink → 2"},
		{"2026-12-17", nil, f64(1.5), 1, "second scale: 1.5 → 1"},
		{"2026-12-17", nil, f64(2), 0, "second scale: two → 0"},
		{"2026-12-17", nil, f64(0.25), 3, "second scale: a quarter rounds up to a half → 3"},
		{"2027-01-01", f64(1.5), f64(0), 7, "second scale: both parts add; 7 is the most a real day gets"},
		{"2026-12-17", f64(1), nil, 2, "second scale: blank [alc] still earns nothing"},
	}
	for _, c := range cases {
		if got := healthSquares(Day{Date: day(c.date), Exe: c.exe, Alc: c.alc}); got != c.want {
			t.Errorf("%s: got %d, want %d", c.why, got, c.want)
		}
	}
}

func TestSabbatical(t *testing.T) {
	days := []Day{
		{
			Date: day("2026-10-01"),
			CategoryMinutes: map[string]int64{
				"nflx": 25, "crco": 5, "staff": 4, "crit": 60, "rk": 15,
				"abi": 3, "hxh": 3, "art": 120, // abi + hxh summed first: 6 → 1
			},
			Exe: f64(1),
			Alc: f64(0),
		},
		{Date: day("2026-10-02"), CategoryMinutes: map[string]int64{"rv": 9, "abi": 1, "pets": 4}},              // 10 → 1; pets 4 → 1 (per 3)
		{Date: day("2026-10-03"), CategoryMinutes: map[string]int64{"art": 300}},                                // nothing → left out
		{Date: day("2026-10-04"), CategoryMinutes: map[string]int64{"nflx": 3, "leet": 3, "bkc": 4, "read": 6}}, // red: summed first, 6 → 1
		{Date: day("2026-12-17"), CategoryMinutes: map[string]int64{"abi": 7, "pets": 7}, Alc: f64(0.5)},        // second scale: abi per 3 → 2, pets 2, health 3
	}
	points := map[string]int{"2026-10-01": 13, "2026-10-05": 4}
	got := Sabbatical(days, points)
	want := []SabbaticalDay{
		{Date: "2026-10-01", Writing: 13, Netflix: 3, CrucialConversations: 1, StaffEngineer: 0, // points are passed through uncapped
			Abi: 1, Health: 4, Editing: 2, Reading: 6},
		{Date: "2026-10-02", Abi: 1, Petcare: 1},
		{Date: "2026-10-04", Netflix: 1, Reading: 1}, // reading: crit + bkc + read summed first, 10 → 1
		{Date: "2026-10-05", Writing: 4},             // points on a day with no minutes file
		{Date: "2026-12-17", Abi: 2, Health: 3, Petcare: 2},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d days %+v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("day %d:\n got  %+v\n want %+v", i, got[i], want[i])
		}
	}

	if out := Sabbatical(days, nil); len(out) != 4 || out[0].Writing != 0 {
		t.Errorf("without points: %+v", out)
	}
	if out := Sabbatical(nil, nil); out == nil || len(out) != 0 {
		t.Errorf("no data must be [] not null: %#v", out)
	}
}

func TestWritingSource(t *testing.T) {
	if NewWritingSource("", "mst_x") != nil || NewWritingSource("http://x", "") != nil {
		t.Fatal("an unconfigured link must give a nil source")
	}
	var calls int32
	var status int32 = http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.URL.Path != "/manuscripts/api/v1/points-daily" || r.Header.Get("Authorization") != "Bearer mst_secret" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if s := atomic.LoadInt32(&status); s != http.StatusOK {
			http.Error(w, "nope", int(s))
			return
		}
		_, _ = w.Write([]byte(`{"today":"2026-10-26","days":[{"date":"2026-10-25","points":13,"daily":12},{"date":"2026-10-26","points":2,"daily":0}]}`))
	}))
	defer srv.Close()

	src := NewWritingSource(srv.URL+"/manuscripts/", "mst_secret")
	points, err := src.Points(context.Background())
	if err != nil || points["2026-10-25"] != 13 || points["2026-10-26"] != 2 || len(points) != 2 {
		t.Fatalf("points %v, err %v", points, err)
	}
	if _, err := src.Points(context.Background()); err != nil || atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("second call within a minute must come from the cache (calls=%d)", calls)
	}

	src.ttl = 0 // expire the cache
	atomic.StoreInt32(&status, http.StatusInternalServerError)
	if _, err := src.Points(context.Background()); err == nil || strings.Contains(err.Error(), "mst_secret") {
		t.Fatalf("a failing upstream must error without the token: %v", err)
	}
	bad := NewWritingSource(srv.URL+"/manuscripts", "mst_wrong")
	if _, err := bad.Points(context.Background()); err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "mst_wrong") {
		t.Fatalf("a rejected token must error (status, no token): %v", err)
	}
}

// The page reads these keys (feathers html/status/sabbatical-27.js schema types).
func TestSabbaticalJSONKeys(t *testing.T) {
	b, err := json.Marshal(SabbaticalDay{Date: "2026-11-07"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"date":"2026-11-07","writing":0,"netflix":0,"crucial-conversations":0,"staff-engineer":0,"abi":0,"health":0,"editing":0,"reading":0,"petcare":0}`
	if string(b) != want {
		t.Errorf("JSON\n got  %s\n want %s", b, want)
	}
}
