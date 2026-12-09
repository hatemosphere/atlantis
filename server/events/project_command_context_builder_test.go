// Copyright 2025 The Atlantis Authors
// SPDX-License-Identifier: Apache-2.0

package events_test

import (
	"testing"

	. "github.com/petergtz/pegomock/v4"
	"github.com/runatlantis/atlantis/server/core/config/valid"
	tfclientmocks "github.com/runatlantis/atlantis/server/core/terraform/tfclient/mocks"
	"github.com/runatlantis/atlantis/server/events"
	"github.com/runatlantis/atlantis/server/events/command"
	"github.com/runatlantis/atlantis/server/events/mocks"
	"github.com/runatlantis/atlantis/server/events/models"
	"github.com/runatlantis/atlantis/server/logging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProjectCommandContextBuilder_PullStatus(t *testing.T) {

	mockCommentBuilder := mocks.NewMockCommentBuilder()
	subject := events.DefaultProjectCommandContextBuilder{
		CommentBuilder: mockCommentBuilder,
	}

	projRepoRelDir := "dir1"
	projWorkspace := "default"
	projName := "project1"

	projCfg := valid.MergedProjectCfg{
		RepoRelDir: projRepoRelDir,
		Workspace:  projWorkspace,
		Name:       projName,
		Workflow: valid.Workflow{
			Name:  valid.DefaultWorkflowName,
			Apply: valid.DefaultApplyStage,
		},
	}

	pullStatus := &models.PullStatus{
		Projects: []models.ProjectStatus{},
	}

	commandCtx := &command.Context{
		Log:        logging.NewNoopLogger(t),
		PullStatus: pullStatus,
	}

	expectedApplyCmt := "Apply Comment"
	expectedPlanCmt := "Plan Comment"

	terraformClient := tfclientmocks.NewMockClient()

	t.Run("with project name defined", func(t *testing.T) {
		When(mockCommentBuilder.BuildPlanComment(projRepoRelDir, projWorkspace, projName, []string{})).ThenReturn(expectedPlanCmt)
		When(mockCommentBuilder.BuildApplyComment(projRepoRelDir, projWorkspace, projName, false, "")).ThenReturn(expectedApplyCmt)

		pullStatus.Projects = []models.ProjectStatus{
			{
				Status:      models.ErroredPolicyCheckStatus,
				ProjectName: "project1",
				RepoRelDir:  "dir1",
				Workspace:   "default",
			},
		}

		result := subject.BuildProjectContext(commandCtx, command.Plan, "", projCfg, []string{}, "some/dir", false, false, false, false, false, terraformClient)
		assert.Equal(t, models.ErroredPolicyCheckStatus, result[0].ProjectPlanStatus)
	})

	t.Run("with no project name defined", func(t *testing.T) {
		projCfg.Name = ""
		When(mockCommentBuilder.BuildPlanComment(projRepoRelDir, projWorkspace, "", []string{})).ThenReturn(expectedPlanCmt)
		When(mockCommentBuilder.BuildApplyComment(projRepoRelDir, projWorkspace, "", false, "")).ThenReturn(expectedApplyCmt)
		pullStatus.Projects = []models.ProjectStatus{
			{
				Status:     models.ErroredPlanStatus,
				RepoRelDir: "dir2",
				Workspace:  "default",
			},
			{
				Status:     models.PlannedPlanStatus,
				RepoRelDir: "dir1",
				Workspace:  "staging",
			},
			{
				Status:     models.ErroredPolicyCheckStatus,
				RepoRelDir: "dir1",
				Workspace:  "default",
			},
		}

		result := subject.BuildProjectContext(commandCtx, command.Plan, "", projCfg, []string{}, "some/dir", false, false, false, false, false, terraformClient)

		assert.Equal(t, models.ErroredPolicyCheckStatus, result[0].ProjectPlanStatus)
	})

	t.Run("when ParallelApply is set to true", func(t *testing.T) {
		projCfg.Name = "Apply Comment"
		When(mockCommentBuilder.BuildPlanComment(projRepoRelDir, projWorkspace, "", []string{})).ThenReturn(expectedPlanCmt)
		When(mockCommentBuilder.BuildApplyComment(projRepoRelDir, projWorkspace, "", false, "")).ThenReturn(expectedApplyCmt)
		pullStatus.Projects = []models.ProjectStatus{
			{
				Status:     models.ErroredPlanStatus,
				RepoRelDir: "dir2",
			},
			{
				Status:     models.ErroredPolicyCheckStatus,
				RepoRelDir: "dir1",
			},
		}

		result := subject.BuildProjectContext(commandCtx, command.Plan, "", projCfg, []string{}, "some/dir", false, true, false, false, false, terraformClient)

		assert.True(t, result[0].ParallelApplyEnabled)
		assert.False(t, result[0].ParallelPlanEnabled)
	})

	t.Run("when AbortOnExecutionOrderFail is set to true", func(t *testing.T) {
		projCfg.Name = "Apply Comment"
		When(mockCommentBuilder.BuildPlanComment(projRepoRelDir, projWorkspace, "", []string{})).ThenReturn(expectedPlanCmt)
		When(mockCommentBuilder.BuildApplyComment(projRepoRelDir, projWorkspace, "", false, "")).ThenReturn(expectedApplyCmt)
		pullStatus.Projects = []models.ProjectStatus{
			{
				Status:     models.ErroredPlanStatus,
				RepoRelDir: "dir2",
			},
			{
				Status:     models.ErroredPolicyCheckStatus,
				RepoRelDir: "dir1",
			},
		}

		result := subject.BuildProjectContext(commandCtx, command.Plan, "", projCfg, []string{}, "some/dir", false, false, false, false, true, terraformClient)

		assert.True(t, result[0].AbortOnExecutionOrderFail)
	})
}

func TestProjectCommandContextBuilder_PropagatesAPIWorkflowFlags(t *testing.T) {
	RegisterMockTestingT(t)
	mockCommentBuilder := mocks.NewMockCommentBuilder()
	subject := events.DefaultProjectCommandContextBuilder{
		CommentBuilder: mockCommentBuilder,
	}
	terraformClient := tfclientmocks.NewMockClient()
	projCfg := valid.MergedProjectCfg{
		RepoRelDir: "env",
		Workspace:  "prod",
		Name:       "app",
		Workflow: valid.Workflow{
			Name: valid.DefaultWorkflowName,
			Plan: valid.DefaultPlanStage,
		},
	}
	When(mockCommentBuilder.BuildPlanComment("env", "prod", "app", []string{})).ThenReturn("plan comment")

	apiCtx := &command.Context{
		Log:                   logging.NewNoopLogger(t),
		API:                   true,
		SkipPRRequirements:    true,
		SkipPRModifiedFiles:   true,
		SuppressVCSStatus:     true,
		SuppressJobOutput:     true,
		SuppressApplyWebhooks: true,
	}
	apiResult := subject.BuildProjectContext(apiCtx, command.Plan, "", projCfg, []string{}, "repo", false, false, false, false, false, terraformClient)
	assert.True(t, apiResult[0].API)
	assert.True(t, apiResult[0].SkipPRRequirements)
	assert.True(t, apiResult[0].SuppressVCSStatus)
	assert.True(t, apiResult[0].SuppressJobOutput)
	assert.True(t, apiResult[0].SuppressApplyWebhooks)

	When(mockCommentBuilder.BuildPlanComment("env", "prod", "app", []string{})).ThenReturn("plan comment")
	normalCtx := &command.Context{Log: logging.NewNoopLogger(t)}
	normalResult := subject.BuildProjectContext(normalCtx, command.Plan, "", projCfg, []string{}, "repo", false, false, false, false, false, terraformClient)
	assert.False(t, normalResult[0].API)
	assert.False(t, normalResult[0].SkipPRRequirements)
	assert.False(t, normalResult[0].SuppressVCSStatus)
	assert.False(t, normalResult[0].SuppressJobOutput)
	assert.False(t, normalResult[0].SuppressApplyWebhooks)
}

func TestPolicyCheckProjectCommandContextBuilder_PolicyCheckPending(t *testing.T) {
	RegisterMockTestingT(t)
	mockCommentBuilder := mocks.NewMockCommentBuilder()
	terraformClient := tfclientmocks.NewMockClient()
	defaultBuilder := &events.DefaultProjectCommandContextBuilder{CommentBuilder: mockCommentBuilder}
	policyCheckBuilder := &events.PolicyCheckProjectCommandContextBuilder{
		ProjectCommandContextBuilder: defaultBuilder,
		CommentBuilder:               mockCommentBuilder,
	}

	tests := []struct {
		name        string
		builder     events.ProjectCommandContextBuilder
		policyCheck bool
		pending     bool
		wantEnabled bool
	}{
		{
			name:        "plan not policy checked",
			builder:     policyCheckBuilder,
			policyCheck: true,
			pending:     true,
			wantEnabled: true,
		},
		{
			name:        "plan policy checked",
			builder:     policyCheckBuilder,
			policyCheck: true,
			wantEnabled: true,
		},
		{
			name:    "policy checks disabled for the project",
			builder: policyCheckBuilder,
			pending: true,
		},
		{
			name:        "policy checks disabled on the server",
			builder:     defaultBuilder,
			policyCheck: true,
			pending:     true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			projCfg := valid.MergedProjectCfg{
				RepoRelDir:  "dir1",
				Workspace:   "default",
				PolicyCheck: tt.policyCheck,
				Workflow: valid.Workflow{
					Name:  valid.DefaultWorkflowName,
					Apply: valid.DefaultApplyStage,
				},
			}
			// The same dir in another workspace has its own status.
			ctx := &command.Context{
				Log: logging.NewNoopLogger(t),
				PullStatus: &models.PullStatus{Projects: []models.ProjectStatus{
					{RepoRelDir: "dir1", Workspace: "staging", PolicyCheckPending: !tt.pending},
					{RepoRelDir: "dir1", Workspace: "default", PolicyCheckPending: tt.pending},
				}},
			}

			got := tt.builder.BuildProjectContext(ctx, command.Apply, "", projCfg, []string{}, "repo", false, false, false, false, false, terraformClient)

			require.Len(t, got, 1)
			assert.Equal(t, tt.wantEnabled, got[0].PolicyCheckEnabled)
			assert.Equal(t, tt.pending, got[0].PolicyCheckPending)
		})
	}
}
