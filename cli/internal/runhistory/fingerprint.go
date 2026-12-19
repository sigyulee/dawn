package runhistory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

func canonicalFingerprint(value any) string {
	body, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
