package runhistory

import (
	"sort"
	"strconv"
	"strings"
)

type parameterSet map[string]*string

func comparisonDifferences(runs []Run) []ParameterDifference {
	parameters := make([]parameterSet, len(runs))
	keys := make(map[string]struct{})
	for index, run := range runs {
		parameters[index] = comparisonParameters(run)
		for key := range parameters[index] {
			keys[key] = struct{}{}
		}
	}
	sortedKeys := make([]string, 0, len(keys))
	for key := range keys {
		sortedKeys = append(sortedKeys, key)
	}
	sort.Strings(sortedKeys)
	result := make([]ParameterDifference, 0)
	for _, key := range sortedKeys {
		values := make([]RunParameterValue, 0, len(runs))
		var first *string
		different := false
		for index, run := range runs {
			value := parameters[index][key]
			if index == 0 {
				first = value
			} else if !sameOptionalString(first, value) {
				different = true
			}
			values = append(values, RunParameterValue{RunID: run.ID, Value: cloneString(value)})
		}
		if !different {
			continue
		}
		parts := strings.SplitN(key, "\x00", 2)
		result = append(result, ParameterDifference{Scope: parts[0], Parameter: parts[1], Values: values})
	}
	return result
}

func comparisonParameters(run Run) parameterSet {
	values := make(parameterSet)
	values.set("run", "requested.agent_definition", optionalString(run.Requested.AgentDefinition))
	values.set("run", "requested.agent_config", optionalString(run.Requested.AgentConfig))
	values.set("run", "requested.model", optionalString(run.Requested.Model))
	values.set("run", "requested.effort", optionalString(run.Requested.Effort))
	values.set("run", "requested.execution_profile", optionalString(run.Requested.ExecutionProfile))
	values.set("run", "requested.cli_version", optionalString(run.Requested.CLIVersion))
	values.set("run", "execution.mode", stringPointer(run.Execution.Mode))
	values.set("run", "execution.max_concurrency", stringPointer(strconv.Itoa(run.Execution.MaxConcurrency)))
	values.set("run", "execution.fail_fast", stringPointer(strconv.FormatBool(run.Execution.FailFast)))
	values.set("run", "execution.retry_count", stringPointer(strconv.Itoa(run.Execution.RetryCount)))
	values.set("run", "execution.instance_timeout_seconds", stringPointer(strconv.Itoa(run.Execution.InstanceTimeoutSeconds)))
	values.set("run", "execution.samples_per_case", stringPointer(strconv.Itoa(run.Execution.SamplesPerCase)))
	values.set("run", "execution.requested_platform", optionalString(run.Execution.RequestedPlatform))
	setBudgetParameters(values, run.Execution.AgentBudget)
	values.set("run", "resolved_models", optionalString(strings.Join(run.ResolvedModels, ",")))
	values.set("run", "resolved_platforms", optionalString(strings.Join(run.ResolvedPlatforms, ",")))
	values.set("run", "observed_agent_versions", optionalString(strings.Join(run.ObservedAgentVersions, ",")))
	for _, item := range run.Cases {
		setCaseParameters(values, item)
	}
	return values
}

func setBudgetParameters(values parameterSet, budget *AgentBudget) {
	if budget == nil {
		for _, name := range []string{"deadline_seconds", "observed_input_tokens", "observed_output_tokens", "observed_total_tokens"} {
			values.set("run", "execution.agent_budget."+name, nil)
		}
		return
	}
	values.set("run", "execution.agent_budget.deadline_seconds", stringPointer(strconv.Itoa(budget.DeadlineSeconds)))
	values.set("run", "execution.agent_budget.observed_input_tokens", stringPointer(strconv.FormatInt(budget.ObservedInputTokens, 10)))
	values.set("run", "execution.agent_budget.observed_output_tokens", stringPointer(strconv.FormatInt(budget.ObservedOutputTokens, 10)))
	values.set("run", "execution.agent_budget.observed_total_tokens", stringPointer(strconv.FormatInt(budget.ObservedTotalTokens, 10)))
}

func setCaseParameters(values parameterSet, item CaseSummary) {
	scope := "case:" + item.Identity.OriginalSuite + "/" + item.Identity.OriginalCaseID + "[" + item.CaseID + "]"
	identity := item.Identity
	values.set(scope, "task_fingerprint", optionalString(identity.TaskFingerprint))
	values.set(scope, "protocol_fingerprint", optionalString(identity.ProtocolFingerprint))
	values.set(scope, "adapter_version", optionalString(identity.AdapterVersion))
	values.set(scope, "source.kind", optionalString(identity.Source.Kind))
	values.set(scope, "source.repository_url", optionalString(identity.Source.RepositoryURL))
	values.set(scope, "source.revision", optionalString(identity.Source.Revision))
	values.set(scope, "source.dataset_revision", optionalString(identity.Source.DatasetRevision))
	values.set(scope, "source.content_sha256", optionalString(identity.Source.ContentSHA256))
	values.set(scope, "content.prompt_sha256", optionalString(identity.Content.PromptSHA256))
	values.set(scope, "content.tests_sha256", optionalString(identity.Content.TestsSHA256))
	values.set(scope, "content.grader_sha256", optionalString(identity.Content.GraderSHA256))
	values.set(scope, "content.environment_sha256", optionalString(identity.Content.EnvironmentSHA256))
	values.set(scope, "content.image_digest", optionalString(identity.Content.ImageDigest))
	values.set(scope, "protocol.test_command", stringPointer(strings.Join(identity.Protocol.TestCommand, "\x1f")))
	values.set(scope, "protocol.agent_cwd", optionalString(identity.Protocol.AgentCwd))
	values.set(scope, "protocol.test_cwd", optionalString(identity.Protocol.TestCwd))
	values.set(scope, "protocol.test_timeout_seconds", stringPointer(strconv.Itoa(identity.Protocol.TestTimeoutSeconds)))
	values.set(scope, "protocol.effective_platform", cloneString(identity.Protocol.EffectivePlatform))
	values.set(scope, "protocol.resolved_image_digest", optionalString(identity.Protocol.ResolvedImageDigest))
	values.set(scope, "samples", stringPointer(strconv.Itoa(item.Scheduled)))
	values.set(scope, "actual_platforms", optionalString(samplePlatforms(item.Samples)))
}

func (values parameterSet) set(scope, parameter string, value *string) {
	values[scope+"\x00"+parameter] = value
}

func optionalString(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return stringPointer(value)
}

func sameOptionalString(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}
