package panel

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/crypto"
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

// ApiTokenAuthResult carries the authenticated token metadata and subject user.
type ApiTokenAuthResult struct {
	TokenId   int
	TokenName string
	Kind      string
	Scope     string   // v3.12.0 scope (admin/monitor/node-sync/node-admin)
	Scopes    []string // delegated scopes
	Subject   *model.User
}

// AuthenticateToken verifies a bearer API token, supporting both v3.12.0 service
// tokens and KashiNet delegated reseller tokens.
func (s *ApiTokenService) AuthenticateToken(presented string) (*ApiTokenAuthResult, error) {
	presented = strings.TrimSpace(presented)
	if presented == "" {
		return nil, errors.New("empty API token")
	}
	db := database.GetDB()
	if db == nil {
		return nil, errors.New("database is not initialized")
	}

	var row model.ApiToken
	if err := db.Model(&model.ApiToken{}).
		Where("token = ? AND enabled = ?", crypto.HashTokenSHA256(presented), true).
		First(&row).Error; err != nil {
		return nil, err
	}

	if row.ExpiresAt > 0 {
		if row.ExpiresAt >= model.ApiTokenUnixMillisecondsThreshold {
			if time.Now().UnixMilli() >= row.ExpiresAt {
				return nil, errors.New("API token has expired")
			}
		} else {
			if time.Now().Unix() >= row.ExpiresAt {
				return nil, errors.New("API token has expired")
			}
		}
	}

	kind := strings.ToLower(strings.TrimSpace(row.Kind))
	if kind == "" {
		kind = model.ApiTokenKindService
	}

	scope := strings.TrimSpace(row.Scope)
	if scope == "" {
		scope = model.ApiScopeAdmin
	} else if !model.IsKnownApiScope(scope) {
		return nil, errors.New("unknown API token scope")
	}

	if kind == model.ApiTokenKindDelegated {
		if row.SubjectAdminId == nil || *row.SubjectAdminId <= 0 {
			return nil, errors.New("delegated API token is missing subject admin")
		}
		var user model.User
		if err := db.Where("id = ?", *row.SubjectAdminId).First(&user).Error; err != nil {
			return nil, errors.New("delegated API token subject admin not found")
		}
		if user.Status != "" && user.Status != model.AdminStatusActive {
			return nil, errors.New("delegated API token subject admin is disabled")
		}
		if err := EnforceLimitedAdminFeatures(&user); err != nil {
			return nil, err
		}
		var scopes []string
		if strings.TrimSpace(row.ScopesJSON) != "" {
			if err := json.Unmarshal([]byte(row.ScopesJSON), &scopes); err != nil {
				return nil, errors.New("invalid delegated API token scopes")
			}
		}
		if len(scopes) == 0 {
			return nil, errors.New("delegated API token has no scopes")
		}
		return &ApiTokenAuthResult{
			TokenId:   row.Id,
			TokenName: row.Name,
			Kind:      kind,
			Scope:     model.ApiScopeAdmin,
			Scopes:    scopes,
			Subject:   &user,
		}, nil
	}

	return &ApiTokenAuthResult{
		TokenId:   row.Id,
		TokenName: row.Name,
		Kind:      model.ApiTokenKindService,
		Scope:     scope,
		Scopes:    []string{"*"},
	}, nil
}
