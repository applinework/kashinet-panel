package service

import (
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func (s *InboundService) DisableClientsByOwnerAdminID(ownerAdminID int) (bool, int, error) {
	if ownerAdminID <= 0 {
		return false, 0, nil
	}
	res := database.GetDB().Model(&model.ClientRecord{}).
		Where("owner_admin_id = ? AND enable = ?", ownerAdminID, true).
		Updates(map[string]any{
			"enable":                     false,
			"disabled_by_owner_admin_id": ownerAdminID,
		})
	if res.Error != nil {
		return false, 0, res.Error
	}
	n := int(res.RowsAffected)
	return n > 0, n, nil
}

func (s *InboundService) DisableClientsByDisabledOwnerAdminID(ownerAdminID int) (bool, int, error) {
	return s.DisableClientsByOwnerAdminID(ownerAdminID)
}

func (s *InboundService) EnableClientsDisabledByOwnerAdminID(ownerAdminID int) (bool, int, error) {
	if ownerAdminID <= 0 {
		return false, 0, nil
	}
	res := database.GetDB().Model(&model.ClientRecord{}).
		Where("owner_admin_id = ? AND disabled_by_owner_admin_id = ? AND enable = ?", ownerAdminID, ownerAdminID, false).
		Updates(map[string]any{
			"enable":                     true,
			"disabled_by_owner_admin_id": 0,
		})
	if res.Error != nil {
		return false, 0, res.Error
	}
	n := int(res.RowsAffected)
	return n > 0, n, nil
}

func (s *InboundService) EnableEligibleClientsByOwnerAdminID(ownerAdminID int) (bool, int, error) {
	return s.EnableClientsDisabledByOwnerAdminID(ownerAdminID)
}
