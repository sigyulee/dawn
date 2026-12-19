package runresults

import (
	"testing"

	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/usage"
)

func TestSummaryReportsCachedTokensAndCoverage(t *testing.T) {
	cached := int64(40)
	summary := Build(store.Run{}, []store.Instance{{InstanceID: "known"}, {InstanceID: "unknown"}}, []store.StoredInstanceResult{{InstanceID: "known", Usage: &usage.Metrics{CachedInputTokens: &cached}}})
	if summary.Usage.CachedInputTokens != 40 || summary.Usage.InstancesWithCachedInputTokens != 1 {
		t.Fatalf("cached aggregate lost: %+v", summary.Usage)
	}
}
