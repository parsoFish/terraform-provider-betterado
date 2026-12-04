package workitemtracking

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
)

// Root query areas that hold every query and folder of a project.
const (
	workItemQuerySharedArea = "Shared Queries"
	workItemQueryMyArea     = "My Queries"
)

// workItemQuerySortColumnAttrTypes is the object type of one element of
// sort_columns.
var workItemQuerySortColumnAttrTypes = map[string]attr.Type{
	"field":      types.StringType,
	"descending": types.BoolType,
}

// workItemQueryView is every API-derived attribute of a query, shared by the
// resource and the data source so both read the same shape.
type workItemQueryView struct {
	ID               types.String
	Name             types.String
	Path             types.String
	Wiql             types.String
	IsPublic         types.Bool
	IsDeleted        types.Bool
	Columns          types.List
	SortColumns      types.List
	QueryType        types.String
	RecursionOption  types.String
	FilterOptions    types.String
	Clauses          types.String
	LinkClauses      types.String
	SourceClauses    types.String
	TargetClauses    types.String
	IsInvalidSyntax  types.Bool
	CreatedBy        types.String
	CreatedDate      types.String
	LastModifiedBy   types.String
	LastModifiedDate types.String
	LastExecutedBy   types.String
	LastExecutedDate types.String
}

// workItemQueryViewOf converts an API query (fetched with $expand=all) into
// state values. A field the API omits becomes null, never unknown.
func workItemQueryViewOf(q *workitemtracking.QueryHierarchyItem) (workItemQueryView, error) {
	v := workItemQueryView{
		ID:               types.StringNull(),
		Name:             workItemQueryString(q.Name),
		Path:             workItemQueryString(q.Path),
		Wiql:             workItemQueryString(q.Wiql),
		IsPublic:         workItemQueryBool(q.IsPublic),
		IsDeleted:        types.BoolValue(q.IsDeleted != nil && *q.IsDeleted),
		QueryType:        workItemQueryString((*string)(q.QueryType)),
		RecursionOption:  workItemQueryString((*string)(q.QueryRecursionOption)),
		FilterOptions:    workItemQueryString((*string)(q.FilterOptions)),
		IsInvalidSyntax:  types.BoolValue(q.IsInvalidSyntax != nil && *q.IsInvalidSyntax), // the service omits false
		CreatedBy:        workItemQueryIdentity(q.CreatedBy),
		CreatedDate:      workItemQueryTime(q.CreatedDate),
		LastModifiedBy:   workItemQueryIdentity(q.LastModifiedBy),
		LastModifiedDate: workItemQueryTime(q.LastModifiedDate),
		LastExecutedBy:   workItemQueryIdentity(q.LastExecutedBy),
		LastExecutedDate: workItemQueryTime(q.LastExecutedDate),
	}
	if q.Id != nil {
		v.ID = types.StringValue(q.Id.String())
	}

	v.Columns = types.ListNull(types.StringType)
	if q.Columns != nil {
		elems := make([]attr.Value, 0, len(*q.Columns))
		for _, c := range *q.Columns {
			if c.ReferenceName == nil {
				continue
			}
			elems = append(elems, types.StringValue(*c.ReferenceName))
		}
		v.Columns = types.ListValueMust(types.StringType, elems)
	}

	v.SortColumns = types.ListNull(types.ObjectType{AttrTypes: workItemQuerySortColumnAttrTypes})
	if q.SortColumns != nil {
		elems := make([]attr.Value, 0, len(*q.SortColumns))
		for _, s := range *q.SortColumns {
			if s.Field == nil || s.Field.ReferenceName == nil {
				continue
			}
			elems = append(elems, types.ObjectValueMust(workItemQuerySortColumnAttrTypes, map[string]attr.Value{
				"field":      types.StringValue(*s.Field.ReferenceName),
				"descending": types.BoolValue(s.Descending != nil && *s.Descending),
			}))
		}
		v.SortColumns = types.ListValueMust(types.ObjectType{AttrTypes: workItemQuerySortColumnAttrTypes}, elems)
	}

	var err error
	if v.Clauses, err = workItemQueryClauseJSON("clauses", q.Clauses); err != nil {
		return v, err
	}
	if v.LinkClauses, err = workItemQueryClauseJSON("linkClauses", q.LinkClauses); err != nil {
		return v, err
	}
	if v.SourceClauses, err = workItemQueryClauseJSON("sourceClauses", q.SourceClauses); err != nil {
		return v, err
	}
	if v.TargetClauses, err = workItemQueryClauseJSON("targetClauses", q.TargetClauses); err != nil {
		return v, err
	}
	return v, nil
}

func workItemQueryString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func workItemQueryBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

func workItemQueryIdentity(i *workitemtracking.IdentityReference) types.String {
	if i == nil || i.DisplayName == nil {
		return types.StringNull()
	}
	return types.StringValue(*i.DisplayName)
}

func workItemQueryTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// workItemQueryClauseJSON renders a server-parsed clause tree as JSON. A
// clause tree is recursive, which a Terraform schema cannot express, so the
// tree is exposed as the API's own JSON.
func workItemQueryClauseJSON(name string, c *workitemtracking.WorkItemQueryClause) (types.String, error) {
	if c == nil {
		return types.StringNull(), nil
	}
	b, err := json.Marshal(c)
	if err != nil {
		return types.StringNull(), fmt.Errorf("encoding %s: %w", name, err)
	}
	return types.StringValue(string(b)), nil
}

// workItemQueryParentID returns the id of the folder holding the query, taken
// from the parent link of the API response. It is empty when the response
// carries no parent link.
func workItemQueryParentID(q *workitemtracking.QueryHierarchyItem) string {
	links, ok := q.Links.(map[string]interface{})
	if !ok {
		return ""
	}
	parent, ok := links["parent"].(map[string]interface{})
	if !ok {
		return ""
	}
	href, ok := parent["href"].(string)
	if !ok {
		return ""
	}
	return href[strings.LastIndex(href, "/")+1:]
}

// workItemQueryParentPath returns the path of the folder holding the query
// ("Shared Queries/Team" for "Shared Queries/Team/Open bugs") and the depth of
// the query below its root area (1 for a direct child of a root area).
func workItemQueryParentPath(queryPath string) (parent string, depth int) {
	segments := strings.Split(queryPath, "/")
	return strings.Join(segments[:len(segments)-1], "/"), len(segments) - 1
}
