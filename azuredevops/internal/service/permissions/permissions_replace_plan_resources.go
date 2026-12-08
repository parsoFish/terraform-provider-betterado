package permissions

// permissions_replace_plan_resources.go gives each of the twenty permissions resources its
// ModifyPlan. Each one only says which of its attributes it hands the shared check and how it opens
// the namespace on its token; the check itself is permissionsReplaceWarnings.

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/replaceplan"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ resource.ResourceWithModifyPlan = &areaPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &iterationPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &buildDefinitionPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &buildFolderPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &gitPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &libraryPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &projectPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &releaseDefinitionPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &serviceendpointPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &servicehookPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &taggingPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &variableGroupPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &workitemqueryPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &workitemtrackingprocessPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &secureFilePermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &taskGroupPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &tfvcPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &releaseFolderPermissionsFrameworkResource{}
	_ resource.ResourceWithModifyPlan = &scopedPermissionsResource{}
)

// permissionsNamespaceUnlessGone passes a namespace on, or reports "nothing to check" (a nil namespace)
// when opening it failed because the object the token hangs on does not exist yet.
func permissionsNamespaceUnlessGone(sn *securityhelper.SecurityNamespace, err error, gone func(error) bool) (*securityhelper.SecurityNamespace, error) {
	if err != nil && gone != nil && gone(err) {
		return nil, nil
	}
	return sn, err
}

func (r *areaPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_area_permissions", r.client,
		func(m *areaPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.Path}}
		},
		func(ctx context.Context, m *areaPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			sn, err := r.newSecurityNamespace(ctx, m)
			return permissionsNamespaceUnlessGone(sn, err, areaPermissionsNotFound)
		})
}

func (r *iterationPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_iteration_permissions", r.client,
		func(m *iterationPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.Path}}
		},
		func(ctx context.Context, m *iterationPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			sn, err := r.newSecurityNamespace(ctx, m)
			return permissionsNamespaceUnlessGone(sn, err, iterationPermissionsNotFound)
		})
}

func (r *buildDefinitionPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_build_definition_permissions", r.client,
		func(m *buildDefinitionPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.BuildDefinitionID}}
		},
		func(ctx context.Context, m *buildDefinitionPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			token, err := buildDefinitionPermissionsToken(ctx, r.client, m.ProjectID.ValueString(), m.BuildDefinitionID.ValueString())
			if err != nil {
				return permissionsNamespaceUnlessGone(nil, err, utils.ResponseWasNotFound)
			}
			return newBuildDefinitionPermissionsNamespace(r.client, token)
		})
}

func (r *buildFolderPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_build_folder_permissions", r.client,
		func(m *buildFolderPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.Path}}
		},
		func(ctx context.Context, m *buildFolderPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			sn, err := newBuildFolderPermissionsNamespace(ctx, r.client, m.ProjectID.ValueString(), m.Path.ValueString())
			return permissionsNamespaceUnlessGone(sn, err, func(err error) bool { return errors.Is(err, errBuildFolderPermissionsFolderGone) })
		})
}

func (r *gitPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_git_permissions", r.client,
		func(m *gitPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.RepositoryID, m.BranchName}}
		},
		func(_ context.Context, m *gitPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return r.newSecurityNamespace(m)
		})
}

func (r *libraryPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_library_permissions", r.client,
		func(m *libraryPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID}}
		},
		func(_ context.Context, m *libraryPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return newLibraryPermissionsNamespace(r.client, m.ProjectID.ValueString())
		})
}

func (r *projectPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_project_permissions", r.client,
		func(m *projectPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID}}
		},
		func(_ context.Context, m *projectPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return r.newSecurityNamespace(m)
		})
}

func (r *releaseDefinitionPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_release_definition_permissions", r.client,
		func(m *releaseDefinitionPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.ReleaseDefinitionID}}
		},
		func(_ context.Context, m *releaseDefinitionPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return r.newSecurityNamespace(m)
		})
}

func (r *serviceendpointPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_serviceendpoint_permissions", r.client,
		func(m *serviceendpointPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.ServiceEndpointID}}
		},
		func(_ context.Context, m *serviceendpointPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return r.newSecurityNamespace(m)
		})
}

func (r *servicehookPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_servicehook_permissions", r.client,
		func(m *servicehookPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID}}
		},
		func(_ context.Context, m *servicehookPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return r.newSecurityNamespace(m)
		})
}

func (r *taggingPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_tagging_permissions", r.client,
		func(m *taggingPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID}}
		},
		func(_ context.Context, m *taggingPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return r.newSecurityNamespace(m)
		})
}

func (r *variableGroupPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_variable_group_permissions", r.client,
		func(m *variableGroupPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.VariableGroupID}}
		},
		func(_ context.Context, m *variableGroupPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return newVariableGroupPermissionsNamespace(r.client, m.ProjectID.ValueString(), m.VariableGroupID.ValueString())
		})
}

func (r *workitemqueryPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_workitemquery_permissions", r.client,
		func(m *workitemqueryPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.Path}}
		},
		func(ctx context.Context, m *workitemqueryPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return newWorkItemQueryPermissionsNamespaceForPath(ctx, r.client, m.ProjectID.ValueString(), m.Path.ValueString())
		})
}

func (r *workitemtrackingprocessPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_workitemtrackingprocess_process_permissions", r.client,
		func(m *workitemtrackingprocessPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProcessID}}
		},
		func(ctx context.Context, m *workitemtrackingprocessPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			sn, err := newWitProcessPermissionsNamespace(ctx, r.client, m.ProcessID.ValueString())
			return permissionsNamespaceUnlessGone(sn, err, func(err error) bool { return errors.Is(err, errWitProcessPermissionsProcessGone) })
		})
}

func (r *secureFilePermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_secure_file_permissions", r.client,
		func(m *secureFilePermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.SecureFileID}}
		},
		func(_ context.Context, m *secureFilePermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return r.newSecurityNamespace(m)
		})
}

func (r *taskGroupPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_task_group_permissions", r.client,
		func(m *taskGroupPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.TaskGroupID}}
		},
		func(_ context.Context, m *taskGroupPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return r.newSecurityNamespace(m)
		})
}

func (r *tfvcPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_tfvc_permissions", r.client,
		func(m *tfvcPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.Path}}
		},
		func(_ context.Context, m *tfvcPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return r.newSecurityNamespace(m)
		})
}

func (r *releaseFolderPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	permissionsModifyPlan(ctx, req, resp, "betterado_release_folder_permissions", r.client,
		func(m *releaseFolderPermissionsModel) permissionsReplaceTarget {
			return permissionsReplaceTarget{m.Principal, m.Permissions, m.Replace, []attr.Value{m.ProjectID, m.Path}}
		},
		func(_ context.Context, m *releaseFolderPermissionsModel) (*securityhelper.SecurityNamespace, error) {
			return r.newSecurityNamespace(m)
		})
}

// ModifyPlan of the environment and agent pool resources: their scope attributes are chosen by the
// spec, so the plan is read attribute by attribute rather than into a model.
func (r *scopedPermissionsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r.client == nil || !replaceplan.PlanChangesTheResource(req) {
		return
	}
	var target permissionsReplaceTarget
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("principal"), &target.Principal)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("permissions"), &target.Permissions)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("replace"), &target.Replace)...)
	scope := make(map[string]string, len(r.spec.ScopeNames))
	for _, name := range r.spec.ScopeNames {
		var value types.String
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(name), &value)...)
		target.Scope = append(target.Scope, value)
		scope[name] = value.ValueString()
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(permissionsReplaceWarnings(ctx, "betterado_"+r.spec.TypeSuffix, target, func() (*securityhelper.SecurityNamespace, error) {
		token, err := r.spec.Token(scope)
		if err != nil {
			return nil, err
		}
		return scopedPermissionsTarget{Namespace: r.spec.Namespace, Token: token, Principal: target.Principal.ValueString()}.namespace(r.client)
	})...)
}
