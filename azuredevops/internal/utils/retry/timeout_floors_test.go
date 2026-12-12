package retry

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// timeoutFloors are the bounds the waits had before they moved to this package. Moving a wait
// here must never shorten it, so each named bound has a floor, and this test fails when one is
// lowered. Keys are "<service package>.<name>"; a bound may be raised, never dropped below the floor.
var timeoutFloors = map[string]time.Duration{
	"accounts.organizationPropertiesWaitTimeout":                         90 * time.Second,
	"advancedsecurity.advsecSettleTimeout":                               90 * time.Second,
	"build.pipelinePermissionsSettleTimeout":                             90 * time.Second,
	"build.buildFolderSettleTimeout":                                     2 * time.Minute,
	"build.pipelineAuthorizationPollTimeout":                             2 * time.Minute,
	"collection.collectionDefaultSettleTimeout":                          90 * time.Second,
	"feed.feedPackageStatePollTimeout":                                   90 * time.Second,
	"feed.feedRestoreTimeout":                                            2 * time.Minute,
	"feed.feedCargoYankPollTimeout":                                      90 * time.Second,
	"feed.feedPromotionPollTimeout":                                      2 * time.Minute,
	"feed.feedPermissionPollTimeout":                                     2 * time.Minute,
	"git.gitBranchPollTimeout":                                           2 * time.Minute,
	"git.gitPullRequestSettleTimeout":                                    2 * time.Minute,
	"git.gitPullRequestMergeTimeout":                                     2 * time.Minute,
	"git.gitRepositoryFileSettleTimeout":                                 2 * time.Minute,
	"graph.membershipSyncTimeout":                                        60 * time.Minute,
	"identity.identityScopePollTimeout":                                  90 * time.Second,
	"memberentitlementmanagement.groupEntitlementPollTimeout":            90 * time.Second,
	"memberentitlementmanagement.servicePrincipalEntitlementPollTimeout": 90 * time.Second,
	"memberentitlementmanagement.userEntitlementPollTimeout":             90 * time.Second,
	"security.securityACLPollTimeout":                                    3 * time.Minute,
	"serviceendpoint.serviceEndpointShareDefaultTimeout":                 2 * time.Minute,
	"taskagent.poolAgentSettleTimeout":                                   2 * time.Minute,
	"taskagent.agentPoolSettleTimeout":                                   2 * time.Minute,
	"taskagent.agentPoolSyncTimeout":                                     5 * time.Minute,
	"taskagent.deploymentGroupSettleTimeout":                             2 * time.Minute,
	"taskagent.deploymentTargetSettleTimeout":                            2 * time.Minute,
	"taskagent.elasticPoolSettleTimeout":                                 2 * time.Minute,
	"taskagent.environmentVMSettleTimeout":                               2 * time.Minute,
	"taskagent.orgExtrasSettleTimeout":                                   2 * time.Minute,
	"taskagent.agentCloudDeleteTimeout":                                  2 * time.Minute,
	"taskagent.agentCloudSettleTimeout":                                  2 * time.Minute,
	"taskagent.queueAuthorizationTimeout":                                2 * time.Minute,
	"taskagent.secureFileAuthorizationTimeout":                           2 * time.Minute,
	"taskagent.secureFileSettleTimeout":                                  2 * time.Minute,
	"taskagent.variableGroupCreateTimeout":                               10 * time.Minute,
	"taskagent.variableGroupDeleteTimeout":                               90 * time.Second,
	"taskagent.variableGroupProjectSharePollTimeout":                     5 * time.Minute,
	"testplan.testSuiteEntryOrderPollTimeout":                            90 * time.Second,
	"wiki.wikiPollTimeout":                                               90 * time.Second,
	"wiki.attachmentPushDeadline":                                        2 * time.Minute,
	"work.boardColumnsPollTimeout":                                       90 * time.Second,
	"work.boardRowsPollTimeout":                                          90 * time.Second,
	"work.deliveryPlanPollTimeout":                                       90 * time.Second,
	"work.taskboardColumnsPollTimeout":                                   90 * time.Second,
	"work.teamIterationCapacityPollTimeout":                              90 * time.Second,
	"work.teamMemberCapacityPollTimeout":                                 90 * time.Second,
	"workitemtracking.workItemQueryDefaultSettleTimeout":                 90 * time.Second,
	"workitemtracking.witMiscPollTimeout":                                90 * time.Second,
	"workitemtrackingprocess.controlWriteTimeout":                        2 * time.Minute,
	"workitemtrackingprocess.fieldSettleTimeout":                         2 * time.Minute,
	"workitemtrackingprocess.groupPollTimeout":                           10 * time.Minute,
	"workitemtrackingprocess.inheritedControlSettleTimeout":              2 * time.Minute,
	"workitemtrackingprocess.inheritedPageSettleTimeout":                 2 * time.Minute,
	"workitemtrackingprocess.pageSettleTimeout":                          2 * time.Minute,
	"workitemtrackingprocess.listSettleTimeout":                          10 * time.Minute,
	"workitemtrackingprocess.processSettleTimeout":                       2 * time.Minute,
}

func TestConvertedWaitsKeepTheirOldBounds(t *testing.T) {
	declared := declaredDurations(t, "../../service")

	for key, floor := range timeoutFloors {
		got, ok := declared[key]
		require.True(t, ok, "%s is not declared as a constant duration any more: a bound that moved must keep its name, or be dropped from this table with a reason", key)
		require.GreaterOrEqual(t, got, floor, "%s is shorter than it was before the wait moved to the retry package", key)
	}
}

// declaredDurations reads every package-level const and var of the service packages whose value is
// a duration written as <n> * time.<Unit> or time.<Unit>, keyed "<package dir>.<name>".
func declaredDurations(t *testing.T, root string) map[string]time.Duration {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "*", "*.go"))
	require.NoError(t, err)
	out := map[string]time.Duration{}
	for _, file := range files {
		if filepath.Ext(file) != ".go" || len(file) > 8 && file[len(file)-8:] == "_test.go" {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		require.NoError(t, err)
		dir := filepath.Base(filepath.Dir(file))
		for _, decl := range parsed.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || (gen.Tok != token.CONST && gen.Tok != token.VAR) {
				continue
			}
			for _, spec := range gen.Specs {
				value := spec.(*ast.ValueSpec)
				for i, name := range value.Names {
					if i < len(value.Values) {
						if d, ok := durationOf(value.Values[i]); ok {
							out[dir+"."+name.Name] = d
						}
					}
				}
			}
		}
	}
	return out
}

func durationOf(expr ast.Expr) (time.Duration, bool) {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		return unit(e)
	case *ast.BinaryExpr:
		lit, ok := e.X.(*ast.BasicLit)
		sel, ok2 := e.Y.(*ast.SelectorExpr)
		if !ok || !ok2 || e.Op != token.MUL {
			return 0, false
		}
		n, err := strconv.Atoi(lit.Value)
		u, ok3 := unit(sel)
		return time.Duration(n) * u, err == nil && ok3
	}
	return 0, false
}

func unit(sel *ast.SelectorExpr) (time.Duration, bool) {
	if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "time" {
		return 0, false
	}
	switch sel.Sel.Name {
	case "Second":
		return time.Second, true
	case "Minute":
		return time.Minute, true
	case "Hour":
		return time.Hour, true
	}
	return 0, false
}
