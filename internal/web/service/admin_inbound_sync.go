package service

import (
	"fmt"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// ExtractAllowedInboundIDsFromAccess extracts normalized positive inbound IDs
// from a decoded AdminRole Access map (supporting both allowed_inbound_ids and
// allowedInboundIds).
func ExtractAllowedInboundIDsFromAccess(access any) []int {
	root, ok := access.(map[string]any)
	if !ok || root == nil {
		return nil
	}
	if value, ok := roleAccessValue(root, "allowAllInbounds", "allow_all_inbounds"); ok && roleAccessBoolValue(value) {
		return nil
	}
	if value, ok := roleAccessValue(root, "allowed_inbound_ids", "allowedInboundIds"); ok {
		return normalizeAllowedInboundIDs(roleAccessIntSlice(value))
	}
	return nil
}

// DiffAddedInboundIDs returns inbound IDs present in nextIDs that were not in prevIDs.
func DiffAddedInboundIDs(prevIDs, nextIDs []int) []int {
	if len(nextIDs) == 0 {
		return nil
	}
	prevSet := make(map[int]struct{}, len(prevIDs))
	for _, id := range prevIDs {
		prevSet[id] = struct{}{}
	}
	var added []int
	for _, id := range nextIDs {
		if _, existed := prevSet[id]; !existed {
			added = append(added, id)
		}
	}
	return added
}

// SyncInboundsForAdmin attaches or detaches the specified inbound IDs across
// all visible clients owned by adminID (owner_admin_id = adminID).
func (s *ClientService) SyncInboundsForAdmin(
	inboundService *InboundService,
	adminID int,
	inboundIDs []int,
	action string,
) (int, bool, error) {
	if adminID <= 0 {
		return 0, false, fmt.Errorf("invalid admin id")
	}
	cleanIDs := normalizeAllowedInboundIDs(inboundIDs)
	if len(cleanIDs) == 0 {
		return 0, false, fmt.Errorf("at least one inbound is required")
	}
	act := strings.ToLower(strings.TrimSpace(action))
	if act == "" {
		act = "attach"
	}
	if act != "attach" && act != "detach" {
		return 0, false, fmt.Errorf("unsupported action: %s", action)
	}

	isOwner := false
	var adminUser model.User
	if err := database.GetDB().Select("id, role_id").Where("id = ?", adminID).First(&adminUser).Error; err == nil && adminUser.RoleId > 0 {
		var role model.AdminRole
		if err := database.GetDB().Select("id, owner_role").Where("id = ?", adminUser.RoleId).First(&role).Error; err == nil && role.OwnerRole {
			isOwner = true
		}
	}

	var emails []string
	query := database.GetDB().Model(&model.ClientRecord{})
	if isOwner {
		query = query.Where("owner_admin_id = ? OR owner_admin_id = 0", adminID)
	} else {
		query = query.Where("owner_admin_id = ?", adminID)
	}
	if err := query.Pluck("email", &emails).Error; err != nil {
		return 0, false, err
	}
	emails = FilterVisibleClientEmails(emails)
	if len(emails) == 0 {
		return 0, false, nil
	}

	if act == "attach" {
		res, nr, err := s.BulkAttach(inboundService, emails, cleanIDs)
		if err != nil {
			return 0, nr, err
		}
		if len(res.Attached) == 0 && len(res.Skipped) == 0 && len(res.Errors) > 0 {
			return 0, nr, fmt.Errorf("%s", res.Errors[0])
		}
		return len(res.Attached), nr, nil
	}
	res, nr, err := s.BulkDetach(inboundService, emails, cleanIDs)
	if err != nil {
		return 0, nr, err
	}
	return len(res.Detached), nr, nil
}

// SyncAddedInboundsForRole automatically attaches newly granted inbound IDs to
// all existing clients owned by every admin currently assigned to roleID.
func (s *ClientService) SyncAddedInboundsForRole(
	inboundService *InboundService,
	roleID int,
	addedInboundIDs []int,
) (int, int, bool, error) {
	cleanIDs := normalizeAllowedInboundIDs(addedInboundIDs)
	if roleID <= 0 || len(cleanIDs) == 0 {
		return 0, 0, false, nil
	}

	var adminIDs []int
	if err := database.GetDB().
		Model(&model.User{}).
		Where("role_id = ?", roleID).
		Pluck("id", &adminIDs).Error; err != nil {
		return 0, 0, false, err
	}
	if len(adminIDs) == 0 {
		return 0, 0, false, nil
	}

	totalClients := 0
	needRestart := false
	for _, aid := range adminIDs {
		cnt, nr, err := s.SyncInboundsForAdmin(inboundService, aid, cleanIDs, "attach")
		if err != nil {
			continue
		}
		totalClients += cnt
		if nr {
			needRestart = true
		}
	}
	return len(adminIDs), totalClients, needRestart, nil
}
