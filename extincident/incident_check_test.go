/*
 * Copyright 2026 steadybit GmbH. All rights reserved.
 */

package extincident

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/extension-newrelic/config"
	"github.com/steadybit/extension-newrelic/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeIncidentsApi struct {
	incidents []types.Incident
	err       error
}

func (f *fakeIncidentsApi) GetIncidents(context.Context, []string, int64) ([]types.Incident, error) {
	return f.incidents, f.err
}

func (f *fakeIncidentsApi) GetEntityTags(context.Context, string) (map[string][]string, error) {
	return map[string][]string{}, nil
}

func unavailable() error {
	return &config.ResponseCodeError{StatusCode: http.StatusServiceUnavailable, Body: "upstream down"}
}

func TestIncidentCheck_TransientErrorToleratedAtLeastOnce(t *testing.T) {
	api := &fakeIncidentsApi{err: unavailable()}
	state := IncidentCheckState{
		End:                time.Now().Add(time.Minute),
		Condition:          conditionAtLeastOneIncident,
		ConditionCheckMode: conditionCheckModeAtLeastOnce,
	}

	// A 503 while the step runs is a poll without an observation, not a failure.
	result, err := IncidentCheckStatus(context.Background(), &state, api)
	require.NoError(t, err)
	assert.False(t, result.Completed)
	assert.Nil(t, result.Error)

	// Still failing at the end: the check fails and names the last API error.
	state.End = time.Now().Add(-time.Second)
	result, err = IncidentCheckStatus(context.Background(), &state, api)
	require.NoError(t, err)
	assert.True(t, result.Completed)
	require.NotNil(t, result.Error)
	assert.Equal(t, action_kit_api.Failed, *result.Error.Status)
	assert.Contains(t, *result.Error.Detail, "Last API error")
	assert.Contains(t, *result.Error.Detail, "503")
}

func TestIncidentCheck_TransientErrorThenSuccessPasses(t *testing.T) {
	api := &fakeIncidentsApi{incidents: []types.Incident{{IncidentId: "1"}}}
	state := IncidentCheckState{
		End:                time.Now().Add(time.Minute),
		Condition:          conditionAtLeastOneIncident,
		ConditionCheckMode: conditionCheckModeAtLeastOnce,
	}
	_, err := IncidentCheckStatus(context.Background(), &state, api)
	require.NoError(t, err)

	api.incidents, api.err = nil, unavailable()
	state.End = time.Now().Add(-time.Second)
	result, err := IncidentCheckStatus(context.Background(), &state, api)
	require.NoError(t, err)
	assert.True(t, result.Completed)
	assert.Nil(t, result.Error)
}

func TestIncidentCheck_TransientErrorFailsAllTheTime(t *testing.T) {
	state := IncidentCheckState{
		End:                time.Now().Add(time.Minute),
		Condition:          conditionNoIncidents,
		ConditionCheckMode: conditionCheckModeAllTheTime,
	}
	_, err := IncidentCheckStatus(context.Background(), &state, &fakeIncidentsApi{err: unavailable()})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Failed to get incidents")
}

func TestIncidentCheck_ClientErrorFailsAtLeastOnce(t *testing.T) {
	state := IncidentCheckState{
		End:                time.Now().Add(time.Minute),
		Condition:          conditionAtLeastOneIncident,
		ConditionCheckMode: conditionCheckModeAtLeastOnce,
	}
	api := &fakeIncidentsApi{err: &config.ResponseCodeError{StatusCode: http.StatusUnauthorized, Body: "invalid key"}}
	_, err := IncidentCheckStatus(context.Background(), &state, api)
	require.Error(t, err)
}
