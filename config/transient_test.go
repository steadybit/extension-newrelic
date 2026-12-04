/*
 * Copyright 2026 steadybit GmbH. All rights reserved.
 */

package config

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsTransient(t *testing.T) {
	for _, tc := range []struct {
		status    int
		transient bool
	}{
		{http.StatusServiceUnavailable, true},
		{http.StatusBadGateway, true},
		{http.StatusTooManyRequests, true},
		{http.StatusUnauthorized, false},
		{http.StatusForbidden, false},
		{http.StatusNotFound, false},
	} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"error":"nope"}`))
		}))
		s := &Specification{ApiBaseUrl: ts.URL, ApiKey: "key"}
		_, err := s.GetIncidents(context.Background(), []string{"HIGH"}, 1)
		ts.Close()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unexpected response code")
		assert.Equal(t, tc.transient, IsTransient(err), "status %d", tc.status)
	}
}

func TestIsTransient_TransportError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	ts.Close() // connection refused

	s := &Specification{ApiBaseUrl: ts.URL, ApiKey: "key"}
	_, err := s.GetWorkloadStatus(context.Background(), "guid", 1)
	require.Error(t, err)
	assert.True(t, IsTransient(err))
}

func TestGetEntityTags_DeletedEntityHasNoTags(t *testing.T) {
	for _, tc := range []struct {
		name    string
		body    string
		wantErr bool
	}{
		{"deleted entity", `{"data":{"actor":{"entities":[]}}}`, false},
		{"missing permission", `{"data":{"actor":{"entities":[]}},"errors":[{"message":"forbidden"}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer ts.Close()

			s := &Specification{ApiBaseUrl: ts.URL, ApiKey: "key"}
			tags, err := s.GetEntityTags(context.Background(), "guid")
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Empty(t, tags)
		})
	}
}

func TestIsTransient_OtherErrors(t *testing.T) {
	assert.False(t, IsTransient(errors.New("errors returned by the New Relic API: missing permission")))
	assert.False(t, IsTransient(nil))
}
