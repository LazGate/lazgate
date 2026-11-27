package native

import (
	"encoding/json"
	"errors"
	"gopkg.in/yaml.v3"
	hy2config "laz/internal/common/protocol/hysteria/config"
	hy2web "laz/internal/common/protocol/hysteria/web"
)

// ConfigurationDocument retains unknown native fields when rendering updated settings.
// Callers retain the original bytes separately for byte-exact rollback.
type ConfigurationDocument struct {
	values              map[string]any
	MasqueradeDirectory string
	ACME                bool
	CertificatePath     string
}

func DecodeConfiguration(raw []byte) (ConfigurationDocument, error) {
	var c ConfigurationDocument
	if err := yaml.Unmarshal(raw, &c.values); err != nil {
		return c, err
	}
	if c.values == nil {
		return c, errors.New("empty Hysteria configuration")
	}
	if masq, ok := c.values["masquerade"].(map[string]any); ok {
		if file, ok := masq["file"].(map[string]any); ok {
			c.MasqueradeDirectory, _ = file["dir"].(string)
		}
	}
	_, c.ACME = c.values["acme"]
	tls, _ := c.values["tls"].(map[string]any)
	c.CertificatePath, _ = tls["cert"].(string)
	return c, nil
}

func (c ConfigurationDocument) Render(settings hy2config.Config, domain string, managed bool) ([]byte, error) {
	copyBytes, err := json.Marshal(c.values)
	if err != nil {
		return nil, err
	}
	var values map[string]any
	if err = json.Unmarshal(copyBytes, &values); err != nil {
		return nil, err
	}
	c.values = values
	overlay, err := hy2config.ReadCascade(c.values)
	if err != nil {
		return nil, err
	}
	if err = hy2config.StripCascade(c.values); err != nil {
		return nil, err
	}
	current, err := hy2web.Runtime(settings, c.values, domain, managed)
	if err != nil {
		return nil, err
	}
	// JSON normalization retains camelCase keys in YAML.
	encoded, err := json.Marshal(current)
	if err != nil {
		return nil, err
	}
	var normalized map[string]any
	if err = json.Unmarshal(encoded, &normalized); err != nil {
		return nil, err
	}
	if err = hy2config.MergeCascade(normalized, overlay); err != nil {
		return nil, err
	}
	return yaml.Marshal(normalized)
}
