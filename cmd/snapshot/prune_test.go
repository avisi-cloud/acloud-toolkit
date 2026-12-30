package snapshot

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPruneFlagDefaultsAreSafe(t *testing.T) {
	flags := NewPruneCmd(nil).Flags()

	dryRun, err := flags.GetBool("dry-run")
	require.NoError(t, err)
	assert.True(t, dryRun)

	includeSkipped, err := flags.GetBool("include-skipped")
	require.NoError(t, err)
	assert.False(t, includeSkipped)

	includeNewest, err := flags.GetBool("include-newest")
	require.NoError(t, err)
	assert.False(t, includeNewest)
}

func TestPruneRejectsInvalidFlags(t *testing.T) {
	tests := map[string]struct {
		args     []string
		expected string
	}{
		"missing --older-than": {
			args:     []string{},
			expected: `required flag(s) "older-than" not set`,
		},
		"zero --older-than": {
			args:     []string{"--older-than", "0d"},
			expected: "must be greater than zero",
		},
		"both -n and -A": {
			args:     []string{"--older-than", "30d", "-n", "ns-a", "-A"},
			expected: "[all-namespaces namespace] were all set",
		},
		"--dry-run false without =": {
			args:     []string{"--older-than", "30d", "--dry-run", "false"},
			expected: "unknown command",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			cmd := NewPruneCmd(nil)
			cmd.SetArgs(test.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			assert.ErrorContains(t, cmd.Execute(), test.expected)
		})
	}
}
