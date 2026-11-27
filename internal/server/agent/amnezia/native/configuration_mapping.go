package native

import (
	"fmt"
	"strconv"

	ini "gopkg.in/ini.v1"
)

// ConfigurationDocument hides INI syntax from the installation scenario.
type ConfigurationDocument struct{ values map[string]string }

func DecodeConfiguration(raw string) (ConfigurationDocument, error) {
	file, err := ini.LoadSources(ini.LoadOptions{AllowNonUniqueSections: true, IgnoreInlineComment: true, IgnoreContinuation: true, KeyValueDelimiters: "="}, []byte(raw))
	if err != nil {
		return ConfigurationDocument{}, &ConfigurationDecodeError{"invalid installer configuration"}
	}
	sections, err := file.SectionsByName("Interface")
	if err != nil || len(sections) != 1 {
		return ConfigurationDocument{}, &ConfigurationDecodeError{"installer must define one Interface section"}
	}
	return ConfigurationDocument{sections[0].KeysHash()}, nil
}

func (c ConfigurationDocument) Matches(address string, port int) bool {
	return c.values["ListenPort"] == strconv.Itoa(port) && c.values["Address"] == address
}

type InterfaceIdentity struct {
	PrivateKey, HeaderProtectionKey, ContentPaddingAddition string
	MTU                                                     int
}

func (c ConfigurationDocument) Identity(defaultMTU int) InterfaceIdentity {
	mtu := defaultMTU
	if c.values["MTU"] != "" {
		mtu, _ = strconv.Atoi(c.values["MTU"])
	}
	return InterfaceIdentity{c.values["PrivateKey"], c.values["HeaderProtectionKey"], c.values["ContentPaddingAddition"], mtu}
}

func (c ConfigurationDocument) CPSDisabled() bool {
	for _, key := range []string{"I1", "I2", "I3", "I4", "I5"} {
		if c.values[key] != "" {
			return false
		}
	}
	return true
}

type InterfaceParameters struct {
	H1, H2, H3, H4                 string
	JC, JMin, JMax, S1, S2, S3, S4 int
}

func (c ConfigurationDocument) Parameters() (InterfaceParameters, error) {
	p := InterfaceParameters{H1: c.values["H1"], H2: c.values["H2"], H3: c.values["H3"], H4: c.values["H4"]}
	for name, target := range map[string]*int{"Jc": &p.JC, "Jmin": &p.JMin, "Jmax": &p.JMax, "S1": &p.S1, "S2": &p.S2, "S3": &p.S3, "S4": &p.S4} {
		var err error
		*target, err = strconv.Atoi(c.values[name])
		if err != nil {
			return p, fmt.Errorf("invalid %s", name)
		}
	}
	return p, nil
}
