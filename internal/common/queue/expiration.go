package queue

import (
	"sort"
	"strings"
	"time"
)

// ExpirationPolicy belongs to the consumer. Types without a positive lifetime
// are excluded from leasing and expiration. DefaultLifetime is optional.
// Treat a policy as immutable while a queue call is running.
type ExpirationPolicy struct {
	Lifetimes       map[string]time.Duration
	DefaultLifetime time.Duration
}

func (p ExpirationPolicy) Lifetime(typ string) time.Duration {
	if ttl, ok := p.Lifetimes[typ]; ok {
		return ttl
	}
	return p.DefaultLifetime
}

func (p ExpirationPolicy) Deadline(m Message) time.Time {
	ttl := p.Lifetime(m.Type)
	if ttl <= 0 || m.ExpirationBase.IsZero() {
		return time.Time{}
	}
	return m.ExpirationBase.Add(ttl)
}

func (p ExpirationPolicy) types() []string {
	keys := make([]string, 0, len(p.Lifetimes))
	for typ := range p.Lifetimes {
		keys = append(keys, typ)
	}
	sort.Strings(keys)
	return keys
}

// FilterSQL compares the stored base with a policy cutoff, allowing indexes on
// (actor_id,status,type,expiration_base_ms). alias must be a trusted SQL alias.
func (p ExpirationPolicy) FilterSQL(alias string, now time.Time, expired bool) (string, []any) {
	if alias != "" {
		alias += "."
	}
	op := ">"
	if expired {
		op = "<="
	}
	var clauses []string
	var args []any
	keys := p.types()
	for _, typ := range keys {
		ttl := p.Lifetimes[typ]
		if ttl <= 0 {
			continue
		}
		clauses = append(clauses, "("+alias+"type=? and "+alias+"expiration_base_ms"+op+"?)")
		args = append(args, typ, now.Add(-ttl).UnixMilli())
	}
	if p.DefaultLifetime > 0 {
		clause := alias + "expiration_base_ms" + op + "?"
		args = append(args, now.Add(-p.DefaultLifetime).UnixMilli())
		if len(keys) > 0 {
			clause += " and " + alias + "type not in (" + strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",") + ")"
			for _, typ := range keys {
				args = append(args, typ)
			}
		}
		clauses = append(clauses, "("+clause+")")
	}
	if len(clauses) == 0 {
		return "(1=0)", nil
	}
	return "(" + strings.Join(clauses, " or ") + ")", args
}
