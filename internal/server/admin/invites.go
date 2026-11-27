package admin

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/apperrors"
	"laz/internal/server/common/model"
)

type EnrollAdminInput struct {
	InviteToken string
	InviteCode  string
	Login       string
	DisplayName string
	Password    string
}

func EnrollAdmin(st InviteStore, auth *Authenticator, input EnrollAdminInput) (LoginResult, model.AdminInvite, error) {
	token, err := accesstoken.Parse(input.InviteToken)
	if err != nil || token.IsZero() {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invite is invalid or expired"}
	}
	invite, err := st.GetAdminInviteByTokenHash(token.Hash())
	if err != nil || invite.Status != model.AdminInviteStatusActive || !time.Now().UTC().Before(invite.ExpiresAt) {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invite is invalid or expired"}
	}
	codeHash := digest.Sum256([]byte(normalizeInviteCode(input.InviteCode)))
	if subtle.ConstantTimeCompare(invite.CodeHash[:], codeHash[:]) != 1 {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invite code is invalid"}
	}
	login := strings.TrimSpace(input.Login)
	if login == "" {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Invalid, Message: "login is required"}
	}
	if _, err := st.FindActiveAdminIdentityByLogin(login); err == nil {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Conflict, Message: "admin login already exists"}
	}
	if err := ValidateAdminPassword(login, input.Password); err != nil {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Invalid, Message: err.Error()}
	}
	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		displayName = login
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(strings.TrimSpace(input.Password)), bcrypt.DefaultCost)
	if err != nil {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Internal, Message: "failed to hash password"}
	}
	identity, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: login, DisplayName: displayName, Status: model.StatusActive, MustChangePassword: false, VerifiedAt: time.Now().UTC()})
	if err != nil {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Conflict, Message: "admin login already exists"}
	}
	if _, err := st.CreateAuthCredential(model.AuthCredential{IdentityID: identity.ID, Type: model.AuthCredentialTypePassword, SecretHash: string(hash), Status: model.StatusActive}); err != nil {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Internal, Message: "failed to create credential"}
	}
	if _, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: identity.ID, Role: invite.Role, Status: model.StatusActive}); err != nil {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Internal, Message: "failed to create admin profile"}
	}
	if _, err := st.MarkAdminInviteUsed(invite.ID, identity.ID); err != nil {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Internal, Message: "failed to mark invite used"}
	}
	result, err := auth.IssueSession(identity)
	if err != nil {
		return LoginResult{}, model.AdminInvite{}, apperrors.Failure{Kind: apperrors.Internal, Message: "failed to issue session"}
	}
	return result, invite, nil
}

type CreatedAdminInvite struct {
	Invite model.AdminInvite
	Token  accesstoken.Token
	Code   string
}

func CreateAdminInvite(st InviteStore, role model.AdminRole, ttl time.Duration, note string, invitedByID util.UUID, invitedByLogin string) (CreatedAdminInvite, error) {
	token, err := accesstoken.New()
	if err != nil {
		return CreatedAdminInvite{}, err
	}
	code, err := newInviteCode()
	if err != nil {
		return CreatedAdminInvite{}, err
	}
	codeHash := digest.Sum256([]byte(code))
	invite, err := st.CreateAdminInvite(model.AdminInvite{TokenHash: token.Hash(), CodeHash: codeHash, Role: role, Status: model.AdminInviteStatusActive, ExpiresAt: time.Now().UTC().Add(ttl), InvitedByIdentityID: invitedByID, InvitedByLoginSnapshot: invitedByLogin, Note: note})
	if err != nil {
		return CreatedAdminInvite{}, err
	}
	return CreatedAdminInvite{Invite: invite, Token: token, Code: code}, nil
}

func newInviteCode() (string, error) {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	value := uint64(0)
	for _, b := range raw {
		value = (value << 8) | uint64(b)
	}
	value %= 1000000000000
	return fmt.Sprintf("%04d-%04d-%04d", value/100000000, (value/10000)%10000, value%10000), nil
}

func normalizeInviteCode(value string) string {
	return strings.ToUpper(strings.TrimSpace(value))
}
