package core

// project_helpers.go — shared helpers for the core package.
//
// The project operation, team member and team administrator helpers the project,
// project features and team resources and data sources share.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	linq "github.com/ahmetb/go-linq"
	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/operations"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// ── Project operation helpers ─────────────────────────────────────────────────

// projectBusyTimeoutDuration is used for retrying operations on projects that
// may be busy (e.g. other apply operations in progress).
var projectBusyTimeoutDuration time.Duration = 6 * time.Minute

// projectOperationPollDelay and projectOperationPollInterval pace the polling of a
// long-running project operation (variables so unit tests can shorten them). A
// project operation is never done within seconds of being queued, so the first read
// waits; the interval is zero, the retry package's default backoff.
var (
	projectOperationPollDelay    = 5 * time.Second
	projectOperationPollInterval time.Duration
)

var (
	// projectOperationPending are the statuses of an operation still running.
	projectOperationPending = []string{
		string(operations.OperationStatusValues.InProgress),
		string(operations.OperationStatusValues.Queued),
		string(operations.OperationStatusValues.NotSet),
	}
	// projectOperationDone are the statuses that end it.
	projectOperationDone = []string{
		string(operations.OperationStatusValues.Failed),
		string(operations.OperationStatusValues.Succeeded),
		string(operations.OperationStatusValues.Cancelled),
	}
)

// projectBusyRetryable: any refusal of a project write may be the project being busy
// with another operation, so every error is tried again until the busy timeout.
func projectBusyRetryable(error) bool { return true }

// projectWaitTimeLeft is the Timeout a poll under ctx gets: what is left of the deadline the
// operation was given (see projectOperationContext), so the poll adds no bound of its own and
// the operation's deadline governs. bound is the operation's configured timeout, used when ctx
// carries no deadline.
func projectWaitTimeLeft(ctx context.Context, bound time.Duration) time.Duration {
	if deadline, ok := ctx.Deadline(); ok {
		return max(time.Until(deadline), time.Millisecond)
	}
	return bound
}

// waitForProjectOperation polls a queued project operation until it reaches a terminal
// status or the operation's deadline passes; bound is the operation's configured timeout,
// named in the error. A failed or cancelled operation is an error carrying the
// service's detailed message.
func waitForProjectOperation(ctx context.Context, clients *client.AggregatedClient, operationRef *operations.OperationReference, bound time.Duration) error {
	var op *operations.Operation
	err := retry.UntilState(ctx, retry.Options{
		What:        "the project operation to finish",
		Timeout:     projectWaitTimeLeft(ctx, bound),
		Delay:       projectOperationPollDelay,
		Interval:    projectOperationPollInterval,
		MaxInterval: retry.DefaultMaxInterval,
	}, retry.StateSet{Target: projectOperationDone, Pending: projectOperationPending}, func(ctx context.Context) (string, error) {
		ret, err := clients.OperationsClient.GetOperation(ctx, operations.GetOperationArgs{
			OperationId: operationRef.Id,
			PluginId:    operationRef.PluginId,
		})
		if err != nil {
			return "", err
		}
		if ret == nil || ret.Status == nil {
			return "", fmt.Errorf("the project operation returned no status")
		}
		op = ret
		if *ret.Status != operations.OperationStatusValues.Succeeded {
			log.Printf("[DEBUG] Waiting for project operation success. Operation result %v", ret.DetailedMessage)
		}
		return string(*ret.Status), nil
	})
	if err != nil {
		return retry.Wrapf(retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("timeout after %s waiting for the project operation to finish (last status %q)", bound, t.LastState)
		}), "waiting for the project operation")
	}
	if *op.Status != operations.OperationStatusValues.Succeeded {
		message := ""
		if op.DetailedMessage != nil {
			message = *op.DetailedMessage
		}
		return fmt.Errorf("the project operation ended %s: %s", *op.Status, message)
	}
	return nil
}

// getProject polls the ADO API until a project with the given ID or name
// becomes available, retrying until the operation's deadline (bound is its configured timeout).
func getProject(ctx context.Context, clients *client.AggregatedClient, projectID string, projectName string, bound time.Duration) (*adocore.TeamProject, error) {
	identifier := projectID
	if identifier == "" {
		identifier = projectName
	}

	project, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("project %s to be served", identifier),
		Timeout:   projectWaitTimeLeft(ctx, bound),
		Delay:     projectOperationPollDelay,
		Interval:  projectOperationPollInterval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*adocore.TeamProject, bool, error) {
		project, err := clients.CoreClient.GetProject(ctx, adocore.GetProjectArgs{
			ProjectId:           &identifier,
			IncludeCapabilities: converter.Bool(true),
			IncludeHistory:      converter.Bool(false),
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				log.Printf("[INFO] Project not found. ID/Name: %s . Error: %+v", identifier, err)
			}
			return nil, false, err
		}
		return project, true, nil
	})
	if err != nil {
		// The wait ran out on 404s: hand back the service's own not-found error, which callers
		// recognise with utils.ResponseWasNotFound, not the timeout that wraps it.
		var timedOut *retry.TimeoutError
		if errors.As(err, &timedOut) && utils.ResponseWasNotFound(timedOut.LastError) {
			return nil, timedOut.LastError
		}
		if utils.ResponseWasNotFound(err) {
			return nil, err
		}
		return nil, fmt.Errorf("Project not found. (ID: %s or name: %s), Error: %+v", projectID, projectName, err)
	}
	return project, nil
}

// updateProject sends an UpdateProject request and waits for the operation to
// complete, retrying on transient busy errors.
func updateProject(ctx context.Context, clients *client.AggregatedClient, project *adocore.TeamProject, timeout time.Duration) error {
	var operationRef *operations.OperationReference

	err := retry.Retry(ctx, retry.Options{What: "the project to accept the update", Timeout: projectBusyTimeoutDuration, Retryable: projectBusyRetryable}, func(ctx context.Context) error {
		var updateErr error
		operationRef, updateErr = clients.CoreClient.UpdateProject(
			ctx,
			adocore.UpdateProjectArgs{
				ProjectUpdate: project,
				ProjectId:     project.Id,
			},
		)
		return updateErr
	})
	if err != nil {
		return err
	}

	if err := waitForProjectOperation(ctx, clients, operationRef, timeout); err != nil {
		return retry.Wrapf(err, "waiting for project ready")
	}
	return nil
}

// deleteProject queues an ADO project deletion and waits for the operation to
// complete, retrying on transient busy errors.
func deleteProject(ctx context.Context, clients *client.AggregatedClient, id string, timeout time.Duration) error {
	projectUUID, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("Invalid project UUID: %s", id)
	}

	var operationRef *operations.OperationReference

	err = retry.Retry(ctx, retry.Options{What: "the project to accept the delete", Timeout: projectBusyTimeoutDuration, Retryable: projectBusyRetryable}, func(ctx context.Context) error {
		var deleteErr error
		operationRef, deleteErr = clients.CoreClient.QueueDeleteProject(ctx, adocore.QueueDeleteProjectArgs{
			ProjectId: &projectUUID,
		})
		return deleteErr
	})
	if err != nil {
		return err
	}

	if err := waitForProjectOperation(ctx, clients, operationRef, timeout); err != nil {
		return retry.Wrapf(err, "waiting for project delete")
	}
	return nil
}

// ── Projects list helpers ─────────────────────────────────────────────────────

// getProjectsForStateAndName returns all ADO projects matching the given state
// and optionally filtered by name. It handles continuation-token pagination.
func getProjectsForStateAndName(ctx context.Context, clients *client.AggregatedClient, projectState string, projectName string) ([]adocore.TeamProjectReference, error) {
	var projects []adocore.TeamProjectReference
	var currentToken string

	for hasMore := true; hasMore; {
		newProjects, latestToken, err := getProjectsWithContinuationToken(ctx, clients, projectState, currentToken)
		currentToken = latestToken
		if err != nil {
			return nil, err
		}

		if projectName != "" {
			for _, project := range newProjects {
				if strings.EqualFold(*project.Name, projectName) {
					return []adocore.TeamProjectReference{project}, nil
				}
			}
		} else {
			projects = append(projects, newProjects...)
		}
		hasMore = currentToken != ""
	}

	return projects, nil
}

// getProjectsWithContinuationToken fetches a page of projects using the given
// continuation token, returning the next token for pagination.
func getProjectsWithContinuationToken(ctx context.Context, clients *client.AggregatedClient, projectState string, continuationToken string) ([]adocore.TeamProjectReference, string, error) {
	args := adocore.GetProjectsArgs{
		StateFilter:            converter.ToPtr(adocore.ProjectState(projectState)),
		GetDefaultTeamImageUrl: converter.Bool(true),
	}
	if continuationToken != "" {
		token, err := strconv.Atoi(continuationToken)
		if err != nil {
			return nil, "", err
		}
		args.ContinuationToken = &token
	}

	response, err := clients.CoreClient.GetProjects(ctx, args)
	if err != nil {
		return nil, "", err
	}

	return response.Value, response.ContinuationToken, nil
}

// ── Project feature helpers ───────────────────────────────────────────────────

// ProjectFeatureType is the short name for an ADO project feature.
type ProjectFeatureType string

type projectFeatureTypeValuesType struct {
	Boards       ProjectFeatureType
	Repositories ProjectFeatureType
	Pipelines    ProjectFeatureType
	TestPlans    ProjectFeatureType
	Artifacts    ProjectFeatureType
}

// ProjectFeatureTypeValues lists the valid ADO project feature short names.
var ProjectFeatureTypeValues = projectFeatureTypeValuesType{
	Boards:       "boards",
	Repositories: "repositories",
	Pipelines:    "pipelines",
	TestPlans:    "testplans",
	Artifacts:    "artifacts",
}

// projectFeatureNameMap maps ADO feature API IDs to their short names.
var projectFeatureNameMap = map[string]ProjectFeatureType{
	"ms.vss-work.agile":           ProjectFeatureTypeValues.Boards,
	"ms.vss-code.version-control": ProjectFeatureTypeValues.Repositories,
	"ms.vss-build.pipelines":      ProjectFeatureTypeValues.Pipelines,
	"ms.vss-test-web.test":        ProjectFeatureTypeValues.TestPlans,
	"ms.azure-artifacts.feature":  ProjectFeatureTypeValues.Artifacts,
}

// projectFeatureNameMapReverse maps short names to their ADO feature API IDs.
var projectFeatureNameMapReverse = map[ProjectFeatureType]string{
	ProjectFeatureTypeValues.Boards:       "ms.vss-work.agile",
	ProjectFeatureTypeValues.Repositories: "ms.vss-code.version-control",
	ProjectFeatureTypeValues.Pipelines:    "ms.vss-build.pipelines",
	ProjectFeatureTypeValues.TestPlans:    "ms.vss-test-web.test",
	ProjectFeatureTypeValues.Artifacts:    "ms.azure-artifacts.feature",
}

// getProjectFeatureStates fetches the current enable/disable state for all
// known ADO project features on the given project. The returned error wraps the
// SDK error, so projectFeaturesWasNotFound can still recognise a missing project.
func getProjectFeatureStates(ctx context.Context, fc featuremanagement.Client, projectID string) (*map[ProjectFeatureType]featuremanagement.ContributedFeatureEnabledValue, error) {
	featureIDs := make([]string, 0, len(projectFeatureNameMap))
	for id := range projectFeatureNameMap {
		featureIDs = append(featureIDs, id)
	}
	sort.Strings(featureIDs)

	states, err := fc.QueryFeatureStates(ctx, featuremanagement.QueryFeatureStatesArgs{
		Query: &featuremanagement.ContributedFeatureStateQuery{
			FeatureIds: &featureIDs,
			ScopeValues: &map[string]string{
				"project": projectID,
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("Get project features error, project: %s, error: %w", projectID, err)
	}
	if states == nil || states.FeatureStates == nil {
		return nil, fmt.Errorf("Get project features error, project: %s: the service returned no feature states", projectID)
	}

	featureStates := make(map[ProjectFeatureType]featuremanagement.ContributedFeatureEnabledValue)
	for k, v := range projectFeatureNameMap {
		if state, ok := (*states.FeatureStates)[k]; ok && state.State != nil {
			featureStates[v] = *state.State
		}
	}
	return &featureStates, nil
}

// projectFeaturesWasNotFound reports whether err (possibly wrapped) says the
// project the feature states were requested for does not exist.
func projectFeaturesWasNotFound(err error) bool {
	var wrapped azuredevops.WrappedError
	if errors.As(err, &wrapped) {
		return utils.ResponseWasNotFound(wrapped)
	}
	return false
}

// ── Process template helpers ──────────────────────────────────────────────────

// projectProcessTemplateLookupTimeout bounds the wait for a process template to
// appear in the process list: a custom process created a moment earlier is not
// always listed yet.
var projectProcessTemplateLookupTimeout = 2 * time.Minute

// lookupProcessTemplateID returns the UUID string of the process template with
// the given name (case-insensitive). A name that is not listed is retried until
// projectProcessTemplateLookupTimeout, because the service lists a newly created
// process after a delay; a failure of the list call is returned at once.
func lookupProcessTemplateID(ctx context.Context, clients *client.AggregatedClient, templateName string) (string, error) {
	var id string
	err := retry.Until(ctx, retry.Options{
		What:    fmt.Sprintf("process template %q to be listed", templateName),
		Timeout: projectProcessTemplateLookupTimeout,
	}, func(ctx context.Context) (bool, error) {
		processes, err := clients.CoreClient.GetProcesses(ctx, adocore.GetProcessesArgs{})
		if err != nil {
			return false, err
		}
		if processes != nil {
			for _, p := range *processes {
				if p.Name != nil && p.Id != nil && strings.EqualFold(*p.Name, templateName) {
					id = p.Id.String()
					return true, nil
				}
			}
		}
		return false, nil
	})
	err = retry.Describe(err, func(*retry.TimeoutError) string { return "No process template found" })
	if err != nil {
		return "", err
	}
	return id, nil
}

// lookupProcessTemplateName returns the name of the process template with the
// given UUID string.
func lookupProcessTemplateName(ctx context.Context, clients *client.AggregatedClient, templateID string) (string, error) {
	id, err := uuid.Parse(templateID)
	if err != nil {
		return "", fmt.Errorf("Error parsing Work Item Template ID, got %s: %v", templateID, err)
	}

	process, err := clients.CoreClient.GetProcessById(ctx, adocore.GetProcessByIdArgs{
		ProcessId: &id,
	})
	if err != nil {
		return "", fmt.Errorf("Error looking up template by ID: %v", err)
	}

	return *process.Name, nil
}

// ── Team member / administrator helpers ──────────────────────────────────────

// getTeamMembers returns the SubjectDescriptors of all members of the given
// team: distinct, in sorted order.
func getTeamMembers(ctx context.Context, clients *client.AggregatedClient, team *adocore.WebApiTeam) ([]string, error) {
	members, err := clients.IdentityClient.ReadMembers(ctx, identity.ReadMembersArgs{
		ContainerId: converter.String(team.Id.String()),
	})
	if err != nil {
		return nil, err
	}

	return getSubjectDescriptors(ctx, clients, members)
}

// setTeamMembers reconciles the team's member list to match subjectDescriptors
// by adding and removing members as needed.
func setTeamMembers(ctx context.Context, clients *client.AggregatedClient, team *adocore.WebApiTeam, subjectDescriptors *[]string) error {
	currentMembers, err := getTeamMembers(ctx, clients, team)
	if err != nil {
		return err
	}
	if (subjectDescriptors == nil || len(*subjectDescriptors) == 0) && len(currentMembers) == 0 {
		return nil
	}
	if subjectDescriptors == nil {
		subjectDescriptors = &[]string{}
	}

	if err := removeTeamMembers(ctx, clients, team, linq.From(currentMembers).Except(linq.From(*subjectDescriptors))); err != nil {
		return err
	}

	if err := addTeamMembers(ctx, clients, team, linq.From(*subjectDescriptors).Except(linq.From(currentMembers)), false); err != nil {
		return err
	}

	return nil
}

// removeTeamMembers removes the identities matching the given LINQ query from
// the team's membership.
func removeTeamMembers(ctx context.Context, clients *client.AggregatedClient, team *adocore.WebApiTeam, query linq.Query) error {
	idList, err := getIdentitiesFromSubjects(ctx, clients, query)
	if err != nil {
		return err
	}

	for _, id := range *idList {
		log.Printf("[TRACE] Removing member %s from team %s", id.Id.String(), *team.Name)

		_, err := clients.IdentityClient.RemoveMember(ctx, identity.RemoveMemberArgs{
			ContainerId: converter.String(team.Id.String()),
			MemberId:    converter.String(id.Id.String()),
		})
		if err != nil {
			return fmt.Errorf("Error removing member %s from team %s: %+v", id.Id.String(), *team.Name, err)
		}
	}
	return nil
}

// addTeamMembers adds the identities matching the given LINQ query to the
// team's membership.
func addTeamMembers(ctx context.Context, clients *client.AggregatedClient, team *adocore.WebApiTeam, query linq.Query, isAddMode bool) error {
	idList, err := getIdentitiesFromSubjects(ctx, clients, query)
	if err != nil {
		return err
	}
	if idList == nil || len(*idList) != query.Count() {
		return fmt.Errorf("Failed to load identity data for subjects")
	}

	for _, id := range *idList {
		log.Printf("[TRACE] Adding member %s to team %s", id.Id.String(), *team.Name)

		ok, err := clients.IdentityClient.AddMember(ctx, identity.AddMemberArgs{
			ContainerId: converter.String(team.Id.String()),
			MemberId:    converter.String(id.Id.String()),
		})
		if err != nil {
			return fmt.Errorf("Error adding member %s to team %s: %+v", *id.SubjectDescriptor, *team.Name, err)
		}
		if ok != nil && !*ok {
			if !isAddMode {
				return fmt.Errorf("Failed adding member %s to team %s", *id.SubjectDescriptor, *team.Name)
			}
			log.Printf("[TRACE] Member %s is already a member of team %s", *id.SubjectDescriptor, *team.Name)
		}
	}

	return nil
}

// getIdentitiesFromSubjects resolves a LINQ query of SubjectDescriptor strings
// to the corresponding Identity objects.
func getIdentitiesFromSubjects(ctx context.Context, clients *client.AggregatedClient, query linq.Query) (*[]identity.Identity, error) {
	if !query.Any() {
		return &[]identity.Identity{}, nil
	}

	descriptors := query.
		Aggregate(func(r interface{}, i interface{}) interface{} {
			if r.(string) == "" {
				return i
			}
			return r.(string) + "," + i.(string)
		}).(string)

	idlist, err := clients.IdentityClient.ReadIdentities(ctx, identity.ReadIdentitiesArgs{
		SubjectDescriptors: converter.String(descriptors),
	})
	if err != nil {
		return nil, err
	}

	return idlist, err
}

// getIdentitySecurityNamespace returns the SecurityNamespace for the given team
// in its project.
func getIdentitySecurityNamespace(ctx context.Context, clients *client.AggregatedClient, team *adocore.WebApiTeam) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		ctx,
		clients,
		securityhelper.SecurityNamespaceIDValues.Identity,
		func(_ *client.AggregatedClient) (string, error) {
			return team.ProjectId.String() + "\\" + team.Id.String(), nil
		},
	)
}

// getTeamAdministrators returns the current list of team administrators as a
// list of SubjectDescriptors: distinct, in sorted order.
func getTeamAdministrators(ctx context.Context, clients *client.AggregatedClient, team *adocore.WebApiTeam) ([]string, error) {
	sn, err := getIdentitySecurityNamespace(ctx, clients, team)
	if err != nil {
		return nil, err
	}

	actionDefinitions, err := sn.GetActionDefinitions()
	if err != nil {
		return nil, err
	}

	acl, err := sn.GetAccessControlList(nil)
	if err != nil {
		return nil, err
	}

	adminDescriptorList := []string{}
	if acl != nil && acl.AcesDictionary != nil {
		bit := *(*actionDefinitions)["Read"].Bit | *(*actionDefinitions)["Write"].Bit | *(*actionDefinitions)["Delete"].Bit | *(*actionDefinitions)["ManageMembership"].Bit | *(*actionDefinitions)["CreateScope"].Bit
		for _, ace := range *acl.AcesDictionary {
			if *ace.Allow&bit == bit {
				adminDescriptorList = append(adminDescriptorList, *ace.Descriptor)
			}
		}
	}
	return getSubjectDescriptors(ctx, clients, &adminDescriptorList)
}

// updateTeamAdministrators reconciles the team's administrator list to match
// subjectDescriptors by granting/revoking the admin permission set.
func updateTeamAdministrators(ctx context.Context, clients *client.AggregatedClient, team *adocore.WebApiTeam, subjectDescriptors *[]string) error {
	currentAdministrators, err := getTeamAdministrators(ctx, clients, team)
	if err != nil {
		return err
	}
	if (subjectDescriptors == nil || len(*subjectDescriptors) == 0) && len(currentAdministrators) == 0 {
		return nil
	}

	log.Print("[DEBUG] updateTeamAdministrators::removing deleted administrators from team")
	err = setTeamAdministratorsPermissions(
		ctx,
		clients,
		team,
		linq.From(currentAdministrators).Except(linq.From(*subjectDescriptors)),
		securityhelper.PermissionTypeValues.NotSet,
	)
	if err != nil {
		return err
	}

	log.Print("[DEBUG] updateTeamAdministrators::adding missing administrators to team")
	err = setTeamAdministratorsPermissions(
		ctx,
		clients,
		team,
		linq.From(*subjectDescriptors).Except(linq.From(currentAdministrators)),
		securityhelper.PermissionTypeValues.Allow,
	)
	if err != nil {
		return err
	}

	return nil
}

// setTeamAdministratorsPermissions grants or revokes admin permissions for the
// given set of SubjectDescriptors.
func setTeamAdministratorsPermissions(ctx context.Context, clients *client.AggregatedClient, team *adocore.WebApiTeam, subjectDescriptors linq.Query, permission securityhelper.PermissionType) error {
	if !subjectDescriptors.Any() {
		log.Print("[DEBUG] setTeamAdministratorsPermissions::list of subject descriptors is empty")
		return nil
	}

	sn, err := getIdentitySecurityNamespace(ctx, clients, team)
	if err != nil {
		return err
	}

	principalPermissionCreator := func(query linq.Query, permission securityhelper.PermissionType) *[]securityhelper.SetPrincipalPermission {
		var subjectList []securityhelper.SetPrincipalPermission

		query.Select(func(item interface{}) interface{} {
			return securityhelper.SetPrincipalPermission{
				Replace: true,
				PrincipalPermission: securityhelper.PrincipalPermission{
					SubjectDescriptor: item.(string),
					Permissions: map[securityhelper.ActionName]securityhelper.PermissionType{
						"Read":             permission,
						"Write":            permission,
						"Delete":           permission,
						"ManageMembership": permission,
						"CreateScope":      permission,
					},
				},
			}
		}).ToSlice(&subjectList)
		return &subjectList
	}

	principalPermissions := principalPermissionCreator(subjectDescriptors, permission)
	err = sn.SetPrincipalPermissions(principalPermissions)
	if err != nil {
		return err
	}

	return nil
}

// getSubjectDescriptors resolves a list of member identity strings (descriptors)
// to the distinct SubjectDescriptor strings, sorted, batching in groups of 20.
func getSubjectDescriptors(ctx context.Context, clients *client.AggregatedClient, members *[]string) ([]string, error) {
	seen := map[string]struct{}{}

	if members == nil || len(*members) == 0 {
		return []string{}, nil
	}

	start := 0
	step := 20 // 20 descriptors per request
	var subMembers []string
	for start*step <= len(*members) {
		if (start+1)*step < len(*members) {
			subMembers = (*members)[start*step : (start+1)*step]
		} else {
			subMembers = (*members)[start*step:]
		}
		start++
		if len(subMembers) > 0 {
			descriptors := linq.From(subMembers).
				Aggregate(func(r interface{}, i interface{}) interface{} {
					if r.(string) == "" {
						return i
					}
					return r.(string) + "," + i.(string)
				}).(string)

			memberIdentities, err := clients.IdentityClient.ReadIdentities(ctx, identity.ReadIdentitiesArgs{
				Descriptors: &descriptors,
			})
			if err != nil {
				return nil, err
			}

			if memberIdentities != nil && len(*memberIdentities) > 0 {
				for _, memberIdentity := range *memberIdentities {
					seen[*memberIdentity.SubjectDescriptor] = struct{}{}
				}
			}
		}
	}

	result := make([]string, 0, len(seen))
	for d := range seen {
		result = append(result, d)
	}
	sort.Strings(result)
	return result, nil
}
