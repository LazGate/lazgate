package hysteriasettings

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	digest "laz/internal/common/digest"
	hy2config "laz/internal/common/protocol/hysteria/config"
	hy2masquerade "laz/internal/common/protocol/hysteria/masquerade"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	profiles "laz/internal/server/subscriptions"
)

type Input struct {
	FileSetID    digest.SHA256    `json:"file_set_id"`
	Version      int64            `json:"config_version_ms"`
	EndpointHost string           `json:"endpoint_host"`
	EndpointPort int              `json:"endpoint_port"`
	Settings     hy2config.Config `json:"settings"`
}
type View struct {
	Input
	ManagedCascade  *ManagedCascadeView     `json:"managed_cascade,omitempty"`
	FileSet         *hy2masquerade.Manifest `json:"file_set,omitempty"`
	AppliedVersion  int64                   `json:"applied_config_version_ms"`
	ErrorID         util.UUID               `json:"config_error_id"`
	ObfsPasswordSet bool                    `json:"obfs_password_set"`
}
type Store interface {
	GetHysteriaFileSetManifest(digest.SHA256) (string, error)
	GetNode(util.UUID) (model.Node, error)
	GetHysteria2NodeConfig(util.UUID) (model.Hysteria2NodeConfig, error)
	UpdateHysteria2NodeConfig(model.Hysteria2NodeConfig, int64, []model.IssuedConfig, *provisioning.NetworkSettings) error
	ListHysteria2ConfigSources(util.UUID) ([]model.Hysteria2ConfigSource, error)
}

type ValidationError struct{ Message string }

func (e ValidationError) Error() string { return e.Message }

func Settings(c model.Hysteria2NodeConfig) (hy2config.Config, error) {
	if c.SettingsJSON == "" {
		return hy2config.Config{}, errors.New("Hysteria settings snapshot is missing")
	}
	return hy2config.Decode(c.SettingsJSON)
}

func OutgoingIPv6Enabled(c model.Hysteria2NodeConfig) bool {
	settings, err := Settings(c)
	if err != nil {
		return false
	}
	if len(settings.Outbounds) == 0 {
		return true
	}
	for _, out := range settings.Outbounds {
		if out.Type == "direct" && out.Mode != "4" {
			return true
		}
	}
	return false
}
func Public(st Store, c model.Hysteria2NodeConfig) (View, error) {
	s, e := Settings(c)
	if e != nil {
		return View{}, e
	}
	set := s.Obfs.Password != ""
	s.Obfs.Password = ""
	for i := range s.Outbounds {
		s.Outbounds[i].Password = ""
	}
	// URLs may contain proxy credentials; those are preserved when unchanged, not exposed.
	for i := range s.Outbounds {
		if s.Outbounds[i].Type == "http" {
			s.Outbounds[i].URL = redactURL(s.Outbounds[i].URL)
		}
	}
	s.Masquerade.URL = redactURL(s.Masquerade.URL)
	view := View{Input: Input{FileSetID: c.MasqueradeFileSetID, Version: c.ConfigVersionMS, EndpointHost: c.EndpointHost, EndpointPort: c.EndpointPort, Settings: s}, AppliedVersion: c.AppliedConfigVersionMS, ErrorID: c.ConfigErrorID, ObfsPasswordSet: set}
	if !c.MasqueradeFileSetID.IsZero() {
		raw, err := st.GetHysteriaFileSetManifest(c.MasqueradeFileSetID)
		if err != nil {
			return view, err
		}
		view.FileSet = &hy2masquerade.Manifest{}
		if err = json.Unmarshal([]byte(raw), view.FileSet); err != nil {
			return view, err
		}
	}
	return view, nil
}

func PrepareFiles(st interface {
	GetHysteriaFileSetManifest(digest.SHA256) (string, error)
}, id digest.SHA256, c *hy2config.Config) error {
	if id.IsZero() {
		if c.Masquerade.Type == "file" && c.Masquerade.Dir == "" {
			return hy2masquerade.ErrMissingIndex
		}
		return nil
	}
	raw, err := st.GetHysteriaFileSetManifest(id)
	if err != nil {
		return errors.New("Набор файлов недоступен. Загрузите его заново")
	}
	if c.Masquerade.Type == "file" {
		var manifest hy2masquerade.Manifest
		if err := json.Unmarshal([]byte(raw), &manifest); err != nil {
			return errors.New("Не удалось прочитать список файлов набора")
		}
		paths := make([]string, 0, len(manifest.Files))
		for _, file := range manifest.Files {
			paths = append(paths, file.Path)
		}
		if err := hy2masquerade.RequireIndex(paths); err != nil {
			return err
		}
	}
	c.Masquerade.Dir = filepath.Join(hy2masquerade.ManagedDirectory, id.String())
	return nil
}

func Candidate(st Store, c model.Hysteria2NodeConfig, in Input) (model.Hysteria2NodeConfig, error) {
	for _, o := range in.Settings.Outbounds {
		if o.Name == CascadeOutbound {
			return c, ValidationError{"Имя выхода зарезервировано каскадом"}
		}
	}
	if err := PrepareFiles(st, in.FileSetID, &in.Settings); err != nil {
		return c, err
	}
	if !hy2config.Domain(in.EndpointHost) || in.EndpointPort < 1 || in.EndpointPort > 65535 {
		return c, errors.New("Укажите корректный публичный домен и порт 1–65535")
	}
	previous, err := Settings(c)
	if err != nil {
		return c, err
	}
	if in.Settings.Masquerade.Type == "file" && in.FileSetID.IsZero() && (!c.MasqueradeFileSetID.IsZero() || previous.Masquerade.Type != "file" || in.Settings.Masquerade.Dir != previous.Masquerade.Dir) {
		return c, ValidationError{"Загрузите файлы или ZIP для маскировки"}
	}
	if in.Settings.Obfs.Password == "" {
		in.Settings.Obfs.Password = previous.Obfs.Password
	}
	for i := range in.Settings.Outbounds {
		for _, old := range previous.Outbounds {
			if old.Name == in.Settings.Outbounds[i].Name && old.Type == in.Settings.Outbounds[i].Type {
				if in.Settings.Outbounds[i].Password == "" {
					in.Settings.Outbounds[i].Password = old.Password
				}
				in.Settings.Outbounds[i].URL = restoreURL(in.Settings.Outbounds[i].URL, old.URL)
			}
		}
	}
	in.Settings.Masquerade.URL = restoreURL(in.Settings.Masquerade.URL, previous.Masquerade.URL)
	// Keep Docker/internal port mapping unless the externally visible port changes.
	if in.EndpointPort != c.EndpointPort {
		in.Settings.ListenPort = in.EndpointPort
	} else {
		in.Settings.ListenPort = previous.ListenPort
	}
	if err := hy2config.Validate(in.Settings); err != nil {
		return c, err
	}
	raw, err := json.Marshal(in.Settings)
	if err != nil {
		return c, err
	}
	c.EndpointHost = in.EndpointHost
	c.EndpointPort = in.EndpointPort
	c.SettingsJSON = string(raw)
	c.MasqueradeFileSetID = in.FileSetID
	c.ObfsEnabled = in.Settings.Obfs.Type != "off"
	c.ObfsType = in.Settings.Obfs.Type
	c.ObfsPassword = in.Settings.Obfs.Password
	c.MasqueradeURL = ""
	if in.Settings.Masquerade.Type == "proxy" {
		c.MasqueradeURL = redactURL(in.Settings.Masquerade.URL)
	}
	c.ConfigVersionMS = max(time.Now().UnixMilli(), in.Version+1)
	c.ConfigErrorID = util.UUID{}
	c.UpdatedAt = time.Now().UTC()
	return c, nil
}

func Publish(st Store, c model.Hysteria2NodeConfig, expected int64, network *provisioning.NetworkSettings) error {
	node, err := st.GetNode(c.NodeID)
	if err != nil {
		return err
	}
	sources, err := st.ListHysteria2ConfigSources(c.NodeID)
	if err != nil {
		return err
	}
	issued := profiles.Hysteria(node, c, sources)
	return st.UpdateHysteria2NodeConfig(c, expected, issued, network)
}
