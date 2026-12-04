package git

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// gitCommitPageSize is the page size used when a commit's changes or statuses are listed.
	gitCommitPageSize = 1000
	// gitCommitMaxPages bounds a paged listing so a service that never returns an empty page cannot loop forever.
	gitCommitMaxPages = 1000
)

// gitCommitStatusModel is one status posted against a commit, as exposed by the commit data sources.
type gitCommitStatusModel struct {
	ID          types.Int64  `tfsdk:"id"`
	State       types.String `tfsdk:"state"`
	Description types.String `tfsdk:"description"`
	TargetURL   types.String `tfsdk:"target_url"`
	ContextName types.String `tfsdk:"context_name"`
	// ContextGenre is empty when the status has no genre.
	ContextGenre types.String `tfsdk:"context_genre"`
	CreatedBy    types.String `tfsdk:"created_by"`
	CreationDate types.String `tfsdk:"creation_date"`
	UpdatedDate  types.String `tfsdk:"updated_date"`
}

var gitCommitStatusAttrTypes = map[string]attr.Type{
	"id":            types.Int64Type,
	"state":         types.StringType,
	"description":   types.StringType,
	"target_url":    types.StringType,
	"context_name":  types.StringType,
	"context_genre": types.StringType,
	"created_by":    types.StringType,
	"creation_date": types.StringType,
	"updated_date":  types.StringType,
}

// gitCommitStatusAttributes is the schema of one status; the same shape serves two data sources.
func gitCommitStatusAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":            schema.Int64Attribute{Computed: true, Description: "The ID of the status."},
		"state":         schema.StringAttribute{Computed: true, Description: "The state of the status: `notSet`, `pending`, `succeeded`, `failed`, `error` or `notApplicable`."},
		"description":   schema.StringAttribute{Computed: true, Description: "The description of the status."},
		"target_url":    schema.StringAttribute{Computed: true, Description: "The URL with the details of the status."},
		"context_name":  schema.StringAttribute{Computed: true, Description: "The name that identifies the status."},
		"context_genre": schema.StringAttribute{Computed: true, Description: "The genre of the status, typically the service that posted it. Empty when the status has none."},
		"created_by":    schema.StringAttribute{Computed: true, Description: "The display name of the identity that posted the status."},
		"creation_date": schema.StringAttribute{Computed: true, Description: "When the status was created, in RFC 3339 format."},
		"updated_date":  schema.StringAttribute{Computed: true, Description: "When the status was last updated, in RFC 3339 format."},
	}
}

// gitCommitIDValidators rejects an empty or blank commit id before any request is made.
func gitCommitIDValidators() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}

// gitCommitTimeString renders a service time as RFC 3339, or null when the service sent none.
func gitCommitTimeString(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

func gitCommitFlattenStatus(s git.GitStatus) gitCommitStatusModel {
	m := gitCommitStatusModel{
		ID:           types.Int64Null(),
		State:        types.StringNull(),
		Description:  types.StringPointerValue(s.Description),
		TargetURL:    types.StringPointerValue(s.TargetUrl),
		ContextName:  types.StringNull(),
		ContextGenre: types.StringNull(),
		CreatedBy:    types.StringNull(),
		CreationDate: gitCommitTimeString(s.CreationDate),
		UpdatedDate:  gitCommitTimeString(s.UpdatedDate),
	}
	if s.Id != nil {
		m.ID = types.Int64Value(int64(*s.Id))
	}
	if s.State != nil {
		m.State = types.StringValue(string(*s.State))
	}
	if s.Context != nil {
		m.ContextName = types.StringPointerValue(s.Context.Name)
		m.ContextGenre = types.StringPointerValue(s.Context.Genre)
	}
	if s.CreatedBy != nil {
		m.CreatedBy = types.StringPointerValue(s.CreatedBy.DisplayName)
	}
	return m
}

func gitCommitFlattenStatuses(ctx context.Context, statuses []git.GitStatus) (types.List, diag.Diagnostics) {
	models := make([]gitCommitStatusModel, 0, len(statuses))
	for _, s := range statuses {
		models = append(models, gitCommitFlattenStatus(s))
	}
	return types.ListValueFrom(ctx, types.ObjectType{AttrTypes: gitCommitStatusAttrTypes}, models)
}

// gitCommitListStatuses reads the statuses of a commit. latestOnly keeps the newest status per context
// name and genre. A full listing is read page by page; the latest-only listing is read in one request,
// because the service applies skip to the ungrouped statuses and a second page would re-add statuses
// the first page already reduced.
func gitCommitListStatuses(ctx context.Context, c git.Client, project, repositoryID, commitID string, latestOnly bool) ([]git.GitStatus, error) {
	request := func(skip int) (*[]git.GitStatus, error) {
		args := git.GetStatusesArgs{
			CommitId:     converter.String(commitID),
			RepositoryId: converter.String(repositoryID),
			Top:          converter.Int(gitCommitPageSize),
			Skip:         converter.Int(skip),
		}
		if project != "" {
			args.Project = converter.String(project)
		}
		if latestOnly {
			args.LatestOnly = converter.Bool(true)
		}
		return c.GetStatuses(ctx, args)
	}

	if latestOnly {
		got, err := request(0)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return nil, nil
		}
		if len(*got) >= gitCommitPageSize {
			return nil, fmt.Errorf("commit %s has %d or more status contexts, more than one latest-only listing returns", commitID, gitCommitPageSize)
		}
		return *got, nil
	}

	var all []git.GitStatus
	for page := 0; page < gitCommitMaxPages; page++ {
		got, err := request(len(all))
		if err != nil {
			return nil, err
		}
		if got == nil || len(*got) == 0 {
			return all, nil
		}
		all = append(all, *got...)
	}
	return nil, fmt.Errorf("commit %s still returned statuses after %d pages", commitID, gitCommitMaxPages)
}

// gitCommitDataSourceClient extracts the aggregated client handed to a data source's Configure.
func gitCommitDataSourceClient(providerData any) (*client.AggregatedClient, diag.Diagnostics) {
	var diags diag.Diagnostics
	if providerData == nil {
		return nil, diags
	}
	c, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", providerData))
		return nil, diags
	}
	return c, diags
}
