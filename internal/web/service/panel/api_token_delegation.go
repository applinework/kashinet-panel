package panel

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const (
	ApiTokenScopeClientsRead       = "clients:read"
	ApiTokenScopeClientsCreate     = "clients:create"
	ApiTokenScopeCustomPanelManage = "custom_panel:manage"
)

type ApiTokenCreateOptions struct {
	Name             string
	Kind             string
	SubjectAdminId   int
	CreatedByAdminId int
	Scopes           []string
	ExpiresAt        int64
}

type ApiTokenView struct {
	Id               int      `json:"id"`
	Name             string   `json:"name"`
	Token            string   `json:"token"`
	Kind             string   `json:"kind"`
	SubjectAdminId   *int     `json:"subjectAdminId,omitempty"`
	CreatedByAdminId *int     `json:"createdByAdminId,omitempty"`
	Scopes           []string `json:"scopes,omitempty"`
	ExpiresAt        int64    `json:"expiresAt"`
	Enabled          bool     `json:"enabled"`
}

func (s *ApiTokenService) CreateWithOptions(opts ApiTokenCreateOptions) (*ApiTokenView, error) {
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		return nil, errors.New("api token name is required")
	}
	kind := strings.TrimSpace(opts.Kind)
	if kind == "" {
		kind = model.ApiTokenKindService
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	plaintext := hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(plaintext))
	hash := hex.EncodeToString(sum[:])

	scopesJSON := "[]"
	if len(opts.Scopes) > 0 {
		if b, err := json.Marshal(opts.Scopes); err == nil {
			scopesJSON = string(b)
		}
	}

	var subjectPtr, creatorPtr *int
	if opts.SubjectAdminId > 0 {
		v := opts.SubjectAdminId
		subjectPtr = &v
	}
	if opts.CreatedByAdminId > 0 {
		v := opts.CreatedByAdminId
		creatorPtr = &v
	}

	row := &model.ApiToken{
		Name:             name,
		Token:            hash,
		Kind:             kind,
		SubjectAdminId:   subjectPtr,
		CreatedByAdminId: creatorPtr,
		ScopesJSON:       scopesJSON,
		Scope:            model.ApiScopeAdmin,
		ExpiresAt:        opts.ExpiresAt,
		Enabled:          true,
	}
	if err := database.GetDB().Create(row).Error; err != nil {
		return nil, err
	}
	return &ApiTokenView{
		Id:               row.Id,
		Name:             row.Name,
		Token:            plaintext,
		Kind:             row.Kind,
		SubjectAdminId:   row.SubjectAdminId,
		CreatedByAdminId: row.CreatedByAdminId,
		Scopes:           append([]string(nil), opts.Scopes...),
		ExpiresAt:        row.ExpiresAt,
		Enabled:          row.Enabled,
	}, nil
}
