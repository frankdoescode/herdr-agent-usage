package limits

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"time"
)

// grokUsageTimeout bounds `grok usage --json`. The command waits on Grok's
// background service, which is slower than a local file read.
const grokUsageTimeout = 10 * time.Second

// grokUsageReport is the JSON from `grok usage --json`. One usedPercent is
// the plan's included monthly (or weekly) meter. payAsYouGo is the separate
// on-demand cap. The settings screen's other-models meter is not in this
// report.
type grokUsageReport struct {
	Status      string   `json:"status"`
	Plan        string   `json:"plan"`
	Period      string   `json:"period"`
	UsedPercent *float64 `json:"usedPercent"`
	ResetsAt    string   `json:"resetsAt"`
	PayAsYouGo  *struct {
		Mode       string  `json:"mode"`
		UsedCents  float64 `json:"usedCents"`
		LimitCents float64 `json:"limitCents"`
	} `json:"payAsYouGo"`
}

// ParseGrokUsageReport turns one `grok usage --json` document into a meter.
// Anything other than status "ok" with a finite usedPercent is not a meter.
func ParseGrokUsageReport(data []byte, nowMs int64, email *string) *ProviderLimits {
	var report grokUsageReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil
	}
	if report.Status != "ok" || report.UsedPercent == nil {
		return nil
	}
	used := *report.UsedPercent
	if math.IsNaN(used) || math.IsInf(used, 0) {
		return nil
	}
	if used < 0 {
		used = 0
	}
	if used > 100 {
		used = 100
	}
	minutes := grokUsageWindowMinutes(report.Period)
	primary := &LimitWindow{UsedPercentage: used, WindowMinutes: &minutes}
	if sec := parseResetsAtEpochSeconds(report.ResetsAt); sec != nil {
		primary.ResetsAt = sec
	}
	var plan *string
	if report.Plan != "" {
		plan = &report.Plan
	}
	return &ProviderLimits{
		ProviderID:  "grok",
		Label:       "Grok",
		Primary:     primary,
		PlanType:    plan,
		Source:      "grok usage",
		FetchedAtMs: nowMs,
		Note:        grokUsageNote(email, report),
	}
}

func grokUsageWindowMinutes(period string) int {
	if period == "weekly" {
		return 7 * 24 * 60
	}
	return 30 * 24 * 60
}

func grokUsageNote(email *string, report grokUsageReport) *string {
	var parts []string
	if email != nil && *email != "" {
		parts = append(parts, "account "+*email)
	}
	if pay := report.PayAsYouGo; pay != nil {
		switch pay.Mode {
		case "limited":
			if pay.LimitCents > 0 {
				parts = append(parts, fmt.Sprintf(
					"on-demand $%.2f / $%.2f",
					pay.UsedCents/100, pay.LimitCents/100,
				))
			}
		case "unlimited":
			parts = append(parts, "on-demand unlimited")
		}
	}
	if len(parts) == 0 {
		return nil
	}
	note := parts[0]
	for _, part := range parts[1:] {
		note += " · " + part
	}
	return &note
}

// TryGrokUsageCLI runs `grok usage --json` and parses the plan meter.
// GROK_BIN selects the executable, otherwise `grok` is resolved from PATH.
func TryGrokUsageCLI(nowMs int64, email *string) *ProviderLimits {
	name := os.Getenv("GROK_BIN")
	if name == "" {
		name = "grok"
	}
	binary, err := exec.LookPath(name)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), grokUsageTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "usage", "--json")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil && stdout.Len() == 0 {
		return nil
	}
	return ParseGrokUsageReport(stdout.Bytes(), nowMs, email)
}
