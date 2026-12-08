package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
)

// notifSubCriteriaDefaultOperator is the operator the service fills in when a clause carries none.
const notifSubCriteriaDefaultOperator = "="

// notifSubCriteriaCanonicalClause is the fully populated form of one filter clause. The service
// returns every field (logicalOperator "" and an index included); the canonical form fills the
// same defaults so a configured JSON string and the service's reading compare equal.
type notifSubCriteriaCanonicalClause struct {
	LogicalOperator string `json:"logicalOperator"`
	FieldName       string `json:"fieldName"`
	Operator        string `json:"operator"`
	Value           string `json:"value"`
	Index           int    `json:"index"`
}

type notifSubCriteriaCanonicalGroup struct {
	Start int `json:"start"`
	End   int `json:"end"`
	Level int `json:"level"`
}

type notifSubCriteriaCanonical struct {
	Clauses       []notifSubCriteriaCanonicalClause `json:"clauses"`
	Groups        []notifSubCriteriaCanonicalGroup  `json:"groups"`
	MaxGroupLevel int                               `json:"maxGroupLevel"`
}

// notifSubCriteriaParse decodes a filter_criteria JSON string. Unknown keys are rejected so a
// misspelt clause field fails at plan time instead of being silently dropped.
func notifSubCriteriaParse(raw string) (*notificationapi.ExpressionFilterModel, error) {
	dec := json.NewDecoder(bytes.NewBufferString(raw))
	dec.DisallowUnknownFields()
	var model notificationapi.ExpressionFilterModel
	if err := dec.Decode(&model); err != nil {
		return nil, fmt.Errorf("filter_criteria is not valid criteria JSON (expected an object with clauses, groups and maxGroupLevel): %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("filter_criteria has trailing content after the JSON object")
	}
	return &model, nil
}

func notifSubStringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func notifSubIntOrZero(i *int) int {
	if i == nil {
		return 0
	}
	return *i
}

// notifSubCriteriaToCanonical fills every default of the service's own representation.
func notifSubCriteriaToCanonical(model *notificationapi.ExpressionFilterModel) notifSubCriteriaCanonical {
	out := notifSubCriteriaCanonical{
		Clauses: []notifSubCriteriaCanonicalClause{},
		Groups:  []notifSubCriteriaCanonicalGroup{},
	}
	if model == nil {
		return out
	}
	if model.Clauses != nil {
		for i, c := range *model.Clauses {
			clause := notifSubCriteriaCanonicalClause{
				LogicalOperator: notifSubStringOrEmpty(c.LogicalOperator),
				FieldName:       notifSubStringOrEmpty(c.FieldName),
				Operator:        notifSubStringOrEmpty(c.Operator),
				Value:           notifSubStringOrEmpty(c.Value),
				Index:           i + 1,
			}
			if c.Index != nil {
				clause.Index = *c.Index
			}
			if clause.Operator == "" {
				clause.Operator = notifSubCriteriaDefaultOperator
			}
			out.Clauses = append(out.Clauses, clause)
		}
	}
	if model.Groups != nil {
		for _, g := range *model.Groups {
			out.Groups = append(out.Groups, notifSubCriteriaCanonicalGroup{
				Start: notifSubIntOrZero(g.Start),
				End:   notifSubIntOrZero(g.End),
				Level: notifSubIntOrZero(g.Level),
			})
		}
	}
	out.Groups, out.MaxGroupLevel = notifSubCriteriaNormalizeGroups(out.Groups)
	return out
}

// notifSubCriteriaNormalizeGroups reproduces what the service does with the groups of criteria: it
// ignores the written levels and the written maximum, derives each level from the nesting (0 for a
// group with no group inside it, one more than the deepest group inside it otherwise) and lists the
// groups by level, then by position. It returns the groups so ordered and the deepest level.
func notifSubCriteriaNormalizeGroups(groups []notifSubCriteriaCanonicalGroup) ([]notifSubCriteriaCanonicalGroup, int) {
	out := make([]notifSubCriteriaCanonicalGroup, len(groups))
	copy(out, groups)
	contains := func(outer, inner notifSubCriteriaCanonicalGroup) bool {
		return inner.Start >= outer.Start && inner.End <= outer.End && (inner.Start != outer.Start || inner.End != outer.End)
	}
	var height func(i int) int
	height = func(i int) int {
		level := 0
		for j := range out {
			if contains(out[i], out[j]) {
				if h := height(j) + 1; h > level {
					level = h
				}
			}
		}
		return level
	}
	deepest := 0
	for i := range out {
		out[i].Level = height(i)
		if out[i].Level > deepest {
			deepest = out[i].Level
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		switch {
		case out[a].Level != out[b].Level:
			return out[a].Level < out[b].Level
		case out[a].Start != out[b].Start:
			return out[a].Start < out[b].Start
		default:
			return out[a].End < out[b].End
		}
	})
	return out, deepest
}

// notifSubCriteriaIsPlaceholder reports whether the criteria carry no real condition. The service
// fills an unfiltered subscription with one empty clause, and refuses that clause when it is sent back.
func notifSubCriteriaIsPlaceholder(model *notificationapi.ExpressionFilterModel) bool {
	for _, c := range notifSubCriteriaToCanonical(model).Clauses {
		if c.FieldName != "" || c.Value != "" || c.LogicalOperator != "" || c.Operator != notifSubCriteriaDefaultOperator {
			return false
		}
	}
	return true
}

// notifSubCriteriaToWire returns the criteria with every defaulted field populated, which is how
// the service expects clauses to arrive (a multi-clause update without indexes is refused).
func notifSubCriteriaToWire(model *notificationapi.ExpressionFilterModel) *notificationapi.ExpressionFilterModel {
	canonical := notifSubCriteriaToCanonical(model)
	clauses := make([]notificationapi.ExpressionFilterClause, 0, len(canonical.Clauses))
	for _, c := range canonical.Clauses {
		c := c
		clauses = append(clauses, notificationapi.ExpressionFilterClause{
			LogicalOperator: &c.LogicalOperator,
			FieldName:       &c.FieldName,
			Operator:        &c.Operator,
			Value:           &c.Value,
			Index:           &c.Index,
		})
	}
	groups := make([]notificationapi.ExpressionFilterGroup, 0, len(canonical.Groups))
	for _, g := range canonical.Groups {
		g := g
		groups = append(groups, notificationapi.ExpressionFilterGroup{Start: &g.Start, End: &g.End, Level: &g.Level})
	}
	maxGroupLevel := canonical.MaxGroupLevel
	return &notificationapi.ExpressionFilterModel{Clauses: &clauses, Groups: &groups, MaxGroupLevel: &maxGroupLevel}
}

// notifSubCriteriaCanonicalJSON renders criteria as stable JSON.
func notifSubCriteriaCanonicalJSON(model *notificationapi.ExpressionFilterModel) (string, error) {
	b, err := json.Marshal(notifSubCriteriaToCanonical(model))
	if err != nil {
		return "", fmt.Errorf("encoding filter criteria: %w", err)
	}
	return string(b), nil
}

// notifSubCriteriaSemanticallyEqual reports whether the configured JSON describes the same
// criteria as the service's reading, ignoring key order, whitespace and defaulted fields. The
// service fills a subscription that has no condition with one empty placeholder clause, so
// criteria with no clause and the service's placeholder are the same criteria.
func notifSubCriteriaSemanticallyEqual(configured string, actual *notificationapi.ExpressionFilterModel) bool {
	parsed, err := notifSubCriteriaParse(configured)
	if err != nil {
		return false
	}
	want := notifSubCriteriaToCanonical(parsed)
	got := notifSubCriteriaToCanonical(actual)
	if notifSubCriteriaIsPlaceholder(parsed) && notifSubCriteriaIsPlaceholder(actual) {
		want.Clauses, got.Clauses = []notifSubCriteriaCanonicalClause{}, []notifSubCriteriaCanonicalClause{}
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		return false
	}
	gotJSON, err := json.Marshal(got)
	if err != nil {
		return false
	}
	return string(wantJSON) == string(gotJSON)
}

type notifSubCriteriaValidatorImpl struct{}

func (notifSubCriteriaValidatorImpl) Description(_ context.Context) string {
	return "value must be a JSON object of filter criteria (clauses, groups, maxGroupLevel)"
}

func (v notifSubCriteriaValidatorImpl) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (notifSubCriteriaValidatorImpl) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := notifSubCriteriaParse(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid filter_criteria", err.Error())
	}
}

func notifSubCriteriaValidator() validator.String { return notifSubCriteriaValidatorImpl{} }
