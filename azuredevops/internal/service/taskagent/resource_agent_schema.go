package taskagent

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// poolAgentBase64 matches the standard base64 alphabet, the encoding the API
// uses for the bytes of an RSA public key.
var poolAgentBase64 = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)

// poolAgentResourceAttributes is the schema of betterado_agent.
func poolAgentResourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   "The ID of the agent in the form `<pool_id>/<agent_id>`.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"pool_id": schema.Int64Attribute{
			Required:      true,
			Description:   "The ID of the agent pool the agent is registered in. Changing it forces a new agent.",
			PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
		},
		"agent_id": schema.Int64Attribute{
			Computed:      true,
			Description:   "The numeric ID of the agent within its pool.",
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		},
		"name": schema.StringAttribute{
			Required:    true,
			Description: "The name of the agent.",
			Validators:  []validator.String{agentPoolNameNotBlank{}},
		},
		"enabled": schema.BoolAttribute{
			Optional:      true,
			Computed:      true,
			Description:   "Whether the agent runs jobs. The service defaults it to true.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"max_parallelism": schema.Int64Attribute{
			Optional:      true,
			Computed:      true,
			Description:   "The maximum number of jobs the agent runs in parallel. The service defaults it to 1.",
			Validators:    []validator.Int64{int64validator.AtLeast(0)},
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		},
		"user_capabilities": schema.MapAttribute{
			Optional:      true,
			Computed:      true,
			ElementType:   types.StringType,
			Description:   "The user-defined capabilities of the agent. Each change replaces the whole map on the agent.",
			PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
		},
		"system_capabilities": schema.MapAttribute{
			Optional:    true,
			Computed:    true,
			ElementType: types.StringType,
			Description: "The system capabilities the agent reports about its host. The service adds `Agent.Name` and " +
				"`Agent.Version` itself; they are neither accepted here nor reported. The service cannot change them on an " +
				"existing agent, so changing this map forces a new agent.",
			Validators: []validator.Map{mapvalidator.KeysAre(poolAgentNotDerivedKey{})},
			PlanModifiers: []planmodifier.Map{
				mapplanmodifier.UseStateForUnknown(),
				mapplanmodifier.RequiresReplaceIfConfigured(),
			},
		},
		"version": schema.StringAttribute{
			Required: true,
			Description: "The agent software version. The service refuses an agent older than " +
				poolAgentMinVersionText + ".",
			Validators: []validator.String{poolAgentMinVersion{}},
		},
		"os_description": schema.StringAttribute{
			Optional:      true,
			Computed:      true,
			Description:   "A description of the operating system of the agent host.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"authorization_public_key": schema.SingleNestedAttribute{
			Optional: true,
			Description: "The RSA public key the agent authenticates with, registered when the agent is created. " +
				"The service does not return it, so it is kept as configured. Changing it forces a new agent.",
			Attributes: map[string]schema.Attribute{
				"exponent": schema.StringAttribute{
					Required:    true,
					Description: "The RSA public exponent, base64 encoded.",
					Validators:  []validator.String{stringvalidator.RegexMatches(poolAgentBase64, "must be base64")},
				},
				"modulus": schema.StringAttribute{
					Required:    true,
					Description: "The RSA modulus, base64 encoded.",
					Validators:  []validator.String{stringvalidator.RegexMatches(poolAgentBase64, "must be base64")},
				},
			},
			PlanModifiers: []planmodifier.Object{objectplanmodifier.RequiresReplace()},
		},
		"authorization_client_id": schema.StringAttribute{
			Computed:      true,
			Description:   "The OAuth client identifier of the agent.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"authorization_url": schema.StringAttribute{
			Computed:      true,
			Description:   "The endpoint the agent obtains access tokens from.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"access_point": schema.StringAttribute{
			Computed:      true,
			Description:   "The access point of the agent.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"provisioning_state": schema.StringAttribute{
			Computed:    true,
			Description: "The provisioning state of the agent.",
		},
		"status": schema.StringAttribute{
			Computed:    true,
			Description: "Whether the agent is `online` or `offline`.",
		},
		"status_changed_on": schema.StringAttribute{
			Computed:    true,
			Description: "When the connectivity status of the agent last changed (RFC 3339).",
		},
		"created_on": schema.StringAttribute{
			Computed:      true,
			Description:   "When the agent was created (RFC 3339).",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"pending_update": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The pending self-update of the agent, null when none is pending.",
			Attributes:  poolAgentPendingUpdateResourceAttributes(),
		},
		"properties": schema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The server-managed property bag of the agent.",
		},
	}
}

func poolAgentPendingUpdateResourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"current_state":  schema.StringAttribute{Computed: true, Description: "The state of the update."},
		"reason":         schema.StringAttribute{Computed: true, Description: "Why the update was requested: `manual`, `minAgentVersionRequired` or `downgrade`."},
		"requested_by":   schema.SingleNestedAttribute{Computed: true, Description: "The identity that requested the update.", Attributes: agentPoolIdentityResourceAttributes()},
		"request_time":   schema.StringAttribute{Computed: true, Description: "When the update was requested (RFC 3339)."},
		"source_version": schema.StringAttribute{Computed: true, Description: "The agent version before the update."},
		"target_version": schema.StringAttribute{Computed: true, Description: "The agent version the update installs."},
	}
}

// poolAgentNotDerivedKey rejects the system capability keys the service derives
// from the agent's name and version.
type poolAgentNotDerivedKey struct{}

func (poolAgentNotDerivedKey) Description(_ context.Context) string {
	return "key must not be one the service derives itself (Agent.Name, Agent.Version)"
}

func (v poolAgentNotDerivedKey) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (poolAgentNotDerivedKey) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if slices.Contains(poolAgentDerivedCapabilities, req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid system capability",
			fmt.Sprintf("The service derives %q from the name and version of the agent; remove it from system_capabilities.", req.ConfigValue.ValueString()))
	}
}

// poolAgentMinVersionText is the oldest agent version the service registers
// ("Agent version '1.0.0' is not supported. Upgrade the agent to version
// '2.102.0' or later."; 2.102.0 itself is accepted).
const poolAgentMinVersionText = "2.102.0"

var poolAgentMinVersionParts = []int{2, 102, 0}

// poolAgentMinVersion rejects a version below the oldest one the service
// registers. A value that is not dotted numbers is left for the service to judge.
type poolAgentMinVersion struct{}

func (poolAgentMinVersion) Description(_ context.Context) string {
	return "version must be " + poolAgentMinVersionText + " or later"
}

func (v poolAgentMinVersion) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (poolAgentMinVersion) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	parts, ok := poolAgentParseVersion(req.ConfigValue.ValueString())
	if !ok || poolAgentVersionAtLeast(parts, poolAgentMinVersionParts) {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Unsupported agent version",
		fmt.Sprintf("Agent version %q is not supported: the service registers agents of version %s or later.",
			req.ConfigValue.ValueString(), poolAgentMinVersionText))
}

// poolAgentParseVersion reads dotted numbers ("3.225.0"); ok is false for anything else.
func poolAgentParseVersion(s string) ([]int, bool) {
	fields := strings.Split(strings.TrimSpace(s), ".")
	parts := make([]int, len(fields))
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return nil, false
		}
		parts[i] = n
	}
	return parts, true
}

// poolAgentVersionAtLeast compares dotted versions, a missing part counting as zero.
func poolAgentVersionAtLeast(have, want []int) bool {
	for i := 0; i < len(have) || i < len(want); i++ {
		var h, w int
		if i < len(have) {
			h = have[i]
		}
		if i < len(want) {
			w = want[i]
		}
		if h != w {
			return h > w
		}
	}
	return true
}
