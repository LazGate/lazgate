package settings

import (
	"golang.org/x/crypto/bcrypt"
	cfg "laz/internal/common/protocol/masque/config"
	"laz/internal/server/common/pki"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"time"
)

// NewMaterial is shared by connection creation and authentication-mode changes.
func NewMaterial(c model.MasqueNodeConfig, id util.UUID, password func() (string, error)) (model.MasqueConnectionMaterial, error) {
	m := model.MasqueConnectionMaterial{ConnectionID: id}
	settings, err := cfg.Decode([]byte(c.SettingsJSON))
	if err != nil {
		return m, err
	}
	if settings.AuthMode == cfg.Basic {
		m.Password, err = password()
		if err != nil {
			return m, err
		}
		hash, e := bcrypt.GenerateFromPassword([]byte(m.Password), bcrypt.DefaultCost)
		m.PasswordHash = string(hash)
		return m, e
	}
	now := time.Now()
	identity, err := pki.IssueClient(pki.Identity{CertificatePEM: c.ClientCAPEM, PrivateKeyPEM: c.ClientCAKeyPEM}, id.String(), now, now.AddDate(5, 0, 0))
	if err == nil {
		m.CertificatePEM, m.PrivateKeyPEM, m.PublicKeySPKI = identity.CertificatePEM, identity.PrivateKeyPEM, identity.PublicKeySPKI
	}
	return m, err
}
