package subscriptions

import (
	"encoding/hex"
	"errors"
	"net/url"
	"strings"

	"laz/internal/server/common/subcode"
)

// Published v1 codes are permanent. Protocol 0 selects a single connection.
var applications = map[byte]string{
	'a': "happ-subscription", 'b': "hiddify-subscription", 'c': "clash-mi-config",
	'd': "karing-config", 'e': "sing-box-config", 'f': "v2box-config",
}
var protocols = map[byte]string{'0': "", '1': "hysteria2", '2': "amneziawg", '3': combinedProtocol}

func registryCode(registry map[byte]string, value string) byte {
	for code, name := range registry {
		if name == value {
			return code
		}
	}
	return 0
}

type Link struct {
	Code, Representation, Protocol, Profile string
	Rules                                   bool
}

func validProfile(s string) bool {
	return s != "" && s != "." && s != ".." && len(s) <= 1024 && !strings.ContainsAny(s, "/\\\x00\r\n")
}

func (e Export) SubscriptionPath(code, protocol, profile string) (string, error) {
	app := registryCode(applications, GroupRepresentationID(e.ID))
	proto := registryCode(protocols, protocol)
	if profile == "" {
		profile = "all"
	}
	if !subcode.Valid(code) || app == 0 || proto == 0 || !validProfile(profile) || app == 'b' && profile != "all" {
		return "", errors.New("invalid subscription parameters")
	}
	path := "/s/" + string([]byte{'1', app, proto}) + code + "/" + url.PathEscape(profile)
	if app == 'c' {
		path += "?overwrite=false"
	}
	return path, nil
}

// ParseLink consumes a URL.Path (already unescaped once). Karing lowercases
// remote rule URLs, so their two case-sensitive fields travel as hex.
func ParseLink(path string) (Link, bool) {
	var l Link
	rest, ok := strings.CutPrefix(path, "/s/")
	head, tail, slash := strings.Cut(rest, "/")
	if !ok || !slash || len(head) < 4 || head[0] != '1' {
		return l, false
	}
	l.Representation = applications[head[1]]
	l.Protocol, ok = protocols[head[2]]
	if !ok || l.Representation == "" {
		return l, false
	}
	l.Code = head[3:]
	profile, file, rules := strings.Cut(tail, "/")
	if rules {
		if l.Representation != "karing-config" || !strings.HasPrefix(file, "lazgate-") || !strings.HasSuffix(file, ".json") || strings.Contains(file, "/") || len(l.Code) > 46 || len(profile) > 2048 {
			return l, false
		}
		code, err := hex.DecodeString(l.Code)
		slug, e := hex.DecodeString(profile)
		if err != nil || e != nil {
			return l, false
		}
		l.Code, profile, l.Rules = string(code), string(slug), true
	}
	if !subcode.Valid(l.Code) || !validProfile(profile) {
		return l, false
	}
	if head[1] == 'b' {
		if profile != "all" {
			return l, false
		}
		profile = ""
	}
	l.Profile = profile
	return l, true
}
