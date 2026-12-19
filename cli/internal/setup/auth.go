package setup

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

type selectedAuth struct {
	mode string
	file string
	env  map[string]string
}

func resolveAuth(basics wizard.Basics) (selectedAuth, error) {
	return resolveAuthWithRaw(basics, basics.AuthValue)
}

func resolveAuthWithRaw(basics wizard.Basics, rawAuthPath string) (selectedAuth, error) {
	auth := selectedAuth{}
	explicit := make(map[string]string)
	switch basics.AuthMode {
	case wizard.AuthFile:
		auth.mode = "auth_json"
		path, err := expandPath(basics.AuthValue)
		if err != nil {
			return auth, fmt.Errorf("resolve auth.json path: %w", err)
		}
		if err := checkAuthFile(rawAuthPath, path); err != nil {
			return auth, err
		}
		auth.file = path
	case wizard.CodexKey:
		auth.mode = "codex_api_key"
		if value := strings.TrimSpace(basics.AuthValue); value != "" {
			explicit["CODEX_API_KEY"] = value
		}
	case wizard.CodexToken:
		auth.mode = "codex_access_token"
		if value := strings.TrimSpace(basics.AuthValue); value != "" {
			explicit["CODEX_ACCESS_TOKEN"] = value
		}
	case wizard.OpenAIKey:
		auth.mode = "openai_api_key"
		if value := strings.TrimSpace(basics.AuthValue); value != "" {
			explicit["OPENAI_API_KEY"] = value
		}
	default:
		return auth, fmt.Errorf("select a supported authentication mode")
	}
	env, err := localexecutor.SelectAuthEnvironment(auth.mode, explicit)
	if err != nil {
		return selectedAuth{}, fmt.Errorf("selected authentication is unavailable: %w", err)
	}
	auth.env = env
	return auth, nil
}

func checkAuthFile(rawPath, path string) error {
	if path == "" {
		return &PathError{Resource: ResourceAuthFile, RawPath: rawPath, ResolvedPath: path, SuggestedRecovery: RecoveryChooseFile, Detail: "select an auth.json file"}
	}
	info, err := os.Stat(path)
	if err != nil {
		return &PathError{Resource: ResourceAuthFile, RawPath: rawPath, ResolvedPath: path, SuggestedRecovery: RecoveryChooseFile, Detail: "selected auth.json file is unavailable", Err: err}
	}
	if !info.Mode().IsRegular() {
		return &PathError{Resource: ResourceAuthFile, RawPath: rawPath, ResolvedPath: path, SuggestedRecovery: RecoveryChooseFile, Detail: "selected auth.json path is not a regular file"}
	}
	file, err := os.Open(path)
	if err != nil {
		return &PathError{Resource: ResourceAuthFile, RawPath: rawPath, ResolvedPath: path, SuggestedRecovery: RecoveryRetry, Detail: "open selected auth.json file", Err: err}
	}
	defer file.Close()
	const maxAuthBytes = 2 * 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(file, maxAuthBytes+1))
	if err != nil {
		return fmt.Errorf("read selected auth.json file: %w", err)
	}
	if len(body) > maxAuthBytes {
		return fmt.Errorf("selected auth.json file exceeds 2 MiB")
	}
	var document struct {
		APIKey string `json:"OPENAI_API_KEY"`
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		return fmt.Errorf("selected auth.json file is not valid credential JSON")
	}
	if strings.TrimSpace(document.APIKey) == "" && strings.TrimSpace(document.Tokens.AccessToken) == "" {
		return fmt.Errorf("selected auth.json file has no access token or OpenAI key")
	}
	return nil
}
