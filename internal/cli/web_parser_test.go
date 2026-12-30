package cli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/rshade/ax-go/axtest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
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
			"Could not parse the project. Check the input and the parser plugin. The terminal shows the reason. " +
				"If the parser needs an option, restart finfocus --web with --parse-option key=value.", nil},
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
			cmd, stderr := parserWebCommand()
			snapshot := parserOverviewSnapshot(t, cmd, tc.parser, overviewParams{filter: tc.filter})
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
			if tc.parser != nil && tc.parser.err != nil {
				assert.Contains(t, stderr.String(), status.Convert(tc.parser.err).Message(),
					"the terminal must carry the reason the page withholds")
			}
		})
	}
}

func parserWebCommand() (*cobra.Command, *bytes.Buffer) {
	cmd, stderr := &cobra.Command{}, &bytes.Buffer{}
	cmd.SetErr(stderr)
	return cmd, stderr
}

// A regional CloudFormation template needs its region from the user, so
// --parse-option must reach the parser the dashboard uses.
//
// Not parallel: Root builders, cwd, env, and the web pipeline hook are process-wide.
func TestWebParseOptionReachesParser(t *testing.T) {
	storeEnv(t)
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_SKIP_MIGRATION_CHECK", "1")
	t.Cleanup(config.ResetGlobalConfigForTest)
	dir := t.TempDir()
	template := []byte("AWSTemplateFormatVersion: '2010-09-09'\n")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "template.yaml"), template, 0o600))
	t.Chdir(dir)
	parser := &cliFakeParseServer{resp: &pbc.ParseResponse{}}
	clients := []*pluginhost.Client{newFakeParserClient(t, parser)}
	webPipelineHook = func(p *OverviewPipeline) {
		p.cfg.openPlugins = func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			return clients, func() {}, nil
		}
		p.cfg.newEngine = fakeNewEngine
		p.cfg.enrichRows = passThroughEnrichment
	}
	t.Cleanup(func() { webPipelineHook = func(*OverviewPipeline) {} })

	out, _, cancel, wait := runWebCommandCapturingStderr(t, []string{
		"--web", "--no-browser",
		"--parse-option", "parameters.AWS::Region=eu-west-1",
		"--parse-option", "parameters.Zones=a,b",
	})
	defer cancel()
	origin, cookie := webHTTP(t, awaitURL(t, out))
	reader := bufio.NewReader(webAPI(t, origin, cookie, "/api/overview/stream", "").Body)
	_, snapshot := webEvent(t, reader)
	for ready := snapshot["ready"] == true; !ready; {
		event, _ := webEvent(t, reader)
		ready = event == "ready"
	}
	cancel()
	require.NoError(t, wait())

	require.NotNil(t, parser.got)
	assert.Equal(t,
		map[string]any{"parameters": map[string]any{"AWS::Region": "eu-west-1", "Zones": "a,b"}},
		parser.got.GetOptions().AsMap())
}

// Not parallel: NewRootCmd mutates process-wide config resolution.
func TestWebParseOptionValidation(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_SKIP_MIGRATION_CHECK", "1")
	t.Chdir(t.TempDir())
	for _, tc := range []struct { //nolint:paralleltest // The root command and cwd are process-wide.
		name, want string
		args       []string
	}{
		{"not key=value", "expected key=value", []string{"--parse-option", "CANARY"}},
		{"no parser project", "applies only to a project a parser plugin reads", []string{"--parse-option", "a=b"}},
		{"explicit Pulumi source", "applies only to a project a parser plugin reads",
			[]string{"--parse-option", "a=b", "--pulumi-state", "state.json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := axtest.Run(context.Background(), t, NewRootCmd("test"),
				append([]string{"--web", "--no-browser"}, tc.args...))
			assert.Equal(t, int(ax.ExitValidation), result.ExitCode)
			assert.Contains(t, string(result.Stderr), tc.want)
			assert.NotContains(t, string(result.Stderr), "CANARY", "an option's text can be a secret")
		})
	}
}

// parserOverviewSnapshot runs the bound web pipeline for the parser project in
// the working directory and returns the first overview stream snapshot.
func parserOverviewSnapshot(
	t *testing.T, cmd *cobra.Command, parser *cliFakeParseServer, params overviewParams,
) map[string]any {
	t.Helper()
	var clients []*pluginhost.Client
	if parser != nil {
		client := newFakeParserClient(t, parser)
		client.Metadata.Metadata[pluginhost.MetadataParseFormats] = "cfn,helm"
		clients = []*pluginhost.Client{client}
	}
	params.cfg = &config.Config{}
	pipe := newOverviewPipeline(overviewPipelineConfig{
		cmd: cmd, params: params, parser: webParseTarget(params),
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

// parserTestCosts prices resources and has billed nothing.
type parserTestCosts struct{ parserTestPrices }

func (parserTestCosts) GetActualCost(
	context.Context, *proto.GetActualCostRequest, ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	return &proto.GetActualCostResponse{}, nil
}

// Every page that prices resources must answer for a parser project. They used
// to fail with 502 while Overview worked.
//
// Not parallel: webParseTarget reads the working directory.
func TestWebParserProjectAnswersEveryPage(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("template.yaml", []byte("AWSTemplateFormatVersion: '2010-09-09'\n"), 0o600))
	parsed := func(id string, action pbc.ParseAction) *pbc.ParsedResource {
		return &pbc.ParsedResource{SourceId: id, Action: action, Resource: &pbc.ResourceDescriptor{
			Provider: "aws", ResourceType: "aws:ec2/instance:Instance", Region: "us-east-1", Sku: "t3.micro",
		}}
	}
	for _, tc := range []struct { //nolint:paralleltest // The parent sets the environment and working directory.
		name           string
		resources      []*pbc.ParsedResource
		live, deployed []string
	}{
		{"declared", []*pbc.ParsedResource{
			parsed("new", pbc.ParseAction_PARSE_ACTION_CREATE),
			parsed("unspecified", pbc.ParseAction_PARSE_ACTION_UNSPECIFIED),
		}, []string{"new", "unspecified"}, nil},
		{"changed", []*pbc.ParsedResource{
			parsed("kept", pbc.ParseAction_PARSE_ACTION_NO_CHANGE),
			parsed("gone", pbc.ParseAction_PARSE_ACTION_DELETE),
		}, []string{"kept"}, []string{"kept", "gone"}},
		{"empty", nil, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clients := []*pluginhost.Client{
				newFakeParserClient(t, &cliFakeParseServer{resp: &pbc.ParseResponse{Resources: tc.resources}}),
				newResolverTestClient(false, parserTestCosts{}),
			}
			params := overviewParams{cfg: &config.Config{}}
			cmd, _ := parserWebCommand()
			eng := engine.New(clients, nil)
			target := webParseTarget(params)
			var source webui.ParserSource
			target.reportParser = func(reported webui.ParserSource) { source = reported }
			pipe := newOverviewPipeline(overviewPipelineConfig{
				cmd: cmd, params: params, parser: target,
				openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
					return clients, func() {}, nil
				},
				newEngine: func(context.Context, *cobra.Command, []*pluginhost.Client) (*engine.Engine, func()) {
					return eng, func() {}
				},
			})
			now := time.Now()
			data := newWebData(cmd, params, engine.DateRange{Start: now.AddDate(0, 0, -7), End: now}, nil)
			joinBilledDays(t, data)
			data.eng, data.clients = eng, clients
			// The dashboard reads the source here, before the pipeline finishes.
			pipe.OnDataReady = func([]engine.OverviewRow, int, string) {
				assert.NoError(t, data.setPipelineSource(t.Context(), pipe.Result()))
			}
			require.NoError(t, runOverviewPipeline(t.Context(), pipe))

			ids := func(resources []engine.ResourceDescriptor) []string {
				var out []string
				for _, resource := range resources {
					out = append(out, resource.ID)
				}
				return out
			}
			estimate, err := data.estimateResources(t.Context())
			require.NoError(t, err)
			assert.Equal(t, tc.live, ids(estimate))
			deployed, err := data.deployedResources()
			require.NoError(t, err)
			assert.Equal(t, tc.deployed, ids(deployed))
			assert.Equal(t, len(tc.deployed) == 0, source.DeclaresOnly)
			fetch, asked := data.fetchRecommendations, []string(nil)
			data.fetchRecommendations = func(ctx context.Context, cmd *cobra.Command, eng *engine.Engine,
				resources []engine.ResourceDescriptor, include bool) (*engine.RecommendationsResult, error) {
				asked = ids(resources)
				return fetch(ctx, cmd, eng, resources, include)
			}
			_, err = data.recommendations(t.Context(), false)
			require.NoError(t, err)
			assert.Equal(t, tc.live, asked)
			_, err = data.actualCosts(t.Context(), "", nil, false)
			require.NoError(t, err)
			_, err = data.assetRegister(t.Context(), false)
			require.NoError(t, err)
			costs, err := data.sessionForecastCosts(t.Context())
			require.NoError(t, err)
			assert.Len(t, costs, len(tc.live))
		})
	}
}
