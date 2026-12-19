package usage

import "testing"

func TestCachedTokensAreKnownAndCloned(t *testing.T) {
	cached := int64(0)
	original := &Metrics{CachedInputTokens: &cached}
	copied := Clone(original)
	if !Known(original) || copied == nil || copied.CachedInputTokens == nil || *copied.CachedInputTokens != 0 {
		t.Fatal("known zero cached usage was lost")
	}
	cached = 9
	if *copied.CachedInputTokens != 0 {
		t.Fatal("cached token clone aliases its source")
	}
}
