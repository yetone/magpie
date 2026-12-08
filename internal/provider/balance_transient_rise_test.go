package provider

import (
	"math"
	"slices"
	"testing"
	"time"
)

// The readings reported in #9092 briefly rebound before spending resumes
// The chart keeps them all while the fit keeps the preceding decline
func TestBalanceTrendKeepsForecastThroughSmallTransientRise(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	points := []BalancePoint{
		{now.Add(-48 * time.Hour), 140},
		{now.Add(-24 * time.Hour), 120},
		{now.Add(-20 * time.Minute), 100.25},
		{now.Add(-15 * time.Minute), 100.30},
		{now.Add(-10 * time.Minute), 100.27},
		{now, 100},
	}
	trend := balanceTrend(points, now)
	if trend == nil || !slices.Equal(trend.Points, points) {
		t.Fatalf("trend = %+v, want all chart readings", trend)
	}
	if trend.FitFrom == nil || !trend.FitFrom.Equal(points[0].At) || trend.RunsOut == nil {
		t.Fatalf("trend = %+v, want a forecast from the start of the decline", trend)
	}
	if math.Abs(trend.PerDay-20) > 0.1 || math.Abs(trend.RunsOut.Sub(now.Add(5*24*time.Hour)).Hours()) > 2 {
		t.Fatalf("pace = %v, runs out = %v, want 20/day and about five days", trend.PerDay, trend.RunsOut)
	}
}

// A lasting, unconfirmed or large increase still starts a new fit window
func TestBalanceTrendStillStartsOverAtTopUp(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	baseline := []BalancePoint{{now.Add(-48 * time.Hour), 140}, {now.Add(-24 * time.Hour), 120}, {now.Add(-2 * time.Hour), 100}}
	for _, tt := range []struct {
		name   string
		latest []BalancePoint
	}{
		{"lasting small increase", []BalancePoint{{now.Add(-time.Hour), 100.05}, {now.Add(-45 * time.Minute), 100.04}, {now, 99}}},
		{"latest increase", []BalancePoint{{now, 100.05}}},
		{"large increase spent quickly", []BalancePoint{{now.Add(-10 * time.Minute), 110}, {now, 99}}},
		{"small increase followed by large increase", []BalancePoint{{now.Add(-10 * time.Minute), 100.05}, {now.Add(-5 * time.Minute), 110}, {now, 99}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			points := append(slices.Clone(baseline), tt.latest...)
			trend := balanceTrend(points, now)
			if trend == nil || !slices.Equal(trend.Points, points) || trend.FitFrom != nil || trend.RunsOut != nil {
				t.Fatalf("trend = %+v, want all chart readings without a fit after the top-up", trend)
			}
		})
	}
}

func TestBalanceTrendTransientRiseBoundaries(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name     string
		rise     float64
		duration time.Duration
		wantFit  bool
	}{
		{"at share and time limits", 100.1, 30 * time.Minute, true},
		{"above share limit", 100.1001, 30 * time.Minute, false},
		{"before time limit", 100.05, 30*time.Minute - time.Second, true},
		{"past time limit", 100.05, 30*time.Minute + time.Second, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			points := []BalancePoint{
				{now.Add(-48 * time.Hour), 140},
				{now.Add(-24 * time.Hour), 120},
				{now.Add(-40 * time.Minute), 100},
				{now.Add(-tt.duration), tt.rise},
				{now, 100},
			}
			trend := balanceTrend(points, now)
			if trend == nil || !slices.Equal(trend.Points, points) {
				t.Fatalf("chart readings changed: %+v", trend)
			}
			if got := trend.FitFrom != nil && trend.RunsOut != nil; got != tt.wantFit {
				t.Fatalf("trend = %+v, want forecast %v", trend, tt.wantFit)
			}
		})
	}
}
