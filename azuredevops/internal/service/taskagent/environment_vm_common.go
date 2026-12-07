package taskagent

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/environmentvm"
)

// The service is eventually consistent after a write: a group or machine that
// was just created can answer 404 for a few seconds, and a deleted one can
// still be served. A write is therefore followed by a bounded, context-aware
// wait before state is built from a read.
const (
	environmentVMSettleInterval = 2 * time.Second
	environmentVMSettleTimeout  = 2 * time.Minute
)

// environmentVMMachineAttrTypes is the object type of one entry of a virtual
// machine group's virtual_machines list.
var environmentVMMachineAttrTypes = map[string]attr.Type{
	"id":         types.Int64Type,
	"agent_id":   types.Int64Type,
	"agent_name": types.StringType,
	"tags":       types.SetType{ElemType: types.StringType},
}

// environmentVMMachineObjectType is the element type of virtual_machines.
var environmentVMMachineObjectType = types.ObjectType{AttrTypes: environmentVMMachineAttrTypes}

// environmentVMConfigure extracts the aggregated client from provider data.
func environmentVMConfigure(data any, diags *diag.Diagnostics) *client.AggregatedClient {
	if data == nil {
		return nil
	}
	agg, ok := data.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", data))
		return nil
	}
	return agg
}

// environmentVMImportID is a parsed import id <project_id>/<environment_id>/<resource_id>.
type environmentVMImportID struct {
	project       string
	environmentID int64
	resourceID    int64
}

// environmentVMParseImportID parses <project_id>/<environment_id>/<resource_id>.
func environmentVMParseImportID(id string) (environmentVMImportID, error) {
	parts := strings.Split(id, "/")
	if len(parts) != 3 || parts[0] == "" {
		return environmentVMImportID{}, fmt.Errorf("expected <project_id>/<environment_id>/<resource_id>, got %q", id)
	}
	environmentID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || environmentID <= 0 {
		return environmentVMImportID{}, fmt.Errorf("environment id %q is not a positive integer", parts[1])
	}
	resourceID, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || resourceID <= 0 {
		return environmentVMImportID{}, fmt.Errorf("resource id %q is not a positive integer", parts[2])
	}
	return environmentVMImportID{project: parts[0], environmentID: environmentID, resourceID: resourceID}, nil
}

// environmentVMTagSet turns an API tag list into a set; a missing list is empty.
func environmentVMTagSet(tags *[]string) (types.Set, diag.Diagnostics) {
	elems := []attr.Value{}
	if tags != nil {
		for _, tag := range *tags {
			elems = append(elems, types.StringValue(tag))
		}
	}
	return types.SetValue(types.StringType, elems)
}

// environmentVMFlattenMachines turns the machines of a group into the
// virtual_machines list, ordered by machine id so the state is stable.
func environmentVMFlattenMachines(machines []taskagent.VirtualMachine) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	ordered := make([]taskagent.VirtualMachine, len(machines))
	copy(ordered, machines)
	sort.SliceStable(ordered, func(i, j int) bool {
		return environmentVMMachineID(ordered[i]) < environmentVMMachineID(ordered[j])
	})

	elems := make([]attr.Value, 0, len(ordered))
	for _, machine := range ordered {
		tags, tagDiags := environmentVMTagSet(machine.Tags)
		diags.Append(tagDiags...)

		agentID, agentName := types.Int64Null(), types.StringNull()
		if machine.Agent != nil {
			if machine.Agent.Id != nil {
				agentID = types.Int64Value(int64(*machine.Agent.Id))
			}
			if machine.Agent.Name != nil {
				agentName = types.StringValue(*machine.Agent.Name)
			}
		}
		id := types.Int64Null()
		if machine.Id != nil {
			id = types.Int64Value(int64(*machine.Id))
		}
		obj, objDiags := types.ObjectValue(environmentVMMachineAttrTypes, map[string]attr.Value{
			"id":         id,
			"agent_id":   agentID,
			"agent_name": agentName,
			"tags":       tags,
		})
		diags.Append(objDiags...)
		elems = append(elems, obj)
	}
	list, listDiags := types.ListValue(environmentVMMachineObjectType, elems)
	diags.Append(listDiags...)
	return list, diags
}

func environmentVMMachineID(machine taskagent.VirtualMachine) int {
	if machine.Id == nil {
		return 0
	}
	return *machine.Id
}

// environmentVMWaitUntil calls check every interval until it reports done, it
// fails, ctx ends or timeout passes. A timeout names what was waited for.
func environmentVMWaitUntil(ctx context.Context, interval, timeout time.Duration, what string, check func() (bool, error)) error {
	if interval <= 0 {
		interval = environmentVMSettleInterval
	}
	if timeout <= 0 {
		timeout = environmentVMSettleTimeout
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		done, err := check()
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s: %w", what, ctx.Err())
		case <-deadline.C:
			return fmt.Errorf("timed out after %s waiting for %s", timeout, what)
		case <-ticker.C:
		}
	}
}

// environmentVMIsNotFound reports that the group or machine, its environment or
// its project is gone.
func environmentVMIsNotFound(err error) bool {
	return environmentvm.IsNotFound(err) || utils.ResponseWasNotFound(err)
}

// environmentVMMachineAttributes is the schema of one machine of a group.
func environmentVMMachineAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.Int64Attribute{
			Computed:    true,
			Description: "The ID of the machine resource.",
		},
		"agent_id": schema.Int64Attribute{
			Computed:    true,
			Description: "The ID of the agent running on the machine.",
		},
		"agent_name": schema.StringAttribute{
			Computed:    true,
			Description: "The name of the agent running on the machine.",
		},
		"tags": schema.SetAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The tags of the machine.",
		},
	}
}

// environmentVMMachineDataAttributes is environmentVMMachineAttributes for a data source.
func environmentVMMachineDataAttributes() map[string]datasourceschema.Attribute {
	return map[string]datasourceschema.Attribute{
		"id": datasourceschema.Int64Attribute{
			Computed:    true,
			Description: "The ID of the machine resource.",
		},
		"agent_id": datasourceschema.Int64Attribute{
			Computed:    true,
			Description: "The ID of the agent running on the machine.",
		},
		"agent_name": datasourceschema.StringAttribute{
			Computed:    true,
			Description: "The name of the agent running on the machine.",
		},
		"tags": datasourceschema.SetAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The tags of the machine.",
		},
	}
}

// environmentVMAgentVersionPattern is the format the service accepts for an
// agent version: major.minor.patch with an optional -semver suffix. It refuses
// a four-part version such as 2.220.0.0 and any version older than 2.102.0.
var environmentVMAgentVersionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

// environmentVMAgentVersionValidator rejects an agent version the service would refuse.
func environmentVMAgentVersionValidator() validator.String {
	return stringvalidator.RegexMatches(environmentVMAgentVersionPattern,
		"must be of the format major.minor.patch with an optional -semver suffix, for example 2.220.0")
}
