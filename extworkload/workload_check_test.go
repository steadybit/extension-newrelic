/*
 * Copyright 2026 steadybit GmbH. All rights reserved.
 */

package extworkload

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/extension-newrelic/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeWorkloadApi struct {
	status *string
	err    error
}

func (f *fakeWorkloadApi) GetWorkloadStatus(context.Context, string, int64) (*string, error) {
	return f.status, f.err
}

func workloadState(mode string) WorkloadCheckState {
	return WorkloadCheckState{
		End: time.Now().Add(time.Minute),
		Target: action_kit_api.Target{Attributes: map[string][]string{
			"new-relic.workload.guid":      {"guid"},
			"new-relic.workload.account":   {"1"},
			"new-relic.workload.name":      {"shop"},
			"new-relic.workload.permalink": {"https://example.com"},
		}},
		ExpectedStates:     []string{"OPERATIONAL"},
		ConditionCheckMode: mode,
		ObservedStates:     map[string]bool{},
	}
}

func TestWorkloadCheck_TransientErrorToleratedAtLeastOnce(t *testing.T) {
	api := &fakeWorkloadApi{err: &config.ResponseCodeError{StatusCode: http.StatusServiceUnavailable, Body: "upstream down"}}
	state := workloadState(conditionCheckModeAtLeastOnce)

	// A 503 while the step runs is a poll without an observation, not a failure.
	result, err := WorkloadCheckStatus(context.Background(), &state, api)
	require.NoError(t, err)
	assert.False(t, result.Completed)
	assert.Nil(t, result.Error)

	// Still failing at the end: the check fails and names the last API error.
	state.End = time.Now().Add(-time.Second)
	result, err = WorkloadCheckStatus(context.Background(), &state, api)
	require.NoError(t, err)
	assert.True(t, result.Completed)
	require.NotNil(t, result.Error)
	assert.Equal(t, action_kit_api.Failed, *result.Error.Status)
	assert.Contains(t, *result.Error.Detail, "Last API error")
	assert.Contains(t, *result.Error.Detail, "503")
}

func TestWorkloadCheck_TransientErrorThenSuccessPasses(t *testing.T) {
	api := &fakeWorkloadApi{status: new("OPERATIONAL")}
	state := workloadState(conditionCheckModeAtLeastOnce)
	_, err := WorkloadCheckStatus(context.Background(), &state, api)
	require.NoError(t, err)

	api.status, api.err = nil, &config.ResponseCodeError{StatusCode: http.StatusBadGateway}
	state.End = time.Now().Add(-time.Second)
	result, err := WorkloadCheckStatus(context.Background(), &state, api)
	require.NoError(t, err)
	assert.True(t, result.Completed)
	assert.Nil(t, result.Error)
}

func TestWorkloadCheck_TransientErrorFailsAllTheTime(t *testing.T) {
	state := workloadState(conditionCheckModeAllTheTime)
	api := &fakeWorkloadApi{err: &config.ResponseCodeError{StatusCode: http.StatusServiceUnavailable}}
	_, err := WorkloadCheckStatus(context.Background(), &state, api)
	require.Error(t, err)
}

func TestWorkloadCheck_ClientErrorFailsAtLeastOnce(t *testing.T) {
	state := workloadState(conditionCheckModeAtLeastOnce)
	api := &fakeWorkloadApi{err: &config.ResponseCodeError{StatusCode: http.StatusForbidden}}
	_, err := WorkloadCheckStatus(context.Background(), &state, api)
	require.Error(t, err)
}
