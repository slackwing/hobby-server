package sxiva

// Sabbatical '27 — the squares grid at the top of the status page (feathers
// foundry/website/html/status/sabbatical-27.js). This is how many squares of
// each type a day earns, BEFORE the page's grid caps and bulldozes them.
// Only these counts leave the server: the page is public, the per-category
// minutes stay private. Types are named for what they measure (the page's
// tooltips show them; for a while they were keyed by grid color to keep
// that private — Andrew lifted it 2026-11-07). Temporary: delete with the
// plugin.
//
// Scales are dated here rather than in the page's schema: the counts are
// computed server-side so the minutes stay private, and a client-chosen
// scale would let any request read them (ask for one square per minute).

import (
	"math"
	"sort"
)

const (
	minutesPerSquare = 10 // every 10 minutes is a square, rounded half-up (5 → 1)
	drinksAllowance  = 2  // health until scale2From: 2 − drinks (rounded half-up), never below 0

	// scale2From is the first day of the sabbatical's second scale (the
	// page's columns grow from 20 to 48 rows that day): abi earns a square
	// per 3 minutes instead of 10, and health's alcohol part becomes
	// 4 − 2·drinks in half-drink steps. Earlier days keep the old scales,
	// so their columns don't move.
	scale2From       = "2026-12-17"
	drinksAllowance2 = 4 // from scale2From: 4 − 2·drinks (half-drink steps), never below 0
)

// SabbaticalDay is one day's square counts, one field per type.
type SabbaticalDay struct {
	Date                 string `json:"date"`
	Writing              int    `json:"writing"`               // manuscript-studio points (the page caps them)
	Netflix              int    `json:"netflix"`               // [nflx] + [leet] minutes
	CrucialConversations int    `json:"crucial-conversations"` // [crco] minutes
	StaffEngineer        int    `json:"staff-engineer"`        // [staff] minutes
	Abi                  int    `json:"abi"`                   // [abi] + [hxh] + [rv] minutes (per 3 from scale2From)
	Health               int    `json:"health"`                // [exe] and [alc]
	Editing              int    `json:"editing"`               // [rk] minutes
	Reading              int    `json:"reading"`               // [crit] + [bkc] + [read] minutes (was critical-reading, [crit] only, until 2026-12-18)
	Petcare              int    `json:"petcare"`               // [pets] minutes, one square per 3
}

func (d SabbaticalDay) empty() bool {
	return d.Writing+d.Netflix+d.CrucialConversations+d.StaffEngineer+d.Abi+d.Health+d.Editing+d.Reading+d.Petcare == 0
}

// Types fed by category minutes: the codes' minutes are summed, then
// turned into squares at that day's minutes-per-square.
var sabbaticalMinutes = []struct {
	codes []string
	per   func(date string) int // minutes per square on that day
	set   func(*SabbaticalDay, int)
}{
	{[]string{"nflx", "leet"}, always(minutesPerSquare), func(d *SabbaticalDay, n int) { d.Netflix = n }},
	{[]string{"crco"}, always(minutesPerSquare), func(d *SabbaticalDay, n int) { d.CrucialConversations = n }},
	{[]string{"staff"}, always(minutesPerSquare), func(d *SabbaticalDay, n int) { d.StaffEngineer = n }},
	{[]string{"crit", "bkc", "read"}, always(minutesPerSquare), func(d *SabbaticalDay, n int) { d.Reading = n }},
	{[]string{"rk"}, always(minutesPerSquare), func(d *SabbaticalDay, n int) { d.Editing = n }},
	{[]string{"abi", "hxh", "rv"}, from(scale2From, 3, minutesPerSquare), func(d *SabbaticalDay, n int) { d.Abi = n }},
	{[]string{"pets"}, always(3), func(d *SabbaticalDay, n int) { d.Petcare = n }},
}

func always(per int) func(string) int { return func(string) int { return per } }

// from: `after` minutes per square from `date` on, `before` earlier.
func from(date string, after, before int) func(string) int {
	return func(d string) int {
		if d >= date {
			return after
		}
		return before
	}
}

// squaresFromMinutes: one per `per` minutes, rounded half-up.
func squaresFromMinutes(m int64, per int) int {
	if m <= 0 {
		return 0
	}
	p := int64(per)
	return int((m + p/2) / p)
}

// healthSquares: one per 0.5 of [exe], plus an alcohol part. Until
// scale2From that is 2 − drinks ([alc] rounded half-up, so half a drink
// counts as one); from scale2From it is 4 − 2·drinks in half-drink steps
// (0 → 4, ½ → 3, 1 → 2, 1½ → 1, 2+ → 0). A blank [alc] is unknown, not
// zero: it earns nothing.
func healthSquares(d Day) int {
	n := 0
	if d.Exe != nil && *d.Exe > 0 {
		n += int(math.Floor(*d.Exe*2 + 1e-9))
	}
	if d.Alc != nil {
		var left int
		if d.Date.Format(dateLayout) >= scale2From {
			left = drinksAllowance2 - int(math.Floor(*d.Alc*2+0.5))
		} else {
			left = drinksAllowance - int(math.Floor(*d.Alc+0.5))
		}
		if left > 0 {
			n += left
		}
	}
	return n
}

// Sabbatical turns the sxiva days and manuscript-studio's daily points
// (date → points; nil when unavailable) into per-day square counts. Days
// that earn nothing are left out; oldest first. No caps here — the page's
// grid applies them (schema max), so the counts stay the raw truth.
func Sabbatical(days []Day, points map[string]int) []SabbaticalDay {
	byDate := map[string]*SabbaticalDay{}
	get := func(date string) *SabbaticalDay {
		if byDate[date] == nil {
			byDate[date] = &SabbaticalDay{Date: date}
		}
		return byDate[date]
	}
	for _, d := range days {
		date := d.Date.Format(dateLayout)
		out := get(date)
		for _, m := range sabbaticalMinutes {
			var sum int64
			for _, code := range m.codes {
				sum += d.CategoryMinutes[code]
			}
			m.set(out, squaresFromMinutes(sum, m.per(date)))
		}
		out.Health = healthSquares(d)
	}
	for date, p := range points {
		get(date).Writing = max(0, p)
	}
	out := []SabbaticalDay{}
	for _, d := range byDate {
		if !d.empty() {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}
