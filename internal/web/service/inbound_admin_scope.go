package service

import (
	"encoding/json"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// FilterInboundsClientsForAdmin enforces strict per-admin client isolation on
// shared inbounds. The Owner role sees all clients; any non-owner admin sees
// only the clients they own (and only inbounds allowed by their role) inside
// both inbound.ClientStats and inbound.Settings["clients"].
// It operates purely on the response structs and never mutates the database.
func (s *ClientService) FilterInboundsClientsForAdmin(user *model.User, inbounds []*model.Inbound) []*model.Inbound {
	if len(inbounds) == 0 || user == nil {
		return inbounds
	}
	scope := s.ClientAccessScopeForAdmin(user, "read")
	if scope.Mode == ClientAccessAll && !scope.RestrictGroups && !scope.RestrictInbounds {
		return inbounds
	}

	var allowedInboundSet map[int]struct{}
	if scope.RestrictInbounds && !scope.AllowAllInbounds {
		allowedInboundSet = make(map[int]struct{}, len(scope.AllowedInboundIDs))
		for _, id := range scope.AllowedInboundIDs {
			allowedInboundSet[id] = struct{}{}
		}
	}

	filtered := make([]*model.Inbound, 0, len(inbounds))
	for _, ib := range inbounds {
		if ib == nil {
			continue
		}
		if allowedInboundSet != nil {
			if _, ok := allowedInboundSet[ib.Id]; !ok {
				continue
			}
		}
		filtered = append(filtered, s.filterSingleInboundForScope(scope, ib))
	}
	return filtered
}

// FilterInboundClientsForAdmin filters a single inbound's clients and stats
// according to the logged-in admin's client access scope.
func (s *ClientService) FilterInboundClientsForAdmin(user *model.User, inbound *model.Inbound) *model.Inbound {
	if inbound == nil || user == nil {
		return inbound
	}
	scope := s.ClientAccessScopeForAdmin(user, "read")
	if scope.Mode == ClientAccessAll && !scope.RestrictGroups && !scope.RestrictInbounds {
		return inbound
	}
	return s.filterSingleInboundForScope(scope, inbound)
}

func (s *ClientService) filterSingleInboundForScope(scope ClientAccessScope, inbound *model.Inbound) *model.Inbound {
	// Collect all distinct client emails referenced by this inbound.
	emailSeen := make(map[string]struct{})
	allEmails := make([]string, 0, len(inbound.ClientStats))
	addEmail := func(raw string) {
		e := strings.TrimSpace(raw)
		if e == "" {
			return
		}
		key := strings.ToLower(e)
		if _, exists := emailSeen[key]; !exists {
			emailSeen[key] = struct{}{}
			allEmails = append(allEmails, e)
		}
	}

	for _, st := range inbound.ClientStats {
		addEmail(st.Email)
	}

	var settingsMap map[string]any
	var rawClients []any
	hasClientsArray := false
	if strings.TrimSpace(inbound.Settings) != "" {
		if err := json.Unmarshal([]byte(inbound.Settings), &settingsMap); err == nil && settingsMap != nil {
			if cVal, ok := settingsMap["clients"]; ok {
				if arr, ok := cVal.([]any); ok {
					hasClientsArray = true
					rawClients = arr
					for _, item := range arr {
						if m, ok := item.(map[string]any); ok {
							if em, ok := m["email"].(string); ok {
								addEmail(em)
							}
						}
					}
				}
			}
		}
	}

	allowedEmails := s.FilterClientEmailsForScope(scope, allEmails)
	allowedSet := make(map[string]struct{}, len(allowedEmails))
	for _, em := range allowedEmails {
		allowedSet[strings.ToLower(strings.TrimSpace(em))] = struct{}{}
	}

	// Copy shallowly so callers never share mutated slices.
	cp := *inbound

	if len(inbound.ClientStats) > 0 {
		newStats := make([]xray.ClientTraffic, 0, len(inbound.ClientStats))
		for _, st := range inbound.ClientStats {
			if _, ok := allowedSet[strings.ToLower(strings.TrimSpace(st.Email))]; ok {
				newStats = append(newStats, st)
			}
		}
		cp.ClientStats = newStats
	}

	if hasClientsArray {
		newClients := make([]any, 0, len(rawClients))
		for _, item := range rawClients {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			em, _ := m["email"].(string)
			if _, ok := allowedSet[strings.ToLower(strings.TrimSpace(em))]; ok {
				newClients = append(newClients, item)
			}
		}
		settingsMap["clients"] = newClients
		if encoded, err := json.Marshal(settingsMap); err == nil {
			cp.Settings = string(encoded)
		}
	}

	return &cp
}
