package policybase

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Names of the attributes every policy resource has.
const (
	attrID                = "id"
	attrProjectID         = "project_id"
	attrEnabled           = "enabled"
	attrBlocking          = "blocking"
	attrEnterpriseManaged = "is_enterprise_managed"
	attrRevision          = "revision"
	attrCreatedBy         = "created_by"
	attrCreatedDate       = "created_date"
)

// IsEnterpriseManagedDescription is the description of the attribute on a
// resource that leaves it unset to keep the service's value.
const IsEnterpriseManagedDescription = "Whether the policy requires the Manage Enterprise Policies permission to create, edit or delete. Unset keeps the service's value."

// commonAttributes are the resource attributes every policy type has.
func (s Spec) commonAttributes() map[string]rschema.Attribute {
	attrs := map[string]rschema.Attribute{
		attrID: rschema.StringAttribute{
			Computed:      true,
			PlanModifiers: []planmodifier.String{useStateForUnknownModifier{}},
		},
		attrProjectID: rschema.StringAttribute{
			Required:      true,
			PlanModifiers: []planmodifier.String{requiresReplaceModifier{}},
		},
		attrEnabled: rschema.BoolAttribute{
			Optional: true,
			Computed: true,
			Default:  StaticBool(true),
		},
		attrBlocking: rschema.BoolAttribute{
			Optional: true,
			Computed: true,
			Default:  StaticBool(true),
		},
		attrEnterpriseManaged: rschema.BoolAttribute{
			Optional:      true,
			Computed:      true,
			Description:   IsEnterpriseManagedDescription,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		attrRevision: rschema.Int64Attribute{
			Computed:    true,
			Description: "The revision number of the policy configuration; the service increments it on every update.",
		},
		// The service stamps createdBy and createdDate afresh on every update
		// (they describe the current revision), so neither keeps its prior value.
		attrCreatedBy: rschema.StringAttribute{
			Computed:    true,
			Description: "The display name of the identity that created the current revision of the policy.",
		},
		attrCreatedDate: rschema.StringAttribute{
			Computed:    true,
			Description: "The time the current revision of the policy was created (RFC 3339, UTC).",
		},
	}
	for name, a := range s.CommonOverrides {
		attrs[name] = a
	}
	return attrs
}

// resourceSchema builds the resource schema of the type.
func (s Spec) resourceSchema() rschema.Schema {
	attrs := s.commonAttributes()
	layoutAttrs, blocks := s.Layout.resourceParts(s)
	for name, a := range layoutAttrs {
		attrs[name] = a
	}
	return rschema.Schema{
		Description:         s.Description,
		MarkdownDescription: s.MarkdownDescription,
		Attributes:          attrs,
		Blocks:              blocks,
	}
}

// dataSchema builds the data source schema of the type: the same attributes,
// computed, behind the id of the configuration and its project.
func (s Spec) dataSchema() dschema.Schema {
	t := s.Data
	attrs := map[string]dschema.Attribute{
		attrID:                dschema.StringAttribute{Required: true, Description: t.ID, Validators: s.DataIDValidators},
		attrProjectID:         dschema.StringAttribute{Required: true, Description: t.ProjectID, Validators: s.DataProjectIDValidators},
		attrEnabled:           dschema.BoolAttribute{Computed: true, Description: t.Enabled},
		attrBlocking:          dschema.BoolAttribute{Computed: true, Description: t.Blocking},
		attrEnterpriseManaged: dschema.BoolAttribute{Computed: true, Description: t.EnterpriseManaged},
		attrRevision:          dschema.Int64Attribute{Computed: true, Description: t.Revision},
		attrCreatedBy:         dschema.StringAttribute{Computed: true, Description: t.CreatedBy},
		attrCreatedDate:       dschema.StringAttribute{Computed: true, Description: t.CreatedDate},
	}
	for name, a := range s.Layout.dataParts(s) {
		attrs[name] = a
	}
	return dschema.Schema{Description: s.DataDescription, Attributes: attrs}
}

// dataAttribute is the computed attribute a field becomes on the data source.
func (f Field) dataAttribute() dschema.Attribute {
	if f.DataSchema != nil {
		return f.DataSchema
	}
	switch a := f.Schema.(type) {
	case rschema.BoolAttribute:
		return dschema.BoolAttribute{Computed: true, Description: f.DataDescription}
	case rschema.Int64Attribute:
		return dschema.Int64Attribute{Computed: true, Description: f.DataDescription}
	case rschema.Float64Attribute:
		return dschema.Float64Attribute{Computed: true, Description: f.DataDescription}
	case rschema.StringAttribute:
		return dschema.StringAttribute{Computed: true, Description: f.DataDescription}
	case rschema.ListAttribute:
		return dschema.ListAttribute{Computed: true, ElementType: a.ElementType, Description: f.DataDescription}
	}
	// A type of attribute no policy field uses: a Field's own DataSchema is
	// required for it, and the schema tests of every type catch the omission.
	return dschema.StringAttribute{Computed: true, Description: f.DataDescription}
}

// fieldAttributes are the resource attributes of the fields, by name.
func (s Spec) fieldAttributes() map[string]rschema.Attribute {
	attrs := make(map[string]rschema.Attribute, len(s.Fields))
	for _, f := range s.Fields {
		attrs[f.Attr] = f.Schema
	}
	return attrs
}

// fieldDataAttributes are the data source attributes of the fields, by name.
func (s Spec) fieldDataAttributes() map[string]dschema.Attribute {
	attrs := make(map[string]dschema.Attribute, len(s.Fields))
	for _, f := range s.Fields {
		attrs[f.Attr] = f.dataAttribute()
	}
	return attrs
}

// fieldTypes are the attribute types of the fields, by name.
func (s Spec) fieldTypes() map[string]attr.Type {
	out := make(map[string]attr.Type, len(s.Fields))
	for _, f := range s.Fields {
		out[f.Attr] = f.Schema.GetType()
	}
	return out
}

// resourceAttrTypes are the attribute types of the resource's whole object.
func (s Spec) resourceAttrTypes() map[string]attr.Type {
	sch := s.resourceSchema()
	obj, ok := sch.Type().(types.ObjectType)
	if !ok {
		return map[string]attr.Type{}
	}
	return obj.AttrTypes
}

// dataAttrTypes are the attribute types of the data source's whole object.
func (s Spec) dataAttrTypes() map[string]attr.Type {
	sch := s.dataSchema()
	obj, ok := sch.Type().(types.ObjectType)
	if !ok {
		return map[string]attr.Type{}
	}
	return obj.AttrTypes
}

// ResourceSchema is the resource schema of the type.
func (s Spec) ResourceSchema() rschema.Schema { return s.resourceSchema() }

// DataSchema is the data source schema of the type.
func (s Spec) DataSchema() dschema.Schema { return s.dataSchema() }
