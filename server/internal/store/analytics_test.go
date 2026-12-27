package store

import (
	"context"
	"testing"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/analytics"
	"github.com/pantherhawk/rgrfineart/server/internal/web"
)

func TestAnalyticsReport(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	view := func(at time.Time, path, visitor string) {
		t.Helper()
		if err := s.RecordView(ctx, analytics.PageView{TS: at, Path: path, Visitor: visitor, Device: "mobile", Country: "US", Referrer: "www.google.com"}); err != nil {
			t.Fatal(err)
		}
	}
	view(now, "/artworks/close-quarters", "a")
	view(now, "/artworks/close-quarters", "a")
	view(now, "/artists/bacon-peggy", "b")
	view(now.AddDate(0, 0, -40), "/", "old")
	for _, term := range []string{"xyl", "xylop", "xylophone"} {
		if err := s.RecordMiss(ctx, now, "a", term); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RecordBot(ctx, now, "/"); err != nil {
		t.Fatal(err)
	}
	r, err := s.AdminAnalytics(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	first := func(name string, rows []web.Stat) web.Stat {
		t.Helper()
		if len(rows) == 0 {
			t.Fatalf("%s is empty", name)
		}
		return rows[0]
	}
	if got := first("days", r.Days); got != (web.Stat{Label: "2026-11-28", Views: 3, Visitors: 2}) {
		t.Errorf("days %+v", r.Days)
	}
	if got := first("pages", r.Pages); got.Label != "/artworks/close-quarters" || got.Views != 2 || got.Visitors != 1 {
		t.Errorf("pages %+v", r.Pages)
	}
	if got := first("works", r.Works); got.Label != "Close Quarters" || got.Views != 2 {
		t.Errorf("works %+v", r.Works)
	}
	if got := first("artists", r.Artists); got.Views < 1 {
		t.Errorf("artists %+v", r.Artists)
	}
	if first("referrers", r.Referrers).Label != "www.google.com" || first("countries", r.Countries).Label != "US" || first("devices", r.Devices).Label != "mobile" {
		t.Errorf("%+v", r)
	}
	if len(r.Misses) != 1 || r.Misses[0].Label != "xylophone" {
		t.Errorf("typing should collapse to one search, got %+v", r.Misses)
	}
	if r.BotViews != 1 {
		t.Errorf("bots %d", r.BotViews)
	}
}

func TestAnalyticsMaintenance(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for _, at := range []time.Time{now, now.AddDate(0, 0, -1), now.AddDate(0, 0, -100)} {
		if err := s.RecordView(ctx, analytics.PageView{TS: at, Path: "/", Visitor: "a"}); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 { // running twice changes nothing
		if err := s.MaintainAnalytics(ctx, now); err != nil {
			t.Fatal(err)
		}
	}
	var daily, raw int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM pageviews_daily`).Scan(&daily)
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM pageviews`).Scan(&raw)
	if daily != 2 || raw != 2 {
		t.Errorf("want 2 finished days rolled up and 2 raw rows kept, got %d and %d", daily, raw)
	}
}
