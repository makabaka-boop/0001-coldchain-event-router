package service

import (
	"sort"

	"coldchain-event-router/internal/domain"
)

func Route(event domain.Event, rules []domain.Rule) domain.RouteResult {
	thresholds := make([]domain.Rule, 0)
	defaults := make([]domain.Rule, 0)
	for _, rule := range rules {
		if rule.Matches(event) {
			thresholds = append(thresholds, rule)
			continue
		}
		if rule.DefaultMatches(event) {
			defaults = append(defaults, rule)
		}
	}
	sortRules(thresholds)
	sortRules(defaults)
	snapshot := domain.DecisionSnapshot{
		ThresholdCandidates: snapshots(thresholds),
		DefaultCandidates:   snapshots(defaults),
	}
	if len(thresholds) > 0 {
		winner := thresholds[0]
		snapshot.Reason = "highest-ranked threshold rule matched"
		return resultFromRule(event.EventID, winner, snapshot, "THRESHOLD_MATCH")
	}
	if len(defaults) > 0 {
		winner := defaults[0]
		snapshot.UsedDefault = true
		snapshot.Reason = "no threshold rule matched; highest-ranked default rule selected"
		return resultFromRule(event.EventID, winner, snapshot, "DEFAULT_FALLBACK")
	}
	snapshot.Reason = "no threshold or default rule matched the event selectors"
	return domain.RouteResult{
		EventID:          event.EventID,
		Outcome:          "NO_ROUTE",
		ReasonCode:       "NO_MATCHING_RULE",
		DecisionSnapshot: snapshot,
		Reason:           snapshot.Reason,
	}
}

func sortRules(rules []domain.Rule) {
	sort.SliceStable(rules, func(i, j int) bool {
		if rules[i].Priority != rules[j].Priority {
			return rules[i].Priority > rules[j].Priority
		}
		left, right := rules[i].CreatedTime(), rules[j].CreatedTime()
		if !left.Equal(right) {
			return left.Before(right)
		}
		return rules[i].RuleID < rules[j].RuleID
	})
}

func snapshots(rules []domain.Rule) []domain.CandidateSnapshot {
	items := make([]domain.CandidateSnapshot, 0, len(rules))
	for _, rule := range rules {
		items = append(items, domain.CandidateSnapshot{
			RuleID: rule.RuleID, Version: rule.Version, Kind: rule.Kind, Priority: rule.Priority,
			LogicalCreatedAt: rule.LogicalCreatedAt, Channel: rule.Channel,
		})
	}
	return items
}

func resultFromRule(eventID string, rule domain.Rule, snapshot domain.DecisionSnapshot, reasonCode string) domain.RouteResult {
	ruleID, version, channel := rule.RuleID, rule.Version, rule.Channel
	return domain.RouteResult{
		EventID: eventID, Outcome: "ROUTED", RuleID: &ruleID, RuleVersion: &version,
		Channel: &channel, ReasonCode: reasonCode, DecisionSnapshot: snapshot, Reason: snapshot.Reason,
	}
}
