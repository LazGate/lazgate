package cascade

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"
)

// Use protobuf's wire decoder without materializing millions of message objects.
// Country entries reference the immutable downloaded buffer; strings are produced
// only for countries actually used by the routing configuration.
type geoField struct {
	number protowire.Number
	kind   protowire.Type
	bytes  []byte
	value  uint64
}

func consumeGeoField(data []byte) (geoField, []byte, error) {
	num, kind, n := protowire.ConsumeTag(data)
	if n < 0 {
		return geoField{}, nil, protowire.ParseError(n)
	}
	data = data[n:]
	f := geoField{number: num, kind: kind}
	switch kind {
	case protowire.BytesType:
		f.bytes, n = protowire.ConsumeBytes(data)
	case protowire.VarintType:
		f.value, n = protowire.ConsumeVarint(data)
	default:
		n = protowire.ConsumeFieldValue(num, kind, data)
	}
	if n < 0 {
		return f, nil, protowire.ParseError(n)
	}
	return f, data[n:], nil
}

func (db *geoDatabase) indexCountries() error {
	for data := db.raw; len(data) > 0; {
		f, rest, err := consumeGeoField(data)
		if err != nil {
			return err
		}
		data = rest
		if f.number != 1 {
			continue
		}
		if f.kind != protowire.BytesType {
			return errors.New("invalid GeoIP entry type")
		}
		code, reverse, err := geoCountryHeader(f.bytes)
		if err != nil {
			return err
		}
		isCountry := countryCode.MatchString(code)
		count, err := walkGeoCIDRs(f.bytes, isCountry, nil)
		if err != nil {
			return fmt.Errorf("GeoIP country %s: %w", code, err)
		}
		if !isCountry {
			continue
		}
		if _, exists := db.countries[code]; exists || reverse || count == 0 {
			return fmt.Errorf("invalid GeoIP country %s", code)
		}
		db.countries[code] = f.bytes
	}
	return nil
}

func geoCountryHeader(data []byte) (code string, reverse bool, err error) {
	for len(data) > 0 {
		var f geoField
		f, data, err = consumeGeoField(data)
		if err != nil {
			return
		}
		switch f.number {
		case 1:
			if f.kind != protowire.BytesType || !utf8.Valid(f.bytes) {
				return "", false, errors.New("invalid GeoIP country code")
			}
			code = strings.ToUpper(string(f.bytes))
		case 2:
			if f.kind != protowire.BytesType {
				return "", false, errors.New("invalid GeoIP CIDR type")
			}
		case 3:
			if f.kind != protowire.VarintType {
				return "", false, errors.New("invalid GeoIP reverse match type")
			}
			reverse = f.value != 0
		}
	}
	return
}

func walkGeoCIDRs(data []byte, validate bool, visit func(netip.Prefix)) (int, error) {
	count := 0
	for len(data) > 0 {
		f, rest, err := consumeGeoField(data)
		if err != nil {
			return 0, err
		}
		data = rest
		if f.number != 2 {
			continue
		}
		if f.kind != protowire.BytesType {
			return 0, errors.New("invalid GeoIP CIDR type")
		}
		p, err := decodeGeoCIDR(f.bytes, validate)
		if err != nil {
			return 0, err
		}
		count++
		if visit != nil {
			visit(p)
		}
	}
	return count, nil
}

func decodeGeoCIDR(data []byte, validate bool) (netip.Prefix, error) {
	var ip []byte
	var bits uint64
	for len(data) > 0 {
		f, rest, err := consumeGeoField(data)
		if err != nil {
			return netip.Prefix{}, err
		}
		data = rest
		switch f.number {
		case 1:
			if f.kind != protowire.BytesType {
				return netip.Prefix{}, errors.New("invalid GeoIP address type")
			}
			ip = f.bytes
		case 2:
			if f.kind != protowire.VarintType {
				return netip.Prefix{}, errors.New("invalid GeoIP prefix type")
			}
			bits = f.value
		}
	}
	if !validate {
		return netip.Prefix{}, nil
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok || addr.Is4In6() || bits == 0 || bits > uint64(addr.BitLen()) {
		return netip.Prefix{}, errors.New("invalid GeoIP CIDR")
	}
	p := netip.PrefixFrom(addr, int(bits))
	if p != p.Masked() {
		return netip.Prefix{}, errors.New("non-canonical GeoIP CIDR")
	}
	return p, nil
}

func (db *geoDatabase) countryNetworks(code string) ([]string, error) {
	data, exists := db.countries[code]
	if !exists {
		return nil, fmt.Errorf("GeoIP database has no country %s", code)
	}
	if networks, exists := db.networks[code]; exists {
		return networks, nil
	}
	var networks []string
	_, err := walkGeoCIDRs(data, true, func(p netip.Prefix) { networks = append(networks, p.String()) })
	if err != nil {
		return nil, err
	}
	slices.Sort(networks)
	networks = slices.Compact(networks)
	db.networks[code] = networks
	return networks, nil
}
