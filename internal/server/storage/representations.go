package store

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"laz/internal/server/common/encryption"

	"laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

func (s *SQLStore) GetMasqueConnectionMaterial(id util.UUID) (model.MasqueConnectionMaterial, error) {
	m := model.MasqueConnectionMaterial{ConnectionID: id}
	var public string
	err := s.queryRow(`select password_encrypted,password_hash,public_key_spki,certificate_encrypted,private_key_encrypted from masque_connection_materials where connection_id=?`, id).Scan(&m.Password, &m.PasswordHash, &public, &m.CertificatePEM, &m.PrivateKeyPEM)
	if err != nil {
		return m, convertErr(err)
	}
	m.PublicKeySPKI, err = base64.StdEncoding.DecodeString(public)
	return m, err
}
func (s *SecureStore) GetMasqueConnectionMaterial(id util.UUID) (model.MasqueConnectionMaterial, error) {
	m, err := s.inner.GetMasqueConnectionMaterial(id)
	if err != nil {
		return m, err
	}
	for _, v := range []*string{&m.Password, &m.CertificatePEM, &m.PrivateKeyPEM} {
		if err = s.decrypt(v); err != nil {
			return model.MasqueConnectionMaterial{}, err
		}
	}
	return m, nil
}

// The primary key arbitrates concurrent first exports. Losers read the winner's
// encrypted data.
func (s *SecureStore) AppleRepresentationData(id util.UUID) (model.AppleRepresentationData, error) {
	decode := func(raw string) (model.AppleRepresentationData, error) {
		var data model.AppleRepresentationData
		if err := s.decrypt(&raw); err != nil {
			return data, err
		}
		err := json.Unmarshal([]byte(raw), &data)
		return data, err
	}
	read := func() (model.AppleRepresentationData, error) {
		var raw string
		err := s.inner.queryRow(`select data_encrypted from connection_representation_data where connection_id=? and representation=?`, id, "apple-relay").Scan(&raw)
		if err != nil {
			return model.AppleRepresentationData{}, convertErr(err)
		}
		return decode(raw)
	}
	data, err := read()
	if err == nil {
		return data, nil
	}
	if !errors.Is(err, storageerrors.ErrNotFound) {
		return data, err
	}
	data = model.AppleRepresentationData{ProfileUUID: id.Derive("apple-profile").String(), RelayUUID: id.Derive("apple-relay").String(), IdentityUUID: id.Derive("apple-identity").String()}
	if data.Password == "" {
		password, e := token.New()
		if e != nil {
			return data, e
		}
		data.Password = password.String()
	}
	raw, e := json.Marshal(data)
	if e != nil {
		return data, e
	}
	encrypted := string(raw)
	if e = s.encrypt(&encrypted); e != nil {
		return data, e
	}
	var saved string
	err = s.inner.queryRow(`insert into connection_representation_data(connection_id,representation,data_encrypted) values(?,?,?) on conflict(connection_id,representation) do nothing returning data_encrypted`, id, "apple-relay", encrypted).Scan(&saved)
	if errors.Is(convertErr(err), storageerrors.ErrNotFound) {
		// A concurrent creator won. DO NOTHING RETURNING yields no row.
		return read()
	}
	if err != nil {
		return model.AppleRepresentationData{}, err
	}
	return decode(saved)
}

func (s *SQLStore) AppleRepresentationData(id util.UUID) (model.AppleRepresentationData, error) {
	box := s.tokenBox
	if box == nil {
		var err error
		box, err = encryption.New("")
		if err != nil {
			return model.AppleRepresentationData{}, err
		}
	}
	return (&SecureStore{inner: s, box: box}).AppleRepresentationData(id)
}

func (s *SQLStore) GetRepresentationSettings(id util.UUID) (model.RepresentationSettings, error) {
	var v model.RepresentationSettings
	var kind model.NodeType
	err := s.queryRow(`select type from nodes where id=?`, id).Scan(&kind)
	if err != nil {
		return v, convertErr(err)
	}
	switch kind {
	case model.NodeTypeNativeHy2, model.NodeTypeNativeShoes:
		v.Protocol = model.ProtocolHysteria2
		var enabled int
		err = s.queryRow(`select obfs_enabled,obfs_type from hysteria2_node_configs where node_id=?`, id).Scan(&enabled, &v.ObfsType)
		v.ObfsEnabled = enabled != 0
	case model.NodeTypeNativeAmneziaWG:
		v.Protocol = model.ProtocolAmneziaWG
		var ipv6 int
		err = s.queryRow(`select content_padding_addition,timings_json,dns,client_route_allowed_ips,outgoing_ipv6,persistent_keepalive from amneziawg_node_configs where node_id=?`, id).Scan(&v.Amnezia.ContentPaddingAddition, &v.Amnezia.TimingsJSON, &v.Amnezia.DNS, &v.Amnezia.AllowedIPs, &ipv6, &v.Amnezia.PersistentKeepalive)
		v.Amnezia.OutgoingIPv6 = ipv6 != 0
	case model.NodeTypeNativeMasque:
		v.Protocol = model.ProtocolMasque
		err = s.queryRow(`select settings_encrypted from masque_node_configs where node_id=?`, id).Scan(&v.MasqueSettings)
	default:
		err = errors.New("unsupported protocol")
	}
	return v, convertErr(err)
}
func (s *SecureStore) GetRepresentationSettings(id util.UUID) (model.RepresentationSettings, error) {
	v, err := s.inner.GetRepresentationSettings(id)
	if err != nil {
		return v, err
	}
	if v.Protocol == model.ProtocolMasque {
		err = s.decrypt(&v.MasqueSettings)
	}
	return v, err
}
