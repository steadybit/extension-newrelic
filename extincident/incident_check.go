// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2022 Steadybit GmbH

package extincident

import (
	"context"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/action-kit/go/action_kit_sdk"
	extension_kit "github.com/steadybit/extension-kit"
	"github.com/steadybit/extension-kit/extbuild"
	"github.com/steadybit/extension-kit/extutil"
	"github.com/steadybit/extension-newrelic/config"
	"github.com/steadybit/extension-newrelic/extaccount"
	"github.com/steadybit/extension-newrelic/types"
	"k8s.io/utils/strings/slices"
)

type IncidentCheckAction struct{}

// Make sure action implements all required interfaces
var (
	_ action_kit_sdk.Action[IncidentCheckState]           = (*IncidentCheckAction)(nil)
	_ action_kit_sdk.ActionWithStatus[IncidentCheckState] = (*IncidentCheckAction)(nil)
)

type IncidentCheckState struct {
	End                    time.Time
	IncidentPriorityFilter []string
	EntityTagFilter        map[string]string
	AccountId              int64
	Condition              string
	ConditionCheckMode     string
	ConditionCheckSuccess  bool
	// LastApiError remembers the last transient API error (transport error, 429 or 5xx) tolerated in
	// 'At least once' mode, so a check that never met its condition can name it.
	LastApiError string
}

func NewIncidentCheckAction() action_kit_sdk.Action[IncidentCheckState] {
	return &IncidentCheckAction{}
}

func (m *IncidentCheckAction) NewEmptyState() IncidentCheckState {
	return IncidentCheckState{}
}

func (m *IncidentCheckAction) Describe() action_kit_api.ActionDescription {
	return action_kit_api.ActionDescription{
		Id:          IncidentCheckActionId,
		Label:       "Incident check",
		Description: "Checks for the existence of incidents in New Relic.",
		Version:     extbuild.GetSemverVersionStringOrUnknown(),
		Icon:        new(incidentCheckActionIcon),
		TargetSelection: new(action_kit_api.TargetSelection{
			TargetType:          extaccount.AccountTargetId,
			QuantityRestriction: extutil.Ptr(action_kit_api.QuantityRestrictionAll),
			SelectionTemplates: new([]action_kit_api.TargetSelectionTemplate{
				{
					Label: "Account ID",
					Query: "new-relic.account.id=\"\"",
				},
			}),
		}),
		Technology: new("New Relic"),

		Kind:        action_kit_api.Check,
		TimeControl: action_kit_api.TimeControlInternal,
		Parameters: []action_kit_api.ActionParameter{
			{
				Name:         "duration",
				Label:        "Duration",
				Description:  new(""),
				Type:         action_kit_api.ActionParameterTypeDuration,
				DefaultValue: new("30s"),
				Order:        new(1),
				Required:     new(true),
			},
			{
				Name:        "incidentPriorityFilter",
				Label:       "Incident priority filter",
				Description: new("Filter incidents by priority."),
				Type:        action_kit_api.ActionParameterTypeStringArray,
				Order:       new(2),
				Required:    new(true),
				Options: new([]action_kit_api.ParameterOption{
					action_kit_api.ExplicitParameterOption{
						Label: "Low",
						Value: "LOW",
					},
					action_kit_api.ExplicitParameterOption{
						Label: "Medium",
						Value: "MEDIUM",
					},
					action_kit_api.ExplicitParameterOption{
						Label: "High",
						Value: "HIGH",
					},
					action_kit_api.ExplicitParameterOption{
						Label: "Critical",
						Value: "CRITICAL",
					},
				}),
				DefaultValue: new("[\"LOW\",\"MEDIUM\",\"HIGH\",\"CRITICAL\"]"),
			},
			{
				Name:        "entityTagFilter",
				Label:       "Entity tag filter",
				Description: new("Filter incidents by a list of required tags of their related entities."),
				Type:        action_kit_api.ActionParameterTypeKeyValue,
				Order:       new(3),
				Required:    new(false),
			},
			{
				Name:        "condition",
				Label:       "Condition",
				Description: new(""),
				Type:        action_kit_api.ActionParameterTypeString,
				Options: new([]action_kit_api.ParameterOption{
					action_kit_api.ExplicitParameterOption{
						Label: "No check, only show incidents",
						Value: conditionShowOnly,
					},
					action_kit_api.ExplicitParameterOption{
						Label: "No incidents expected",
						Value: conditionNoIncidents,
					},
					action_kit_api.ExplicitParameterOption{
						Label: "At least one incident expected",
						Value: conditionAtLeastOneIncident,
					},
				}),
				DefaultValue: new(conditionShowOnly),
				Order:        new(4),
				Required:     new(true),
			},
			{
				Name:         "conditionCheckMode",
				Label:        "Condition check mode",
				Description:  new("Should the step succeed if the condition is met at least once or all the time?"),
				Type:         action_kit_api.ActionParameterTypeString,
				DefaultValue: new(conditionCheckModeAllTheTime),
				Options: new([]action_kit_api.ParameterOption{
					action_kit_api.ExplicitParameterOption{
						Label: "All the time",
						Value: conditionCheckModeAllTheTime,
					},
					action_kit_api.ExplicitParameterOption{
						Label: "At least once",
						Value: conditionCheckModeAtLeastOnce,
					},
				}),
				Required: new(true),
				Order:    new(5),
			},
		},
		Widgets: new([]action_kit_api.Widget{
			action_kit_api.StateOverTimeWidget{
				Type:  action_kit_api.ComSteadybitWidgetStateOverTime,
				Title: "New Relic incidents",
				Identity: action_kit_api.StateOverTimeWidgetIdentityConfig{
					From: "newrelic.incident-id",
				},
				Label: action_kit_api.StateOverTimeWidgetLabelConfig{
					From: "title",
				},
				State: action_kit_api.StateOverTimeWidgetStateConfig{
					From: "state",
				},
				Tooltip: action_kit_api.StateOverTimeWidgetTooltipConfig{
					From: "tooltip",
				},
				Url: new(action_kit_api.StateOverTimeWidgetUrlConfig{
					From: new("url"),
				}),
				Value: new(action_kit_api.StateOverTimeWidgetValueConfig{
					Hide: new(true),
				}),
			},
		}),
		Prepare: action_kit_api.MutatingEndpointReference{},
		Start:   action_kit_api.MutatingEndpointReference{},
		Status: new(action_kit_api.MutatingEndpointReferenceWithCallInterval{
			CallInterval: new("5s"),
		}),
	}
}

func (m *IncidentCheckAction) Prepare(_ context.Context, state *IncidentCheckState, request action_kit_api.PrepareActionRequestBody) (*action_kit_api.PrepareResult, error) {
	duration := request.Config["duration"].(float64)
	state.End = time.Now().Add(time.Millisecond * time.Duration(duration))
	state.IncidentPriorityFilter = extutil.ToStringArray(request.Config["incidentPriorityFilter"])
	state.AccountId = extutil.ToInt64(request.Target.Attributes["new-relic.account.id"][0])

	if request.Config["entityTagFilter"] != nil {
		entityTagFilter, err := extutil.ToKeyValue(request.Config, "entityTagFilter")
		if err != nil {
			log.Error().Err(err).Msg("Failed to parse entityTagFilter")
			return nil, err
		}
		state.EntityTagFilter = entityTagFilter
	}

	if request.Config["condition"] != nil {
		state.Condition = fmt.Sprintf("%v", request.Config["condition"])
	}
	if request.Config["conditionCheckMode"] != nil {
		state.ConditionCheckMode = fmt.Sprintf("%v", request.Config["conditionCheckMode"])
	}

	return nil, nil
}

func (m *IncidentCheckAction) Start(ctx context.Context, state *IncidentCheckState) (*action_kit_api.StartResult, error) {
	statusResult, err := IncidentCheckStatus(ctx, state, &config.Config)
	if statusResult == nil {
		return nil, err
	}
	startResult := action_kit_api.StartResult{
		Artifacts: statusResult.Artifacts,
		Error:     statusResult.Error,
		Messages:  statusResult.Messages,
		Metrics:   statusResult.Metrics,
	}
	return &startResult, err
}

func (m *IncidentCheckAction) Status(ctx context.Context, state *IncidentCheckState) (*action_kit_api.StatusResult, error) {
	return IncidentCheckStatus(ctx, state, &config.Config)
}

type IncidentsApi interface {
	GetIncidents(ctx context.Context, incidentPriorityFilter []string, accountId int64) ([]types.Incident, error)
	GetEntityTags(ctx context.Context, guid string) (map[string][]string, error)
}

func IncidentCheckStatus(ctx context.Context, state *IncidentCheckState, api IncidentsApi) (*action_kit_api.StatusResult, error) {
	now := time.Now()
	completed := now.After(state.End)
	filteredIncidents, apiErr, transient := loadIncidents(ctx, state, api)
	if apiErr != nil {
		// A transient error is a poll without an observation where a later poll can still pass the check: in
		// 'At least once' mode, or when only showing incidents. Anything else, like a 4xx (wrong API key) or
		// any error in 'All the time' mode, fails the check at once.
		hasCondition := state.Condition == conditionNoIncidents || state.Condition == conditionAtLeastOneIncident
		if !transient || (hasCondition && state.ConditionCheckMode != conditionCheckModeAtLeastOnce) {
			return nil, *apiErr
		}
		state.LastApiError = apiErrorText(apiErr)
		var checkError *action_kit_api.ActionKitError
		if completed && hasCondition && !state.ConditionCheckSuccess {
			checkError = new(action_kit_api.ActionKitError{
				Title:  "Incident condition wasn't met at least once",
				Detail: new("Last API error: " + state.LastApiError),
				Status: extutil.Ptr(action_kit_api.Failed),
			})
		}
		return &action_kit_api.StatusResult{Completed: completed, Error: checkError}, nil
	}

	var checkError *action_kit_api.ActionKitError
	if state.ConditionCheckMode == conditionCheckModeAllTheTime {
		if state.Condition == conditionNoIncidents && len(filteredIncidents) > 0 {
			checkError = new(action_kit_api.ActionKitError{
				Title:  fmt.Sprintf("No incident expected, but %d incidents found", len(filteredIncidents)),
				Status: extutil.Ptr(action_kit_api.Failed),
			})
		}
		if state.Condition == conditionAtLeastOneIncident && len(filteredIncidents) == 0 {
			checkError = new(action_kit_api.ActionKitError{
				Title:  "At least one incident expected, but no incidents found",
				Status: extutil.Ptr(action_kit_api.Failed),
			})
		}

	} else if state.ConditionCheckMode == conditionCheckModeAtLeastOnce {
		if state.Condition == conditionNoIncidents && len(filteredIncidents) == 0 {
			state.ConditionCheckSuccess = true
		}
		if state.Condition == conditionAtLeastOneIncident && len(filteredIncidents) > 0 {
			state.ConditionCheckSuccess = true
		}
		if completed && !state.ConditionCheckSuccess {
			var detail *string
			if state.LastApiError != "" {
				detail = new("Some polls failed, last API error: " + state.LastApiError)
			}
			if state.Condition == conditionNoIncidents {
				checkError = new(action_kit_api.ActionKitError{
					Title:  "No incident expected, but incidents found",
					Detail: detail,
					Status: extutil.Ptr(action_kit_api.Failed),
				})
			} else if state.Condition == conditionAtLeastOneIncident {
				checkError = new(action_kit_api.ActionKitError{
					Title:  "At least one incident expected, but no incidents found",
					Detail: detail,
					Status: extutil.Ptr(action_kit_api.Failed),
				})
			}
		}
	}

	metrics := make([]action_kit_api.Metric, 0)
	for _, incident := range filteredIncidents {
		metrics = append(metrics, toMetric(incident, now))
	}

	return &action_kit_api.StatusResult{
		Completed: completed,
		Error:     checkError,
		Metrics:   new(metrics),
	}, nil
}

// loadIncidents returns the incidents matching the entity tag filter, or an error and whether it is transient
// (see config.IsTransient).
func loadIncidents(ctx context.Context, state *IncidentCheckState, api IncidentsApi) ([]types.Incident, *extension_kit.ExtensionError, bool) {
	incidents, err := api.GetIncidents(ctx, state.IncidentPriorityFilter, state.AccountId)
	if err != nil {
		return nil, new(extension_kit.ToError("Failed to get incidents from New Relic", err)), config.IsTransient(err)
	}
	if len(state.EntityTagFilter) == 0 {
		return incidents, nil, false
	}
	filteredIncidents := make([]types.Incident, 0)
	for _, incident := range incidents {
		matches, err := matchesEntityTagFilter(ctx, api, incident, state.EntityTagFilter)
		if err != nil {
			// Dropping the incident here would let the check pass although an incident exists.
			return nil, new(extension_kit.ToError(fmt.Sprintf("Failed to get entity tags from New Relic for entity %s of incident %s", incident.EntityGuids, incident.IncidentId), err)), config.IsTransient(err)
		}
		if matches {
			filteredIncidents = append(filteredIncidents, incident)
		}
	}
	return filteredIncidents, nil, false
}

func apiErrorText(err *extension_kit.ExtensionError) string {
	if err.Detail != nil {
		return err.Title + ": " + *err.Detail
	}
	return err.Title
}

func matchesEntityTagFilter(ctx context.Context, api IncidentsApi, incident types.Incident, filter map[string]string) (bool, error) {
	tags, err := api.GetEntityTags(ctx, incident.EntityGuids)
	if err != nil {
		return false, err
	}

	for key, value := range filter {
		if _, ok := tags[key]; !ok {
			log.Debug().Str("entityGuid", incident.EntityGuids).Str("incident", incident.IncidentId).Str("key", key).Msg("Entity does not have tag - ignoring incident.")
			return false, nil
		}
		if !slices.Contains(tags[key], value) {
			log.Debug().Str("entityGuid", incident.EntityGuids).Str("incident", incident.IncidentId).Str("key", key).Str("value", value).Msg("Entity does not have tag value - ignoring incident.")
			return false, nil
		}
	}
	return true, nil
}

func toMetric(incident types.Incident, now time.Time) action_kit_api.Metric {
	title := incident.EntityNames
	if len(title) == 0 {
		title = incident.Title
	}
	description := ""
	if len(incident.Description) > 0 {
		description = incident.Description[0]
	}
	return action_kit_api.Metric{
		Name: new("new_relic_incidents"),
		Metric: map[string]string{
			"newrelic.incident-id": incident.IncidentId,
			"title":                title,
			"state":                "danger",
			"tooltip":              fmt.Sprintf("Priority: %s\nTitle: %s\nDescription: %s\nEntity: %s", incident.Priority, incident.Title, description, incident.EntityNames),
		},
		Timestamp: now,
		Value:     0,
	}
}
