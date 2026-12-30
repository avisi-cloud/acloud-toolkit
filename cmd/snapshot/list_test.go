package snapshot

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestListRejectsUnknownOutputFormat(t *testing.T) {
	cmd := NewListCmd(nil)
	cmd.SetArgs([]string{"-o", "json"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)

	assert.ErrorContains(t, cmd.Execute(), `invalid output format "json"`)
}
