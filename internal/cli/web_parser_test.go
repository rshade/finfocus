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

// The dashboard's parser banner and error text, read from the overview stream
// the page renders. Each case parses its own project, reached through a
// symlink, as a shell can leave the working directory.
func TestWebParserOverviewStream(t *testing.T) {
	cfn := map[string]string{"template.yaml": "AWSTemplateFormatVersion: '2010-09-09'\n"}
	helm := map[string]string{"Chart.yaml": "name: demo\n", "templates/deployment.yaml": "kind: Deployment\n"}
	resource := &pbc.ParsedResource{SourceId: "server", Resource: &pbc.ResourceDescriptor{
		Provider: "aws", ResourceType: "aws:ec2/instance:Instance", Region: "us-east-1", Sku: "t3.micro",
	}}
	parsed := func(severities ...pbc.ParseWarningSeverity) *cliFakeParseServer {
		resp := &pbc.ParseResponse{Resources: []*pbc.ParsedResource{resource}}
		for _, severity := range severities {
			resp.Warnings = append(resp.Warnings, &pbc.ParseWarning{Severity: severity, Code: "note", Message: "m"})
		}
		return &cliFakeParseServer{resp: resp}
	}
	failed := func(diagnostic string) *cliFakeParseServer {
		return &cliFakeParseServer{err: status.Error(codes.InvalidArgument, diagnostic)}
	}
	info, warning := pbc.ParseWarningSeverity_PARSE_WARNING_SEVERITY_INFO,
		pbc.ParseWarningSeverity_PARSE_WARNING_SEVERITY_WARNING
	// Not parallel: each case sets the environment and changes directory.
	for _, tc := range []struct {
		name     string
		files    map[string]string
		parser   *cliFakeParseServer
		filter   []string
		message  string
		warnings any
	}{
		{"no parser plugin", cfn, nil, nil,
			"No compatible parser for cfn. Install a plugin supporting this format and input mode, then restart finfocus --web.",
			nil},
		{"file diagnostic", cfn, failed("template.yaml:17: token=secret"), nil,
			"Could not parse template.yaml at line 17. Check the input and retry.", nil},
		{"bad filter after a good parse", cfn, parsed(), []string{"bogus"}, "Overview loading failed", nil},
		{"chart file diagnostic", helm, failed("templates/deployment.yaml:4: bad value"), nil,
			"Could not parse deployment.yaml at line 4. Check the input and retry.", nil},
		{"diagnostic outside the chart", helm, failed("/etc/secret.yaml:9: invalid"), nil,
			"Could not parse the project. Check the input and the parser plugin.", nil},
		{"info notes are not warnings", cfn, parsed(info), nil, "", nil},
		{"warnings exclude info notes", cfn, parsed(info, warning), nil, "", float64(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("FINFOCUS_HOME", t.TempDir())
			projectDir := t.TempDir()
			for name, body := range tc.files {
				require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(projectDir, name)), 0o700))
				require.NoError(t, os.WriteFile(filepath.Join(projectDir, name), []byte(body), 0o600))
			}
			link := filepath.Join(t.TempDir(), "project")
			require.NoError(t, os.Symlink(projectDir, link))
			t.Chdir(link)
			t.Setenv("PWD", link)
			snapshot := parserOverviewSnapshot(t, tc.parser, tc.filter)
			errs, ok := snapshot["errors"].([]any)
			require.True(t, ok)
			if tc.message == "" {
				assert.Empty(t, errs)
			} else {
				require.Len(t, errs, 1)
				shown, isMap := errs[0].(map[string]any)
				require.True(t, isMap)
				assert.Equal(t, tc.message, shown["message"])
			}
			if tc.parser != nil && tc.parser.err == nil {
				source, isMap := snapshot["parserSource"].(map[string]any)
				require.True(t, isMap)
				assert.Equal(t, tc.warnings, source["warnings"])
			}
			assert.NotContains(t, fmt.Sprint(snapshot), "secret")
		})
	}
}

// parserOverviewSnapshot runs the bound web pipeline for the parser project in
// the working directory and returns the first overview stream snapshot.
func parserOverviewSnapshot(t *testing.T, parser *cliFakeParseServer, filter []string) map[string]any {
	t.Helper()
	var clients []*pluginhost.Client
	if parser != nil {
		client := newFakeParserClient(t, parser)
		client.Metadata.Metadata[pluginhost.MetadataParseFormats] = "cfn,helm"
		clients = []*pluginhost.Client{client}
	}
	params := overviewParams{cfg: &config.Config{}, filter: filter}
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
	_ = pipe.Run(t.Context()) // Failure cases are read from the stream below.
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
	// Runs before Shutdown, which otherwise waits out an unused client connection.
	t.Cleanup(http.DefaultClient.CloseIdleConnections)
	origin, cookie := webHTTP(t, server.URL())
	response := webAPI(t, origin, cookie, "/api/overview/stream", "")
	event, snapshot := webEvent(t, bufio.NewReader(response.Body))
	require.Equal(t, "snapshot", event)
	return snapshot
}
