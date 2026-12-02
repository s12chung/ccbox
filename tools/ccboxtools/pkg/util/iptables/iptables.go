// Package iptables inspects installed iptables policy.
package iptables

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// FilterTable is grouped by chain, with unrecognized rows preserved.
type FilterTable struct {
	Chains map[string]Chain // keyed by chain name, such as INPUT or FORWARD
	Rest   [][]string
}

// Chain holds a chain's policy and its rules in installed order.
type Chain struct {
	Policy string
	Rules  [][]string
}

// readFilterOutput is a var so tests can stub the iptables command.
var readFilterOutput = func(ctx context.Context) ([]byte, error) {
	return exec.CommandContext(ctx, "iptables", "-S").CombinedOutput() //nolint:gosec // fixed command
}

// ReadFilter reads the current network namespace's filter table.
func ReadFilter(ctx context.Context) (FilterTable, error) {
	out, err := readFilterOutput(ctx)
	if err != nil {
		return FilterTable{}, fmt.Errorf("iptables -S: %w\n%s", err, out)
	}
	return ParseFilter(out), nil
}

// ParseFilter parses `iptables -S` output.
func ParseFilter(body []byte) FilterTable {
	table := FilterTable{Chains: make(map[string]Chain)}
	for line := range strings.SplitSeq(string(body), "\n") {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 3 && fields[0] == "-P": // -P INPUT ACCEPT: built-in chain policy
			chain := table.Chains[fields[1]]
			chain.Policy = fields[2]
			table.Chains[fields[1]] = chain
		case len(fields) == 2 && fields[0] == "-N": // -N custom: user-defined chain without a policy
			if _, exists := table.Chains[fields[1]]; !exists {
				table.Chains[fields[1]] = Chain{}
			}
		case len(fields) >= 3 && fields[0] == "-A": // -A INPUT ...: rules stay in evaluation order
			chain := table.Chains[fields[1]]
			chain.Rules = append(chain.Rules, fields)
			table.Chains[fields[1]] = chain
		case len(fields) > 0:
			table.Rest = append(table.Rest, fields) // preserve rows callers may need to reject
		}
	}
	return table
}

// RuleIndex returns the index of a semantically equivalent rule.
func (c Chain) RuleIndex(want []string) int {
	wantKey := ruleKey(want)
	return slices.IndexFunc(c.Rules, func(rule []string) bool {
		return ruleKey(rule) == wantKey
	})
}

// ruleKey returns a normalized chain-and-options string for comparing rules.
// For example, `-A INPUT -p tcp -m tcp -d 192.0.2.1/32 -j ACCEPT` becomes
// `INPUT -d=192.0.2.1 -j=ACCEPT -p=tcp`; malformed rules return empty.
func ruleKey(fields []string) string {
	if len(fields) < 2 || fields[0] != "-A" || (len(fields)-2)%2 != 0 {
		return "" // only complete append rows can match
	}
	options := make([]string, 0, (len(fields)-2)/2)
	seen := make(map[string]struct{}, cap(options))
	for i := 2; i < len(fields); i += 2 {
		key, value := fields[i], fields[i+1]
		if _, exists := seen[key]; exists {
			return "" // duplicate options are malformed, never equivalent
		}

		seen[key] = struct{}{}
		if key == "-m" && value == "tcp" {
			continue // iptables adds this to serialized `-p tcp` rules
		}
		if key == "-d" {
			value = strings.TrimSuffix(value, "/32") // iptables expands host destinations
		}
		options = append(options, key+"="+value)
	}
	slices.Sort(options) // serialization order does not change the rule
	return fields[1] + " " + strings.Join(options, " ")
}
