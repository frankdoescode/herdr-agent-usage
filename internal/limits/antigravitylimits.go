/**
 * Antigravity CLI limit collection.
 *
 * Antigravity keeps no local limits file the way Claude's statusLine cache
 * does; its statusLine payload is the only local surface, exactly like this
 * provider's context resolution. The collector therefore reads the newest
 * fresh snapshot across every session under sessionsDir rather than one keyed
 * by pane or session: quota is billed per Google account, not per
 * conversation, so whichever pane last reported the account's usage speaks
 * for the whole account.
 */
package limits

import (
	"time"

	"github.com/senna-lang/herdr-agent-usage/internal/providers/antigravity"
)

// CollectAntigravityLimitsOptions injects the sessions directory for tests.
type CollectAntigravityLimitsOptions struct {
	SessionsDir string
}

const (
	antigravityFiveHourMinutes = 300
	antigravityWeeklyMinutes   = 10080
)

// antigravityQuotaOrder is Gemini first, then third-party models, short
// window before the week. A bucket Antigravity did not send is skipped.
var antigravityQuotaOrder = []struct {
	key     string
	tag     string
	minutes int
}{
	{"gemini-5h", "Gem 5h", antigravityFiveHourMinutes},
	{"gemini-weekly", "Gem 7d", antigravityWeeklyMinutes},
	{"3p-5h", "3p 5h", antigravityFiveHourMinutes},
	{"3p-weekly", "3p 7d", antigravityWeeklyMinutes},
}

// CollectAntigravityLimits builds a ProviderLimits from the freshest
// Antigravity statusLine snapshot across every known session.
//
// Antigravity reports separate Gemini and third-party allotments, each with
// a 5-hour window and a weekly window. The tag names the family because the
// duration alone collides.
func CollectAntigravityLimits(nowMs int64, opts CollectAntigravityLimitsOptions) ProviderLimits {
	const providerID = "agy"
	const label = "Antigravity"

	sessionsDir := opts.SessionsDir
	if sessionsDir == "" {
		stateDir := antigravity.StateDir()
		if stateDir == "" {
			note := "no home directory"
			return ProviderLimits{ProviderID: providerID, Label: label, Source: "none", FetchedAtMs: nowMs, Note: &note}
		}
		sessionsDir = antigravity.SessionsDir(stateDir)
	}

	snap, ok := antigravity.LatestFreshSnapshot(sessionsDir, nowMs)
	if !ok {
		note := "no statusLine observation yet — see docs/antigravity-contract.md"
		return ProviderLimits{ProviderID: providerID, Label: label, Source: "none", FetchedAtMs: nowMs, Note: &note, NoReadingYet: true}
	}

	pl := ProviderLimits{
		ProviderID:  providerID,
		Label:       label,
		Source:      "antigravity statusLine",
		FetchedAtMs: nowMs,
	}
	if snap.PlanTier != "" {
		plan := snap.PlanTier
		pl.PlanType = &plan
	}
	var windows []*LimitWindow
	for _, bucket := range antigravityQuotaOrder {
		w, ok := snap.Quota[bucket.key]
		if !ok {
			continue
		}
		windows = append(windows, quotaLimitWindow(w, bucket.minutes, bucket.tag))
	}
	if len(windows) > 0 {
		pl.Primary = windows[0]
	}
	if len(windows) > 1 {
		pl.Secondary = windows[1]
	}
	if len(windows) > 2 {
		pl.Tertiary = windows[2]
	}
	if len(windows) > 3 {
		pl.Extra = windows[3:]
	}
	return pl
}

// quotaLimitWindow converts one statusLine quota bucket into a LimitWindow.
// ResetsAt is parsed from the bucket's own absolute reset_time rather than
// derived from a relative "seconds remaining" figure, which would only be
// accurate at the instant it was captured. minutes and tag come from the
// bucket id: a reset_time of the Unix epoch is not a duration.
func quotaLimitWindow(w antigravity.QuotaWindow, minutes int, tag string) *LimitWindow {
	used := (1 - w.RemainingFraction) * 100
	if used < 0 {
		used = 0
	}
	if used > 100 {
		used = 100
	}
	window := LimitWindow{UsedPercentage: used, Tag: tag, WindowMinutes: &minutes}
	if t, err := time.Parse(time.RFC3339, w.ResetTime); err == nil && t.Unix() > 0 {
		resetsAt := t.Unix()
		window.ResetsAt = &resetsAt
	}
	return &window
}
