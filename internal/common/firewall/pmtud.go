package firewall

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// PMTUDPath describes a related, unicast packet-size error after conntrack
// (including reverse NAT). Input and Output are the known packet interfaces.
type PMTUDPath struct {
	Direction Direction
	Input     string
	Output    string
}

type PMTUDObstruction struct {
	Path     PMTUDPath
	Rule     string
	Definite bool
}

type pmtudMatch uint8

const (
	pmtudNever pmtudMatch = iota
	pmtudMaybe
	pmtudAlways
)

type pmtudRule struct {
	chain  string
	number int
	words  []string
}

type pmtudVerdicts struct {
	pass, accept bool            // Pass returns to the caller, or falls through to the root policy.
	deny         map[string]bool // Value indicates an explicit match for this ICMP type.
}

// InspectPMTUD follows live xtables filter chains in traversal order. Unknown
// selectors branch rather than being assumed to match or supersede a later
// rule. Only a path with no possible acceptance is reported as blocked.
func InspectPMTUD(family Family, rules string, paths []PMTUDPath) ([]PMTUDObstruction, error) {
	chains := make(map[string][]pmtudRule)
	policies := make(map[string]string)
	for line := range strings.SplitSeq(rules, "\n") {
		if line == "" {
			continue
		}
		args, err := ruleWords(line)
		if err != nil || len(args) < 2 {
			return nil, fmt.Errorf("invalid IPv%d filter rule listing", family)
		}
		chain := args[1]
		switch args[0] {
		case "-A":
			chains[chain] = append(chains[chain], pmtudRule{chain, len(chains[chain]) + 1, args[2:]})
		case "-P":
			if len(args) != 3 || (args[2] != "ACCEPT" && args[2] != "DROP") {
				return nil, fmt.Errorf("invalid IPv%d filter policy in %s", family, chain)
			}
			policies[chain] = args[2]
		case "-N":
			if _, exists := chains[chain]; !exists {
				chains[chain] = nil
			}
		}
	}

	var out []PMTUDObstruction
	for _, path := range paths {
		root := rootChain(path.Direction)
		if policies[root] == "" {
			return nil, fmt.Errorf("missing IPv%d filter policy in %s", family, root)
		}
		memo := make(map[string]pmtudVerdicts)
		result := tracePMTUD(family, path, root, chains, memo)
		if result.pass {
			if policies[root] == "ACCEPT" {
				result.accept = true
			} else {
				result.deny["-P "+root+" DROP"] = false
			}
		}
		for rule, explicit := range result.deny {
			// A conditional generic rule (e.g. GeoIP or the policy behind
			// a rate-limited allow) is not evidence that PMTUD is disabled.
			if !result.accept || explicit {
				out = append(out, PMTUDObstruction{path, rule, !result.accept})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b PMTUDObstruction) int {
		if cmp := strings.Compare(string(a.Path.Direction), string(b.Path.Direction)); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Rule, b.Rule)
	})
	return out, nil
}

func tracePMTUD(family Family, path PMTUDPath, chain string, chains map[string][]pmtudRule, memo map[string]pmtudVerdicts) pmtudVerdicts {
	if result, ok := memo[chain]; ok {
		return result
	}
	// The kernel rejects chain loops. Keep traversal bounded even if the
	// supplied listing is malformed or incomplete.
	memo[chain] = pmtudVerdicts{accept: true}
	result := pmtudVerdicts{deny: make(map[string]bool)}
	next := true
	for _, rule := range chains[chain] {
		match, target, gotoChain, explicit := rule.match(family, path)
		if match == pmtudNever {
			continue
		}
		fallsThrough := false
		switch target {
		case "ACCEPT":
			result.accept = true
		case "DROP", "REJECT":
			result.deny[rule.description()] = explicit
		case "RETURN":
			result.pass = true
		case "QUEUE", "NFQUEUE":
			// Userspace determines the verdict.
			result.accept = true
		default:
			if _, ok := chains[target]; ok {
				sub := tracePMTUD(family, path, target, chains, memo)
				result.accept = result.accept || sub.accept
				for denial, typed := range sub.deny {
					result.deny[denial] = typed
				}
				if gotoChain {
					result.pass = result.pass || sub.pass
				} else {
					fallsThrough = sub.pass
				}
			} else {
				fallsThrough = true // For example, LOG or NFLOG.
			}
		}
		if match == pmtudAlways && !fallsThrough {
			next = false
			break
		}
	}
	result.pass = result.pass || next
	memo[chain] = result
	return result
}

func (r pmtudRule) description() string {
	words := []string{"-A", r.chain}
	for i := 0; i < len(r.words); i++ {
		word := r.words[i]
		if word == "--comment" && i+1 < len(r.words) {
			words = append(words, word, "<comment>")
			i++
		} else {
			words = append(words, word)
		}
	}
	return fmt.Sprintf("%s rule %d (%s)", r.chain, r.number, strings.Join(words, " "))
}

func (r pmtudRule) match(family Family, path PMTUDPath) (pmtudMatch, string, bool, bool) {
	match := pmtudAlways
	var target string
	var gotoChain, explicit, inverted bool
	for i := 0; i < len(r.words); i++ {
		flag := r.words[i]
		if flag == "!" {
			inverted = true
			continue
		}
		var value string
		if i+1 < len(r.words) && (flag == "--comment" || !strings.HasPrefix(r.words[i+1], "-") && r.words[i+1] != "!") {
			i++
			value = r.words[i]
		}
		current := pmtudMaybe
		switch flag {
		case "-j", "--jump", "-g", "--goto":
			target = value
			gotoChain = flag == "-g" || flag == "--goto"
			current = pmtudAlways
		case "-p", "--protocol":
			current = pmtudTruth(value == "all" || value == "0" ||
				family == IPv4 && (value == "icmp" || value == "1") ||
				family == IPv6 && (value == "icmpv6" || value == "ipv6-icmp" || value == "58"))
			explicit = explicit || !inverted && value != "all" && value != "0" && current == pmtudAlways
		case "--icmp-type", "--icmpv6-type":
			current = pmtudICMPType(family, value)
			explicit = explicit || !inverted && current == pmtudAlways
		case "-i", "--in-interface":
			current = pmtudTruth(pmtudInterface(path.Input, value))
		case "-o", "--out-interface":
			current = pmtudTruth(pmtudInterface(path.Output, value))
		case "--ctstate", "--state":
			current = pmtudTruth(slices.Contains(strings.Split(value, ","), "RELATED"))
		case "--dst-type":
			if value == "LOCAL" {
				current = pmtudTruth(path.Direction == Incoming)
			}
		case "--rt-type", "-f", "--fragment":
			// The path describes an ordinary error without a routing header
			// or a noninitial fragment.
			current = pmtudNever
		case "-s", "--source", "-d", "--destination":
			if prefix, err := parseRulePrefix(value); err == nil && prefix.Bits() == 0 {
				current = pmtudAlways
			}
		case "-m", "--match":
			switch value {
			case "icmp", "icmp6", "comment", "addrtype", "conntrack", "state", "rt":
				current = pmtudAlways // Its options are evaluated separately.
			}
		case "--comment", "--reject-with":
			current = pmtudAlways
		}
		if inverted && current != pmtudMaybe {
			current = pmtudAlways - current
		}
		inverted = false
		match = min(match, current)
	}
	return match, target, gotoChain, explicit
}

func pmtudTruth(match bool) pmtudMatch {
	if match {
		return pmtudAlways
	}
	return pmtudNever
}

func pmtudInterface(actual, rule string) bool {
	if prefix, wildcard := strings.CutSuffix(rule, "+"); wildcard {
		return actual != "" && strings.HasPrefix(actual, prefix)
	}
	return actual == rule
}

func pmtudICMPType(family Family, value string) pmtudMatch {
	if value == "any" {
		return pmtudAlways
	}
	kind, code := 3, 4
	if family == IPv6 {
		kind, code = 2, 0
	}
	switch value {
	case "destination-unreachable", "fragmentation-needed":
		return pmtudTruth(family == IPv4)
	case "packet-too-big":
		return pmtudTruth(family == IPv6)
	}
	rawKind, rawCode, hasCode := strings.Cut(value, "/")
	n, err := strconv.Atoi(rawKind)
	if err != nil {
		// The named selectors that include this type were handled above.
		return pmtudNever
	}
	return pmtudTruth(n == kind && (!hasCode || rawCode == strconv.Itoa(code)))
}
