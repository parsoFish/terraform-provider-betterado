package approvalsandchecks

// task_check_common.go — shared plumbing for the resources and data sources that wrap a
// "Task Check" configuration whose definitionRef is not one of the three hard-wired
// definitions (branch control, business hours, REST API): betterado_check_task,
// betterado_check_azure_function, betterado_check_azure_monitor.
//
// A task check is a check configuration of type "Task Check" whose settings carry
// {definitionRef, displayName, inputs, linkedVariableGroup, retryInterval}.
//
// Every helper in this file is prefixed taskCheck so it cannot collide with a helper of
// another check resource in this package.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

const (
	// taskCheckDefaultTimeoutMinutes is the timeout the service applies when none is sent.
	taskCheckDefaultTimeoutMinutes = 1440
	// taskCheckSettleTimeout bounds how long a write waits for the service to return the
	// settings of a check it has just written.
	taskCheckSettleTimeout = 60 * time.Second
	// taskCheckSettleInterval is the pause between settle polls.
	taskCheckSettleInterval = 2 * time.Second
)

// taskCheckDefinitionRef identifies the task a task check runs.
type taskCheckDefinitionRef struct {
	ID      string
	Name    string
	Version string
}

func (d taskCheckDefinitionRef) settingsValue() map[string]interface{} {
	return map[string]interface{}{"id": d.ID, "name": d.Name, "version": d.Version}
}

// taskCheckSettings is the decoded "settings" object of a task check configuration.
type taskCheckSettings struct {
	DisplayName         string
	Definition          taskCheckDefinitionRef
	Inputs              map[string]string
	RetryInterval       *int64
	LinkedVariableGroup *string
}

// taskCheckEnvelope is the writable part of a check configuration that is outside settings.
type taskCheckEnvelope struct {
	ID                 string
	ProjectID          string
	TargetResourceID   string
	TargetResourceType string
	Timeout            int64
	Version            int64
}

// taskCheckBuildConfiguration assembles the request body of a task check write.
func taskCheckBuildConfiguration(env taskCheckEnvelope, s taskCheckSettings) (*pipelineschecksextras.CheckConfiguration, error) {
	inputs := make(map[string]interface{}, len(s.Inputs))
	for k, v := range s.Inputs {
		inputs[k] = v
	}
	settings := map[string]interface{}{
		"definitionRef": s.Definition.settingsValue(),
		"displayName":   s.DisplayName,
		"inputs":        inputs,
	}
	if s.RetryInterval != nil {
		settings["retryInterval"] = int(*s.RetryInterval)
	}
	if s.LinkedVariableGroup != nil && *s.LinkedVariableGroup != "" {
		settings["linkedVariableGroup"] = *s.LinkedVariableGroup
	}
	version := int(env.Version)
	timeout := int(env.Timeout)
	if timeout == 0 {
		timeout = taskCheckDefaultTimeoutMinutes
	}
	targetID := env.TargetResourceID
	targetType := env.TargetResourceType
	check := &pipelineschecksextras.CheckConfiguration{
		Type:     approvalAndCheckType.TaskCheck,
		Settings: settings,
		Resource: &pipelineschecksextras.Resource{Id: &targetID, Type: &targetType},
		Version:  &version,
		Timeout:  &timeout,
	}
	if env.ID != "" {
		id, err := strconv.Atoi(env.ID)
		if err != nil {
			return nil, fmt.Errorf("check id %q is not an integer: %w", env.ID, err)
		}
		check.Id = &id
	}
	return check, nil
}

// taskCheckDecodeSettings decodes the settings object the service returned.
func taskCheckDecodeSettings(check *pipelineschecksextras.CheckConfiguration) (*taskCheckSettings, error) {
	if check == nil || check.Settings == nil {
		return nil, fmt.Errorf("the service returned no settings for the check")
	}
	raw, err := json.Marshal(check.Settings)
	if err != nil {
		return nil, fmt.Errorf("encoding settings: %w", err)
	}
	var wire struct {
		DisplayName   string `json:"displayName"`
		DefinitionRef struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"definitionRef"`
		Inputs              map[string]interface{} `json:"inputs"`
		RetryInterval       *float64               `json:"retryInterval"`
		LinkedVariableGroup *string                `json:"linkedVariableGroup"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("decoding settings: %w", err)
	}
	out := &taskCheckSettings{
		DisplayName: wire.DisplayName,
		Definition: taskCheckDefinitionRef{
			ID: wire.DefinitionRef.ID, Name: wire.DefinitionRef.Name, Version: wire.DefinitionRef.Version,
		},
		Inputs:              make(map[string]string, len(wire.Inputs)),
		LinkedVariableGroup: wire.LinkedVariableGroup,
	}
	for k, v := range wire.Inputs {
		switch typed := v.(type) {
		case string:
			out.Inputs[k] = typed
		case nil:
			// A null input is the same as an absent one.
		default:
			out.Inputs[k] = fmt.Sprint(typed)
		}
	}
	if wire.RetryInterval != nil {
		v := int64(*wire.RetryInterval)
		out.RetryInterval = &v
	}
	return out, nil
}

// taskCheckApplyEnvelope copies id, target, timeout and version from a service response.
func taskCheckApplyEnvelope(env *taskCheckEnvelope, check *pipelineschecksextras.CheckConfiguration) error {
	if check == nil || check.Id == nil {
		return fmt.Errorf("the service returned a check without an id")
	}
	env.ID = strconv.Itoa(*check.Id)
	if check.Resource != nil {
		if check.Resource.Id != nil {
			env.TargetResourceID = *check.Resource.Id
		}
		if check.Resource.Type != nil {
			env.TargetResourceType = *check.Resource.Type
		}
	}
	env.Timeout = taskCheckDefaultTimeoutMinutes
	if check.Timeout != nil {
		env.Timeout = int64(*check.Timeout)
	}
	if check.Version != nil {
		env.Version = int64(*check.Version)
	}
	return nil
}

// taskCheckIsTaskCheck reports whether the configuration is a Task Check.
func taskCheckIsTaskCheck(check *pipelineschecksextras.CheckConfiguration) bool {
	if check == nil || check.Type == nil || check.Type.Id == nil || approvalAndCheckType.TaskCheck.Id == nil {
		return false
	}
	return *check.Type.Id == *approvalAndCheckType.TaskCheck.Id
}

// taskCheckAPI is the part of the check client the task check helpers use.
type taskCheckAPI interface {
	AddCheckConfiguration(context.Context, pipelineschecksextras.AddCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error)
	UpdateCheckConfiguration(context.Context, pipelineschecksextras.UpdateCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error)
	GetCheckConfiguration(context.Context, pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error)
	DeleteCheckConfiguration(context.Context, pipelineschecksextras.DeleteCheckConfigurationArgs) error
}

// taskCheckPoller waits between settle polls; replaced in tests.
type taskCheckPoller struct {
	timeout  time.Duration
	interval time.Duration
}

func taskCheckDefaultPoller() taskCheckPoller {
	return taskCheckPoller{timeout: taskCheckSettleTimeout, interval: taskCheckSettleInterval}
}

// taskCheckWrite sends a create (check.Id == nil) or update, and returns the written
// configuration. The state of a write is built from the write's own response; when the
// response lacks the settings, the read is polled (bounded, context-aware) until the
// service returns them for the written id.
func taskCheckWrite(ctx context.Context, api taskCheckAPI, projectID string, check *pipelineschecksextras.CheckConfiguration, poll taskCheckPoller) (*pipelineschecksextras.CheckConfiguration, error) {
	var written *pipelineschecksextras.CheckConfiguration
	var err error
	if check.Id == nil {
		written, err = api.AddCheckConfiguration(ctx, pipelineschecksextras.AddCheckConfigurationArgs{
			Project: &projectID, Configuration: check,
		})
	} else {
		written, err = api.UpdateCheckConfiguration(ctx, pipelineschecksextras.UpdateCheckConfigurationArgs{
			Project: &projectID, Configuration: check, Id: check.Id,
		})
	}
	if err != nil {
		return nil, err
	}
	if written == nil || written.Id == nil {
		return nil, fmt.Errorf("the service accepted the write but returned no check id")
	}
	if written.Settings != nil {
		return written, nil
	}
	return taskCheckPollSettings(ctx, api, projectID, *written.Id, poll)
}

func taskCheckPollSettings(ctx context.Context, api taskCheckAPI, projectID string, id int, poll taskCheckPoller) (*pipelineschecksextras.CheckConfiguration, error) {
	deadline := time.Now().Add(poll.timeout)
	for {
		check, notFound, err := taskCheckRead(ctx, api, projectID, id)
		if err != nil {
			return nil, err
		}
		if !notFound && check != nil && check.Settings != nil {
			return check, nil
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("timed out after %s waiting for check %d to be readable with its settings", poll.timeout, id)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(poll.interval):
		}
	}
}

// taskCheckRead reads one check with its settings. notFound is true when the service
// reports it does not exist; every other error is returned.
func taskCheckRead(ctx context.Context, api taskCheckAPI, projectID string, id int) (*pipelineschecksextras.CheckConfiguration, bool, error) {
	expand := pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings
	check, err := api.GetCheckConfiguration(ctx, pipelineschecksextras.GetCheckConfigurationArgs{
		Project: &projectID, Id: &id, Expand: &expand,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, true, nil
		}
		return nil, false, err
	}
	if check == nil || check.Id == nil {
		return nil, true, nil
	}
	return check, false, nil
}

// taskCheckDelete removes a check; a check that is already gone is not an error.
func taskCheckDelete(ctx context.Context, api taskCheckAPI, projectID string, id int) error {
	err := api.DeleteCheckConfiguration(ctx, pipelineschecksextras.DeleteCheckConfigurationArgs{
		Project: &projectID, Id: &id,
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		return err
	}
	return nil
}

// ── Value helpers ────────────────────────────────────────────────────────────

// taskCheckOptionalString is the input's value, or null when the input is absent or empty.
func taskCheckOptionalString(inputs map[string]string, key string) types.String {
	if v, ok := inputs[key]; ok && v != "" {
		return types.StringValue(v)
	}
	return types.StringNull()
}

// taskCheckStringOrDefault is the input's value, or def when the input is absent.
func taskCheckStringOrDefault(inputs map[string]string, key, def string) string {
	if v, ok := inputs[key]; ok && v != "" {
		return v
	}
	return def
}

// taskCheckPtrString returns a pointer to v, or nil when v is null, unknown or empty.
func taskCheckPtrString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil
	}
	s := v.ValueString()
	return &s
}

// taskCheckSetInput records an optional string attribute as an input when it is set.
func taskCheckSetInput(inputs map[string]string, key string, v types.String) {
	if p := taskCheckPtrString(v); p != nil {
		inputs[key] = *p
	}
}

// taskCheckJoinSorted joins the values with commas in lexical order, the form the
// multi-select inputs use.
func taskCheckJoinSorted(values []string) string {
	sorted := append([]string(nil), values...)
	sort.Strings(sorted)
	return strings.Join(sorted, ",")
}

// taskCheckSplitList splits a comma-separated multi-select input into trimmed values.
func taskCheckSplitList(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// taskCheckRetryPtr returns the retry interval to send, or nil when it is unset or zero
// (the service treats an absent interval as zero).
func taskCheckRetryPtr(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() || v.ValueInt64() <= 0 {
		return nil
	}
	n := v.ValueInt64()
	return &n
}

// taskCheckRetryValue is the retry interval as a framework value; zero when the service
// holds none.
func taskCheckRetryValue(v *int64) types.Int64 {
	if v == nil {
		return types.Int64Value(0)
	}
	return types.Int64Value(*v)
}

// taskCheckVariableGroupValue is the linked variable group as a framework value.
func taskCheckVariableGroupValue(v *string) types.String {
	if v == nil || *v == "" {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// taskCheckReadForDataSource reads the check a data source describes. The check must exist
// and, when wantDefinitionID is set, must run that task definition; anything else is an
// error that names what was found.
func taskCheckReadForDataSource(ctx context.Context, api taskCheckAPI, projectID, checkID, wantDefinitionID, label string) (*pipelineschecksextras.CheckConfiguration, error) {
	id, err := strconv.Atoi(checkID)
	if err != nil {
		return nil, fmt.Errorf("check id %q is not an integer: %w", checkID, err)
	}
	check, notFound, err := taskCheckRead(ctx, api, projectID, id)
	if err != nil {
		return nil, fmt.Errorf("reading check %d: %w", id, err)
	}
	if notFound {
		return nil, fmt.Errorf("check %d does not exist in project %s", id, projectID)
	}
	if wantDefinitionID == "" {
		if !taskCheckIsTaskCheck(check) {
			return nil, fmt.Errorf("check %d is not a task check", id)
		}
		return check, nil
	}
	settings, err := taskCheckDecodeSettings(check)
	if err != nil {
		return nil, fmt.Errorf("check %d: %w", id, err)
	}
	if !taskCheckIsTaskCheck(check) || !strings.EqualFold(settings.Definition.ID, wantDefinitionID) {
		return nil, fmt.Errorf("check %d is not %s (task definition %q)", id, label, settings.Definition.ID)
	}
	return check, nil
}
