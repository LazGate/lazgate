package native

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	awgconfig "laz/internal/common/protocol/amnezia/config"
	"strings"
)

type InterfaceConfig struct {
	Timings                map[string]string
	RandomTrailers         bool
	DisableCookies         bool
	PrivateKey             string
	HeaderProtectionKey    string
	ContentPaddingAddition string
	ListenPort             int
	JC                     int
	JMin                   int
	JMax                   int
	S1                     int
	S2                     int
	S3                     int
	S4                     int
	H1                     string
	H2                     string
	H3                     string
	H4                     string
	I1                     string
	I2                     string
	I3                     string
	I4                     string
	I5                     string
}

// InterfaceCommand carries validated native parameters, without host-network policy.
type InterfaceCommand struct{ config InterfaceConfig }

func (c *Client) PrepareInterface(config InterfaceConfig) (InterfaceCommand, error) {
	if config.H1 == "" {
		config.H1 = "1"
	}
	if config.H2 == "" {
		config.H2 = "2"
	}
	if config.H3 == "" {
		config.H3 = "3"
	}
	if config.H4 == "" {
		config.H4 = "4"
	}
	if err := awgconfig.Validate([4]string{config.H1, config.H2, config.H3, config.H4}, [5]string{config.I1, config.I2, config.I3, config.I4, config.I5}, config.ContentPaddingAddition, config.Timings); err != nil {
		return InterfaceCommand{}, err
	}
	if strings.TrimSpace(config.PrivateKey) == "" {
		return InterfaceCommand{}, errors.New("interface private key is required")
	}
	if err := awgconfig.ValidateHeaderProtectionKey(config.HeaderProtectionKey); err != nil || config.HeaderProtectionKey == "" || strings.ContainsAny(config.PrivateKey, "\r\n\x00") {
		return InterfaceCommand{}, errors.New("interface header protection key must be a base64-encoded 32-byte key and private key must be single-line")
	}
	if err := awgconfig.ValidateHeaderProtectionPadding(true, [4]int{config.S1, config.S2, config.S3, config.S4}); err != nil {
		return InterfaceCommand{}, errors.New("interface S1-S4 must be at least 12 with header protection")
	}
	return InterfaceCommand{config: config}, nil
}

func (c *Client) SetInterfaceConfig(ctx context.Context, command InterfaceCommand) error {
	config := command.config
	if err := awgconfig.ValidatePort(config.ListenPort); err != nil {
		return errors.New("interface listen port must be between 1 and 65535")
	}
	dir, err := newPrivateKeyTmpfsDir()
	if err != nil {
		return err
	}
	args := []string{"listen-port", fmt.Sprintf("%d", config.ListenPort),
		"jc", fmt.Sprintf("%d", config.JC),
		"jmin", fmt.Sprintf("%d", config.JMin),
		"jmax", fmt.Sprintf("%d", config.JMax),
		"s1", fmt.Sprintf("%d", config.S1),
		"s2", fmt.Sprintf("%d", config.S2),
		"s3", fmt.Sprintf("%d", config.S3),
		"s4", fmt.Sprintf("%d", config.S4),
		"h1", config.H1,
		"h2", config.H2,
		"h3", config.H3,
		"h4", config.H4,
	}
	for index, value := range []string{config.I1, config.I2, config.I3, config.I4, config.I5} {
		args = append(args, fmt.Sprintf("i%d", index+1), value)
	}
	args = append(args, "content-padding-addition", defaultParameter(config.ContentPaddingAddition), "random-trailers", awgconfig.FormatBool(config.RandomTrailers), "disable-cookies", awgconfig.FormatBool(config.DisableCookies))
	for _, key := range awgconfig.Timings {
		args = append(args, timingFlag(key), defaultParameter(config.Timings[key]))
	}
	argv := []string{"sh", "-ceu", interfaceConfigStdinScript, "sh", c.awgBinary, fmt.Sprint(c.useSudo), c.iface, dir}
	argv = append(argv, args...)
	_, err = c.runtime.Run(ctx, argv, []byte(strings.TrimSpace(config.PrivateKey)+"\n"+config.HeaderProtectionKey+"\n"), config.PrivateKey, config.HeaderProtectionKey)
	if err != nil {
		return &InterfaceApplyError{Err: err}
	}
	return nil
}

func defaultParameter(value string) string {
	if value == "" || value == "(off)" {
		return "0"
	}
	return value
}

func timingFlag(key string) string {
	switch key {
	case "RekeyAfterTime":
		return "rekey-after-time"
	case "RekeyTimeout":
		return "rekey-timeout"
	case "RejectAfterTime":
		return "reject-after-time"
	case "KeepaliveTimeout":
		return "keepalive-timeout"
	default:
		return "max-handshake-attempts"
	}
}

func newPrivateKeyTmpfsDir() (string, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", fmt.Errorf("generate private key tmpfs directory ID: %w", err)
	}
	return keyTmpfsPrefix + hex.EncodeToString(id), nil
}
