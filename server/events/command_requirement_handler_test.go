// Copyright 2025 The Atlantis Authors
// SPDX-License-Identifier: Apache-2.0

package events_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	. "github.com/petergtz/pegomock/v4"
	"github.com/runatlantis/atlantis/server/core/boltdb"
	"github.com/runatlantis/atlantis/server/core/config/raw"
	"github.com/runatlantis/atlantis/server/core/config/valid"
	"github.com/runatlantis/atlantis/server/core/db"
	"github.com/runatlantis/atlantis/server/core/redis"
	"github.com/runatlantis/atlantis/server/events"
	"github.com/runatlantis/atlantis/server/events/models"
	"github.com/runatlantis/atlantis/server/logging"

	"github.com/runatlantis/atlantis/server/events/command"
	"github.com/runatlantis/atlantis/server/events/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAggregateApplyRequirements_ValidatePlanProject(t *testing.T) {
	repoDir := "repoDir"
	fullRequirements := []string{
		raw.ApprovedRequirement,
		valid.PoliciesPassedCommandReq,
		raw.MergeableRequirement,
		raw.UnDivergedRequirement,
	}
	tests := []struct {
		name        string
		ctx         command.ProjectContext
		setup       func(workingDir *mocks.MockWorkingDir)
		wantFailure string
		wantErr     assert.ErrorAssertionFunc
	}{
		{
			name:    "pass no requirements",
			ctx:     command.ProjectContext{},
			wantErr: assert.NoError,
		},
		{
			name: "pass full requirements",
			ctx: command.ProjectContext{
				PlanRequirements: fullRequirements,
				PullReqStatus: models.PullReqStatus{
					ApprovalStatus:  models.ApprovalStatus{IsApproved: true},
					MergeableStatus: models.MergeableStatus{IsMergeable: true},
				},
				ProjectPlanStatus: models.PassedPolicyCheckStatus,
			},
			setup: func(workingDir *mocks.MockWorkingDir) {
				When(workingDir.HasDivergedFromPullHead(Any[logging.SimpleLogging](), Any[string](), Any[string](), Any[[]string](), Any[models.PullRequest]())).ThenReturn(false)
			},
			wantErr: assert.NoError,
		},
		{
			name: "fail by no approved",
			ctx: command.ProjectContext{
				PlanRequirements: []string{raw.ApprovedRequirement},
				PullReqStatus: models.PullReqStatus{
					ApprovalStatus: models.ApprovalStatus{IsApproved: false},
				},
			},
			wantFailure: "Pull request must be approved according to the project's approval rules before running plan.",
			wantErr:     assert.NoError,
		},
		{
			name: "fail by no mergeable",
			ctx: command.ProjectContext{
				PlanRequirements: []string{raw.MergeableRequirement},
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{IsMergeable: false},
				},
			},
			wantFailure: "Pull request must be mergeable before running plan.",
			wantErr:     assert.NoError,
		},
		{
			name: "fail by no mergeable with reason",
			ctx: command.ProjectContext{
				PlanRequirements: []string{raw.MergeableRequirement},
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable: false,
						Reason:      "some reason",
					},
				},
			},
			wantFailure: "Pull request must be mergeable before running plan (some reason).",
			wantErr:     assert.NoError,
		},
		{
			name: "fail by diverged",
			ctx: command.ProjectContext{
				PlanRequirements: []string{raw.UnDivergedRequirement},
			},
			setup: func(workingDir *mocks.MockWorkingDir) {
				When(workingDir.HasDivergedFromPullHead(Any[logging.SimpleLogging](), Any[string](), Any[string](), Any[[]string](), Any[models.PullRequest]())).ThenReturn(true)
			},
			wantFailure: "Default branch must be rebased onto pull request before running plan.",
			wantErr:     assert.NoError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			RegisterMockTestingT(t)
			workingDir := mocks.NewMockWorkingDir()
			a := &events.DefaultCommandRequirementHandler{WorkingDir: workingDir}
			if tt.setup != nil {
				tt.setup(workingDir)
			}
			gotFailure, err := a.ValidatePlanProject(repoDir, tt.ctx)
			if !tt.wantErr(t, err, fmt.Sprintf("ValidatePlanProject(%v, %v)", repoDir, tt.ctx)) {
				return
			}
			assert.Equalf(t, tt.wantFailure, gotFailure, "ValidatePlanProject(%v, %v)", repoDir, tt.ctx)
		})
	}
}

func TestAggregateApplyRequirements_ValidateApplyProject(t *testing.T) {
	repoDir := "repoDir"
	fullRequirements := []string{
		raw.ApprovedRequirement,
		valid.PoliciesPassedCommandReq,
		raw.MergeableRequirement,
		raw.UnDivergedRequirement,
	}
	tests := []struct {
		name        string
		ctx         command.ProjectContext
		setup       func(workingDir *mocks.MockWorkingDir)
		wantFailure string
		wantErr     assert.ErrorAssertionFunc
	}{
		{
			name:    "pass no requirements",
			ctx:     command.ProjectContext{},
			wantErr: assert.NoError,
		},
		{
			name: "API call without PR enforces approved requirement by default",
			ctx: command.ProjectContext{
				Log:               logging.NewNoopLogger(t),
				API:               true,
				Pull:              models.PullRequest{Num: -1},
				ApplyRequirements: []string{raw.ApprovedRequirement},
				PullReqStatus: models.PullReqStatus{
					ApprovalStatus: models.ApprovalStatus{IsApproved: false},
				},
			},
			wantFailure: "Pull request must be approved according to the project's approval rules before running apply.",
			wantErr:     assert.NoError,
		},
		{
			name: "explicit non-PR API opt-in skips approved requirement",
			ctx: command.ProjectContext{
				Log:                logging.NewNoopLogger(t),
				API:                true,
				SkipPRRequirements: true,
				Pull:               models.PullRequest{Num: -1},
				ApplyRequirements:  []string{raw.ApprovedRequirement},
				PullReqStatus: models.PullReqStatus{
					ApprovalStatus: models.ApprovalStatus{IsApproved: false},
				},
			},
			wantErr: assert.NoError,
		},
		{
			name: "API call without PR enforces mergeable requirement by default",
			ctx: command.ProjectContext{
				Log:               logging.NewNoopLogger(t),
				API:               true,
				Pull:              models.PullRequest{Num: -2},
				ApplyRequirements: []string{raw.MergeableRequirement},
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{IsMergeable: false},
				},
			},
			wantFailure: "Pull request must be mergeable before running apply.",
			wantErr:     assert.NoError,
		},
		{
			name: "explicit non-PR API opt-in skips mergeable requirement",
			ctx: command.ProjectContext{
				Log:                logging.NewNoopLogger(t),
				API:                true,
				SkipPRRequirements: true,
				Pull:               models.PullRequest{Num: -2},
				ApplyRequirements:  []string{raw.MergeableRequirement},
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{IsMergeable: false},
				},
			},
			wantErr: assert.NoError,
		},
		{
			name: "API call with PR still enforces approved requirement",
			ctx: command.ProjectContext{
				Log:               logging.NewNoopLogger(t),
				API:               true,
				Pull:              models.PullRequest{Num: 123},
				ApplyRequirements: []string{raw.ApprovedRequirement},
				PullReqStatus: models.PullReqStatus{
					ApprovalStatus: models.ApprovalStatus{IsApproved: false},
				},
			},
			wantFailure: "Pull request must be approved according to the project's approval rules before running apply.",
			wantErr:     assert.NoError,
		},
		{
			name: "API call without PR still enforces undiverged requirement",
			ctx: command.ProjectContext{
				Log:               logging.NewNoopLogger(t),
				API:               true,
				Pull:              models.PullRequest{Num: 0},
				ApplyRequirements: []string{raw.UnDivergedRequirement},
			},
			setup: func(workingDir *mocks.MockWorkingDir) {
				When(workingDir.HasDiverged(
					Any[logging.SimpleLogging](),
					Any[string](),
					Any[string](),
					Any[[]string](),
					Any[models.PullRequest](),
				)).ThenReturn(true)
			},
			wantFailure: "Default branch must be rebased onto pull request before running apply.",
			wantErr:     assert.NoError,
		},
		{
			name: "opted-in API call without PR fails policies_passed when no policy status exists",
			ctx: command.ProjectContext{
				Log:               logging.NewNoopLogger(t),
				API:               true,
				Pull:              models.PullRequest{Num: -1},
				RunPolicyChecks:   true,
				ApplyRequirements: []string{valid.PoliciesPassedCommandReq},
				PolicySets: valid.PolicySets{
					PolicySets: []valid.PolicySet{{
						Name:         "policy1",
						ApproveCount: 1,
					}},
				},
			},
			wantFailure: "All policies must pass for project before running apply.",
			wantErr:     assert.NoError,
		},
		{
			name: "API call without policy execution uses existing policy status semantics",
			ctx: command.ProjectContext{
				Log:               logging.NewNoopLogger(t),
				API:               true,
				Pull:              models.PullRequest{Num: 0},
				ApplyRequirements: []string{valid.PoliciesPassedCommandReq},
				PolicySets: valid.PolicySets{
					PolicySets: []valid.PolicySet{{
						Name:         "policy1",
						ApproveCount: 1,
					}},
				},
			},
			wantFailure: "",
			wantErr:     assert.NoError,
		},
		{
			name: "API call without PR still enforces policies_passed requirement",
			ctx: command.ProjectContext{
				Log:               logging.NewNoopLogger(t),
				API:               true,
				Pull:              models.PullRequest{Num: 0},
				ApplyRequirements: []string{valid.PoliciesPassedCommandReq},
				ProjectPlanStatus: models.ErroredPolicyCheckStatus,
				ProjectPolicyStatus: []models.PolicySetStatus{
					{
						PolicySetName: "policy1",
						Passed:        false,
						Approvals:     []models.PolicySetApproval{},
					},
				},
				PolicySets: valid.PolicySets{
					PolicySets: []valid.PolicySet{
						{
							Name:         "policy1",
							ApproveCount: 1,
						},
					},
				},
			},
			wantFailure: "All policies must pass for project before running apply.",
			wantErr:     assert.NoError,
		},
		{
			name: "pass full requirements",
			ctx: command.ProjectContext{
				ApplyRequirements: fullRequirements,
				PullReqStatus: models.PullReqStatus{
					ApprovalStatus:  models.ApprovalStatus{IsApproved: true},
					MergeableStatus: models.MergeableStatus{IsMergeable: true},
				},
				ProjectPlanStatus: models.PassedPolicyCheckStatus,
			},
			setup: func(workingDir *mocks.MockWorkingDir) {
				When(workingDir.HasDiverged(Any[logging.SimpleLogging](), Any[string](), Any[string](), Any[[]string](), Any[models.PullRequest]())).ThenReturn(false)
			},
			wantErr: assert.NoError,
		},
		{
			name: "fail by no approved",
			ctx: command.ProjectContext{
				ApplyRequirements: []string{raw.ApprovedRequirement},
				PullReqStatus: models.PullReqStatus{
					ApprovalStatus: models.ApprovalStatus{IsApproved: false},
				},
			},
			wantFailure: "Pull request must be approved according to the project's approval rules before running apply.",
			wantErr:     assert.NoError,
		},
		{
			name: "fail by no policy passed",
			ctx: command.ProjectContext{
				ApplyRequirements: []string{valid.PoliciesPassedCommandReq},
				ProjectPlanStatus: models.ErroredPolicyCheckStatus,
				ProjectPolicyStatus: []models.PolicySetStatus{
					{
						PolicySetName: "policy1",
						Passed:        false,
						Approvals:     nil,
					},
				},
				PolicySets: valid.PolicySets{
					PolicySets: []valid.PolicySet{
						{
							Name:         "policy1",
							ApproveCount: 1,
						},
					},
				},
			},
			wantFailure: "All policies must pass for project before running apply.",
			wantErr:     assert.NoError,
		},
		{
			name: "fail by no mergeable",
			ctx: command.ProjectContext{
				ApplyRequirements: []string{raw.MergeableRequirement},
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{IsMergeable: false},
				},
			},
			wantFailure: "Pull request must be mergeable before running apply.",
			wantErr:     assert.NoError,
		},
		{
			name: "fail by diverged",
			ctx: command.ProjectContext{
				ApplyRequirements: []string{raw.UnDivergedRequirement},
			},
			setup: func(workingDir *mocks.MockWorkingDir) {
				When(workingDir.HasDiverged(Any[logging.SimpleLogging](), Any[string](), Any[string](), Any[[]string](), Any[models.PullRequest]())).ThenReturn(true)
			},
			wantFailure: "Default branch must be rebased onto pull request before running apply.",
			wantErr:     assert.NoError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			RegisterMockTestingT(t)
			workingDir := mocks.NewMockWorkingDir()
			a := &events.DefaultCommandRequirementHandler{WorkingDir: workingDir}
			if tt.setup != nil {
				tt.setup(workingDir)
			}
			gotFailure, err := a.ValidateApplyProject(repoDir, tt.ctx)
			if !tt.wantErr(t, err, fmt.Sprintf("ValidateApplyProject(%v, %v)", repoDir, tt.ctx)) {
				return
			}
			assert.Equalf(t, tt.wantFailure, gotFailure, "ValidateApplyProject(%v, %v)", repoDir, tt.ctx)
		})
	}
}

// TestAggregateApplyRequirements_MergeableScopedToProject verifies that the
// mergeable apply requirement is evaluated per project: a failing Atlantis plan
// status for a different project in the same pull request must not block
// applying a project whose own plan succeeded, while the project's own plan,
// external CI, MR-level signals, and lone aggregate plan failures still block.
func TestAggregateApplyRequirements_MergeableScopedToProject(t *testing.T) {
	repoDir := "repoDir"
	const vcsStatusName = "atlantis"
	mergeableReq := []string{raw.MergeableRequirement}
	longProjectName := strings.Repeat("very-long-project-name-", 20)
	truncatedOwnPlanStatus := truncateStatusContextForTest(fmt.Sprintf("%s/plan: %s", vcsStatusName, longProjectName))

	tests := []struct {
		name          string
		vcsStatusName string
		ctx           command.ProjectContext
		wantFailure   string
	}{
		{
			name:          "other project's plan failure does not block this project's apply",
			vcsStatusName: vcsStatusName,
			ctx: command.ProjectContext{
				ProjectName:       "app",
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable:      false,
						Reason:           "Pipeline atlantis/plan: network has status failed",
						BlockingStatuses: []string{"atlantis/plan: network"},
					},
				},
			},
			wantFailure: "",
		},
		{
			name:          "combined plan status with another project's plan failure does not block this project's apply",
			vcsStatusName: vcsStatusName,
			ctx: command.ProjectContext{
				ProjectName:       "app",
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable:      false,
						Reason:           "Pipeline atlantis/plan has status failed",
						BlockingStatuses: []string{"atlantis/plan", "atlantis/plan: network"},
					},
				},
			},
			wantFailure: "",
		},
		{
			name:          "this project's own plan failure still blocks",
			vcsStatusName: vcsStatusName,
			ctx: command.ProjectContext{
				ProjectName:       "app",
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable:      false,
						Reason:           "Pipeline atlantis/plan: app has status failed",
						BlockingStatuses: []string{"atlantis/plan: app"},
					},
				},
			},
			wantFailure: "Pull request must be mergeable before running apply (Pipeline atlantis/plan: app has status failed).",
		},
		{
			name:          "combined plan status alone still blocks a per-project apply",
			vcsStatusName: vcsStatusName,
			ctx: command.ProjectContext{
				ProjectName:       "app",
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable:      false,
						Reason:           "Pipeline atlantis/plan has status failed",
						BlockingStatuses: []string{"atlantis/plan"},
					},
				},
			},
			wantFailure: "Pull request must be mergeable before running apply (Pipeline atlantis/plan has status failed).",
		},
		{
			name:          "external CI failure still blocks",
			vcsStatusName: vcsStatusName,
			ctx: command.ProjectContext{
				ProjectName:       "app",
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable:      false,
						Reason:           "Pipeline ci/build has status failed",
						BlockingStatuses: []string{"ci/build"},
					},
				},
			},
			wantFailure: "Pull request must be mergeable before running apply (Pipeline ci/build has status failed).",
		},
		{
			name:          "other project's plan plus this project's own plan still blocks",
			vcsStatusName: vcsStatusName,
			ctx: command.ProjectContext{
				ProjectName:       "app",
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable:      false,
						Reason:           "Pipeline atlantis/plan: network has status failed",
						BlockingStatuses: []string{"atlantis/plan: network", "atlantis/plan: app"},
					},
				},
			},
			wantFailure: "Pull request must be mergeable before running apply (Pipeline atlantis/plan: network has status failed).",
		},
		{
			name:          "other project's plan plus external CI still blocks",
			vcsStatusName: vcsStatusName,
			ctx: command.ProjectContext{
				ProjectName:       "app",
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable:      false,
						Reason:           "Pipeline atlantis/plan: network has status failed",
						BlockingStatuses: []string{"atlantis/plan: network", "ci/build"},
					},
				},
			},
			wantFailure: "Pull request must be mergeable before running apply (Pipeline atlantis/plan: network has status failed).",
		},
		{
			name:          "not mergeable with no blocking statuses (e.g. approvals) still blocks",
			vcsStatusName: vcsStatusName,
			ctx: command.ProjectContext{
				ProjectName:       "app",
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable: false,
						Reason:      "Still require 2 approvals",
					},
				},
			},
			wantFailure: "Pull request must be mergeable before running apply (Still require 2 approvals).",
		},
		{
			name:          "project without a name ignores another project's plan failure",
			vcsStatusName: vcsStatusName,
			ctx: command.ProjectContext{
				RepoRelDir:        "infra/staging",
				Workspace:         "default",
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable:      false,
						Reason:           "Pipeline atlantis/plan: infra/production/default has status failed",
						BlockingStatuses: []string{"atlantis/plan: infra/production/default"},
					},
				},
			},
			wantFailure: "",
		},
		{
			name:          "project without a name is still blocked by its own plan",
			vcsStatusName: vcsStatusName,
			ctx: command.ProjectContext{
				RepoRelDir:        "infra/staging",
				Workspace:         "default",
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable:      false,
						Reason:           "Pipeline atlantis/plan: infra/staging/default has status failed",
						BlockingStatuses: []string{"atlantis/plan: infra/staging/default"},
					},
				},
			},
			wantFailure: "Pull request must be mergeable before running apply (Pipeline atlantis/plan: infra/staging/default has status failed).",
		},
		{
			name:          "truncated own project plan status still blocks",
			vcsStatusName: vcsStatusName,
			ctx: command.ProjectContext{
				ProjectName:       longProjectName,
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable:      false,
						Reason:           fmt.Sprintf("Pipeline %s has status failed", truncatedOwnPlanStatus),
						BlockingStatuses: []string{truncatedOwnPlanStatus},
					},
				},
			},
			wantFailure: fmt.Sprintf("Pull request must be mergeable before running apply (Pipeline %s has status failed).", truncatedOwnPlanStatus),
		},
		{
			name:          "empty vcs status name disables per-project scoping and stays blocked",
			vcsStatusName: "",
			ctx: command.ProjectContext{
				ProjectName:       "app",
				ApplyRequirements: mergeableReq,
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{
						IsMergeable:      false,
						Reason:           "Pipeline atlantis/plan: network has status failed",
						BlockingStatuses: []string{"atlantis/plan: network"},
					},
				},
			},
			wantFailure: "Pull request must be mergeable before running apply (Pipeline atlantis/plan: network has status failed).",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			RegisterMockTestingT(t)
			workingDir := mocks.NewMockWorkingDir()
			a := &events.DefaultCommandRequirementHandler{
				WorkingDir:    workingDir,
				VCSStatusName: tt.vcsStatusName,
			}
			gotFailure, err := a.ValidateApplyProject(repoDir, tt.ctx)
			require.NoError(t, err)
			assert.Equal(t, tt.wantFailure, gotFailure)
		})
	}
}

func TestAggregateCommandRequirements_MergeableScopingOnlyAppliesToApply(t *testing.T) {
	repoDir := "repoDir"
	const vcsStatusName = "atlantis"
	mergeableReq := []string{raw.MergeableRequirement}
	blockedByOtherProjectPlan := models.PullReqStatus{
		MergeableStatus: models.MergeableStatus{
			IsMergeable:      false,
			Reason:           "Pipeline atlantis/plan: network has status failed",
			BlockingStatuses: []string{"atlantis/plan: network"},
		},
	}

	tests := []struct {
		name        string
		ctx         command.ProjectContext
		validate    func(*events.DefaultCommandRequirementHandler, string, command.ProjectContext) (string, error)
		wantFailure string
	}{
		{
			name: "plan command still requires MR-wide mergeability",
			ctx: command.ProjectContext{
				ProjectName:      "app",
				PlanRequirements: mergeableReq,
				PullReqStatus:    blockedByOtherProjectPlan,
			},
			validate:    (*events.DefaultCommandRequirementHandler).ValidatePlanProject,
			wantFailure: "Pull request must be mergeable before running plan (Pipeline atlantis/plan: network has status failed).",
		},
		{
			name: "import command still requires MR-wide mergeability",
			ctx: command.ProjectContext{
				ProjectName:        "app",
				ImportRequirements: mergeableReq,
				PullReqStatus:      blockedByOtherProjectPlan,
			},
			validate:    (*events.DefaultCommandRequirementHandler).ValidateImportProject,
			wantFailure: "Pull request must be mergeable before running import (Pipeline atlantis/plan: network has status failed).",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			RegisterMockTestingT(t)
			workingDir := mocks.NewMockWorkingDir()
			a := &events.DefaultCommandRequirementHandler{
				WorkingDir:    workingDir,
				VCSStatusName: vcsStatusName,
			}
			gotFailure, err := tt.validate(a, repoDir, tt.ctx)
			require.NoError(t, err)
			assert.Equal(t, tt.wantFailure, gotFailure)
		})
	}
}

func truncateStatusContextForTest(s string) string {
	const maxStatusContext = 255
	if len(s) <= maxStatusContext {
		return s
	}
	hash := sha256.Sum256([]byte(s))
	suffix := fmt.Sprintf("-%x", hash[:6])
	return s[:maxStatusContext-len(suffix)] + suffix
}

func TestRequirements_ValidateProjectDependencies(t *testing.T) {
	tests := []struct {
		name        string
		ctx         command.ProjectContext
		setup       func(workingDir *mocks.MockWorkingDir)
		wantFailure string
		wantErr     assert.ErrorAssertionFunc
	}{
		{
			name:    "pass no dependencies",
			ctx:     command.ProjectContext{},
			wantErr: assert.NoError,
		},
		{
			name: "pass all dependencies applied",
			ctx: command.ProjectContext{
				DependsOn: []string{"project1"},
				PullStatus: &models.PullStatus{
					Projects: []models.ProjectStatus{
						{
							ProjectName: "project1",
							Status:      models.AppliedPlanStatus,
						},
					},
				},
			},
			wantErr: assert.NoError,
		},
		{
			name: "Fail all dependencies are not applied",
			ctx: command.ProjectContext{
				DependsOn: []string{"project1", "project2"},
				PullStatus: &models.PullStatus{
					Projects: []models.ProjectStatus{
						{
							ProjectName: "project1",
							Status:      models.PlannedPlanStatus,
						},
						{
							ProjectName: "project2",
							Status:      models.ErroredApplyStatus,
						},
					},
				},
			},
			wantFailure: "Can't apply your project unless you apply its dependencies: [project1]",
			wantErr:     assert.NoError,
		},
		{
			name: "Fail one of dependencies is not applied",
			ctx: command.ProjectContext{
				DependsOn: []string{"project1", "project2"},
				PullStatus: &models.PullStatus{
					Projects: []models.ProjectStatus{
						{
							ProjectName: "project1",
							Status:      models.AppliedPlanStatus,
						},
						{
							ProjectName: "project2",
							Status:      models.ErroredApplyStatus,
						},
					},
				},
			},
			wantFailure: "Can't apply your project unless you apply its dependencies: [project2]",
			wantErr:     assert.NoError,
		},
		{
			name: "Should not fail if one of dependencies is not applied but it has no changes to apply",
			ctx: command.ProjectContext{
				DependsOn: []string{"project1", "project2"},
				PullStatus: &models.PullStatus{
					Projects: []models.ProjectStatus{
						{
							ProjectName: "project1",
							Status:      models.AppliedPlanStatus,
						},
						{
							ProjectName: "project2",
							Status:      models.PlannedNoChangesPlanStatus,
						},
					},
				},
			},
			wantErr: assert.NoError,
		},
		{
			name: "In the case of more than one dependency, should not continue to check dependencies if one of them is not in applied status",
			ctx: command.ProjectContext{
				DependsOn: []string{"project1", "project2"},
				PullStatus: &models.PullStatus{
					Projects: []models.ProjectStatus{
						{
							ProjectName: "project1",
							Status:      models.AppliedPlanStatus,
						},
						{
							ProjectName: "project2",
							Status:      models.ErroredApplyStatus,
						},
						{
							ProjectName: "project3",
							Status:      models.PlannedPlanStatus,
						},
					},
				},
			},
			wantFailure: "Can't apply your project unless you apply its dependencies: [project2]",
			wantErr:     assert.NoError,
		},
		{
			name: "Fail missing dependency when strict dependency status is required",
			ctx: command.ProjectContext{
				DependsOn:                 []string{"project1"},
				FailOnMissingDependencies: true,
				PullStatus: &models.PullStatus{
					Projects: []models.ProjectStatus{},
				},
			},
			wantFailure: "Can't apply your project unless you apply its dependencies: [project1]",
			wantErr:     assert.NoError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			RegisterMockTestingT(t)
			workingDir := mocks.NewMockWorkingDir()
			a := &events.DefaultCommandRequirementHandler{WorkingDir: workingDir}
			gotFailure, err := a.ValidateProjectDependencies(tt.ctx)
			if !tt.wantErr(t, err, fmt.Sprintf("ValidateProjectDependencies(%v)", tt.ctx)) {
				return
			}
			assert.Equalf(t, tt.wantFailure, gotFailure, "ValidateProjectDependencies(%v)", tt.ctx)
		})
	}
}

func TestAggregateApplyRequirements_ValidateImportProject(t *testing.T) {
	repoDir := "repoDir"
	fullRequirements := []string{
		raw.ApprovedRequirement,
		raw.MergeableRequirement,
		raw.UnDivergedRequirement,
	}
	tests := []struct {
		name        string
		ctx         command.ProjectContext
		setup       func(workingDir *mocks.MockWorkingDir)
		wantFailure string
		wantErr     assert.ErrorAssertionFunc
	}{
		{
			name:    "pass no requirements",
			ctx:     command.ProjectContext{},
			wantErr: assert.NoError,
		},
		{
			name: "pass full requirements",
			ctx: command.ProjectContext{
				ImportRequirements: fullRequirements,
				PullReqStatus: models.PullReqStatus{
					ApprovalStatus:  models.ApprovalStatus{IsApproved: true},
					MergeableStatus: models.MergeableStatus{IsMergeable: true},
				},
				ProjectPlanStatus: models.PassedPolicyCheckStatus,
			},
			setup: func(workingDir *mocks.MockWorkingDir) {
				When(workingDir.HasDiverged(Any[logging.SimpleLogging](), Any[string](), Any[string](), Any[[]string](), Any[models.PullRequest]())).ThenReturn(false)
			},
			wantErr: assert.NoError,
		},
		{
			name: "fail by no approved",
			ctx: command.ProjectContext{
				ImportRequirements: []string{raw.ApprovedRequirement},
				PullReqStatus: models.PullReqStatus{
					ApprovalStatus: models.ApprovalStatus{IsApproved: false},
				},
			},
			wantFailure: "Pull request must be approved according to the project's approval rules before running import.",
			wantErr:     assert.NoError,
		},
		{
			name: "fail by no mergeable",
			ctx: command.ProjectContext{
				ImportRequirements: []string{raw.MergeableRequirement},
				PullReqStatus: models.PullReqStatus{
					MergeableStatus: models.MergeableStatus{IsMergeable: false},
				},
			},
			wantFailure: "Pull request must be mergeable before running import.",
			wantErr:     assert.NoError,
		},
		{
			name: "fail by diverged",
			ctx: command.ProjectContext{
				ImportRequirements: []string{raw.UnDivergedRequirement},
			},
			setup: func(workingDir *mocks.MockWorkingDir) {
				When(workingDir.HasDiverged(Any[logging.SimpleLogging](), Any[string](), Any[string](), Any[[]string](), Any[models.PullRequest]())).ThenReturn(true)
			},
			wantFailure: "Default branch must be rebased onto pull request before running import.",
			wantErr:     assert.NoError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			RegisterMockTestingT(t)
			workingDir := mocks.NewMockWorkingDir()
			a := &events.DefaultCommandRequirementHandler{WorkingDir: workingDir}
			if tt.setup != nil {
				tt.setup(workingDir)
			}
			gotFailure, err := a.ValidateImportProject(repoDir, tt.ctx)
			if !tt.wantErr(t, err, fmt.Sprintf("ValidateImportProject(%v, %v)", repoDir, tt.ctx)) {
				return
			}
			assert.Equalf(t, tt.wantFailure, gotFailure, "ValidateImportProject(%v, %v)", repoDir, tt.ctx)
		})
	}
}

// TestPoliciesPassed_RequiresPolicyCheckOfPlan verifies that the
// policies_passed requirement is not met by a plan that has not been policy
// checked. Policy checks are skipped for every project of a plan command in
// which any project failed to plan, which leaves the other projects planned
// with no policy status, or with the status of an earlier plan.
func TestPoliciesPassed_RequiresPolicyCheckOfPlan(t *testing.T) {
	const notChecked = "Policies have not been checked for this plan; plan the project again before running %s."
	const notPassed = "All policies must pass for project before running %s."

	passed := []models.PolicySetStatus{{PolicySetName: "policy1", Passed: true}}
	failed := []models.PolicySetStatus{{PolicySetName: "policy1"}}
	approved := []models.PolicySetStatus{{
		PolicySetName: "policy1",
		Approvals:     []models.PolicySetApproval{{Approver: "owner"}},
	}}

	tests := []struct {
		name                string
		pending             bool
		planStatus          models.ProjectPlanStatus
		policyStatus        []models.PolicySetStatus
		policyCheckDisabled bool
		api                 bool
		// wantApply is the failure for apply and import, wantPlan for plan.
		wantApply string
		wantPlan  string
	}{
		{
			name:       "planned and never policy checked",
			pending:    true,
			planStatus: models.PlannedPlanStatus,
			wantApply:  notChecked,
		},
		{
			name:       "planned with no changes and never policy checked",
			pending:    true,
			planStatus: models.PlannedNoChangesPlanStatus,
			wantApply:  notChecked,
		},
		{
			name:         "planned again after an earlier plan passed",
			pending:      true,
			planStatus:   models.PlannedPlanStatus,
			policyStatus: passed,
			wantApply:    notChecked,
		},
		{
			name:         "planned again after an earlier plan was approved",
			pending:      true,
			planStatus:   models.PlannedPlanStatus,
			policyStatus: approved,
			wantApply:    notChecked,
		},
		{
			name:         "planned again after an earlier plan failed",
			pending:      true,
			planStatus:   models.PlannedPlanStatus,
			policyStatus: failed,
			wantApply:    notChecked,
			wantPlan:     notPassed,
		},
		{
			// A refused apply is recorded as a failed one.
			name:       "never policy checked and an apply was refused",
			pending:    true,
			planStatus: models.ErroredApplyStatus,
			wantApply:  notChecked,
		},
		{
			name:         "planned again after an earlier plan passed and an apply was refused",
			pending:      true,
			planStatus:   models.ErroredApplyStatus,
			policyStatus: passed,
			wantApply:    notChecked,
		},
		{
			name:       "policy check errored without results",
			pending:    true,
			planStatus: models.ErroredPolicyCheckStatus,
			wantApply:  notChecked,
		},
		{
			name:         "policy check passed",
			planStatus:   models.PassedPolicyCheckStatus,
			policyStatus: passed,
		},
		{
			name:       "policy check ran with no policy sets",
			planStatus: models.PassedPolicyCheckStatus,
		},
		{
			name:         "policy check failed",
			planStatus:   models.ErroredPolicyCheckStatus,
			policyStatus: failed,
			wantApply:    notPassed,
			wantPlan:     notPassed,
		},
		{
			name:         "policy check failed and was approved",
			planStatus:   models.PassedPolicyCheckStatus,
			policyStatus: approved,
		},
		{
			name:         "apply failed after the policy check passed",
			planStatus:   models.ErroredApplyStatus,
			policyStatus: passed,
		},
		{
			name:         "apply was refused after the policy check failed",
			planStatus:   models.ErroredApplyStatus,
			policyStatus: failed,
			wantApply:    notPassed,
			wantPlan:     notPassed,
		},
		{
			name:                "planned with policy checks disabled for the project",
			pending:             true,
			planStatus:          models.PlannedPlanStatus,
			policyCheckDisabled: true,
		},
		{
			name:       "API call keeps its own policy status semantics",
			pending:    true,
			planStatus: models.PlannedPlanStatus,
			api:        true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requirements := []string{valid.PoliciesPassedCommandReq}
			ctx := command.ProjectContext{
				Log:                 logging.NewNoopLogger(t),
				API:                 tt.api,
				PlanRequirements:    requirements,
				ApplyRequirements:   requirements,
				ImportRequirements:  requirements,
				PolicyCheckEnabled:  !tt.policyCheckDisabled,
				PolicyCheckPending:  tt.pending,
				ProjectPlanStatus:   tt.planStatus,
				ProjectPolicyStatus: tt.policyStatus,
				PolicySets: valid.PolicySets{
					PolicySets: []valid.PolicySet{{Name: "policy1", ApproveCount: 1}},
				},
			}
			a := &events.DefaultCommandRequirementHandler{}
			want := func(format string, cmd command.Name) string {
				if format == "" {
					return ""
				}
				return fmt.Sprintf(format, cmd)
			}

			gotApply, err := a.ValidateApplyProject("repoDir", ctx)
			assert.NoError(t, err)
			assert.Equal(t, want(tt.wantApply, command.Apply), gotApply)

			gotImport, err := a.ValidateImportProject("repoDir", ctx)
			assert.NoError(t, err)
			assert.Equal(t, want(tt.wantApply, command.Import), gotImport)

			// A plan is never refused for a missing policy check, or the
			// project could not be planned again to get one.
			gotPlan, err := a.ValidatePlanProject("repoDir", ctx)
			assert.NoError(t, err)
			assert.Equal(t, want(tt.wantPlan, command.Plan), gotPlan)
		})
	}
}

// TestPoliciesPassed_PullStatusLifecycle runs the policies_passed requirement
// against the status each database backend records for the commands of a pull
// request.
func TestPoliciesPassed_PullStatusLifecycle(t *testing.T) {
	const notChecked = "Policies have not been checked for this plan; plan the project again before running apply."
	const notPassed = "All policies must pass for project before running apply."

	result := func(cmd command.Name, dir string, output command.ProjectCommandOutput) command.ProjectResult {
		return command.ProjectResult{Command: cmd, RepoRelDir: dir, Workspace: "default", ProjectCommandOutput: output}
	}
	planned := func(dir string) command.ProjectResult {
		return result(command.Plan, dir, command.ProjectCommandOutput{
			PlanSuccess: &models.PlanSuccess{TerraformOutput: "Plan: 1 to add, 0 to change, 0 to destroy."},
		})
	}
	planFailed := func(dir string) command.ProjectResult {
		return result(command.Plan, dir, command.ProjectCommandOutput{Error: errors.New("exit status 1")})
	}
	policyChecked := func(cmd command.Name, dir string, passed bool, approvers ...string) command.ProjectResult {
		var approvals []models.PolicySetApproval
		for _, approver := range approvers {
			approvals = append(approvals, models.PolicySetApproval{Approver: approver})
		}
		failure := ""
		if !passed && len(approvals) == 0 {
			failure = "Some policy sets did not pass."
		}
		return result(cmd, dir, command.ProjectCommandOutput{
			Failure: failure,
			PolicyCheckResults: &models.PolicyCheckResults{
				PolicySetResults: []models.PolicySetResult{{
					PolicySetName:    "policy1",
					Passed:           passed,
					ReqApprovalCount: 1,
					Approvals:        approvals,
				}},
			},
		})
	}

	type fixture struct {
		t    *testing.T
		db   db.Database
		pull models.PullRequest
	}
	// run records the results of one command, as the command runners do.
	run := func(f *fixture, results ...command.ProjectResult) {
		f.t.Helper()
		_, err := f.db.UpdatePullWithResults(f.pull, results)
		require.NoError(f.t, err)
	}
	project := func(f *fixture, dir string) models.ProjectStatus {
		f.t.Helper()
		status, err := f.db.GetPullStatus(f.pull)
		require.NoError(f.t, err)
		for _, p := range status.Projects {
			if p.RepoRelDir == dir {
				return p
			}
		}
		f.t.Fatalf("no status for %s", dir)
		return models.ProjectStatus{}
	}
	// apply validates an apply of dir and records a refusal, which is what
	// lets a second apply see a different status than the first.
	apply := func(f *fixture, dir string) string {
		f.t.Helper()
		p := project(f, dir)
		failure, err := (&events.DefaultCommandRequirementHandler{}).ValidateApplyProject("repoDir", command.ProjectContext{
			Log:                 logging.NewNoopLogger(f.t),
			ApplyRequirements:   []string{valid.PoliciesPassedCommandReq},
			PolicyCheckEnabled:  true,
			PolicyCheckPending:  p.PolicyCheckPending,
			ProjectPlanStatus:   p.Status,
			ProjectPolicyStatus: p.PolicyStatus,
			PolicySets: valid.PolicySets{
				PolicySets: []valid.PolicySet{{Name: "policy1", ApproveCount: 1}},
			},
		})
		require.NoError(f.t, err)
		if failure != "" {
			run(f, result(command.Apply, dir, command.ProjectCommandOutput{Failure: failure}))
		}
		return failure
	}

	backends := map[string]func(t *testing.T) db.Database{
		"boltdb": func(t *testing.T) db.Database {
			b, err := boltdb.New(t.TempDir())
			require.NoError(t, err)
			return b
		},
		"redis": func(t *testing.T) db.Database {
			s := miniredis.RunT(t)
			r, err := redis.New(s.Host(), s.Server().Addr().Port, "", false, false, 0)
			require.NoError(t, err)
			return r
		},
	}
	scenarios := map[string]func(f *fixture){
		"plan error in another project": func(f *fixture) {
			// dir2 fails to plan, so no policy check runs for dir1 either.
			run(f, planned("dir1"), planFailed("dir2"))
			assert.Empty(f.t, project(f, "dir1").PolicyStatus)
			assert.Equal(f.t, notChecked, apply(f, "dir1"))

			// The refused apply replaced the plan status of dir1.
			assert.Equal(f.t, models.ErroredApplyStatus, project(f, "dir1").Status)
			assert.Equal(f.t, notChecked, apply(f, "dir1"))

			// Approving does not stand in for the policy check.
			run(f, policyChecked(command.ApprovePolicies, "dir1", false, "owner"))
			assert.Equal(f.t, notChecked, apply(f, "dir1"))

			// Planning dir2 alone runs its policy check, and only its.
			run(f, planned("dir2"))
			run(f, policyChecked(command.PolicyCheck, "dir2", true))
			assert.Empty(f.t, apply(f, "dir2"))
			assert.Equal(f.t, notChecked, apply(f, "dir1"))

			// dir1 then goes through its policy check and approval as usual.
			run(f, planned("dir1"))
			run(f, policyChecked(command.PolicyCheck, "dir1", false))
			assert.Equal(f.t, notPassed, apply(f, "dir1"))
			assert.Equal(f.t, notPassed, apply(f, "dir1"))
			run(f, policyChecked(command.ApprovePolicies, "dir1", false, "owner"))
			assert.Empty(f.t, apply(f, "dir1"))
		},
		"earlier pass does not cover a later plan": func(f *fixture) {
			run(f, planned("dir1"), planned("dir2"))
			run(f, policyChecked(command.PolicyCheck, "dir1", true), policyChecked(command.PolicyCheck, "dir2", true))
			assert.Empty(f.t, apply(f, "dir1"))

			run(f, planned("dir1"), planFailed("dir2"))
			// The pass of the earlier plan is still recorded.
			assert.True(f.t, project(f, "dir1").PolicyStatus[0].Passed)
			assert.Equal(f.t, notChecked, apply(f, "dir1"))
			assert.Equal(f.t, notChecked, apply(f, "dir1"))
		},
		"earlier approval does not cover a plan of a new commit": func(f *fixture) {
			run(f, planned("dir1"), planned("dir2"))
			run(f, policyChecked(command.PolicyCheck, "dir1", false), policyChecked(command.PolicyCheck, "dir2", true))
			run(f, policyChecked(command.ApprovePolicies, "dir1", false, "owner"))
			assert.Empty(f.t, apply(f, "dir1"))

			f.pull.HeadCommit = "sha2"
			run(f, planned("dir1"), planFailed("dir2"))
			// The approval is carried to the new commit for sticky approvals.
			assert.Len(f.t, project(f, "dir1").PolicyStatus[0].Approvals, 1)
			assert.Equal(f.t, notChecked, apply(f, "dir1"))
			assert.Equal(f.t, notChecked, apply(f, "dir1"))
		},
		"policy check that errors leaves the plan unchecked": func(f *fixture) {
			run(f, planned("dir1"))
			run(f, result(command.PolicyCheck, "dir1", command.ProjectCommandOutput{Error: errors.New("conftest: exit status 2")}))
			assert.Equal(f.t, notChecked, apply(f, "dir1"))
		},
		"failed apply keeps the policy result": func(f *fixture) {
			run(f, planned("dir1"))
			run(f, policyChecked(command.PolicyCheck, "dir1", true))
			run(f, result(command.Apply, "dir1", command.ProjectCommandOutput{Error: errors.New("exit status 1")}))
			assert.Empty(f.t, apply(f, "dir1"))
		},
	}
	for backend, newDB := range backends {
		for name, scenario := range scenarios {
			t.Run(backend+"/"+name, func(t *testing.T) {
				database := newDB(t)
				t.Cleanup(func() { database.Close() })
				scenario(&fixture{t: t, db: database, pull: models.PullRequest{
					Num:        1,
					HeadCommit: "sha1",
					BaseRepo: models.Repo{
						FullName: "owner/repo",
						VCSHost:  models.VCSHost{Hostname: "github.com"},
					},
				}})
			})
		}
	}
}
