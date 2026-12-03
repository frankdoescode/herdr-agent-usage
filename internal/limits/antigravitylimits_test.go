/**
 * Tests for Antigravity limit collection.
 */
package limits

import (
	"path/filepath"
	"testing"

	"github.com/senna-lang/herdr-agent-usage/internal/providers/antigravity"
)

func TestCollectAntigravityLimits_NoSnapshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	got := CollectAntigravityLimits(1000, CollectAntigravityLimitsOptions{SessionsDir: dir})
	if got.ProviderID != "agy" || got.Source != "none" {
		t.Fatalf("got %+v", got)
	}
	if got.Note == nil {
		t.Fatal("expected a note explaining the missing observation")
	}
	if got.Primary != nil || got.Secondary != nil {
		t.Fatalf("got %+v, want no windows", got)
	}
}

func TestCollectAntigravityLimits_ReadsFreshestSnapshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	if err := antigravity.WriteSnapshot(dir, antigravity.Snapshot{
		SessionID: "a",
		PlanTier:  "Antigravity Starter Quota",
		Quota: map[string]antigravity.QuotaWindow{
			"gemini-weekly": {RemainingFraction: 0.75, ResetTime: "2026-09-22T10:06:55Z"},
			"3p-weekly":     {RemainingFraction: 1, ResetTime: "2026-09-22T10:11:18Z"},
		},
		UpdatedAtMs: 1000,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	got := CollectAntigravityLimits(1000, CollectAntigravityLimitsOptions{SessionsDir: dir})
	if got.ProviderID != "agy" || got.Label != "Antigravity" {
		t.Fatalf("got %+v", got)
	}
	if got.PlanType == nil || *got.PlanType != "Antigravity Starter Quota" {
		t.Fatalf("PlanType = %v", got.PlanType)
	}
	if got.Primary == nil || got.Primary.UsedPercentage != 25 {
		t.Fatalf("Primary (gemini-weekly) = %+v", got.Primary)
	}
	if got.Secondary == nil || got.Secondary.UsedPercentage != 0 {
		t.Fatalf("Secondary (3p-weekly) = %+v", got.Secondary)
	}
	wantReset := int64(1790071615) // 2026-09-22T10:06:55Z
	if got.Primary.ResetsAt == nil || *got.Primary.ResetsAt != wantReset {
		t.Fatalf("Primary.ResetsAt = %v, want %d", got.Primary.ResetsAt, wantReset)
	}
}

// Quota is billed per Google account, not per conversation: the freshest
// observation from any session speaks for the whole account, and an older
// session's snapshot must not shadow it.
func TestCollectAntigravityLimits_PicksNewestAcrossSessions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	if err := antigravity.WriteSnapshot(dir, antigravity.Snapshot{
		SessionID:   "old",
		Quota:       map[string]antigravity.QuotaWindow{"gemini-weekly": {RemainingFraction: 0.1, ResetTime: "2026-09-22T10:06:55Z"}},
		UpdatedAtMs: 1,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := antigravity.WriteSnapshot(dir, antigravity.Snapshot{
		SessionID:   "new",
		Quota:       map[string]antigravity.QuotaWindow{"gemini-weekly": {RemainingFraction: 0.9, ResetTime: "2026-09-22T10:06:55Z"}},
		UpdatedAtMs: 2000,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	got := CollectAntigravityLimits(2000, CollectAntigravityLimitsOptions{SessionsDir: dir})
	if got.Primary == nil {
		t.Fatal("got nil Primary")
	}
	if diff := got.Primary.UsedPercentage - 10; diff < -1e-9 || diff > 1e-9 {
		t.Fatalf("got %+v, want the newer session's 10%% used", got.Primary)
	}
}

func TestCollectAntigravityLimits_StaleSnapshotYieldsNone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	if err := antigravity.WriteSnapshot(dir, antigravity.Snapshot{
		SessionID:   "old",
		Quota:       map[string]antigravity.QuotaWindow{"gemini-weekly": {RemainingFraction: 0.5, ResetTime: "2026-09-22T10:06:55Z"}},
		UpdatedAtMs: 0,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	got := CollectAntigravityLimits(antigravity.SnapshotFreshnessMs+1000, CollectAntigravityLimitsOptions{SessionsDir: dir})
	if got.Source != "none" || got.Primary != nil {
		t.Fatalf("got %+v, want no usable observation", got)
	}
}

// A snapshot that only has the third-party week shows that bucket and
// does not invent a Gemini window beside it.
func TestCollectAntigravityLimits_MissingBucketLeavesWindowNil(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	if err := antigravity.WriteSnapshot(dir, antigravity.Snapshot{
		SessionID:   "a",
		Quota:       map[string]antigravity.QuotaWindow{"3p-weekly": {RemainingFraction: 1, ResetTime: "2026-09-22T10:11:18Z"}},
		UpdatedAtMs: 1000,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	got := CollectAntigravityLimits(1000, CollectAntigravityLimitsOptions{SessionsDir: dir})
	if got.Primary == nil || got.Primary.Tag != "3p 7d" {
		t.Fatalf("Primary = %+v, want the present 3p-weekly bucket", got.Primary)
	}
	if got.Secondary != nil {
		t.Fatalf("Secondary = %+v, want nil", got.Secondary)
	}
}

func TestCollectAntigravityLimits_IncludesFiveHourQuotas(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	if err := antigravity.WriteSnapshot(dir, antigravity.Snapshot{
		SessionID: "a",
		Quota: map[string]antigravity.QuotaWindow{
			"gemini-5h":     {RemainingFraction: 0.5, ResetTime: "2026-12-03T02:13:24Z"},
			"gemini-weekly": {RemainingFraction: 0.75, ResetTime: "2026-12-09T21:13:24Z"},
			"3p-5h":         {RemainingFraction: 1, ResetTime: "1970-01-01T00:00:00Z"},
			"3p-weekly":     {RemainingFraction: 0.2, ResetTime: "1970-01-01T00:00:00Z"},
		},
		UpdatedAtMs: 1000,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	got := CollectAntigravityLimits(1000, CollectAntigravityLimitsOptions{SessionsDir: dir})
	if len(got.Extra) != 1 {
		t.Fatalf("Extra = %+v", got.Extra)
	}
	want := []struct {
		window  *LimitWindow
		tag     string
		used    float64
		reset   bool
		minutes int
	}{
		{got.Primary, "Gem 5h", 50, true, 300},
		{got.Secondary, "Gem 7d", 25, true, 10080},
		{got.Tertiary, "3p 5h", 0, false, 300},
		{got.Extra[0], "3p 7d", 80, false, 10080},
	}
	for _, w := range want {
		if w.window == nil || w.window.Tag != w.tag || w.window.UsedPercentage != w.used {
			t.Fatalf("%s = %+v", w.tag, w.window)
		}
		if w.window.WindowMinutes == nil || *w.window.WindowMinutes != w.minutes {
			t.Fatalf("%s minutes = %v", w.tag, w.window.WindowMinutes)
		}
		if w.reset != (w.window.ResetsAt != nil) {
			t.Fatalf("%s reset = %v", w.tag, w.window.ResetsAt)
		}
	}
}
