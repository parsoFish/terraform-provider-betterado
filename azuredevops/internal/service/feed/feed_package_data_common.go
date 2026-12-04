package feed

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
)

// Shared by the package data sources: betterado_feed_packages,
// betterado_feed_package_versions and betterado_feed_package_version. The
// schema and the conversion of a package version live here once; the minimal
// shape (a version listed under a package) is a subset of the full shape (one
// version fetched on its own).

// ── attribute types ───────────────────────────────────────────────────────────

var (
	feedPackageDataViewObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"id": types.StringType, "name": types.StringType, "type": types.StringType, "visibility": types.StringType,
	}}
	feedPackageDependencyObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"group": types.StringType, "package_name": types.StringType, "version_range": types.StringType,
	}}
	feedPackageSourceObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"id": types.StringType, "name": types.StringType, "location": types.StringType,
		"display_location": types.StringType, "protocol": types.StringType, "upstream_source_type": types.StringType,
	}}
	feedPackageOtherVersionObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"id": types.StringType, "version": types.StringType, "normalized_version": types.StringType,
		"is_latest": types.BoolType, "is_listed": types.BoolType, "is_deleted": types.BoolType,
	}}
)

// feedPackageMinimalVersionTypes is the shape of a version listed under a package.
func feedPackageMinimalVersionTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"id":                        types.StringType,
		"version":                   types.StringType,
		"normalized_version":        types.StringType,
		"is_latest":                 types.BoolType,
		"is_listed":                 types.BoolType,
		"is_deleted":                types.BoolType,
		"is_cached_version":         types.BoolType,
		"publish_date":              types.StringType,
		"direct_upstream_source_id": types.StringType,
		"storage_id":                types.StringType,
		"package_description":       types.StringType,
		"views":                     types.ListType{ElemType: feedPackageDataViewObjectType},
	}
}

// feedPackageFullVersionTypes is the shape of one version fetched on its own.
func feedPackageFullVersionTypes() map[string]attr.Type {
	out := feedPackageMinimalVersionTypes()
	out["author"] = types.StringType
	out["description"] = types.StringType
	out["summary"] = types.StringType
	out["deleted_date"] = types.StringType
	out["tags"] = types.ListType{ElemType: types.StringType}
	out["file_names"] = types.ListType{ElemType: types.StringType}
	out["dependencies"] = types.ListType{ElemType: feedPackageDependencyObjectType}
	out["source_chain"] = types.ListType{ElemType: feedPackageSourceObjectType}
	out["other_versions"] = types.ListType{ElemType: feedPackageOtherVersionObjectType}
	out["protocol_metadata_schema_version"] = types.Int64Type
	out["protocol_metadata_json"] = types.StringType
	return out
}

// ── data source schema ────────────────────────────────────────────────────────

func feedPackageComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func feedPackageComputedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{Computed: true, Description: description}
}

func feedPackageMinimalVersionSchemaAttrs() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":                        feedPackageComputedString("The ID (UUID) of the package version."),
		"version":                   feedPackageComputedString("The version as published."),
		"normalized_version":        feedPackageComputedString("The normalized form of the version."),
		"is_latest":                 feedPackageComputedBool("Whether this is the latest version of the package."),
		"is_listed":                 feedPackageComputedBool("Whether the version is listed. Only NuGet and Cargo report it."),
		"is_deleted":                feedPackageComputedBool("Whether the version is deleted or unpublished."),
		"is_cached_version":         feedPackageComputedBool("Whether the version was saved from an upstream source."),
		"publish_date":              feedPackageComputedString("When the version was published, RFC 3339."),
		"direct_upstream_source_id": feedPackageComputedString("The ID of the upstream source the version came from, when it came from one."),
		"storage_id":                feedPackageComputedString("The ID of the stored package content."),
		"package_description":       feedPackageComputedString("The description of the package at this version."),
		"views": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The feed views the version is a member of.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"id":         feedPackageComputedString("The ID of the view."),
				"name":       feedPackageComputedString("The name of the view."),
				"type":       feedPackageComputedString("The view type."),
				"visibility": feedPackageComputedString("The view visibility."),
			}},
		},
	}
}

func feedPackageFullVersionSchemaAttrs() map[string]schema.Attribute {
	out := feedPackageMinimalVersionSchemaAttrs()
	out["author"] = feedPackageComputedString("The author of the package version.")
	out["description"] = feedPackageComputedString("The description of the package version.")
	out["summary"] = feedPackageComputedString("The summary of the package version.")
	out["deleted_date"] = feedPackageComputedString("When the version was deleted, RFC 3339. Empty when it is not deleted.")
	out["tags"] = schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The tags of the package version."}
	out["file_names"] = schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The names of the files in the package version."}
	out["dependencies"] = schema.ListNestedAttribute{
		Computed:    true,
		Description: "The dependencies of the package version.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"group":         feedPackageComputedString("The dependency group, for example a target framework."),
			"package_name":  feedPackageComputedString("The name of the dependency."),
			"version_range": feedPackageComputedString("The accepted version range."),
		}},
	}
	out["source_chain"] = schema.ListNestedAttribute{
		Computed:    true,
		Description: "The upstream sources the version was saved through; the first is the immediate source.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id":                   feedPackageComputedString("The ID of the upstream source."),
			"name":                 feedPackageComputedString("The name of the upstream source."),
			"location":             feedPackageComputedString("The location of the upstream source."),
			"display_location":     feedPackageComputedString("The display location of the upstream source."),
			"protocol":             feedPackageComputedString("The package protocol of the upstream source."),
			"upstream_source_type": feedPackageComputedString("The kind of upstream source."),
		}},
	}
	out["other_versions"] = schema.ListNestedAttribute{
		Computed:    true,
		Description: "The other versions of the same package.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id":                 feedPackageComputedString("The ID of the version."),
			"version":            feedPackageComputedString("The version."),
			"normalized_version": feedPackageComputedString("The normalized form of the version."),
			"is_latest":          feedPackageComputedBool("Whether it is the latest version."),
			"is_listed":          feedPackageComputedBool("Whether it is listed."),
			"is_deleted":         feedPackageComputedBool("Whether it is deleted."),
		}},
	}
	out["protocol_metadata_schema_version"] = schema.Int64Attribute{Computed: true, Description: "The schema version of the protocol metadata."}
	out["protocol_metadata_json"] = feedPackageComputedString("The protocol-specific metadata of the version as a JSON document.")
	return out
}

// ── conversion ────────────────────────────────────────────────────────────────

func feedPackageString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func feedPackageBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

// feedPackageFlag reads a flag the service leaves out when it is false.
func feedPackageFlag(b *bool) types.Bool {
	return types.BoolValue(b != nil && *b)
}

func feedPackageUUID(u *uuid.UUID) types.String {
	if u == nil {
		return types.StringNull()
	}
	return types.StringValue(u.String())
}

func feedPackageTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func feedPackageStringList(values *[]string) (types.List, diag.Diagnostics) {
	if values == nil {
		return types.ListNull(types.StringType), nil
	}
	elems := make([]attr.Value, 0, len(*values))
	for _, v := range *values {
		elems = append(elems, types.StringValue(v))
	}
	return types.ListValue(types.StringType, elems)
}

func feedPackageViews(views *[]feedapi.FeedView) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	if views == nil {
		return types.ListNull(feedPackageDataViewObjectType), nil
	}
	objects := make([]attr.Value, 0, len(*views))
	for _, v := range *views {
		typ, vis := types.StringNull(), types.StringNull()
		if v.Type != nil {
			typ = types.StringValue(string(*v.Type))
		}
		if v.Visibility != nil {
			vis = types.StringValue(string(*v.Visibility))
		}
		obj, d := types.ObjectValue(feedPackageDataViewObjectType.AttrTypes, map[string]attr.Value{
			"id": feedPackageUUID(v.Id), "name": feedPackageString(v.Name), "type": typ, "visibility": vis,
		})
		diags.Append(d...)
		objects = append(objects, obj)
	}
	list, d := types.ListValue(feedPackageDataViewObjectType, objects)
	diags.Append(d...)
	return list, diags
}

// feedPackageMinimalVersionValues converts a version listed under a package.
func feedPackageMinimalVersionValues(v feedapi.MinimalPackageVersion) (map[string]attr.Value, diag.Diagnostics) {
	views, diags := feedPackageViews(v.Views)
	return map[string]attr.Value{
		"id":                        feedPackageUUID(v.Id),
		"version":                   feedPackageString(v.Version),
		"normalized_version":        feedPackageString(v.NormalizedVersion),
		"is_latest":                 feedPackageFlag(v.IsLatest),
		"is_listed":                 feedPackageBool(v.IsListed),
		"is_deleted":                feedPackageFlag(v.IsDeleted),
		"is_cached_version":         feedPackageFlag(v.IsCachedVersion),
		"publish_date":              feedPackageTime(v.PublishDate),
		"direct_upstream_source_id": feedPackageUUID(v.DirectUpstreamSourceId),
		"storage_id":                feedPackageString(v.StorageId),
		"package_description":       feedPackageString(v.PackageDescription),
		"views":                     views,
	}, diags
}

// feedPackageMinimalVersionObject converts a version listed under a package to an object value.
func feedPackageMinimalVersionObject(v feedapi.MinimalPackageVersion) (types.Object, diag.Diagnostics) {
	values, diags := feedPackageMinimalVersionValues(v)
	obj, d := types.ObjectValue(feedPackageMinimalVersionTypes(), values)
	diags.Append(d...)
	return obj, diags
}

func feedPackageMinimalFromFull(v feedapi.PackageVersion) feedapi.MinimalPackageVersion {
	return feedapi.MinimalPackageVersion{
		DirectUpstreamSourceId: v.DirectUpstreamSourceId, Id: v.Id, IsCachedVersion: v.IsCachedVersion,
		IsDeleted: v.IsDeleted, IsLatest: v.IsLatest, IsListed: v.IsListed, NormalizedVersion: v.NormalizedVersion,
		PackageDescription: v.PackageDescription, PublishDate: v.PublishDate, StorageId: v.StorageId,
		Version: v.Version, Views: v.Views,
	}
}

// feedPackageFullVersionValues converts one version fetched on its own.
func feedPackageFullVersionValues(v feedapi.PackageVersion) (map[string]attr.Value, diag.Diagnostics) {
	values, diags := feedPackageMinimalVersionValues(feedPackageMinimalFromFull(v))

	tags, d := feedPackageStringList(v.Tags)
	diags.Append(d...)

	var fileNames *[]string
	if v.Files != nil {
		names := feedPackageFileNames(*v.Files, "")
		fileNames = &names
	}
	files, d := feedPackageStringList(fileNames)
	diags.Append(d...)

	deps, d := feedPackageDependencies(v.Dependencies)
	diags.Append(d...)
	chain, d := feedPackageSourceChain(v.SourceChain)
	diags.Append(d...)
	others, d := feedPackageOtherVersions(v.OtherVersions)
	diags.Append(d...)

	values["author"] = feedPackageString(v.Author)
	values["description"] = feedPackageString(v.Description)
	values["summary"] = feedPackageString(v.Summary)
	values["deleted_date"] = feedPackageTime(v.DeletedDate)
	values["tags"] = tags
	values["file_names"] = files
	values["dependencies"] = deps
	values["source_chain"] = chain
	values["other_versions"] = others

	values["protocol_metadata_schema_version"] = types.Int64Null()
	values["protocol_metadata_json"] = types.StringNull()
	if v.ProtocolMetadata != nil {
		if v.ProtocolMetadata.SchemaVersion != nil {
			values["protocol_metadata_schema_version"] = types.Int64Value(int64(*v.ProtocolMetadata.SchemaVersion))
		}
		if v.ProtocolMetadata.Data != nil {
			raw, err := json.Marshal(v.ProtocolMetadata.Data)
			if err != nil {
				diags.AddError("Invalid protocol metadata", fmt.Sprintf("encoding the protocol metadata of a package version: %s", err))
			} else {
				values["protocol_metadata_json"] = types.StringValue(string(raw))
			}
		}
	}
	return values, diags
}

// feedPackageFullVersionObject converts one version fetched on its own to an object value.
func feedPackageFullVersionObject(v feedapi.PackageVersion) (types.Object, diag.Diagnostics) {
	values, diags := feedPackageFullVersionValues(v)
	obj, d := types.ObjectValue(feedPackageFullVersionTypes(), values)
	diags.Append(d...)
	return obj, diags
}

// feedPackageFileNames flattens the file tree to the slash-joined name of every file.
func feedPackageFileNames(files []feedapi.PackageFile, prefix string) []string {
	names := []string{}
	for _, f := range files {
		name := ""
		if f.Name != nil {
			name = prefix + *f.Name
		}
		if f.Children != nil && len(*f.Children) > 0 {
			names = append(names, feedPackageFileNames(*f.Children, strings.TrimSuffix(name, "/")+"/")...)
			continue
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

func feedPackageDependencies(deps *[]feedapi.PackageDependency) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	if deps == nil {
		return types.ListNull(feedPackageDependencyObjectType), nil
	}
	objects := make([]attr.Value, 0, len(*deps))
	for _, dep := range *deps {
		obj, d := types.ObjectValue(feedPackageDependencyObjectType.AttrTypes, map[string]attr.Value{
			"group": feedPackageString(dep.Group), "package_name": feedPackageString(dep.PackageName),
			"version_range": feedPackageString(dep.VersionRange),
		})
		diags.Append(d...)
		objects = append(objects, obj)
	}
	list, d := types.ListValue(feedPackageDependencyObjectType, objects)
	diags.Append(d...)
	return list, diags
}

func feedPackageSourceChain(chain *[]feedapi.UpstreamSource) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	if chain == nil {
		return types.ListNull(feedPackageSourceObjectType), nil
	}
	objects := make([]attr.Value, 0, len(*chain))
	for _, src := range *chain {
		kind := types.StringNull()
		if src.UpstreamSourceType != nil {
			kind = types.StringValue(string(*src.UpstreamSourceType))
		}
		obj, d := types.ObjectValue(feedPackageSourceObjectType.AttrTypes, map[string]attr.Value{
			"id": feedPackageUUID(src.Id), "name": feedPackageString(src.Name), "location": feedPackageString(src.Location),
			"display_location": feedPackageString(src.DisplayLocation), "protocol": feedPackageString(src.Protocol),
			"upstream_source_type": kind,
		})
		diags.Append(d...)
		objects = append(objects, obj)
	}
	list, d := types.ListValue(feedPackageSourceObjectType, objects)
	diags.Append(d...)
	return list, diags
}

func feedPackageOtherVersions(others *[]feedapi.MinimalPackageVersion) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	if others == nil {
		return types.ListNull(feedPackageOtherVersionObjectType), nil
	}
	objects := make([]attr.Value, 0, len(*others))
	for _, o := range *others {
		obj, d := types.ObjectValue(feedPackageOtherVersionObjectType.AttrTypes, map[string]attr.Value{
			"id": feedPackageUUID(o.Id), "version": feedPackageString(o.Version),
			"normalized_version": feedPackageString(o.NormalizedVersion), "is_latest": feedPackageFlag(o.IsLatest),
			"is_listed": feedPackageBool(o.IsListed), "is_deleted": feedPackageFlag(o.IsDeleted),
		})
		diags.Append(d...)
		objects = append(objects, obj)
	}
	list, d := types.ListValue(feedPackageOtherVersionObjectType, objects)
	diags.Append(d...)
	return list, diags
}
