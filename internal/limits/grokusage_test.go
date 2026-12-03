package limits

import "testing"

func TestParseGrokUsageReport(t *testing.T) {
	email := "a@b.c"
	raw := []byte(`{
		"status": "ok",
		"plan": "Pro+",
		"period": "monthly",
		"usedPercent": 8.5,
		"resetsAt": "2026-12-27T19:13:19Z",
		"payAsYouGo": {"mode": "limited", "usedCents": 0, "limitCents": 12000}
	}`)
	got := ParseGrokUsageReport(raw, 1_700_000_000_000, &email)
	if got == nil || got.Primary == nil || got.Primary.UsedPercentage != 8.5 {
		t.Fatalf("%+v", got)
	}
	if got.Source != "grok usage" {
		t.Fatalf("source %q", got.Source)
	}
	if got.PlanType == nil || *got.PlanType != "Pro+" {
		t.Fatalf("plan %v", got.PlanType)
	}
	if got.Primary.WindowMinutes == nil || *got.Primary.WindowMinutes != 30*24*60 {
		t.Fatalf("window %v", got.Primary.WindowMinutes)
	}
	if got.Primary.ResetsAt == nil || *got.Primary.ResetsAt != 1798398799 {
		t.Fatalf("reset %v", got.Primary.ResetsAt)
	}
	if got.Note == nil || *got.Note != "account a@b.c · on-demand $0.00 / $120.00" {
		t.Fatalf("note %v", got.Note)
	}
	if ParseGrokUsageReport([]byte(`{"status":"noBillingData"}`), 0, nil) != nil {
		t.Fatal("a report without a meter must not invent one")
	}
}

func TestCollectGrokLimits_UsageReportOutranksDeadRPC(t *testing.T) {
	useAgentDB(t, grokObservationRows(grokAccountEmail, grokAccountID)...)
	var opts CollectGrokLimitsOptions
	for _, deadEnd := range grokDeadEnds() {
		if deadEnd.name == "no rate meters" {
			opts = deadEnd.options(t)
		}
	}
	opts.FetchUsageReport = func(int64, *string) *ProviderLimits {
		return ParseGrokUsageReport([]byte(`{
			"status": "ok",
			"plan": "Pro+",
			"period": "monthly",
			"usedPercent": 9,
			"resetsAt": "2026-12-27T19:13:19Z",
			"payAsYouGo": {"mode": "limited", "usedCents": 0, "limitCents": 12000}
		}`), grokNowMs, nil)
	}
	got := CollectGrokLimits(grokNowMs, opts)
	if got.Source != "grok usage" || got.Primary == nil || got.Primary.UsedPercentage != 9 {
		t.Fatalf("Source %q Primary %v", got.Source, got.Primary)
	}
	if got.PlanType == nil || *got.PlanType != "Pro+" {
		t.Fatalf("plan %v", got.PlanType)
	}
	if got.FetchedAtMs != grokNowMs {
		t.Fatalf("fetched %d", got.FetchedAtMs)
	}
}
