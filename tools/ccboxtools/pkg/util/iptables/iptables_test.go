package iptables

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadFilter(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		readErr error
		wantErr string
	}{
		{"parsed", "-P FORWARD DROP\n", nil, ""},
		{"read failure", "permission denied", errors.New("exit status 4"), "iptables -S: exit status 4\npermission denied"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orig := readFilterOutput
			readFilterOutput = func(context.Context) ([]byte, error) {
				return []byte(tt.body), tt.readErr
			}
			t.Cleanup(func() { readFilterOutput = orig })

			table, err := ReadFilter(t.Context())
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "DROP", table.Chains["FORWARD"].Policy)
		})
	}
}

func TestParseFilter(t *testing.T) {
	tests := []struct {
		name string
		body string
		want FilterTable
	}{
		{
			"policies, declarations, rules, and other rows",
			"-P INPUT ACCEPT\n-P FORWARD DROP\n-N custom\n-A INPUT -i lo -j ACCEPT\n-A custom -j DROP\n-X stale\nmalformed\n",
			FilterTable{
				Chains: map[string]Chain{
					"INPUT":   {Policy: "ACCEPT", Rules: [][]string{{"-A", "INPUT", "-i", "lo", "-j", "ACCEPT"}}},
					"FORWARD": {Policy: "DROP"},
					"custom":  {Rules: [][]string{{"-A", "custom", "-j", "DROP"}}},
				},
				Rest: [][]string{{"-X", "stale"}, {"malformed"}},
			},
		},
		{
			"rule order",
			"-A INPUT -s 192.0.2.1 -j ACCEPT\n-A INPUT -j DROP\n",
			FilterTable{Chains: map[string]Chain{
				"INPUT": {Rules: [][]string{
					{"-A", "INPUT", "-s", "192.0.2.1", "-j", "ACCEPT"},
					{"-A", "INPUT", "-j", "DROP"},
				}},
			}},
		},
		{
			"declaration preserves an existing chain",
			"-A custom -j ACCEPT\n-N custom\n",
			FilterTable{Chains: map[string]Chain{
				"custom": {Rules: [][]string{{"-A", "custom", "-j", "ACCEPT"}}},
			}},
		},
		{
			"rule creates an undeclared chain",
			"-A custom -j ACCEPT\n",
			FilterTable{Chains: map[string]Chain{
				"custom": {Rules: [][]string{{"-A", "custom", "-j", "ACCEPT"}}},
			}},
		},
		{
			"malformed directives are preserved",
			"-P INPUT\n-N custom extra\n-A INPUT\n",
			FilterTable{
				Chains: map[string]Chain{},
				Rest: [][]string{
					{"-P", "INPUT"},
					{"-N", "custom", "extra"},
					{"-A", "INPUT"},
				},
			},
		},
		{
			"blank lines are ignored",
			"\n \t\n",
			FilterTable{Chains: map[string]Chain{}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ParseFilter([]byte(tt.body)))
		})
	}
}

func TestChain_RuleIndex(t *testing.T) {
	chain := Chain{Rules: [][]string{
		{"-A", "INPUT", "-i", "lo", "-j", "ACCEPT"},
		{"-A", "INPUT", "-p", "tcp", "-m", "tcp", "--dport", "8888", "-d", "169.254.100.1/32", "-i", "proxy-parent", "-j", "ACCEPT"},
	}}

	assert.Equal(t, 1, chain.RuleIndex([]string{
		"-A", "INPUT", "-i", "proxy-parent", "-d", "169.254.100.1", "-p", "tcp", "--dport", "8888", "-j", "ACCEPT",
	}))
	assert.Equal(t, -1, chain.RuleIndex([]string{"-A", "INPUT", "-i", "proxy-parent", "-j", "DROP"}))
}
