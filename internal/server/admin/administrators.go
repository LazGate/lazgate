package admin

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"laz/internal/common/util"
	"laz/internal/server/common/apperrors"
	"laz/internal/server/common/model"
)

func preventLastActiveOwner(st AdministratorStore, targetID util.UUID, targetRole model.AdminRole, identityStatus model.Status, profileStatus model.Status) error {
	if targetRole == model.AdminRoleOwner && identityStatus == model.StatusActive && profileStatus == model.StatusActive {
		return nil
	}
	activeOwners := 0
	for _, item := range st.ListAdminIdentityProfiles() {
		if item.Identity.ID == targetID {
			item.Profile.Role = targetRole
			item.Identity.Status = identityStatus
			item.Profile.Status = profileStatus
		}
		if item.Profile.Role == model.AdminRoleOwner && item.Identity.Status == model.StatusActive && item.Profile.Status == model.StatusActive {
			activeOwners++
		}
	}
	if activeOwners == 0 {
		return errors.New("cannot remove the last active owner")
	}
	return nil
}

func ValidAdminRole(role model.AdminRole) bool {
	return role == model.AdminRoleOwner || role == model.AdminRoleAdmin || role == model.AdminRoleViewer
}

type UpdateAdminInput struct {
	Role        *string
	Status      *string
	DisplayName *string
}

func UpdateAdministrator(st AdministratorStore, identity model.AuthIdentity, profile model.AdminProfile, input UpdateAdminInput) (model.AdminIdentityProfile, error) {
	unlock := st.LockAdminAuth()
	defer unlock()
	var err error
	identity, err = st.GetAuthIdentity(identity.ID)
	if err != nil {
		return model.AdminIdentityProfile{}, err
	}
	profile, err = st.GetAdminProfile(identity.ID)
	if err != nil {
		return model.AdminIdentityProfile{}, err
	}
	if input.Role != nil {
		role := model.AdminRole(strings.TrimSpace(*input.Role))
		if !ValidAdminRole(role) {
			return model.AdminIdentityProfile{}, apperrors.Failure{Kind: apperrors.Invalid, Message: "invalid role"}
		}
		profile.Role = role
	}
	if input.Status != nil {
		status := model.Status(strings.TrimSpace(*input.Status))
		if status != model.StatusActive && status != model.StatusDeleted {
			return model.AdminIdentityProfile{}, apperrors.Failure{Kind: apperrors.Invalid, Message: "invalid status"}
		}
		identity.Status = status
		profile.Status = status
	}
	if input.DisplayName != nil {
		identity.DisplayName = strings.TrimSpace(*input.DisplayName)
	}
	if err := preventLastActiveOwner(st, identity.ID, profile.Role, identity.Status, profile.Status); err != nil {
		return model.AdminIdentityProfile{}, apperrors.Failure{Kind: apperrors.Invalid, Message: err.Error()}
	}
	updatedIdentity, err := st.UpdateAuthIdentity(identity)
	if err != nil {
		return model.AdminIdentityProfile{}, apperrors.Failure{Kind: apperrors.Internal, Message: "failed to update admin identity"}
	}
	updatedProfile, err := st.UpdateAdminProfile(profile)
	if err != nil {
		return model.AdminIdentityProfile{}, apperrors.Failure{Kind: apperrors.Internal, Message: "failed to update admin profile"}
	}
	_ = st.RevokeAuthSessionsByIdentityID(identity.ID)
	return model.AdminIdentityProfile{Identity: updatedIdentity, Profile: updatedProfile}, nil
}

func ChangeOwnAdminPassword(st PasswordChangeStore, identity model.AuthIdentity, currentPassword, newPassword string, sessionID util.UUID) (bool, error) {
	unlock := st.LockAdminAuth()
	defer unlock()
	credential, err := st.GetAuthCredential(identity.ID, model.AuthCredentialTypePassword)
	if err != nil {
		return false, apperrors.Failure{Kind: apperrors.NotFound, Message: "credential not found"}
	}
	if bcrypt.CompareHashAndPassword([]byte(credential.SecretHash), []byte(currentPassword)) != nil {
		return false, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "current password is invalid"}
	}
	if err := ValidateAdminPassword(identity.Login, newPassword); err != nil {
		return false, apperrors.Failure{Kind: apperrors.Invalid, Message: err.Error()}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(strings.TrimSpace(newPassword)), bcrypt.DefaultCost)
	if err != nil {
		return false, err
	}
	if err := st.SetAdminPassword(identity.ID, string(hash), false, sessionID); err != nil {
		return false, apperrors.Failure{Kind: apperrors.Internal, Message: "failed to change password and revoke sessions"}
	}
	return !sessionID.IsZero(), nil
}

func ResetAdminPassword(st PasswordResetStore, identity model.AuthIdentity) (string, error) {
	unlock := st.LockAdminAuth()
	defer unlock()
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	password := base64.RawURLEncoding.EncodeToString(random[:]) + "aA1!"
	hash, err := bcrypt.GenerateFromPassword([]byte(strings.TrimSpace(password)), bcrypt.DefaultCost)
	if err != nil {
		return "", apperrors.Failure{Kind: apperrors.Internal, Message: "failed to hash password"}
	}
	if err := st.SetAdminPassword(identity.ID, string(hash), true, util.UUID{}); err != nil {
		return "", apperrors.Failure{Kind: apperrors.Internal, Message: "failed to reset password and revoke sessions"}
	}
	return password, nil
}
