package taskagent

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// agentCloudNotFoundTypeKey is the type key the service answers with for an
// agent cloud that does not exist. It arrives as HTTP 500, not 404.
const agentCloudNotFoundTypeKey = "TaskAgentCloudNotFoundException"

// agentCloudGone reports whether err says the agent cloud does not exist.
func agentCloudGone(err error) bool {
	return utils.ResponseWasNotFound(err) || utils.ResponseWasTypeKey(err, agentCloudNotFoundTypeKey)
}

// agentCloudStringOrNull maps an unset or empty API string to null.
func agentCloudStringOrNull(v *string) types.String {
	if v == nil || *v == "" {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// agentCloudIntOrNull maps an unset API integer to null.
func agentCloudIntOrNull(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// agentCloudSetString returns a pointer to the configured value, or nil when
// the attribute is null or unknown.
func agentCloudSetString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// agentCloudSetInt returns a pointer to the configured value, or nil when the
// attribute is null or unknown.
func agentCloudSetInt(v types.Int64) *int {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	i := int(v.ValueInt64())
	return &i
}

// agentCloudKnown returns planned when the plan knows it and fallback (what
// the service reported, null when it reported nothing) when it does not: a
// state may not hold an unknown.
func agentCloudKnown[T interface{ IsUnknown() bool }](planned, fallback T) T {
	if planned.IsUnknown() {
		return fallback
	}
	return planned
}

// agentCloudParseID parses an agent cloud's integer id.
func agentCloudParseID(raw string) (int, error) {
	id, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("agent cloud id %q is not an integer: %w", raw, err)
	}
	return id, nil
}

// agentCloudFlat is an agent cloud as the service reports it, without the
// write-only shared secret.
type agentCloudFlat struct {
	id                            types.String
	agentCloudID                  types.Int64
	name                          types.String
	cloudType                     types.String
	internal                      types.Bool
	acquireAgentEndpoint          types.String
	releaseAgentEndpoint          types.String
	getAgentDefinitionEndpoint    types.String
	getAgentRequestStatusEndpoint types.String
	getAccountParallelismEndpoint types.String
	acquisitionTimeout            types.Int64
	maxParallelism                types.Int64
}

func agentCloudFlatten(c *taskagent.TaskAgentCloud) agentCloudFlat {
	flat := agentCloudFlat{
		id:                            types.StringNull(),
		agentCloudID:                  agentCloudIntOrNull(c.AgentCloudId),
		name:                          agentCloudStringOrNull(c.Name),
		cloudType:                     agentCloudStringOrNull(c.Type),
		internal:                      types.BoolValue(c.Internal != nil && *c.Internal),
		acquireAgentEndpoint:          agentCloudStringOrNull(c.AcquireAgentEndpoint),
		releaseAgentEndpoint:          agentCloudStringOrNull(c.ReleaseAgentEndpoint),
		getAgentDefinitionEndpoint:    agentCloudStringOrNull(c.GetAgentDefinitionEndpoint),
		getAgentRequestStatusEndpoint: agentCloudStringOrNull(c.GetAgentRequestStatusEndpoint),
		getAccountParallelismEndpoint: agentCloudStringOrNull(c.GetAccountParallelismEndpoint),
		acquisitionTimeout:            agentCloudIntOrNull(c.AcquisitionTimeout),
		maxParallelism:                agentCloudIntOrNull(c.MaxParallelism),
	}
	if c.Id != nil && *c.Id != uuid.Nil {
		flat.id = types.StringValue(c.Id.String())
	}
	return flat
}

// agentCloudGet reads one agent cloud by its integer id. A nil result with a
// nil error means the cloud does not exist.
func agentCloudGet(ctx context.Context, c taskagent.Client, id int) (*taskagent.TaskAgentCloud, error) {
	cloud, err := c.GetAgentCloud(ctx, taskagent.GetAgentCloudArgs{AgentCloudId: &id})
	if err != nil {
		if agentCloudGone(err) {
			return nil, nil
		}
		return nil, err
	}
	if cloud == nil || cloud.AgentCloudId == nil {
		return nil, nil
	}
	return cloud, nil
}

// agentCloudFindByUUID finds an agent cloud in the list by its UUID.
func agentCloudFindByUUID(ctx context.Context, c taskagent.Client, id uuid.UUID) (*taskagent.TaskAgentCloud, error) {
	clouds, err := c.GetAgentClouds(ctx, taskagent.GetAgentCloudsArgs{})
	if err != nil {
		return nil, err
	}
	if clouds == nil {
		return nil, nil
	}
	for i := range *clouds {
		if cur := (*clouds)[i]; cur.Id != nil && *cur.Id == id {
			return &cur, nil
		}
	}
	return nil, nil
}
