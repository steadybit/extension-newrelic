/*
 * Copyright 2023 steadybit GmbH. All rights reserved.
 */

package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/kelseyhightower/envconfig"
	"github.com/rs/zerolog/log"
	"github.com/steadybit/extension-newrelic/types"
	"io"
	"net/http"
	"strings"
	"time"
)

// Specification is the configuration specification for the extension. Configuration values can be applied
// through environment variables. Learn more through the documentation of the envconfig package.
// https://github.com/kelseyhightower/envconfig
type Specification struct {
	// The New Relic Base Url, like 'https://api.newrelic.com' or 'https://api.eu.newrelic.com'
	ApiBaseUrl string `json:"apiBaseUrl" split_words:"true" required:"true"`
	// The New Relic API Key
	ApiKey string `json:"apiKey" split_words:"true" required:"true"`
	// The New Relic Insights Base Url, like 'https://insights-collector.newrelic.com' or 'https://insights-collector.eu01.nr-data.net'
	InsightsCollectorApiBaseUrl string `json:"insightsCollectorApiBaseUrl" split_words:"true" required:"true"`
	// The New Relic API Key of type "INGEST - LICENSE"
	InsightsCollectorApiKey string `json:"insightsCollectorApiKey" split_words:"true" required:"true"`
}

var (
	Config Specification
	// httpClient is shared and has a timeout so a slow or unresponsive New Relic API
	// cannot block discovery, status checks or event delivery indefinitely.
	httpClient = &http.Client{Timeout: 30 * time.Second}
)

// graphQlRequestBody builds the `{"query": ...}` request envelope. Using json.Marshal
// (rather than hand-formatting the JSON) ensures the query is correctly escaped.
func graphQlRequestBody(query string) []byte {
	body, _ := json.Marshal(map[string]string{"query": query})
	return body
}

// graphQlString renders a value as a quoted, escaped GraphQL string literal so that
// quotes, backslashes or newlines in the value cannot break out of the literal and
// inject into the surrounding query (JSON string escaping is valid for GraphQL).
func graphQlString(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

// graphQlErrors renders the GraphQL-level errors of a response as a single string, or
// "" if there are none. New Relic answers authorization problems ("user's role doesn't
// permit this action") and field timeouts with HTTP 200 and a populated `errors` array,
// so these are the only indication that a query returned partial or no data.
func graphQlErrors(result *types.GraphQlResponse) string {
	if result.Errors == nil || len(*result.Errors) == 0 {
		return ""
	}
	messages := make([]string, 0, len(*result.Errors))
	for i := range *result.Errors {
		messages = append(messages, (*result.Errors)[i].String())
	}
	return strings.Join(messages, "; ")
}

func ParseConfiguration() {
	err := envconfig.Process("steadybit_extension", &Config)
	if err != nil {
		log.Fatal().Err(err).Msgf("Failed to parse configuration from environment.")
	}
}

func ValidateConfiguration() {
	// envconfig's `required:"true"` only checks that the variable is *set*: an empty
	// value satisfies it, so the extension would start with a blank configuration and
	// fail much later against the target system. Reject blank values here instead.
	if strings.TrimSpace(Config.ApiBaseUrl) == "" {
		log.Fatal().Msg("STEADYBIT_EXTENSION_API_BASE_URL must not be empty.")
	}
	if strings.TrimSpace(Config.ApiKey) == "" {
		log.Fatal().Msg("STEADYBIT_EXTENSION_API_KEY must not be empty.")
	}
	if strings.TrimSpace(Config.InsightsCollectorApiBaseUrl) == "" {
		log.Fatal().Msg("STEADYBIT_EXTENSION_INSIGHTS_COLLECTOR_API_BASE_URL must not be empty.")
	}
	if strings.TrimSpace(Config.InsightsCollectorApiKey) == "" {
		log.Fatal().Msg("STEADYBIT_EXTENSION_INSIGHTS_COLLECTOR_API_KEY must not be empty.")
	}
}

// accountsQuery asks for the organization's managed accounts, which is the authoritative
// list of accounts to operate on. `actor.accounts` alone is not: it also contains the
// organization's storage account, an internal account holding organization-level data that
// no role has workload, incident or event permissions on, so querying it yields nothing but
// permission errors.
//
// Reading the organization requires a permission the API key's user may not have, so
// `actor.accounts` and `storageAccountId` are requested in the same round trip as a
// fallback - see accountIds.
const accountsQuery = `{actor {accounts {id} organization {accountManagement {managedAccounts {id isCanceled}} storageAccountId}}}`

// accountIds picks the accounts to operate on, preferring the organization's managed
// accounts. It reports whether that list was available; if it wasn't, it falls back to
// `actor.accounts` without the storage account.
func accountIds(actor *types.GraphQlResponseActor) ([]int64, bool) {
	var storageAccountId int64
	if actor.Organization != nil {
		if actor.Organization.StorageAccountId != nil {
			storageAccountId = *actor.Organization.StorageAccountId
		}
		if actor.Organization.AccountManagement != nil && len(actor.Organization.AccountManagement.ManagedAccounts) > 0 {
			managed := actor.Organization.AccountManagement.ManagedAccounts
			accounts := make([]int64, 0, len(managed))
			for _, account := range managed {
				if account.IsCanceled {
					continue
				}
				accounts = append(accounts, account.Id)
			}
			return accounts, true
		}
	}

	accounts := make([]int64, 0, len(actor.Accounts))
	for _, account := range actor.Accounts {
		// Without the organization we cannot know the storage account id, so this only
		// filters it out when `storageAccountId` alone was readable.
		if account.Id == storageAccountId {
			continue
		}
		accounts = append(accounts, account.Id)
	}
	return accounts, false
}

func (s *Specification) GetAccountIds(_ context.Context) ([]int64, error) {
	url := fmt.Sprintf("%s/graphql", s.ApiBaseUrl)

	responseBody, response, err := s.do(url, "POST", graphQlRequestBody(accountsQuery), s.ApiKey)
	if err != nil {
		log.Error().Err(err).Msgf("Failed to get accounts from New Relic. Full response %+v", string(responseBody))
		return nil, err
	}

	if response.StatusCode != 200 {
		log.Error().Int("code", response.StatusCode).Err(err).Msgf("Unexpected response %+v", string(responseBody))
		return nil, &ResponseCodeError{StatusCode: response.StatusCode, Body: strings.TrimSpace(string(responseBody))}
	}

	var result types.GraphQlResponse
	if responseBody != nil {
		err = json.Unmarshal(responseBody, &result)
		if err != nil {
			log.Error().Err(err).Str("body", string(responseBody)).Msgf("Failed to parse body")
			return nil, err
		}
		errs := graphQlErrors(&result)

		if result.Data == nil || result.Data.Actor == nil {
			log.Error().Str("operation", "accounts").Str("errors", errs).Str("body", string(responseBody)).Msg("Response contains no accounts.")
			return nil, errors.New("unexpected response body")
		}

		accounts, managed := accountIds(result.Data.Actor)
		if errs != "" {
			// Not being allowed to read the organization is expected for some API keys and
			// handled by the fallback, so it is only worth a warning if it cost us the
			// authoritative account list.
			event := log.Debug()
			if !managed {
				event = log.Warn()
			}
			event.Str("operation", "accounts").Str("errors", errs).Msg("New Relic API returned errors.")
		}
		log.Debug().Bool("managedAccounts", managed).Ints64("accounts", accounts).Msg("Resolved New Relic accounts.")

		return accounts, err
	} else {
		log.Error().Err(err).Msgf("Empty response body")
		return nil, errors.New("empty response body")
	}
}

const workloadQuery = `{actor {account(id: %d){workload {collections {guid name permalink}}}}}`

func (s *Specification) GetWorkloads(_ context.Context, accountId int64) ([]types.Workload, error) {
	url := fmt.Sprintf("%s/graphql", s.ApiBaseUrl)

	responseBody, response, err := s.do(url, "POST", graphQlRequestBody(fmt.Sprintf(workloadQuery, accountId)), s.ApiKey)
	if err != nil {
		log.Error().Err(err).Msgf("Failed to get workloads from New Relic. Full response %+v", string(responseBody))
		return nil, err
	}

	if response.StatusCode != 200 {
		log.Error().Int("code", response.StatusCode).Err(err).Msgf("Unexpected response %+v", string(responseBody))
		return nil, &ResponseCodeError{StatusCode: response.StatusCode, Body: strings.TrimSpace(string(responseBody))}
	}

	var result types.GraphQlResponse
	if responseBody != nil {
		err = json.Unmarshal(responseBody, &result)
		if err != nil {
			log.Error().Err(err).Str("body", string(responseBody)).Msgf("Failed to parse body")
			return nil, err
		}
		if errs := graphQlErrors(&result); errs != "" {
			log.Warn().Str("operation", "workloads").Int64("accountId", accountId).Str("errors", errs).Msg("New Relic API returned errors.")
		}
		if result.Data == nil || result.Data.Actor == nil || result.Data.Actor.Account == nil || result.Data.Actor.Account.Workload == nil {
			log.Error().Int64("accountId", accountId).Str("body", string(responseBody)).Msg("Response contains no workloads.")
			return nil, errors.New("unexpected response body")
		}
		return result.Data.Actor.Account.Workload.Collections, err
	} else {
		log.Error().Err(err).Msgf("Empty response body")
		return nil, errors.New("empty response body")
	}
}

const workloadStatusQuery = `{actor {account(id: %d){ workload { collection(guid: %s) {status {value}}}}}}`

func (s *Specification) GetWorkloadStatus(_ context.Context, workloadGuid string, accountId int64) (*string, error) {
	url := fmt.Sprintf("%s/graphql", s.ApiBaseUrl)

	responseBody, response, err := s.do(url, "POST", graphQlRequestBody(fmt.Sprintf(workloadStatusQuery, accountId, graphQlString(workloadGuid))), s.ApiKey)
	if err != nil {
		log.Error().Err(err).Str("workloadGuid", workloadGuid).Msgf("Failed to get workload status from New Relic. Full response %+v", string(responseBody))
		return nil, err
	}

	if response.StatusCode != 200 {
		log.Error().Int("code", response.StatusCode).Err(err).Str("workloadGuid", workloadGuid).Msgf("Unexpected response %+v", string(responseBody))
		return nil, &ResponseCodeError{StatusCode: response.StatusCode, Body: strings.TrimSpace(string(responseBody))}
	}

	var result types.GraphQlResponse
	if responseBody != nil {
		err = json.Unmarshal(responseBody, &result)
		if err != nil {
			log.Error().Err(err).Str("body", string(responseBody)).Msgf("Failed to parse body")
			return nil, err
		}
		if errs := graphQlErrors(&result); errs != "" {
			log.Warn().Str("operation", "workloadStatus").Int64("accountId", accountId).Str("workloadGuid", workloadGuid).Str("errors", errs).Msg("New Relic API returned errors.")
		}
		if result.Data != nil && result.Data.Actor != nil && result.Data.Actor.Account != nil && result.Data.Actor.Account.Workload != nil &&
			result.Data.Actor.Account.Workload.Collection != nil && result.Data.Actor.Account.Workload.Collection.Status != nil {
			return &result.Data.Actor.Account.Workload.Collection.Status.Value, err
		}
		//Workaround - New Relic has regular timeouts
		//{"data":{"actor":{"account":{"workload":{"collection":null}}}},"errors":[{"extensions":{"errorClass":"TIMEOUT"},"locations":[{"column":42,"line":1}],"message":"Resolution of this field timed out","path":["actor","account","workload","collection"]}]}
		log.Warn().Err(err).Str("body", string(responseBody)).Msgf("Unexpected response body, return status UNKNOWN")
		return new("UNKNOWN"), nil
	} else {
		log.Error().Err(err).Msgf("Empty response body")
		return nil, errors.New("empty response body")
	}
}

const mutingRuleCreate = `mutation{alertsMutingRuleCreate(accountId: %d rule: {condition: {conditions: {attribute: "accountId", operator: EQUALS, values: "%d"}, operator: AND}, name: %s, schedule: {endTime: "%s", timeZone: "UTC"}, description: %s, enabled: true}  ) {id}}`

func (s *Specification) CreateMutingRule(_ context.Context, accountId int64, name string, description string, end time.Time) (*string, error) {
	url := fmt.Sprintf("%s/graphql", s.ApiBaseUrl)
	endString := end.UTC().Format("2006-01-02T15:04:05")
	responseBody, response, err := s.do(url, "POST", graphQlRequestBody(fmt.Sprintf(mutingRuleCreate, accountId, accountId, graphQlString(name), endString, graphQlString(description))), s.ApiKey)
	if err != nil {
		log.Error().Err(err).Msgf("Failed to create muting rule in New Relic. Full response %+v", string(responseBody))
		return nil, err
	}

	if response.StatusCode != 200 {
		log.Error().Int("code", response.StatusCode).Err(err).Msgf("Unexpected response %+v", string(responseBody))
		return nil, &ResponseCodeError{StatusCode: response.StatusCode, Body: strings.TrimSpace(string(responseBody))}
	}

	var result types.GraphQlResponse
	if responseBody != nil {
		err = json.Unmarshal(responseBody, &result)
		if err != nil {
			log.Error().Err(err).Str("body", string(responseBody)).Msgf("Failed to parse body")
			return nil, err
		}
		if result.Data != nil && result.Data.AlertsMutingRuleCreate != nil {
			return &result.Data.AlertsMutingRuleCreate.Id, err
		}
		if errs := graphQlErrors(&result); errs != "" {
			log.Error().Str("operation", "createMutingRule").Int64("accountId", accountId).Str("errors", errs).Msg("New Relic API returned errors.")
			return nil, fmt.Errorf("errors returned by the New Relic API: %s", errs)
		}
		log.Error().Err(err).Msgf("Unexpected response body %+v", string(responseBody))
		return nil, errors.New("unexpected response body")
	} else {
		log.Error().Err(err).Msgf("Empty response body")
		return nil, errors.New("empty response body")
	}
}

const mutingRuleDelete = `mutation {alertsMutingRuleDelete(id: %s, accountId: %d){id}}`

func (s *Specification) DeleteMutingRule(_ context.Context, accountId int64, mutingRuleId string) error {
	url := fmt.Sprintf("%s/graphql", s.ApiBaseUrl)
	responseBody, response, err := s.do(url, "POST", graphQlRequestBody(fmt.Sprintf(mutingRuleDelete, graphQlString(mutingRuleId), accountId)), s.ApiKey)
	if err != nil {
		log.Error().Err(err).Msgf("Failed to delete muting rule in New Relic. Full response %+v", string(responseBody))
		return err
	}

	if response.StatusCode != 200 {
		log.Error().Int("code", response.StatusCode).Err(err).Msgf("Unexpected response %+v", string(responseBody))
		return &ResponseCodeError{StatusCode: response.StatusCode, Body: strings.TrimSpace(string(responseBody))}
	}

	return nil
}

const entityTagsQuery = `{actor {entities(guids: %s){tags {key values}}}}`

func (s *Specification) GetEntityTags(_ context.Context, guid string) (map[string][]string, error) {
	url := fmt.Sprintf("%s/graphql", s.ApiBaseUrl)

	responseBody, response, err := s.do(url, "POST", graphQlRequestBody(fmt.Sprintf(entityTagsQuery, graphQlString(guid))), s.ApiKey)
	if err != nil {
		log.Error().Err(err).Msgf("Failed to get entity tags from New Relic. Full response %+v", string(responseBody))
		return nil, err
	}

	if response.StatusCode != 200 {
		log.Error().Int("code", response.StatusCode).Err(err).Msgf("Unexpected response %+v", string(responseBody))
		return nil, &ResponseCodeError{StatusCode: response.StatusCode, Body: strings.TrimSpace(string(responseBody))}
	}

	var result types.GraphQlResponse
	if responseBody != nil {
		err = json.Unmarshal(responseBody, &result)
		if err != nil {
			log.Error().Err(err).Str("body", string(responseBody)).Msgf("Failed to parse body")
			return nil, err
		}
		errs := graphQlErrors(&result)
		if errs != "" {
			log.Warn().Str("operation", "entityTags").Str("entityGuid", guid).Str("errors", errs).Msg("New Relic API returned errors.")
		}

		if result.Data != nil && result.Data.Actor != nil && len(result.Data.Actor.Entities) == 1 {
			tags := make(map[string][]string)
			for _, tag := range result.Data.Actor.Entities[0].Tags {
				tags[tag.Key] = tag.Values
			}
			return tags, err
		}
		// An entity that was deleted comes back as an empty list without errors. It has no tags, so it can't match a
		// tag filter; failing here would fail every filtered check until its incident closes. With errors (e.g. a
		// missing permission) the tags are unknown, so that stays an error.
		if errs == "" && result.Data != nil && result.Data.Actor != nil && len(result.Data.Actor.Entities) == 0 {
			log.Debug().Str("entityGuid", guid).Msg("Entity not found in New Relic, treating it as having no tags.")
			return map[string][]string{}, nil
		}
		log.Error().Err(err).Msgf("Unexpected response body %+v", string(responseBody))
		return nil, errors.New("unexpected response body")
	} else {
		log.Error().Err(err).Msgf("Empty response body")
		return nil, errors.New("empty response body")
	}
}

const incidentsQuery = `{actor {account(id: %d){aiIssues {incidents(filter: {priority: [%s], states: CREATED}) {incidents {incidentId entityGuids entityNames title description priority}}}}}}`

func (s *Specification) GetIncidents(_ context.Context, incidentPriorityFilter []string, accountId int64) ([]types.Incident, error) {
	url := fmt.Sprintf("%s/graphql", s.ApiBaseUrl)

	var priorityFilter strings.Builder
	for i, priority := range incidentPriorityFilter {
		if i > 0 {
			priorityFilter.WriteString(",")
		}
		priorityFilter.WriteString(graphQlString(priority))
	}
	responseBody, response, err := s.do(url, "POST", graphQlRequestBody(fmt.Sprintf(incidentsQuery, accountId, priorityFilter.String())), s.ApiKey)
	if err != nil {
		log.Error().Err(err).Msgf("Failed to get incidents from New Relic. Full response %+v", string(responseBody))
		return nil, err
	}

	if response.StatusCode != 200 {
		log.Error().Int("code", response.StatusCode).Err(err).Msgf("Unexpected response %+v", string(responseBody))
		return nil, &ResponseCodeError{StatusCode: response.StatusCode, Body: strings.TrimSpace(string(responseBody))}
	}

	var result types.GraphQlResponse
	if responseBody != nil {
		err = json.Unmarshal(responseBody, &result)
		if err != nil {
			log.Error().Err(err).Str("body", string(responseBody)).Msgf("Failed to parse body")
			return nil, err
		}
		errs := graphQlErrors(&result)
		if errs != "" {
			log.Warn().Str("operation", "incidents").Int64("accountId", accountId).Str("errors", errs).Msg("New Relic API returned errors.")
		}
		if result.Data != nil && result.Data.Actor != nil && result.Data.Actor.Account != nil && result.Data.Actor.Account.AiIssues != nil && result.Data.Actor.Account.AiIssues.Incidents != nil {
			return result.Data.Actor.Account.AiIssues.Incidents.Incidents, err
		}
		// No incidents payload at all. If New Relic reported errors (a missing permission
		// answers with `aiIssues: null` and HTTP 200) we must not report an empty list:
		// the incident check would read that as "no incidents" and silently pass.
		if errs != "" {
			return nil, fmt.Errorf("errors returned by the New Relic API: %s", errs)
		}
		return []types.Incident{}, nil
	} else {
		log.Error().Err(err).Msgf("Empty response body")
		return nil, errors.New("empty response body")
	}
}

func (s *Specification) PostEvent(_ context.Context, event *types.EventIngest, accountId int64) error {
	url := fmt.Sprintf("%s/v1/accounts/%d/events", s.InsightsCollectorApiBaseUrl, accountId)

	objects := []types.EventIngest{*event}

	b, err := json.Marshal(objects)
	if err != nil {
		log.Error().Err(err).Msgf("Failed to marshal request")
		return err
	}

	responseBody, response, err := s.do(url, "POST", b, s.InsightsCollectorApiKey)
	if err != nil {
		log.Error().Err(err).Msgf("Failed to post event to New Relic. Full response %+v", string(responseBody))
		return err
	}

	if response.StatusCode != 200 {
		log.Error().Int("code", response.StatusCode).Err(err).Msgf("Unexpected response %+v", string(responseBody))
		return &ResponseCodeError{StatusCode: response.StatusCode, Body: strings.TrimSpace(string(responseBody))}
	}

	return nil
}

// ResponseCodeError is a New Relic API response with a status code other than 200.
type ResponseCodeError struct {
	StatusCode int
	Body       string
}

func (e *ResponseCodeError) Error() string {
	return fmt.Sprintf("unexpected response code %d: %s", e.StatusCode, e.Body)
}

// transportError is a request that got no (complete) response: connection refused, timeout, reset.
type transportError struct {
	err error
}

func (e *transportError) Error() string { return e.err.Error() }
func (e *transportError) Unwrap() error { return e.err }

// IsTransient reports whether a request may succeed when repeated: a transport error, 429 or 5xx. A 4xx
// (wrong API key or id), errors in the GraphQL response or an unexpected body won't.
func IsTransient(err error) bool {
	var te *transportError
	if errors.As(err, &te) {
		return true
	}
	var rce *ResponseCodeError
	return errors.As(err, &rce) && (rce.StatusCode == http.StatusTooManyRequests || rce.StatusCode >= 500)
}

func (s *Specification) do(url string, method string, body []byte, apiKey string) ([]byte, *http.Response, error) {
	log.Debug().Str("url", url).Str("method", method).Msg("Requesting New Relic API")
	if body != nil {
		log.Debug().Int("len", len(body)).Str("body", string(body)).Msg("Request body")
	}

	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}
	request, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		log.Error().Err(err).Msgf("Failed to create request")
		return nil, nil, err
	}
	request.Header.Set("Content-Type", "application/json; charset=UTF-8")
	request.Header.Set("API-Key", apiKey)

	response, err := httpClient.Do(request)
	if err != nil {
		log.Error().Err(err).Msgf("Failed to execute request")
		return nil, response, &transportError{err: err}
	}
	defer func(Body io.ReadCloser) {
		err := Body.Close()
		if err != nil {
			log.Error().Err(err).Msgf("Failed to close response body")
		}
	}(response.Body)

	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		log.Error().Err(err).Msgf("Failed to read body")
		return nil, response, &transportError{err: err}
	}

	return responseBody, response, err
}
