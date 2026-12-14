package firewall

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// InspectUFWPolicy reads the rules installed through the UFW CLI and the
// active filter tables. Its raw output is for the planner, not the GUI.
const InspectUFWPolicy = InspectUFW + `set -eu
test "$ufw_state" != absent || exit 0
` + inspectUFWRuleTables

// InspectActiveUFWPolicy skips dormant configuration during normal installation.
const InspectActiveUFWPolicy = InspectUFW + `set -eu
test "$ufw_state" = active || exit 0
` + inspectUFWRuleTables

const InspectPublicIPv6 = `ufw_addresses6=$(ip -6 -o address show scope global)
ufw_global6=$(printf '%s\n' "$ufw_addresses6" | awk 'NF && $2 != "awg0" && $2 != "masque0" && $2 != "lz-awg-out"')
if test -n "$ufw_global6"; then printf '%s\n' 'GLOBAL6: yes'; else printf '%s\n' 'GLOBAL6: no'; fi
`

const inspectUFWRuleTables = `test "$(id -u)" = 0 || { echo 'UFW policy inspection requires root' >&2; exit 1; }
` + InspectPublicIPv6 + `ufw_ipv6=$(awk -F= '/^[[:space:]]*IPV6[[:space:]]*=/ {gsub(/[[:space:]]/, "", $2); print $2}' /etc/default/ufw)
case "$ufw_ipv6" in yes|no) ;; *) echo 'Cannot determine UFW IPv6 support from /etc/default/ufw' >&2; exit 1;; esac
printf 'IPV6: %s\n' "$ufw_ipv6"
for chain in INPUT OUTPUT FORWARD; do
 policy=$(awk -F= -v key="DEFAULT_${chain}_POLICY" '$1 ~ ("^[[:space:]]*" key "[[:space:]]*$") {gsub(/[[:space:]"]/, "", $2); gsub(sprintf("%c", 39), "", $2); print $2}' /etc/default/ufw)
 case "$policy" in ACCEPT|DROP|REJECT) ;; *) echo "Cannot determine UFW default $chain policy" >&2; exit 1;; esac
 printf '%s: %s\n' "$chain" "$policy"
done
printf '%s\n' '--- config'
sha256sum /etc/default/ufw /etc/ufw/ufw.conf /etc/ufw/before.rules /etc/ufw/after.rules
for path in /etc/ufw/before6.rules /etc/ufw/after6.rules /etc/ufw/before.init /etc/ufw/after.init /etc/ufw/sysctl.conf; do
 if test -e "$path" || test -L "$path"; then
  sha256sum "$path"
 fi
done
printf '%s\n' '--- live4'
iptables -w 5 -S
printf '%s\n' '--- saved4'
cat /etc/ufw/user.rules
if test "$ufw_ipv6" = yes; then
 printf '%s\n' '--- live6'
 ip6tables -w 5 -S
 printf '%s\n' '--- saved6'
 cat /etc/ufw/user6.rules
fi
printf '%s\n' '--- end'
`

type UFWMode string

const (
	UFWAbsent   UFWMode = "absent"
	UFWInactive UFWMode = "inactive"
	UFWActive   UFWMode = "active"
)

type familyPolicy struct {
	defaults   map[Direction]string
	live       []filterRule
	saved      []filterRule
	fileDigest [32]byte
}

type UFWPolicy struct {
	ConfiguredDefaults map[Direction]string
	Mode               UFWMode
	IPv6               bool
	GlobalIPv6         bool
	Fingerprint        [32]byte
	families           map[Family]familyPolicy
}

// ParseUFWPolicy rejects truncated reports and distinguishes an unavailable
// family from a disabled UFW installation.
func ParseUFWPolicy(raw string) (UFWPolicy, error) {
	header, body, _ := strings.Cut(raw, "\n")
	result := UFWPolicy{Mode: UFWMode(strings.TrimPrefix(header, "UFW: ")), Fingerprint: sha256.Sum256([]byte(strings.TrimRight(raw, "\n") + "\n"))}
	switch result.Mode {
	case UFWAbsent:
		if header == "UFW: "+string(result.Mode) && strings.TrimSpace(body) == "" {
			return result, nil
		}
	case UFWActive, UFWInactive:
		if result.Mode == UFWInactive && header == "UFW: inactive" && strings.TrimSpace(body) == "" {
			return result, nil
		}
		if header != "UFW: "+string(result.Mode) {
			break
		}
		global6, body, _ := strings.Cut(body, "\n")
		if global6 != "GLOBAL6: yes" && global6 != "GLOBAL6: no" {
			break
		}
		result.GlobalIPv6 = global6 == "GLOBAL6: yes"
		ipv6, sections, _ := strings.Cut(body, "\n")
		if ipv6 != "IPV6: yes" && ipv6 != "IPV6: no" {
			break
		}
		result.IPv6 = ipv6 == "IPV6: yes"
		result.ConfiguredDefaults = make(map[Direction]string)
		for _, direction := range []Direction{Incoming, Outgoing, Routed} {
			prefix := rootChain(direction) + ": "
			if !strings.HasPrefix(sections, prefix) {
				continue
			}
			var value string
			value, sections, _ = strings.Cut(strings.TrimPrefix(sections, prefix), "\n")
			switch value {
			case "ACCEPT", "DROP", "REJECT":
				result.ConfiguredDefaults[direction] = value
			default:
				return UFWPolicy{}, fmt.Errorf("invalid configured UFW %s policy", rootChain(direction))
			}
		}
		result.families = make(map[Family]familyPolicy)
		// Some UFW versions end user.rules at COMMIT without a final LF.
		// Restore only the report boundary, keeping the raw fingerprint and
		// the exact bytes of each saved file for the pre-write digest check.
		boundaries := map[Family]string{IPv4: "end"}
		if result.IPv6 {
			boundaries[IPv4], boundaries[IPv6] = "live6", "end"
		}
		missingLF := make(map[Family]bool)
		sections = strings.TrimSuffix(sections, "\n") + "\n"
		for family, next := range boundaries {
			marker := "--- " + next + "\n"
			if before, after, found := strings.Cut(sections, "\nCOMMIT"+marker); found {
				missingLF[family] = true
				sections = before + "\nCOMMIT\n" + marker + after
			}
		}
		parts := strings.Split("\n"+sections, "\n--- ")
		expected := []string{"config", "live4", "saved4"}
		if result.IPv6 {
			expected = append(expected, "live6", "saved6")
		}
		if len(parts) != len(expected)+2 || parts[0] != "" || strings.TrimSpace(parts[len(parts)-1]) != "end" {
			break
		}
		for i, name := range expected {
			if !strings.HasPrefix(parts[i+1], name+"\n") {
				return UFWPolicy{}, fmt.Errorf("invalid UFW policy section %s", name)
			}
		}
		if err := validateUFWConfigChecksums(strings.TrimPrefix(parts[1], "config\n")); err != nil {
			return UFWPolicy{}, err
		}
		for i := 1; i < len(expected); i += 2 {
			family := IPv4
			if i != 1 {
				family = IPv6
			}
			live, defaults, err := parseFilterRules(family, parts[i+1], false)
			if err != nil {
				return UFWPolicy{}, err
			}
			saved, _, err := parseFilterRules(family, parts[i+2], true)
			if err != nil {
				return UFWPolicy{}, err
			}
			// Netfilter can represent a terminal UFW REJECT via a chain
			// rather than the root policy. Neither a persistent restriction
			// nor a stricter running kernel should be treated as allow.
			if configuredOutput := result.ConfiguredDefaults[Outgoing]; configuredOutput != "" && configuredOutput != "ACCEPT" {
				defaults[Outgoing] = configuredOutput
			}
			_, savedText, _ := strings.Cut(parts[i+2], "\n")
			if !missingLF[family] {
				savedText += "\n"
			}
			result.families[family] = familyPolicy{
				defaults: defaults, live: live, saved: saved,
				fileDigest: sha256.Sum256([]byte(savedText)),
			}
		}
		return result, nil
	}
	return UFWPolicy{}, fmt.Errorf("invalid or incomplete UFW policy report")
}

func validateUFWConfigChecksums(raw string) error {
	required := map[string]bool{
		"/etc/default/ufw": true, "/etc/ufw/ufw.conf": true, "/etc/ufw/before.rules": true, "/etc/ufw/after.rules": true,
	}
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return fmt.Errorf("invalid UFW configuration checksum")
		}
		digest, err := hex.DecodeString(fields[0])
		if err != nil || len(digest) != sha256.Size {
			return fmt.Errorf("invalid UFW configuration checksum")
		}
		delete(required, fields[1])
	}
	if len(required) != 0 {
		return fmt.Errorf("incomplete UFW configuration checksums")
	}
	return nil
}

// RestrictedOutput reports whether any enabled family has a default
// policy which requires an explicit egress rule for new connections.
func (p UFWPolicy) RestrictedOutput() bool {
	if p.Mode != UFWActive {
		return false
	}
	for _, family := range p.families {
		if family.defaults[Outgoing] != "ACCEPT" {
			return true
		}
	}
	return false
}

// HasRuleTables reports whether the observation includes a rule inventory.
func (p UFWPolicy) HasRuleTables() bool { return len(p.families) > 0 }

// RuleFileDigest binds an operation to the exact persistent rules it planned.
func (p UFWPolicy) RuleFileDigest(family Family) ([32]byte, bool) {
	policy, ok := p.families[family]
	return policy.fileDigest, ok
}

type disposition string

const (
	nativePath         disposition = "native"
	alreadyAllowed     disposition = "external-cli-allow"
	missingAllow       disposition = "needs-allow"
	conflictingRule    disposition = "conflict"
	defaultAllows      disposition = "default-allows"
	configurationDrift disposition = "rule-drift"
	presenceDrift      disposition = "rule-presence-drift"
	outgoingPolicy     disposition = "outgoing-policy"
	unavailableIP      disposition = "unavailable-family"
)

type PlanEntry struct {
	Requirement
	Disposition disposition `json:"disposition"`
	Detail      string      `json:"detail"`
}

// AllowArguments returns a candidate for a missing rule. A candidate still
// needs effective packet path validation before it can be applied.
func (p PlanEntry) AllowArguments() ([]string, error) {
	if p.Disposition != missingAllow {
		return nil, nil
	}
	return AllowArguments(p.Flow)
}

func (p PlanEntry) NeedsAllow() bool { return p.Disposition == missingAllow }

// IsAllowPresent reports an explicit CLI allow visible in the observed policy.
func (p PlanEntry) IsAllowPresent() bool { return p.Disposition == alreadyAllowed }

// NeedsRecovery permits consulting durable ownership intent, never adding a
// new permission or accepting an unverified external rule.
func (p PlanEntry) NeedsRecovery() bool { return p.Disposition == presenceDrift }

func (p PlanEntry) Blocked() bool {
	switch p.Disposition {
	case conflictingRule, configurationDrift, presenceDrift, outgoingPolicy, unavailableIP:
		return true
	}
	return false
}

// PlanUFW estimates idempotent requirements for inspection. An external CLI
// allow is evidence from both rule representations, subject to packet path
// verification before a mutating adapter can use the plan.
func PlanUFW(policy UFWPolicy, requirements []Requirement) ([]PlanEntry, error) {
	requirements, err := Requirements(requirements)
	if err != nil {
		return nil, err
	}
	if policy.Mode != UFWAbsent && policy.Mode != UFWInactive && policy.Mode != UFWActive {
		return nil, fmt.Errorf("UFW policy mode is unknown")
	}
	out := make([]PlanEntry, 0, len(requirements))
	for _, req := range requirements {
		entry := PlanEntry{Requirement: req, Disposition: nativePath, Detail: "штатный путь без активного UFW"}
		if policy.Mode == UFWActive || policy.Mode == UFWInactive && policy.families != nil {
			family, known := policy.families[req.Family]
			if !known {
				entry.Disposition = unavailableIP
				entry.Detail = "семейство выключено в конфигурации UFW"
			} else {
				if policy.Mode == UFWInactive {
					// Plan dormant permissions from their persistent representation.
					// Never infer future OUTPUT policy from the disabled kernel.
					family.live = family.saved
					family.defaults = policy.ConfiguredDefaults
				}
				entry.Disposition, entry.Detail = family.plan(req.Flow)
				if policy.Mode == UFWInactive {
					switch entry.Disposition {
					case alreadyAllowed:
						entry.Detail = "подходящее разрешение найдено в сохранённых правилах UFW"
					case defaultAllows:
						entry.Detail = "сохранённая политика OUTPUT ACCEPT; требуется проверка пути после включения"
					}
				}
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

// PlanActivation allows a missing outbound permission only for a single
// declared destination and transport port. Unbounded requirements, such as a
// download that may redirect, still require adequate existing policy.
func PlanActivation(policy UFWPolicy, requirements []Requirement) ([]PlanEntry, error) {
	entries, err := PlanUFW(policy, requirements)
	if err != nil {
		return nil, err
	}
	for i, entry := range entries {
		if entry.Disposition != outgoingPolicy || entry.Direction != Outgoing || entry.Port == 0 ||
			!entry.Destination.IsSingleIP() || policy.Mode != UFWInactive ||
			policy.ConfiguredDefaults[Outgoing] == "" {
			continue
		}
		entries[i].Disposition = missingAllow
		entries[i].Detail = "требуется постоянное исходящее разрешение для указанного адреса и порта"
	}
	return entries, nil
}

func (p familyPolicy) plan(flow Flow) (disposition, string) {
	root := rootChain(flow.Direction)
	if conflict := p.checkHooks(flow); conflict != "" {
		return conflictingRule, "возможен конфликт с правилом hook UFW: " + conflict
	}
	for _, rule := range p.live {
		if rule.chain != root || !rule.matchesNewPacket(flow) {
			continue
		}
		switch rule.action {
		case "DROP", "REJECT":
			if rule.action == "DROP" && rule.awgGeoIP && (flow.Direction == Incoming || flow.Direction == Routed && rule.Input == flow.Input) {
				// Amnezia's destination ACL stays ahead of UFW on awg0.
				// A later UFW permission does not supersede it.
				continue
			}
			return conflictingRule, "возможен конфликт с прямым правилом " + rule.description()
		case "ACCEPT":
			if rule.nativeVPNAllow {
				continue
			}
			return configurationDrift, "прямое разрешение вне UFW CLI требует проверки порядка правил: " + rule.description()
		case "", "LOG", "NFLOG":
		case "LZ_MASQUE_IN", "LZ_MASQUE_FWD":
			expected := "INPUT"
			if rule.action == "LZ_MASQUE_FWD" {
				expected = "FORWARD"
			}
			if root != expected || rule.raw != "-A "+root+" -j "+rule.action {
				return configurationDrift, "unexpected MASQUE firewall jump"
			}
			for _, member := range p.live {
				if member.chain == rule.action && !member.nativeVPNAllow {
					return conflictingRule, "unrecognized MASQUE firewall rule: " + member.description()
				}
			}
		case "LZC_GUARD_IN", "LZC_GUARD_OUT":
			if rule.action == "LZC_GUARD_IN" && flow.Direction != Routed ||
				rule.action == "LZC_GUARD_OUT" && flow.Direction != Outgoing {
				return configurationDrift, "неожиданный переход в защиту каскада: " + rule.description()
			}
		default:
			prefix := "ufw-"
			if flow.Family == IPv6 {
				prefix = "ufw6-"
			}
			known := false
			for _, hook := range []string{"before-logging-", "before-", "after-", "after-logging-", "reject-", "track-"} {
				known = known || rule.action == prefix+hook+strings.ToLower(root)
			}
			if !known {
				return configurationDrift, "неизвестный переход в пути пакета требует проверки: " + rule.description()
			}
		}
	}
	saved, conflict := checkUserChain(p.saved, flow)
	if conflict != "" {
		return conflictingRule, "постоянное правило " + conflict
	}
	live, conflict := checkUserChain(p.live, flow)
	if conflict != "" {
		return conflictingRule, "действующее правило " + conflict
	}
	if live != saved {
		return presenceDrift, "сохранённые и действующие разрешения UFW расходятся"
	}
	if live {
		return alreadyAllowed, "подходящее внешнее разрешение найдено в UFW CLI и в действующих правилах"
	}
	if flow.Direction == Outgoing {
		if p.defaults[Outgoing] == "" {
			return outgoingPolicy, "не удалось определить политику OUTPUT"
		}
		if p.defaults[Outgoing] != "ACCEPT" {
			return outgoingPolicy, "политика OUTPUT " + p.defaults[Outgoing] + "; требуется явное исходящее разрешение"
		}
		return defaultAllows, "действующая политика OUTPUT ACCEPT; требуется проверка пути"
	}
	return missingAllow, "требуется проверка и постоянное разрешение UFW"
}

func (p familyPolicy) checkHooks(flow Flow) string {
	before := ufwHookChain(flow.Family, flow.Direction, "before")
	after := ufwHookChain(flow.Family, flow.Direction, "after")
	beforeLogging := ufwHookChain(flow.Family, flow.Direction, "before-logging")
	afterLogging := ufwHookChain(flow.Family, flow.Direction, "after-logging")
	for _, rule := range p.live {
		if (rule.chain != before && rule.chain != after && rule.chain != beforeLogging && rule.chain != afterLogging) ||
			!rule.matchesNewPacket(flow) {
			continue
		}
		switch rule.action {
		case "", "ACCEPT", "LOG", "NFLOG":
			continue
		}
		switch rule.raw {
		case "-A " + before + " -j " + cliChain(flow.Family, flow.Direction),
			"-A ufw-after-input -m addrtype --dst-type BROADCAST -j ufw-skip-to-policy-input":
			continue
		case "-A ufw-before-input -j ufw-not-local":
			if conflict := p.checkLocalInput(flow); conflict != "" {
				return conflict
			}
			continue
		case "-A " + before + " -m rt --rt-type 0 -j DROP":
			if flow.Family == IPv6 {
				// UFW drops deprecated IPv6 routing headers independently of CLI rules.
				continue
			}
		}
		return rule.description()
	}
	return ""
}

func (p familyPolicy) checkLocalInput(flow Flow) string {
	for _, rule := range p.live {
		if rule.chain != "ufw-not-local" || !rule.matchesNewPacket(flow) {
			continue
		}
		switch rule.raw {
		case "-A ufw-not-local -m addrtype --dst-type LOCAL -j RETURN":
			return ""
		case "-A ufw-not-local -m addrtype --dst-type MULTICAST -j RETURN",
			"-A ufw-not-local -m addrtype --dst-type BROADCAST -j RETURN":
			continue
		}
		switch rule.action {
		case "", "LOG", "NFLOG":
		default:
			return rule.description()
		}
	}
	return "не подтверждён проход через ufw-not-local для локального адреса"
}

type filterRule struct {
	raw string
	Flow
	action          string
	chain           string
	extra           bool
	ports           []portInterval
	establishedOnly bool
	awgGeoIP        bool
	nativeVPNAllow  bool
}

func rootChain(dir Direction) string {
	switch dir {
	case Incoming:
		return "INPUT"
	case Outgoing:
		return "OUTPUT"
	case Routed:
		return "FORWARD"
	}
	return ""
}

func cliChain(f Family, dir Direction) string {
	name := string(dir)
	switch dir {
	case Incoming:
		name = "input"
	case Outgoing:
		name = "output"
	case Routed:
		name = "forward"
	}
	if f == IPv6 {
		return "ufw6-user-" + name
	}
	return "ufw-user-" + name
}

// Address the UFW hook chains whose rules are independent of CLI ownership.
func ufwHookChain(family Family, direction Direction, hook string) string {
	name := strings.ToLower(rootChain(direction))
	prefix := "ufw-"
	if family == IPv6 {
		prefix = "ufw6-"
	}
	return prefix + hook + "-" + name
}

func checkUserChain(rules []filterRule, flow Flow) (bool, string) {
	chain := cliChain(flow.Family, flow.Direction)
	var restricted string
	for _, rule := range rules {
		if chain != rule.chain || !rule.overlaps(flow) || rule.establishedOnly {
			continue
		}
		switch rule.action {
		case "DROP", "REJECT":
			return false, rule.description()
		case "ACCEPT":
			if rule.covers(flow) {
				return true, ""
			}
			if flow.Direction != Outgoing && restricted == "" {
				restricted = "новое разрешение расширяет область существующего: " + rule.description()
			}
		case "", "LOG", "NFLOG":
			// Non-terminating rules do not change the path to the candidate.
		default:
			// UFW implements LIMIT as a jump. Unknown jumps and RETURN
			// may also reject traffic or bypass a rule appended here.
			return false, fmt.Sprintf("с ограничением или переходом %s", rule.description())
		}
	}
	return false, restricted
}

func (r filterRule) matchesNewPacket(f Flow) bool {
	return r.overlaps(f) && !r.establishedOnly && (r.Input != "lo" || f.Input == "lo") && (r.Output != "lo" || f.Output == "lo")
}

func (r filterRule) overlaps(f Flow) bool {
	return overlapsPrefix(r.Source, f.Source) && overlapsPrefix(r.Destination, f.Destination) &&
		(r.Transport == "" || f.Transport == "" || r.Transport == f.Transport) &&
		(f.Port == 0 || r.matchesPort(f.Port)) &&
		overlapsInterface(r.Input, f.Input) && overlapsInterface(r.Output, f.Output)
}

func (r filterRule) covers(f Flow) bool {
	return !r.extra && containsPrefix(r.Source, f.Source) && containsPrefix(r.Destination, f.Destination) &&
		(r.Transport == "" || r.Transport == f.Transport) &&
		(len(r.ports) == 0 || f.Port != 0 && r.matchesPort(f.Port)) &&
		(r.Input == "" || r.Input == f.Input) && (r.Output == "" || r.Output == f.Output)
}

func (r filterRule) matchesPort(port uint16) bool {
	for _, span := range r.ports {
		if span.low <= port && port <= span.high {
			return true
		}
	}
	return len(r.ports) == 0
}

func (r filterRule) description() string {
	label := fmt.Sprintf("%s %s (%s)", r.action, r.Flow, r.chain)
	if len(r.ports) == 0 {
		return label
	}
	var ports []string
	for _, span := range r.ports {
		if span.low == span.high {
			ports = append(ports, strconv.Itoa(int(span.low)))
		} else {
			ports = append(ports, fmt.Sprintf("%d:%d", span.low, span.high))
		}
	}
	return label + " port " + strings.Join(ports, ",")
}

func overlapsPrefix(a, b netip.Prefix) bool {
	return !a.IsValid() || !b.IsValid() || a.Overlaps(b)
}

func containsPrefix(a, b netip.Prefix) bool {
	return !a.IsValid() || b.IsValid() && a.Bits() <= b.Bits() && a.Contains(b.Addr())
}

func overlapsInterface(a, b string) bool {
	return a == "" || b == "" || a == b || strings.HasSuffix(a, "+") && strings.HasPrefix(b, strings.TrimSuffix(a, "+"))
}

func parseFilterRules(family Family, text string, saved bool) ([]filterRule, map[Direction]string, error) {
	defaults := map[Direction]string{}
	chains := map[string]Direction{
		cliChain(family, Incoming): Incoming,
		cliChain(family, Outgoing): Outgoing,
		cliChain(family, Routed):   Routed,
	}
	policies := map[string]Direction{"INPUT": Incoming, "OUTPUT": Outgoing, "FORWARD": Routed}
	if !saved {
		chains["LZ_MASQUE_IN"] = Incoming
		chains["LZ_MASQUE_FWD"] = Routed
		for _, direction := range policies {
			for _, hook := range []string{"before-logging", "before", "after", "after-logging"} {
				chains[ufwHookChain(family, direction, hook)] = direction
			}
		}
		if family == IPv4 {
			chains["ufw-not-local"] = Incoming
		}
	}
	var rules []filterRule
	inFilter := !saved
	var complete bool
	scan := bufio.NewScanner(strings.NewReader(text))
	for scan.Scan() {
		line := scan.Text()
		if saved && strings.HasPrefix(line, "*") {
			inFilter = line == "*filter"
		}
		if saved && line == "COMMIT" {
			complete = complete || inFilter
			inFilter = false
		}
		if !inFilter {
			continue
		}
		// The first three fields are always unquoted. Parse the remainder
		// only for the CLI chains, whose comments may contain spaces.
		args := strings.Fields(line)
		if len(args) < 3 {
			continue
		}
		if args[0] == "-P" && !saved {
			if d, ok := policies[args[1]]; ok {
				if args[2] != "ACCEPT" && args[2] != "DROP" {
					return nil, nil, fmt.Errorf("unknown IPv%d %s policy", family, d)
				}
				defaults[d] = args[2]
			}
		}
		direction, ok := chains[args[1]]
		if !ok && !saved {
			direction, ok = policies[args[1]]
		}
		if args[0] != "-A" || !ok {
			continue
		}
		rule, err := parseFilterRule(family, direction, line)
		if err != nil {
			return nil, nil, fmt.Errorf("cannot parse IPv%d rule in %s: %w", family, args[1], err)
		}
		rules = append(rules, rule)
	}
	if err := scan.Err(); err != nil {
		return nil, nil, err
	}
	if saved && !complete {
		return nil, nil, fmt.Errorf("incomplete saved IPv%d filter table", family)
	}
	if !saved && len(defaults) != 3 {
		return nil, nil, fmt.Errorf("incomplete IPv%d filter policies", family)
	}
	return rules, defaults, nil
}

func parseFilterRule(family Family, direction Direction, line string) (filterRule, error) {
	args, err := ruleWords(line)
	if err != nil {
		return filterRule{}, err
	}
	r := filterRule{Flow: Flow{Family: family, Direction: direction}, chain: args[1], raw: line}
	if len(args) == 15 && args[2] == "-i" && args[3] == "awg0" &&
		args[4] == "-m" && args[5] == "set" && args[6] == "--match-set" &&
		args[8] == "dst" && args[9] == "-m" && args[10] == "comment" &&
		args[11] == "--comment" && args[12] == "lazgate-awg-geoip" && args[13] == "-j" && args[14] == "DROP" {
		r.awgGeoIP = true
	}
	inverted := false
	for i := 2; i < len(args); i++ {
		flag := args[i]
		if flag == "!" {
			inverted = true
			r.extra = true
			continue
		}
		if !strings.HasPrefix(flag, "-") {
			r.extra = true
			continue
		}
		if i+1 == len(args) || flag != "--comment" && strings.HasPrefix(args[i+1], "-") {
			r.extra = true
			continue
		}
		i++
		arg := args[i]
		switch flag {
		case "-p", "--protocol":
			if !inverted && arg != "all" {
				r.Transport = Transport(arg)
			}
		case "-s", "--source", "-d", "--destination":
			if inverted {
				break
			}
			prefix, e := parseRulePrefix(arg)
			if e != nil {
				return filterRule{}, e
			}
			if prefix.Bits() == 0 {
				prefix = netip.Prefix{}
			}
			if flag == "-s" || flag == "--source" {
				r.Source = prefix
			} else {
				r.Destination = prefix
			}
		case "-i", "--in-interface":
			if !inverted {
				r.Input = arg
			}
		case "-o", "--out-interface":
			if !inverted {
				r.Output = arg
			}
		case "--dport", "--destination-port", "--dports":
			if !inverted {
				ports, ok := parsePortIntervals(arg)
				if !ok {
					r.extra = true
				} else {
					r.ports = ports
				}
			}
		case "-j", "--jump", "-g", "--goto":
			r.action = arg
		case "--comment", "--reject-with":
		case "--ctstate", "--state":
			if !inverted && onlyEstablishedState(arg) {
				r.establishedOnly = true
			}
			r.extra = true
		case "-m", "--match":
			if arg != "tcp" && arg != "udp" && arg != "comment" && arg != "multiport" {
				r.extra = true
			}
		default:
			r.extra = true
		}
		inverted = false
	}
	if r.action == "ACCEPT" {
		args := append([]string(nil), args[2:len(args)-2]...)
		iface := "masque0"
		if r.chain == "INPUT" || r.chain == "FORWARD" {
			iface = "awg0"
			marker := "-m comment --comment lazgate-awg"
			text := " " + strings.Join(args, " ") + " "
			if !strings.Contains(text, " "+marker+" ") {
				return r, nil
			}
			args = strings.Fields(strings.Replace(text, " "+marker+" ", " ", 1))
		}
		switch r.chain {
		case "INPUT", "LZ_MASQUE_IN":
			if len(args) == 6 && args[0] == "-p" && (args[1] == "udp" || r.chain == "LZ_MASQUE_IN" && args[1] == "tcp") && args[2] == "-m" && args[3] == args[1] && args[4] == "--dport" {
				n, e := strconv.ParseUint(args[5], 10, 16)
				r.nativeVPNAllow = e == nil && n != 0
			}
		case "FORWARD", "LZ_MASQUE_FWD":
			// iptables -S emits the network prefix before the interface.
			if len(args) == 4 && args[0] == "-s" && r.Source.IsValid() && args[2] == "-i" && args[3] == iface {
				r.nativeVPNAllow = true
			}
			if len(args) == 8 && args[0] == "-d" && r.Destination.IsValid() && args[2] == "-o" && args[3] == iface && args[4] == "-m" && args[5] == "conntrack" && args[6] == "--ctstate" && (args[7] == "ESTABLISHED,RELATED" || args[7] == "RELATED,ESTABLISHED") {
				r.nativeVPNAllow = true
			}
		}
	}
	return r, nil
}

// These selectors cannot match a new flow. Any other conntrack state
// remains a possible match.
func onlyEstablishedState(raw string) bool {
	for _, state := range strings.Split(raw, ",") {
		if state != "ESTABLISHED" && state != "RELATED" && state != "INVALID" {
			return false
		}
	}
	return true
}

func parseRulePrefix(v string) (netip.Prefix, error) {
	if addr, err := netip.ParseAddr(v); err == nil {
		return netip.PrefixFrom(addr, addr.BitLen()), nil
	}
	prefix, err := netip.ParsePrefix(v)
	if err != nil {
		return netip.Prefix{}, err
	}
	return prefix.Masked(), nil
}

type portInterval struct {
	low, high uint16
}

func parsePortIntervals(arg string) ([]portInterval, bool) {
	var ports []portInterval
	for _, item := range strings.Split(arg, ",") {
		lo, hi, rangePort := strings.Cut(item, ":")
		if !rangePort {
			hi = lo
		}
		low, e1 := strconv.ParseUint(lo, 10, 16)
		high, e2 := strconv.ParseUint(hi, 10, 16)
		if e1 != nil || e2 != nil || high < low {
			return nil, false
		}
		ports = append(ports, portInterval{low: uint16(low), high: uint16(high)})
	}
	return ports, true
}

// iptables-save quotes comments and escapes quotes and backslashes inside
// them. Treat each such argument as opaque text.
func ruleWords(line string) ([]string, error) {
	var words []string
	var word strings.Builder
	var quoted, escaped, started bool
	for _, ch := range line {
		switch {
		case escaped:
			word.WriteRune(ch)
			escaped = false
		case ch == '\\':
			escaped, started = true, true
		case ch == '"':
			quoted, started = !quoted, true
		case (ch == ' ' || ch == '\t') && !quoted:
			if started {
				words = append(words, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteRune(ch)
			started = true
		}
	}
	if escaped || quoted {
		return nil, fmt.Errorf("unterminated quoted argument")
	}
	if started {
		words = append(words, word.String())
	}
	return words, nil
}

// InspectUFWFingerprint repeats the same observation without printing the
// actual rules. Capture and check the script before starting the hash command.
const InspectUFWFingerprint = fingerprintStart + InspectUFWPolicy + fingerprintEnd
const InspectActiveUFWFingerprint = fingerprintStart + InspectActiveUFWPolicy + fingerprintEnd

const fingerprintStart = `set -eu
ufw_report=$(sh <<'LAZGATE_UFW_REPORT'
`
const fingerprintEnd = `LAZGATE_UFW_REPORT
)
printf '%s\n' "$ufw_report" | sha256sum
`

// NewPackagePolicy describes the package defaults reviewed before installation.
// Callers must inspect the real package before accepting or enabling these rules.
func NewPackagePolicy(publicIPv6 bool) UFWPolicy {
	return UFWPolicy{Mode: UFWInactive, IPv6: true, GlobalIPv6: publicIPv6,
		ConfiguredDefaults: map[Direction]string{Incoming: "DROP", Outgoing: "ACCEPT", Routed: "DROP"},
		families:           map[Family]familyPolicy{IPv4: {}, IPv6: {}}}
}
