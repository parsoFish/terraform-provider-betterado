//go:build all || taskagent_library_reads

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func secureFilesListConfig(t *testing.T, set map[string]tftypes.Value) tfsdk.Config {
	t.Helper()
	if _, ok := set["project_id"]; !ok {
		set["project_id"] = taskAgentLibraryString(taskAgentLibraryTestProjectID)
	}
	return taskAgentLibraryConfig(t, NewSecureFilesDataSource(), set)
}

func secureFilesListFile(name string, properties map[string]string) taskagent.SecureFile {
	id := uuid.New()
	created := azuredevops.Time{Time: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	file := taskagent.SecureFile{
		Id:         &id,
		Name:       converter.String(name),
		CreatedBy:  &webapi.IdentityRef{DisplayName: converter.String("Ann")},
		CreatedOn:  &created,
		ModifiedBy: &webapi.IdentityRef{DisplayName: converter.String("Bob")},
		ModifiedOn: &created,
		// A download ticket must never reach the state, even when the service sent one.
		Ticket: converter.String("do-not-expose"),
	}
	if properties != nil {
		file.Properties = &properties
	}
	return file
}

func secureFilesListRead(t *testing.T, fake *taskAgentLibraryFake, set map[string]tftypes.Value) (secureFilesDataModel, bool, string) {
	t.Helper()
	ds := &SecureFilesDataSource{client: taskAgentLibraryClient(fake)}
	resp := taskAgentLibraryRead(t, ds, secureFilesListConfig(t, set))
	if resp.Diagnostics.HasError() {
		return secureFilesDataModel{}, true, resp.Diagnostics.Errors()[0].Detail()
	}
	var model secureFilesDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	return model, false, ""
}

func TestSecureFilesDataSource_Read_listsSortedWithoutTickets(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t, listSecureFiles: func(args *taskagentlibrary.ListSecureFilesArgs) (*[]taskagent.SecureFile, error) {
		assert.Equal(t, taskAgentLibraryTestProjectID, *args.Project)
		assert.Nil(t, args.ActionFilter)
		return &[]taskagent.SecureFile{secureFilesListFile("b.pfx", map[string]string{"k": "v"}), secureFilesListFile("A.key", nil)}, nil
	}}
	model, failed, detail := secureFilesListRead(t, fake, map[string]tftypes.Value{})
	require.False(t, failed, detail)

	assert.Equal(t, taskAgentLibraryTestProjectID, model.ID.ValueString())
	require.Len(t, model.SecureFiles, 2)
	assert.Equal(t, "A.key", model.SecureFiles[0].Name.ValueString(), "sorted by name without regard to case")
	assert.Equal(t, "b.pfx", model.SecureFiles[1].Name.ValueString())
	assert.Equal(t, "Ann", model.SecureFiles[1].CreatedBy.ValueString())
	assert.Equal(t, "Bob", model.SecureFiles[1].ModifiedBy.ValueString())
	assert.Equal(t, "2026-12-04T10:00:00Z", model.SecureFiles[1].CreatedOn.ValueString())
	assert.Len(t, model.SecureFiles[1].Properties.Elements(), 1)
	assert.False(t, model.SecureFiles[0].Properties.IsNull(), "no properties is an empty map, not null")
	assert.Empty(t, model.SecureFiles[0].Properties.Elements())
}

func TestSecureFilesDataSource_Read_noFilesIsAnEmptyList(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t, listSecureFiles: func(*taskagentlibrary.ListSecureFilesArgs) (*[]taskagent.SecureFile, error) {
		return &[]taskagent.SecureFile{}, nil
	}}
	model, failed, detail := secureFilesListRead(t, fake, map[string]tftypes.Value{})
	require.False(t, failed, detail)
	assert.NotNil(t, model.SecureFiles)
	assert.Empty(t, model.SecureFiles)
}

func TestSecureFilesDataSource_Read_filtersByNameAndID(t *testing.T) {
	one, two, three := secureFilesListFile("one.pfx", nil), secureFilesListFile("Two.pfx", nil), secureFilesListFile("three.pfx", nil)
	fake := &taskAgentLibraryFake{t: t, listSecureFiles: func(*taskagentlibrary.ListSecureFilesArgs) (*[]taskagent.SecureFile, error) {
		return &[]taskagent.SecureFile{one, two, three}, nil
	}}

	model, failed, detail := secureFilesListRead(t, fake, map[string]tftypes.Value{"names": taskAgentLibraryStringList("two.PFX", "three.pfx")})
	require.False(t, failed, detail)
	require.Len(t, model.SecureFiles, 2)
	assert.Equal(t, "three.pfx", model.SecureFiles[0].Name.ValueString())
	assert.Equal(t, "Two.pfx", model.SecureFiles[1].Name.ValueString())

	model, failed, detail = secureFilesListRead(t, fake, map[string]tftypes.Value{"ids": taskAgentLibraryStringList(one.Id.String())})
	require.False(t, failed, detail)
	require.Len(t, model.SecureFiles, 1)
	assert.Equal(t, "one.pfx", model.SecureFiles[0].Name.ValueString())

	model, failed, detail = secureFilesListRead(t, fake, map[string]tftypes.Value{
		"names": taskAgentLibraryStringList("one.pfx"),
		"ids":   taskAgentLibraryStringList(two.Id.String()),
	})
	require.False(t, failed, detail)
	assert.Empty(t, model.SecureFiles, "both filters must hold")

	model, failed, detail = secureFilesListRead(t, fake, map[string]tftypes.Value{"names": taskAgentLibraryStringList("missing.pfx")})
	require.False(t, failed, detail)
	assert.Empty(t, model.SecureFiles, "a name that matches nothing is an empty list, not an error")
}

func TestSecureFilesDataSource_Read_passesTheActionFilter(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t, listSecureFiles: func(args *taskagentlibrary.ListSecureFilesArgs) (*[]taskagent.SecureFile, error) {
		assert.Equal(t, taskagent.SecureFileActionFilterValues.Manage, *args.ActionFilter)
		return &[]taskagent.SecureFile{}, nil
	}}
	_, failed, detail := secureFilesListRead(t, fake, map[string]tftypes.Value{"action_filter": taskAgentLibraryString("manage")})
	require.False(t, failed, detail)
}

func TestSecureFilesDataSource_Read_apiErrorIsReported(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t, listSecureFiles: func(*taskagentlibrary.ListSecureFilesArgs) (*[]taskagent.SecureFile, error) {
		return nil, errors.New("boom")
	}}
	_, failed, detail := secureFilesListRead(t, fake, map[string]tftypes.Value{})
	require.True(t, failed)
	assert.Contains(t, detail, "boom")
}

func TestSecureFilesDataSource_Schema_validators(t *testing.T) {
	ds := NewSecureFilesDataSource()
	validate := func(set map[string]tftypes.Value, attr string) bool {
		return taskAgentLibraryValidateAttribute(t, ds, secureFilesListConfig(t, set), attr).HasError()
	}
	assert.True(t, validate(map[string]tftypes.Value{"project_id": taskAgentLibraryString("not-a-uuid")}, "project_id"))
	assert.False(t, validate(map[string]tftypes.Value{}, "project_id"))
	assert.True(t, validate(map[string]tftypes.Value{"action_filter": taskAgentLibraryString("all")}, "action_filter"))
	assert.False(t, validate(map[string]tftypes.Value{"action_filter": taskAgentLibraryString("use")}, "action_filter"))
	assert.True(t, validate(map[string]tftypes.Value{"names": taskAgentLibraryStringList()}, "names"))
	assert.True(t, validate(map[string]tftypes.Value{"names": taskAgentLibraryStringList(" ")}, "names"))
	assert.True(t, validate(map[string]tftypes.Value{"ids": taskAgentLibraryStringList("nope")}, "ids"))
	assert.False(t, validate(map[string]tftypes.Value{"ids": taskAgentLibraryStringList(uuid.NewString())}, "ids"))
}
