package taskagent

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// elasticPoolModel is the Terraform state model for betterado_elastic_pool.
type elasticPoolModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	AzureResourceID       types.String `tfsdk:"azure_resource_id"`
	ServiceEndpointID     types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointScope  types.String `tfsdk:"service_endpoint_scope"`
	DesiredIdle           types.Int64  `tfsdk:"desired_idle"`
	MaxCapacity           types.Int64  `tfsdk:"max_capacity"`
	RecycleAfterEachUse   types.Bool   `tfsdk:"recycle_after_each_use"`
	AgentInteractiveUI    types.Bool   `tfsdk:"agent_interactive_ui"`
	TimeToLiveMinutes     types.Int64  `tfsdk:"time_to_live_minutes"`
	AutoProvision         types.Bool   `tfsdk:"auto_provision"`
	AutoUpdate            types.Bool   `tfsdk:"auto_update"`
	ProjectID             types.String `tfsdk:"project_id"`
	AuthorizeAllPipelines types.Bool   `tfsdk:"authorize_all_pipelines"`
	OsType                types.String `tfsdk:"os_type"`
	MaxSavedNodeCount     types.Int64  `tfsdk:"max_saved_node_count"`
	OrchestrationType     types.String `tfsdk:"orchestration_type"`
	AutoSize              types.Bool   `tfsdk:"auto_size"`
	DesiredSize           types.Int64  `tfsdk:"desired_size"`
	OfflineSince          types.String `tfsdk:"offline_since"`
	SizingAttempts        types.Int64  `tfsdk:"sizing_attempts"`
	State                 types.String `tfsdk:"state"`
	AgentQueueID          types.Int64  `tfsdk:"agent_queue_id"`
	Options               types.String `tfsdk:"options"`
	Size                  types.Int64  `tfsdk:"size"`
	TargetSize            types.Int64  `tfsdk:"target_size"`
	CreatedOn             types.String `tfsdk:"created_on"`
	CreatedBy             types.Object `tfsdk:"created_by"`
	Owner                 types.Object `tfsdk:"owner"`
	IsHosted              types.Bool   `tfsdk:"is_hosted"`
	IsLegacy              types.Bool   `tfsdk:"is_legacy"`
	Scope                 types.String `tfsdk:"scope"`
	Properties            types.Map    `tfsdk:"properties"`
}

// apply stores a read of the service in the model. The auto flags and the
// service endpoint keep their prior value when the service reports none.
func (m *elasticPoolModel) apply(v elasticPoolView) {
	m.Name = v.Name
	m.AzureResourceID = v.AzureResourceID
	if !v.ServiceEndpointID.IsNull() {
		m.ServiceEndpointID = v.ServiceEndpointID
	}
	if !v.ServiceEndpointScope.IsNull() {
		m.ServiceEndpointScope = v.ServiceEndpointScope
	}
	m.DesiredIdle = v.DesiredIdle
	m.MaxCapacity = v.MaxCapacity
	m.RecycleAfterEachUse = v.RecycleAfterEachUse
	m.AgentInteractiveUI = v.AgentInteractiveUI
	m.TimeToLiveMinutes = v.TimeToLiveMinutes
	if !v.AutoProvision.IsNull() {
		m.AutoProvision = v.AutoProvision
	}
	if !v.AutoUpdate.IsNull() {
		m.AutoUpdate = v.AutoUpdate
	}
	m.OsType = v.OsType
	m.MaxSavedNodeCount = v.MaxSavedNodeCount
	m.OrchestrationType = v.OrchestrationType
	m.DesiredSize = v.DesiredSize
	m.OfflineSince = v.OfflineSince
	m.SizingAttempts = v.SizingAttempts
	m.State = v.State
	m.AutoSize = v.Backing.AutoSize
	m.Options = v.Backing.Options
	m.Size = v.Backing.Size
	m.TargetSize = v.Backing.TargetSize
	m.CreatedOn = v.Backing.CreatedOn
	m.CreatedBy = v.Backing.CreatedBy
	m.Owner = v.Backing.Owner
	m.IsHosted = v.Backing.IsHosted
	m.IsLegacy = v.Backing.IsLegacy
	m.Scope = v.Backing.Scope
	m.Properties = v.Backing.Properties
}

// normalizeCreateOnly gives the create-only attributes a concrete value: the
// service never reports project_id or authorize_all_pipelines, and an unset
// agent_queue_id is null, never unknown.
func (m *elasticPoolModel) normalizeCreateOnly() {
	if m.ProjectID.IsNull() || m.ProjectID.IsUnknown() {
		m.ProjectID = types.StringValue("")
	}
	if m.AuthorizeAllPipelines.IsNull() || m.AuthorizeAllPipelines.IsUnknown() {
		m.AuthorizeAllPipelines = types.BoolValue(false)
	}
	if m.AgentQueueID.IsUnknown() {
		m.AgentQueueID = types.Int64Null()
	}
}

// elasticPoolConfigured reports whether a value was written in the configuration.
func elasticPoolConfigured(isNull, isUnknown bool) bool { return !isNull && !isUnknown }

// validateCapacity rejects a desired_idle above max_capacity, which the service
// refuses.
func (m elasticPoolModel) validateCapacity() error {
	if m.DesiredIdle.ValueInt64() > m.MaxCapacity.ValueInt64() {
		return fmt.Errorf("`desired_idle` cannot be greater than `max_capacity`. Valid range is from 0 to the maximum number of virtual machines in the scale set")
	}
	return nil
}

// endpointIDs parses the service endpoint id and scope.
func (m elasticPoolModel) endpointIDs() (id, scope uuid.UUID, err error) {
	if id, err = uuid.Parse(m.ServiceEndpointID.ValueString()); err != nil {
		return id, scope, fmt.Errorf("parse service_endpoint_id: %w", err)
	}
	if scope, err = uuid.Parse(m.ServiceEndpointScope.ValueString()); err != nil {
		return id, scope, fmt.Errorf("parse service_endpoint_scope: %w", err)
	}
	return id, scope, nil
}

// elasticPoolOptionalSettings are the writable elastic pool attributes the
// service chooses when unset: they are sent only when the configuration sets them.
type elasticPoolOptionalSettings struct {
	osType            *elastic.OperatingSystemType
	orchestrationType *elastic.OrchestrationType
	maxSavedNodeCount *int
}

func newElasticPoolOptionalSettings(cfg elasticPoolModel) elasticPoolOptionalSettings {
	var s elasticPoolOptionalSettings
	if elasticPoolConfigured(cfg.OsType.IsNull(), cfg.OsType.IsUnknown()) {
		s.osType = converter.ToPtr(elastic.OperatingSystemType(cfg.OsType.ValueString()))
	}
	if elasticPoolConfigured(cfg.OrchestrationType.IsNull(), cfg.OrchestrationType.IsUnknown()) {
		s.orchestrationType = converter.ToPtr(elastic.OrchestrationType(cfg.OrchestrationType.ValueString()))
	}
	if elasticPoolConfigured(cfg.MaxSavedNodeCount.IsNull(), cfg.MaxSavedNodeCount.IsUnknown()) {
		s.maxSavedNodeCount = converter.Int(int(cfg.MaxSavedNodeCount.ValueInt64()))
	}
	return s
}

// createArgs builds the create call from the plan; cfg is the configuration, which
// says which of the optional attributes the user set.
func (m elasticPoolModel) createArgs(cfg elasticPoolModel) (elastic.CreateElasticPoolArgs, error) {
	seID, seScope, err := m.endpointIDs()
	if err != nil {
		return elastic.CreateElasticPoolArgs{}, err
	}
	opt := newElasticPoolOptionalSettings(cfg)
	desiredIdle := int(m.DesiredIdle.ValueInt64())
	maxCapacity := int(m.MaxCapacity.ValueInt64())
	ttl := int(m.TimeToLiveMinutes.ValueInt64())
	args := elastic.CreateElasticPoolArgs{
		ElasticPool: &elastic.ElasticPool{
			AgentInteractiveUI:   converter.ToPtr(m.AgentInteractiveUI.ValueBool()),
			AzureId:              converter.ToPtr(m.AzureResourceID.ValueString()),
			DesiredIdle:          &desiredIdle,
			MaxCapacity:          &maxCapacity,
			TimeToLiveMinutes:    &ttl,
			RecycleAfterEachUse:  converter.ToPtr(m.RecycleAfterEachUse.ValueBool()),
			ServiceEndpointId:    &seID,
			ServiceEndpointScope: &seScope,
			OsType:               opt.osType,
			OrchestrationType:    opt.orchestrationType,
			MaxSavedNodeCount:    opt.maxSavedNodeCount,
		},
		PoolName:                  converter.String(m.Name.ValueString()),
		AuthorizeAllPipelines:     converter.ToPtr(m.AuthorizeAllPipelines.ValueBool()),
		AutoProvisionProjectPools: converter.ToPtr(m.AutoProvision.ValueBool()),
	}
	if elasticPoolConfigured(m.ProjectID.IsNull(), m.ProjectID.IsUnknown()) && m.ProjectID.ValueString() != "" {
		projectID, parseErr := uuid.Parse(m.ProjectID.ValueString())
		if parseErr != nil {
			return args, fmt.Errorf("parse project_id: %w", parseErr)
		}
		args.ProjectId = &projectID
	}
	return args, nil
}

// updateSettings builds the elastic pool update from the plan.
func (m elasticPoolModel) updateSettings(cfg elasticPoolModel) (*elastic.ElasticPoolSettings, error) {
	seID, seScope, err := m.endpointIDs()
	if err != nil {
		return nil, err
	}
	opt := newElasticPoolOptionalSettings(cfg)
	desiredIdle := int(m.DesiredIdle.ValueInt64())
	maxCapacity := int(m.MaxCapacity.ValueInt64())
	ttl := int(m.TimeToLiveMinutes.ValueInt64())
	return &elastic.ElasticPoolSettings{
		AgentInteractiveUI:   converter.ToPtr(m.AgentInteractiveUI.ValueBool()),
		AzureId:              converter.ToPtr(m.AzureResourceID.ValueString()),
		TimeToLiveMinutes:    &ttl,
		RecycleAfterEachUse:  converter.ToPtr(m.RecycleAfterEachUse.ValueBool()),
		ServiceEndpointId:    &seID,
		ServiceEndpointScope: &seScope,
		DesiredIdle:          &desiredIdle,
		MaxCapacity:          &maxCapacity,
		OsType:               opt.osType,
		OrchestrationType:    opt.orchestrationType,
		MaxSavedNodeCount:    opt.maxSavedNodeCount,
	}, nil
}

// agentPool builds the backing agent pool update: the name, the auto flags and,
// when the configuration sets it, auto_size.
func (m elasticPoolModel) agentPool(cfg elasticPoolModel) *taskagent.TaskAgentPool {
	pool := &taskagent.TaskAgentPool{
		Name:          converter.String(m.Name.ValueString()),
		AutoProvision: converter.Bool(m.AutoProvision.ValueBool()),
		AutoUpdate:    converter.Bool(m.AutoUpdate.ValueBool()),
	}
	if elasticPoolConfigured(cfg.AutoSize.IsNull(), cfg.AutoSize.IsUnknown()) {
		pool.AutoSize = converter.Bool(cfg.AutoSize.ValueBool())
	}
	return pool
}

// elasticPoolImportID splits an import id: "<pool id>" or "<project id>/<pool id>".
// The second form also records the project the pool's queue was created in.
func elasticPoolImportID(id string) (projectID, poolID string, err error) {
	parts := strings.Split(id, "/")
	switch len(parts) {
	case 1:
		poolID = parts[0]
	case 2:
		projectID, poolID = parts[0], parts[1]
		if _, err = uuid.Parse(projectID); err != nil {
			return "", "", fmt.Errorf("the project id in %q is not a UUID: %w", id, err)
		}
	default:
		return "", "", fmt.Errorf("expected <pool id> or <project id>/<pool id>, got %q", id)
	}
	if strings.TrimSpace(poolID) == "" {
		return "", "", fmt.Errorf("the pool id in %q is empty", id)
	}
	return projectID, poolID, nil
}
