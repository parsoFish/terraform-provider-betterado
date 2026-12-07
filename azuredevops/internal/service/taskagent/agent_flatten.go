package taskagent

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// poolAgentPublicKeyAttrTypes is the object type of authorization_public_key:
// the RSA exponent and modulus, base64 encoded the way the API carries them.
var poolAgentPublicKeyAttrTypes = map[string]attr.Type{
	"exponent": types.StringType,
	"modulus":  types.StringType,
}

// poolAgentPendingUpdateAttrTypes is the object type of pending_update.
var poolAgentPendingUpdateAttrTypes = map[string]attr.Type{
	"current_state":  types.StringType,
	"reason":         types.StringType,
	"requested_by":   types.ObjectType{AttrTypes: agentPoolIdentityAttrTypes},
	"request_time":   types.StringType,
	"source_version": types.StringType,
	"target_version": types.StringType,
}

// poolAgentValues holds every attribute read from an agent. The resource and
// the data source copy it into their own models.
type poolAgentValues struct {
	AgentID            types.Int64
	Name               types.String
	Enabled            types.Bool
	MaxParallelism     types.Int64
	UserCapabilities   types.Map
	SystemCapabilities types.Map
	Version            types.String
	OsDescription      types.String
	// PublicKey is null when the service does not return the key (it does not
	// for agents registered through the REST API); the resource then keeps the
	// configured key.
	PublicKey         types.Object
	ClientID          types.String
	AuthorizationURL  types.String
	AccessPoint       types.String
	ProvisioningState types.String
	Status            types.String
	StatusChangedOn   types.String
	CreatedOn         types.String
	PendingUpdate     types.Object
	Properties        types.Map
}

// flattenPoolAgent converts an API agent. Capability maps the service omits
// read as empty maps, so that an agent without capabilities is not "unknown".
func flattenPoolAgent(agent *taskagent.TaskAgent) (poolAgentValues, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := poolAgentValues{
		AgentID:           int64Ptr(agent.Id),
		Name:              stringPtr(agent.Name),
		Enabled:           boolPtr(agent.Enabled),
		MaxParallelism:    int64Ptr(agent.MaxParallelism),
		Version:           stringPtr(agent.Version),
		OsDescription:     stringPtr(agent.OsDescription),
		PublicKey:         types.ObjectNull(poolAgentPublicKeyAttrTypes),
		ClientID:          types.StringNull(),
		AuthorizationURL:  types.StringNull(),
		AccessPoint:       stringPtr(agent.AccessPoint),
		ProvisioningState: stringPtr(agent.ProvisioningState),
		Status:            types.StringNull(),
		StatusChangedOn:   poolAgentTime(agent.StatusChangedOn),
		CreatedOn:         poolAgentTime(agent.CreatedOn),
	}
	if agent.Status != nil {
		out.Status = types.StringValue(string(*agent.Status))
	}

	var d diag.Diagnostics
	out.UserCapabilities, d = poolAgentCapabilities(agent.UserCapabilities)
	diags.Append(d...)
	out.SystemCapabilities, d = poolAgentCapabilities(agent.SystemCapabilities)
	diags.Append(d...)

	if auth := agent.Authorization; auth != nil {
		out.AuthorizationURL = stringPtr(auth.AuthorizationUrl)
		if auth.ClientId != nil {
			out.ClientID = types.StringValue(auth.ClientId.String())
		}
		if key := auth.PublicKey; key != nil && key.Exponent != nil && key.Modulus != nil {
			out.PublicKey, d = types.ObjectValue(poolAgentPublicKeyAttrTypes, map[string]attr.Value{
				"exponent": types.StringValue(base64.StdEncoding.EncodeToString(*key.Exponent)),
				"modulus":  types.StringValue(base64.StdEncoding.EncodeToString(*key.Modulus)),
			})
			diags.Append(d...)
		}
	}

	out.PendingUpdate, d = flattenPoolAgentPendingUpdate(agent.PendingUpdate)
	diags.Append(d...)
	out.Properties, d = flattenAgentPoolProperties(agent.Properties)
	diags.Append(d...)
	return out, diags
}

func poolAgentTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func poolAgentCapabilities(in *map[string]string) (types.Map, diag.Diagnostics) {
	values := map[string]attr.Value{}
	if in != nil {
		for k, v := range *in {
			values[k] = types.StringValue(v)
		}
	}
	return types.MapValue(types.StringType, values)
}

// flattenPoolAgentPendingUpdate converts the pending self-update of an agent;
// an agent without one yields a null object.
func flattenPoolAgentPendingUpdate(update *taskagent.TaskAgentUpdate) (types.Object, diag.Diagnostics) {
	if update == nil {
		return types.ObjectNull(poolAgentPendingUpdateAttrTypes), nil
	}
	reason := types.StringNull()
	if update.Reason != nil && update.Reason.Code != nil {
		reason = types.StringValue(string(*update.Reason.Code))
	}
	requestTime := types.StringNull()
	if update.RequestTime != nil {
		requestTime = types.StringValue(update.RequestTime.Time.UTC().Format(time.RFC3339))
	}
	requestedBy, diags := flattenAgentPoolIdentity(update.RequestedBy)
	obj, d := types.ObjectValue(poolAgentPendingUpdateAttrTypes, map[string]attr.Value{
		"current_state":  stringPtr(update.CurrentState),
		"reason":         reason,
		"requested_by":   requestedBy,
		"request_time":   requestTime,
		"source_version": poolAgentPackageVersion(update.SourceVersion),
		"target_version": poolAgentPackageVersion(update.TargetVersion),
	})
	diags.Append(d...)
	return obj, diags
}

func poolAgentPackageVersion(v *taskagent.PackageVersion) types.String {
	if v == nil {
		return types.StringNull()
	}
	part := func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	}
	return types.StringValue(fmt.Sprintf("%d.%d.%d", part(v.Major), part(v.Minor), part(v.Patch)))
}

// poolAgentMapFromTypes converts a Terraform string map; null and unknown yield nil.
func poolAgentMapFromTypes(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	if m.IsNull() || m.IsUnknown() {
		return nil, nil
	}
	out := make(map[string]string, len(m.Elements()))
	var diags diag.Diagnostics
	diags.Append(m.ElementsAs(ctx, &out, false)...)
	return out, diags
}

// poolAgentPublicKeyFromObject decodes authorization_public_key into the API
// shape; a null or unknown object yields nil.
func poolAgentPublicKeyFromObject(obj types.Object) (*taskagent.TaskAgentPublicKey, error) {
	if obj.IsNull() || obj.IsUnknown() {
		return nil, nil
	}
	attrs := obj.Attributes()
	decode := func(name string) (*[]byte, error) {
		s, ok := attrs[name].(types.String)
		if !ok || s.IsNull() || s.IsUnknown() {
			return nil, fmt.Errorf("authorization_public_key.%s must be set", name)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s.ValueString()))
		if err != nil {
			return nil, fmt.Errorf("authorization_public_key.%s is not base64: %w", name, err)
		}
		return &raw, nil
	}
	exponent, err := decode("exponent")
	if err != nil {
		return nil, err
	}
	modulus, err := decode("modulus")
	if err != nil {
		return nil, err
	}
	return &taskagent.TaskAgentPublicKey{Exponent: exponent, Modulus: modulus}, nil
}

// poolAgentStringPtr returns a pointer to the string of a known value, else nil.
func poolAgentStringPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return converter.String(v.ValueString())
}

func poolAgentBoolPtr(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return converter.Bool(v.ValueBool())
}

func poolAgentIntPtr(v types.Int64) *int {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return converter.Int(int(v.ValueInt64()))
}

// poolAgentDerivedCapabilities are the system capabilities the service derives
// from the agent's name and version; it adds them on every write, so the
// resource neither accepts nor reports them.
var poolAgentDerivedCapabilities = []string{"Agent.Name", "Agent.Version"}

// poolAgentWithoutDerivedCapabilities returns the map without the capabilities
// the service derives itself.
func poolAgentWithoutDerivedCapabilities(m types.Map) (types.Map, diag.Diagnostics) {
	kept := make(map[string]attr.Value, len(m.Elements()))
	for k, v := range m.Elements() {
		kept[k] = v
	}
	for _, k := range poolAgentDerivedCapabilities {
		delete(kept, k)
	}
	return types.MapValue(types.StringType, kept)
}
