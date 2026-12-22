package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/webui"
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

// The dashboard's error banner text for a parser project, read from the
// overview stream the page renders.
func TestParserFailureMessageDirectoryInput(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "templates"), 0o700))
	require.NoError(
		t,
		os.WriteFile(filepath.Join(dir, "templates", "deployment.yaml"), []byte("kind: Deployment\n"), 0o600),
	)
	target := costProjectedParams{inputFormat: "helm", inputPath: dir}
	for _, tc := range []struct {
		name, diagnostic, want string
	}{
		{"file in the chart", "templates/deployment.yaml:4: bad value", "Could not parse deployment.yaml at line 4."},
		{"file outside the chart", "/etc/secret.yaml:9: invalid", "Could not parse the project."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			message := parserFailureMessage(target, status.Error(codes.InvalidArgument, tc.diagnostic))
			assert.Contains(t, message, tc.want)
		})
	}
}

func TestWebParserFailureBanner(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("template.yaml", []byte("AWSTemplateFormatVersion: '2010-09-09'\n"), 0o600))
	resource := &pbc.ParsedResource{SourceId: "server", Resource: &pbc.ResourceDescriptor{
		Provider: "aws", ResourceType: "aws:ec2/instance:Instance", Region: "us-east-1", Sku: "t3.micro",
	}}
	for _, tc := range []struct { //nolint:paralleltest // The parent sets the environment and working directory.
		name    string
		parser  *cliFakeParseServer
		filter  []string
		message string
	}{
		{"no parser plugin", nil, nil,
			"No compatible parser for cfn. Install a plugin supporting this format and input mode, then restart finfocus --web."},
		{"diagnostic with a line", &cliFakeParseServer{err: status.Error(codes.InvalidArgument,
			"template.yaml:17: token=secret")}, nil, "Could not parse template.yaml at line 17. Check the input and retry."},
		{"bad filter after a good parse", &cliFakeParseServer{resp: &pbc.ParseResponse{
			Resources: []*pbc.ParsedResource{resource},
		}}, []string{"bogus"}, "Overview loading failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var clients []*pluginhost.Client
			if tc.parser != nil {
				clients = []*pluginhost.Client{newFakeParserClient(t, tc.parser)}
			}
			params := overviewParams{cfg: &config.Config{}, filter: tc.filter}
			pipe := newOverviewPipeline(overviewPipelineConfig{
				cmd: &cobra.Command{}, params: params, parser: webParseTarget(params),
				openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
					return clients, func() {}, nil
				},
				newEngine: func(context.Context, *cobra.Command, []*pluginhost.Client) (*engine.Engine, func()) {
					return engine.New(clients, nil), func() {}
				},
			})
			session := webui.NewSession(t.Context(), webui.SessionOptions{})
			t.Cleanup(session.Close)
			bindWebPipeline(t.Context(), pipe, session, engine.DateRange{})
			require.Error(t, pipe.Run(t.Context()))
			if cleanup := pipe.Cleanup(); cleanup != nil {
				t.Cleanup(cleanup)
			}
			server, err := webui.New(webui.Options{Session: session})
			require.NoError(t, err)
			require.NoError(t, server.Listen())
			served := make(chan error, 1)
			go func() { served <- server.Serve() }()
			t.Cleanup(func() {
				require.NoError(t, server.Shutdown(context.Background()))
				require.ErrorIs(t, <-served, http.ErrServerClosed)
			})
			origin, cookie := webHTTP(t, server.URL())
			response := webAPI(t, origin, cookie, "/api/overview/stream", "")
			event, snapshot := webEvent(t, bufio.NewReader(response.Body))
			require.Equal(t, "snapshot", event)
			errs, ok := snapshot["errors"].([]any)
			require.True(t, ok)
			require.Len(t, errs, 1)
			shown, ok := errs[0].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, tc.message, shown["message"])
			assert.NotContains(t, fmt.Sprint(snapshot), "secret")
		})
	}
}
