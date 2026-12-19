package wizard

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"

	"dawn.local/dawn/runner/runner-core/platform"
)

// PreparationKey fingerprints only the settings consumed by preparation.
// Its digest is safe to compare or log because it never contains plaintext
// credential material.
func PreparationKey(basics Basics) string {
	encoded := []byte("dawn-preparation-v2")
	appendText := func(value string) {
		encoded = binary.AppendUvarint(encoded, uint64(len(value)))
		encoded = append(encoded, value...)
	}

	appendText(string(basics.AuthMode))
	appendText(basics.AuthValue)
	encoded = binary.AppendUvarint(encoded, uint64(len(basics.Suites)))
	for _, suite := range basics.Suites {
		appendText(suite)
	}
	appendText(basics.CacheRoot)
	appendText(basics.ScratchRoot)
	appendText(basics.ImageArchiveDir)
	appendText(basics.DockerContext)
	encoded = binary.AppendVarint(encoded, int64(basics.Concurrency))
	target, err := platform.ParseTarget(string(basics.TargetPlatform))
	if err != nil {
		target = basics.TargetPlatform
	}
	appendText(string(target))

	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}
