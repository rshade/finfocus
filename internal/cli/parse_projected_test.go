package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/rshade/ax-go/axtest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/webui"
)

type cliFakeParseServer struct {
	pbc.UnimplementedCostParseServiceServer

	resp *pbc.ParseResponse
	err  error
	got  *pbc.ParseRequest
}

func (f *cliFakeParseServer) Parse(_ context.Context, req *pbc.ParseRequest) (*pbc.ParseResponse, error) {
	f.got = req
	if f.err != nil {
		return nil, f.err
	}
	return f.resp, nil
}

func newFakeParserClient(t *testing.T, srvImpl *cliFakeParseServer) *pluginhost.Client {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer()
	pbc.RegisterCostParseServiceServer(srv, srvImpl)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	return &pluginhost.Client{
		Name: "fake-parser",
		Conn: conn,
		Metadata: &proto.PluginMetadata{
			Capabilities: []string{pluginhost.CapabilityCostParse},
			Metadata: map[string]string{
				pluginhost.MetadataParseFormats:       "cfn",
				pluginhost.MetadataParseInputModes:    "content,path",
				pluginhost.MetadataParseMaxInputBytes: "1048576",
			},
		},
	}
}

func TestValidateCostProjectedParams_ParseInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		params      costProjectedParams
		wantErr     bool
		errContains string
	}{
		{
			name: "valid generic input",
			params: costProjectedParams{
				inputPath:    "stack.yaml",
				inputFormat:  "cfn",
				parseOptions: []string{"parameters.AWS::Region=us-east-1"},
				output:       "table",
			},
		},
		{
			name: "input without format allowed for auto-detection",
			params: costProjectedParams{
				inputPath: "stack.yaml",
				output:    "table",
			},
		},
		{
			name: "parse option allowed for auto-detected directory",
			params: costProjectedParams{
				parseOptions: []string{"parameters.AWS::Region=us-east-1"},
				output:       "table",
			},
		},
		{
			name: "mutually exclusive with pulumi-json",
			params: costProjectedParams{
				inputPath:      "chart",
				inputFormat:    "helm",
				pulumiJSONPath: "plan.json",
				output:         "table",
			},
			wantErr:     true,
			errContains: "mutually exclusive",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateCostProjectedParams(tt.params)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errContains)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestNoParserPluginError(t *testing.T) {
	t.Parallel()

	contentOnly := &pluginhost.Client{
		Name: "k8s-parser",
		Metadata: &proto.PluginMetadata{
			Capabilities: []string{pluginhost.CapabilityCostParse},
			Metadata: map[string]string{
				pluginhost.MetadataParseFormats:    "helm",
				pluginhost.MetadataParseInputModes: "content",
			},
		},
	}

	err := noParserPluginError([]*pluginhost.Client{contentOnly}, "helm", "path")
	assert.Contains(t, err.Error(), `plugin "k8s-parser"`)
	assert.Contains(t, err.Error(), `does not advertise "path" input mode`)

	err = noParserPluginError([]*pluginhost.Client{contentOnly}, "bicep", "content")
	assert.Contains(t, err.Error(), "no installed plugin advertises cost_parse")
	assert.Contains(t, err.Error(), `"bicep"`)
}

func TestPrintParseWarnings(t *testing.T) {
	t.Parallel()

	var stderr bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetErr(&stderr)

	printParseWarnings(cmd, []*pbc.ParseWarning{
		nil,
		{
			Severity: pbc.ParseWarningSeverity_PARSE_WARNING_SEVERITY_WARNING,
			Code:     "resource_skipped",
			SourceId: "NestedStack",
			Message:  "nested stack skipped",
		},
		{
			Severity: pbc.ParseWarningSeverity_PARSE_WARNING_SEVERITY_INFO,
			Code:     "empty_template",
			Message:  "no supported resources found",
		},
	})

	assert.Equal(t,
		"WARNING: resource_skipped (NestedStack): nested stack skipped\n"+
			"INFO: empty_template: no supported resources found\n",
		stderr.String(),
	)
}

func TestLoadParsedInput_ContentAndPathDispatch(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	filePath := filepath.Join(dir, "stack.yaml")
	require.NoError(t, os.WriteFile(filePath, []byte("Resources: {}\n"), 0o600))

	fake := &cliFakeParseServer{
		resp: &pbc.ParseResponse{
			Resources: []*pbc.ParsedResource{{
				SourceId: "WebServer",
				Resource: &pbc.ResourceDescriptor{
					Provider:     "aws",
					ResourceType: "aws:ec2/instance:Instance",
					Region:       "us-east-1",
					Sku:          "t3.micro",
				},
			}},
			Warnings: []*pbc.ParseWarning{{
				Severity: pbc.ParseWarningSeverity_PARSE_WARNING_SEVERITY_WARNING,
				Code:     "resource_skipped",
				SourceId: "Queue",
				Message:  "unsupported type",
			}, {
				Severity: pbc.ParseWarningSeverity_PARSE_WARNING_SEVERITY_INFO,
				Code:     "defaults_applied",
				Message:  "region defaulted",
			}},
		},
	}
	client := newFakeParserClient(t, fake)

	var stderr bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetErr(&stderr)

	// Content (file) mode with options.
	var source webui.ParserSource
	got, err := loadParsedInput(t.Context(), cmd, costProjectedParams{
		reportParser: func(data webui.ParserSource) { source = data },
		inputPath:    filePath,
		inputFormat:  "cfn",
		parseOptions: []string{"parameters.AWS::Region=us-east-1"},
	}, []*pluginhost.Client{client})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, webui.ParserSource{
		Input: "stack.yaml", Format: "cfn", Plugin: "fake-parser", Warnings: 1, DeclaresOnly: true,
	}, source)
	assert.Equal(t, "WebServer", got[0].ID)
	assert.Equal(t, "us-east-1", got[0].Properties["region"])
	assert.Equal(t, "t3.micro", got[0].Properties["sku"])
	assert.Equal(t, "stack.yaml", fake.got.GetFiles().GetFiles()[0].GetPath())
	assert.Equal(t, map[string]any{
		"parameters": map[string]any{"AWS::Region": "us-east-1"},
	}, fake.got.GetOptions().AsMap())
	assert.Contains(t, stderr.String(), "WARNING: resource_skipped (Queue): unsupported type")

	// Path (directory) mode.
	_, err = loadParsedInput(t.Context(), cmd, costProjectedParams{
		inputPath:   dir,
		inputFormat: "cfn",
	}, []*pluginhost.Client{client})
	require.NoError(t, err)
	assert.Equal(t, dir, fake.got.GetRootPath())
}

func TestLoadParsedInput_RejectsMalformedResponse(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	filePath := filepath.Join(dir, "stack.yaml")
	require.NoError(t, os.WriteFile(filePath, []byte("Resources: {}\n"), 0o600))

	fake := &cliFakeParseServer{
		resp: &pbc.ParseResponse{
			Resources: []*pbc.ParsedResource{{
				SourceId: "", // invalid: source_id must be non-empty
				Resource: &pbc.ResourceDescriptor{
					Provider:     "aws",
					ResourceType: "aws:ec2/instance:Instance",
				},
			}},
		},
	}
	client := newFakeParserClient(t, fake)

	_, err := loadParsedInput(t.Context(), &cobra.Command{}, costProjectedParams{
		inputPath:   filePath,
		inputFormat: "cfn",
	}, []*pluginhost.Client{client})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid parse response")
	assert.False(t, isParseValidationError(err))
}

func TestIsParseValidationError(t *testing.T) {
	t.Parallel()

	assert.True(t, isParseValidationError(fmt.Errorf("%w: bad opt", errParseInput)))
	assert.True(t, isParseValidationError(fmt.Errorf("wrap: %w", os.ErrNotExist)))
	assert.True(t, isParseValidationError(fmt.Errorf("wrap: %w", status.Error(codes.InvalidArgument, "bad"))))
	assert.True(t, isParseValidationError(fmt.Errorf("wrap: %w", status.Error(codes.FailedPrecondition, "mode"))))
	assert.True(t, isParseValidationError(fmt.Errorf("wrap: %w", status.Error(codes.ResourceExhausted, "big"))))

	assert.False(t, isParseValidationError(fmt.Errorf("wrap: %w", status.Error(codes.Unavailable, "down"))))
	assert.False(t, isParseValidationError(fmt.Errorf("wrap: %w", status.Error(codes.Internal, "boom"))))
	assert.False(t, isParseValidationError(fmt.Errorf("wrap: %w", status.Error(codes.Canceled, "canceled"))))
}

type parserTestPrices struct{ proto.CostSourceClient }

func (parserTestPrices) GetProjectedCost(
	context.Context,
	*proto.GetProjectedCostRequest,
	...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	return &proto.GetProjectedCostResponse{Results: []*proto.CostResult{{Currency: "USD", MonthlyCost: 42}}}, nil
}

func (parserTestPrices) GetRecommendations(
	context.Context,
	*proto.GetRecommendationsRequest,
	...grpc.CallOption,
) (*proto.GetRecommendationsResponse, error) {
	return &proto.GetRecommendationsResponse{}, nil
}

func TestParsedProjectPricing(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.WriteFile("template.yaml", []byte("AWSTemplateFormatVersion: '2010-09-09'\n"), 0o600))
	ctx := t.Context()
	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	fake := &cliFakeParseServer{resp: &pbc.ParseResponse{Resources: []*pbc.ParsedResource{
		{
			SourceId: "server",
			Resource: &pbc.ResourceDescriptor{
				Provider:     "aws",
				ResourceType: "aws:ec2/instance:Instance",
				Region:       "us-east-1",
				Sku:          "t3.micro",
			},
		},
	}}}
	parser := newFakeParserClient(t, fake)
	parser.Metadata.Metadata[pluginhost.MetadataParseInputModes] = "content"
	prices := newResolverTestClient(false, parserTestPrices{})
	clients := []*pluginhost.Client{parser, prices}
	target, ok := resolveParseTarget(costProjectedParams{})
	require.True(t, ok)
	open := func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
		return clients, func() {}, nil
	}
	projected := newCostProjectedCmd(open)
	var output bytes.Buffer
	projected.SetOut(&output)
	projected.SetArgs([]string{"--output", "json"})
	require.NoError(t, projected.ExecuteContext(ctx))
	require.Len(t, fake.got.GetFiles().GetFiles(), 1)
	assert.Equal(t, "template.yaml", fake.got.GetFiles().GetFiles()[0].GetPath())
	var result struct {
		Finfocus struct {
			Diff engine.DiffSummary `json:"diff"`
		} `json:"finfocus"`
	}
	require.NoError(t, json.Unmarshal(output.Bytes(), &result))
	assert.InDelta(t, 42, result.Finfocus.Diff.TotalAfter, 1e-9)
	eng := engine.New(clients, nil)
	params := overviewParams{}
	_, err := checkWebProjectSource(ctx, params)
	require.NoError(t, err)
	webTarget := webParseTarget(params)
	require.NotNil(t, webTarget)
	pipe := newOverviewPipeline(overviewPipelineConfig{cmd: cmd, params: params, parser: webTarget,
		openPlugins: open,
		newEngine: func(context.Context, *cobra.Command, []*pluginhost.Client) (*engine.Engine, func()) {
			return eng, func() {}
		},
	})
	require.NoError(t, runOverviewPipeline(ctx, pipe))
	rows := pipe.Result().Rows
	require.Len(t, rows, 1)
	assert.Equal(t, "server", rows[0].URN)
	assert.InDelta(t, 42, sumOverviewProjectedCost(rows), 1e-9)

	parser.Metadata.Metadata[pluginhost.MetadataParseInputModes] = "path"
	_, err = loadParsedInput(ctx, cmd, target, clients)
	require.NoError(t, err)
	assert.Equal(t, dir, fake.got.GetRootPath())
	fake.err = status.Error(codes.InvalidArgument, "template.yaml:17: invalid resource")
	_, err = loadParsedInput(ctx, cmd, target, clients)
	require.ErrorContains(t, err, "template.yaml:17")
}

func (parserTestPrices) Supports(
	context.Context,
	*pbc.SupportsRequest,
	...grpc.CallOption,
) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: true}, nil
}

// The command's exit code and rendered message for parser failures: input the
// user can fix exits 2, a plugin that fails exits 1.
func TestCostProjectedParserFailureOutput(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("template.yaml", []byte("AWSTemplateFormatVersion: '2010-09-09'\n"), 0o600))
	fake := &cliFakeParseServer{err: status.Error(codes.Unavailable, "parser crashed")}
	parser := newFakeParserClient(t, fake)
	for _, tc := range []struct { //nolint:paralleltest // The parent sets the environment and working directory.
		name    string
		clients []*pluginhost.Client
		code    int
		message string
	}{
		{"no parser plugin", nil, 2, `no installed plugin advertises cost_parse capability for format \"cfn\"`},
		{"parser unavailable", []*pluginhost.Client{parser}, 1, "parser crashed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			open := func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
				return tc.clients, func() {}, nil
			}
			result := axtest.Run(t.Context(), t, newCostProjectedCmd(open),
				[]string{"--input", "template.yaml", "--input-format", "cfn"})
			assert.Equal(t, tc.code, result.ExitCode)
			assert.Contains(t, string(result.Stdout)+string(result.Stderr), tc.message)
		})
	}
}
