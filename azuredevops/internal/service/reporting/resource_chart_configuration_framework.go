package reporting

// resource_chart_configuration_framework.go — terraform-plugin-framework
// implementation of betterado_reporting_chart_configuration: a saved chart
// (the charts of a work item query or a test plan).

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/reportingchart"
)

var (
	_ resource.Resource                = (*ChartConfigurationResource)(nil)
	_ resource.ResourceWithConfigure   = (*ChartConfigurationResource)(nil)
	_ resource.ResourceWithImportState = (*ChartConfigurationResource)(nil)
)

// chartSettleTimeout bounds the wait for the service to serve a written chart
// (a variable so unit tests can shorten it).
var chartSettleTimeout = 2 * time.Minute

var errChartStale = errors.New("the service does not yet serve the written chart configuration")

// ChartConfigurationResource is the resource for betterado_reporting_chart_configuration.
type ChartConfigurationResource struct {
	client *client.AggregatedClient
}

// NewChartConfigurationResource returns the chart configuration resource.
func NewChartConfigurationResource() resource.Resource { return &ChartConfigurationResource{} }

type chartConfigurationModel struct {
	ID               types.String           `tfsdk:"id"`
	ProjectID        types.String           `tfsdk:"project_id"`
	Scope            types.String           `tfsdk:"scope"`
	GroupKey         types.String           `tfsdk:"group_key"`
	Title            types.String           `tfsdk:"title"`
	ChartType        types.String           `tfsdk:"chart_type"`
	TransformOptions *chartTransformOptions `tfsdk:"transform_options"`
}

type chartTransformOptions struct {
	Filter       types.String  `tfsdk:"filter"`
	GroupBy      types.String  `tfsdk:"group_by"`
	Series       types.String  `tfsdk:"series"`
	HistoryRange types.String  `tfsdk:"history_range"`
	OrderBy      *chartOrderBy `tfsdk:"order_by"`
	Measure      *chartMeasure `tfsdk:"measure"`
}

type chartOrderBy struct {
	Direction    types.String `tfsdk:"direction"`
	PropertyName types.String `tfsdk:"property_name"`
}

type chartMeasure struct {
	Aggregation  types.String `tfsdk:"aggregation"`
	PropertyName types.String `tfsdk:"property_name"`
}

func (r *ChartConfigurationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_reporting_chart_configuration"
}

func (r *ChartConfigurationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a saved chart configuration of the Reporting service: the chart behind the charts tab of a work item query or test plan. " +
			"The chart is attached to a scope and group key: the charts of a work item query use the scope `WorkItemTracking.Queries` and the query ID as group key.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the chart configuration.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID or name of the project. Changing it replaces the chart.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"scope": schema.StringAttribute{
				Required:      true,
				Description:   "The scope the chart belongs to, for example the work item query charts scope.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"group_key": schema.StringAttribute{
				Required:      true,
				Description:   "The key that groups charts within the scope, for example the ID of the query.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"title": schema.StringAttribute{
				Required:    true,
				Description: "The title of the chart.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"chart_type": schema.StringAttribute{
				Required:    true,
				Description: "The type of chart, for example `pieChart`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"transform_options": schema.SingleNestedAttribute{
				Required:    true,
				Description: "How the data behind the chart is filtered, grouped, ordered and measured.",
				Attributes: map[string]schema.Attribute{
					"filter": schema.StringAttribute{
						Required:    true,
						Description: "What the chart reads: for a work item query chart, the ID of the query.",
						Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"group_by": schema.StringAttribute{
						Optional:    true,
						Description: "The field the data is grouped by, for example `System.State`.",
						Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"series": schema.StringAttribute{
						Optional:    true,
						Description: "The field that splits each group into series, for the chart types that have them.",
						Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"history_range": schema.StringAttribute{
						Optional:    true,
						Description: "The range of history a trend chart covers.",
						Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"order_by": schema.SingleNestedAttribute{
						Required:    true,
						Description: "How the groups are ordered.",
						Attributes: map[string]schema.Attribute{
							"direction": schema.StringAttribute{
								Required:    true,
								Description: "`ascending` or `descending`.",
								Validators:  []validator.String{stringvalidator.OneOf(chartDirectionAscending, chartDirectionDescending)},
							},
							"property_name": schema.StringAttribute{
								Required:    true,
								Description: "The field the groups are ordered by.",
								Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
							},
						},
					},
					"measure": schema.SingleNestedAttribute{
						Required:    true,
						Description: "What the chart measures.",
						Attributes: map[string]schema.Attribute{
							"aggregation": schema.StringAttribute{
								Required:    true,
								Description: "How the values are aggregated, for example `count`.",
								Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
							},
							"property_name": schema.StringAttribute{
								Optional:    true,
								Description: "The field that is aggregated; not needed for `count`.",
								Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
							},
						},
					},
				},
			},
		},
	}
}

func (r *ChartConfigurationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *ChartConfigurationResource) chartClient(diags *diag.Diagnostics, op string) reportingchart.Client {
	if r.client == nil || r.client.ReportingChartClient == nil {
		diags.AddError("Client not configured", "betterado_reporting_chart_configuration "+op+": provider client not configured")
		return nil
	}
	return r.client.ReportingChartClient
}

const (
	chartDirectionAscending  = "ascending"
	chartDirectionDescending = "descending"
)

// chartOptional is the API form of an optional string: nil when unset.
func chartOptional(s types.String) *string {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	v := s.ValueString()
	return &v
}

// chartServed is the model form of an optional string the service fills with
// "" when it is unset.
func chartServed(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func chartString(s types.String) *string {
	v := s.ValueString()
	return &v
}

// chartFromModel builds the request body.
func chartFromModel(m *chartConfigurationModel, id *uuid.UUID) *reportingchart.ChartConfiguration {
	t := m.TransformOptions
	return &reportingchart.ChartConfiguration{
		ID: id, Scope: chartString(m.Scope), GroupKey: chartString(m.GroupKey),
		Title: chartString(m.Title), ChartType: chartString(m.ChartType),
		TransformOptions: &reportingchart.TransformOptions{
			Filter: chartString(t.Filter), GroupBy: chartOptional(t.GroupBy), Series: chartOptional(t.Series),
			HistoryRange: chartOptional(t.HistoryRange),
			OrderBy:      &reportingchart.OrderBy{Direction: chartString(t.OrderBy.Direction), PropertyName: chartString(t.OrderBy.PropertyName)},
			Measure:      &reportingchart.Measure{Aggregation: chartString(t.Measure.Aggregation), PropertyName: chartOptional(t.Measure.PropertyName)},
		},
	}
}

// chartApply copies what the service holds onto the model.
func chartApply(m *chartConfigurationModel, c *reportingchart.ChartConfiguration) {
	m.ID = types.StringValue(c.ID.String())
	if c.Scope != nil {
		m.Scope = types.StringValue(*c.Scope)
	}
	if c.GroupKey != nil {
		m.GroupKey = types.StringValue(*c.GroupKey)
	}
	if c.Title != nil {
		m.Title = types.StringValue(*c.Title)
	}
	if c.ChartType != nil {
		m.ChartType = types.StringValue(*c.ChartType)
	}
	t := c.TransformOptions
	if t == nil {
		return
	}
	next := chartTransformOptions{
		Filter: chartServed(t.Filter), GroupBy: chartServed(t.GroupBy), Series: chartServed(t.Series),
		HistoryRange: chartServed(t.HistoryRange),
		OrderBy:      &chartOrderBy{Direction: types.StringNull(), PropertyName: types.StringNull()},
		Measure:      &chartMeasure{Aggregation: types.StringNull(), PropertyName: types.StringNull()},
	}
	if t.OrderBy != nil {
		next.OrderBy = &chartOrderBy{Direction: chartServed(t.OrderBy.Direction), PropertyName: chartServed(t.OrderBy.PropertyName)}
	}
	if t.Measure != nil {
		next.Measure = &chartMeasure{Aggregation: chartServed(t.Measure.Aggregation), PropertyName: chartServed(t.Measure.PropertyName)}
	}
	m.TransformOptions = &next
}

// chartReflects reports whether the served chart carries what was written.
func chartReflects(want *chartConfigurationModel, got *reportingchart.ChartConfiguration) bool {
	same := func(w types.String, g *string) bool { return g != nil && *g == w.ValueString() }
	if !same(want.Scope, got.Scope) || !same(want.GroupKey, got.GroupKey) || !same(want.Title, got.Title) || !same(want.ChartType, got.ChartType) {
		return false
	}
	t, g := want.TransformOptions, got.TransformOptions
	if g == nil || g.OrderBy == nil || g.Measure == nil {
		return false
	}
	optional := func(w types.String, served *string) bool {
		if w.IsNull() || w.IsUnknown() {
			return served == nil || *served == ""
		}
		return served != nil && *served == w.ValueString()
	}
	return same(t.Filter, g.Filter) && optional(t.GroupBy, g.GroupBy) && optional(t.Series, g.Series) && optional(t.HistoryRange, g.HistoryRange) &&
		same(t.OrderBy.Direction, g.OrderBy.Direction) && same(t.OrderBy.PropertyName, g.OrderBy.PropertyName) &&
		same(t.Measure.Aggregation, g.Measure.Aggregation) && optional(t.Measure.PropertyName, g.Measure.PropertyName)
}

// chartGet reads a chart; found is false when the service has none with the ID.
func chartGet(ctx context.Context, cc reportingchart.Client, project string, id uuid.UUID) (*reportingchart.ChartConfiguration, bool, error) {
	chart, err := cc.GetChartConfiguration(ctx, reportingchart.GetArgs{Project: &project, ID: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) || errors.Is(err, reportingchart.ErrChartNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return chart, true, nil
}

// chartSettle polls the chart until accept reports that it reflects the write,
// or, with want false, until the service no longer serves it.
func chartSettle(ctx context.Context, cc reportingchart.Client, project string, id uuid.UUID, want bool, accept func(*reportingchart.ChartConfiguration) bool) (*reportingchart.ChartConfiguration, error) {
	var settled *reportingchart.ChartConfiguration
	err := utils.RetryOnCondition(ctx, chartSettleTimeout, func() error {
		chart, found, err := chartGet(ctx, cc, project, id)
		if err != nil {
			return err
		}
		if found != want || (found && accept != nil && !accept(chart)) {
			return errChartStale
		}
		settled = chart
		return nil
	}, func(err error) bool { return errors.Is(err, errChartStale) })
	return settled, err
}

func (r *ChartConfigurationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	cc := r.chartClient(&resp.Diagnostics, "Create")
	if cc == nil {
		return
	}
	var plan chartConfigurationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := plan.ProjectID.ValueString()
	created, err := cc.CreateChartConfiguration(ctx, reportingchart.WriteArgs{Project: &project, Chart: chartFromModel(&plan, nil)})
	if err != nil {
		resp.Diagnostics.AddError("Error creating chart configuration", err.Error())
		return
	}
	// The write answered with the stored chart; wait until reads agree before
	// trusting them, the service is eventually consistent.
	settled, err := chartSettle(ctx, cc, project, *created.ID, true, func(got *reportingchart.ChartConfiguration) bool { return chartReflects(&plan, got) })
	if err != nil {
		resp.Diagnostics.AddError("Chart configuration not visible after create", fmt.Sprintf("chart %s: %s", created.ID, err))
		return
	}
	chartApply(&plan, settled)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ChartConfigurationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	cc := r.chartClient(&resp.Diagnostics, "Read")
	if cc == nil {
		return
	}
	var state chartConfigurationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid chart ID in state", err.Error())
		return
	}
	chart, found, err := chartGet(ctx, cc, state.ProjectID.ValueString(), id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading chart configuration", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	chartApply(&state, chart)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ChartConfigurationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	cc := r.chartClient(&resp.Diagnostics, "Update")
	if cc == nil {
		return
	}
	var plan, prior chartConfigurationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(prior.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid chart ID in state", err.Error())
		return
	}
	project := plan.ProjectID.ValueString()
	// The service refuses an update whose transform options do not carry the
	// identifier of the stored transform.
	current, found, err := chartGet(ctx, cc, project, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading chart configuration before update", err.Error())
		return
	}
	if !found || current.TransformOptions == nil {
		resp.Diagnostics.AddError("Chart configuration not found", fmt.Sprintf("chart %s no longer exists; refresh the state", id))
		return
	}
	body := chartFromModel(&plan, &id)
	body.TransformOptions.TransformID = current.TransformOptions.TransformID
	if _, err := cc.UpdateChartConfiguration(ctx, reportingchart.WriteArgs{Project: &project, Chart: body}); err != nil {
		resp.Diagnostics.AddError("Error updating chart configuration", err.Error())
		return
	}
	settled, err := chartSettle(ctx, cc, project, id, true, func(got *reportingchart.ChartConfiguration) bool { return chartReflects(&plan, got) })
	if err != nil {
		resp.Diagnostics.AddError("Chart configuration not visible after update", fmt.Sprintf("chart %s: %s", id, err))
		return
	}
	chartApply(&plan, settled)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ChartConfigurationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	cc := r.chartClient(&resp.Diagnostics, "Delete")
	if cc == nil {
		return
	}
	var state chartConfigurationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid chart ID in state", err.Error())
		return
	}
	project := state.ProjectID.ValueString()
	if err := cc.DeleteChartConfiguration(ctx, reportingchart.GetArgs{Project: &project, ID: &id}); err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting chart configuration", err.Error())
		return
	}
	if _, err := chartSettle(ctx, cc, project, id, false, nil); err != nil {
		resp.Diagnostics.AddError("Chart configuration still served after delete", err.Error())
	}
}

// ImportState imports by "<project id or name>/<chart id>".
func (r *ChartConfigurationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, id, err := parseChartImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, pathRoot("id"), id.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, pathRoot("project_id"), project)...)
}
