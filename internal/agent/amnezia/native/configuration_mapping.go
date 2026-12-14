package native

import (
	"bytes"
	"errors"
	"fmt"
	"gopkg.in/ini.v1"
	"strings"
)

var snapshotOptions = ini.LoadOptions{
	AllowNonUniqueSections: true, AllowShadows: true, AllowDuplicateShadowValues: true,
	IgnoreInlineComment: true, IgnoreContinuation: true, PreserveSurroundedQuote: true,
	KeyValueDelimiters: "=",
}

func parseSnapshot(raw []byte) (*ini.File, error) {
	cfg, err := ini.LoadSources(snapshotOptions, raw)
	if err != nil {
		return nil, errors.New("invalid native AWG snapshot INI")
	}
	interfaces, err := cfg.SectionsByName("Interface")
	if err != nil || len(interfaces) != 1 {
		return nil, errors.New("native AWG snapshot must contain one Interface section")
	}
	interfaceKeys := strings.Fields("PrivateKey ListenPort FwMark Jc Jmin Jmax S1 S2 S3 S4 H1 H2 H3 H4 I1 I2 I3 I4 I5 HeaderProtectionKey ContentPaddingAddition RekeyAfterTime RekeyTimeout RejectAfterTime KeepaliveTimeout MaxHandshakeAttempts RandomTrailers DisableCookies")
	peerKeys := strings.Fields("PublicKey PresharedKey AllowedIPs Endpoint PersistentKeepalive AdvancedSecurity")
	for _, section := range cfg.Sections() {
		var allowed []string
		switch section.Name() {
		case ini.DefaultSection:
			if len(section.Keys()) != 0 {
				return nil, errors.New("native AWG snapshot has keys outside a section")
			}
			continue
		case "Interface":
			allowed = interfaceKeys
		case "Peer":
			allowed = peerKeys
		default:
			return nil, errors.New("native AWG snapshot has an unsupported section")
		}
		for _, key := range section.Keys() {
			found := false
			for _, name := range allowed {
				if key.Name() == name {
					found = true
					break
				}
			}
			if !found {
				return nil, errors.New("native AWG snapshot contains a non-native setting")
			}
			for _, value := range key.ValueWithShadows() {
				if err := singleLine(value); err != nil {
					return nil, err
				}
			}
		}
	}
	return cfg, nil
}

// Keep native values literal (not INI-quoted), including AWG I1-I5 expressions.
func encodeSnapshot(cfg *ini.File) []byte {
	var out bytes.Buffer
	for _, section := range cfg.Sections() {
		if section.Name() == ini.DefaultSection {
			continue
		}
		fmt.Fprintf(&out, "[%s]\n", section.Name())
		for _, key := range section.Keys() {
			values := key.ValueWithShadows()
			if len(values) == 0 {
				values = []string{""}
			}
			for _, value := range values {
				if section.Name() == "Interface" && emptyInstruction(key.Name(), value) {
					continue
				}
				fmt.Fprintf(&out, "%s = %s\n", key.Name(), value)
			}
		}
		out.WriteByte('\n')
	}
	return out.Bytes()
}

func singleLine(values ...string) error {
	for _, value := range values {
		if strings.ContainsAny(value, "\r\n\x00") {
			return errors.New("native AWG config values must be single-line")
		}
	}
	return nil
}

// awg showconf emits unset instructions that awg setconf cannot read back.
func emptyInstruction(key, value string) bool {
	return len(key) == 2 && key[0] == 'I' && key[1] >= '1' && key[1] <= '5' && strings.TrimSpace(value) == ""
}

// Keep awg-quick hooks, comments and peer sections byte-for-byte.
func cleanBootInstructions(raw []byte) []byte {
	var out bytes.Buffer
	inInterface := false
	for _, line := range bytes.SplitAfter(raw, []byte("\n")) {
		text := strings.TrimSpace(string(line))
		if strings.HasPrefix(text, "[") {
			inInterface = text == "[Interface]"
		}
		if key, value, ok := strings.Cut(text, "="); inInterface && ok && emptyInstruction(strings.TrimSpace(key), value) {
			continue
		}
		out.Write(line)
	}
	return out.Bytes()
}
