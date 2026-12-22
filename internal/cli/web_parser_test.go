package cli

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestParserFailureMessage(t *testing.T) {
	t.Parallel()
	target := costProjectedParams{inputFormat: "cfn", detectedFile: "/private/demo.yaml"}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"missing", missingParserError{errors.New("private")}, "Install a plugin"},
		{"location", status.Error(codes.InvalidArgument, "/private/demo.yaml:17: token=secret"), "demo.yaml at line 17"},
		{"unknown file", status.Error(codes.InvalidArgument, "secret.yaml:9: invalid"), "Check the input"},
		{"transport", status.Error(codes.Unavailable, "private token=secret"), "Check the input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			message := parserFailureMessage(target, &PhaseError{Err: fmt.Errorf("private: %w", tc.err)})
			assert.Contains(t, message, tc.want)
			assert.NotContains(t, message, "private")
			assert.NotContains(t, message, "secret")
		})
	}
}
