package agentserverembed

import "embed"

//go:embed generated/manifest.json generated/definitions.json
//go:embed generated/agent-server-linux-amd64 generated/agent-server-linux-arm64
var embeddedFiles embed.FS
