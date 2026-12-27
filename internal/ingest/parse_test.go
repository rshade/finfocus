package ingest_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
)

func TestAdaptParseResponse(t *testing.T) {
	t.Parallel()

	assert.Nil(t, ingest.AdaptParseResponse(nil))

	attrs, err := structpb.NewStruct(map[string]any{"instanceType": "t3.micro"})
	require.NoError(t, err)

	resp := &pbc.ParseResponse{
		Resources: []*pbc.ParsedResource{
			nil,
			{SourceId: "no-resource"},
			{
				SourceId:          "Web",
				Action:            pbc.ParseAction_PARSE_ACTION_UNSPECIFIED,
				UnknownProperties: []string{"availabilityZone"},
				Resource: &pbc.ResourceDescriptor{
					Provider:     "aws",
					ResourceType: "aws:ec2/instance:Instance",
					Region:       "us-east-1",
					Sku:          "t3.micro",
					Tags:         map[string]string{"env": "prod"},
					Attributes:   attrs,
				},
			},
			{
				SourceId: "Db",
				Action:   pbc.ParseAction_PARSE_ACTION_REPLACE,
				Resource: &pbc.ResourceDescriptor{
					Provider:     "aws",
					ResourceType: "aws:rds/instance:Instance",
				},
			},
			{
				SourceId: "Svc",
				Action:   pbc.ParseAction_PARSE_ACTION_CREATE,
				Resource: &pbc.ResourceDescriptor{
					Provider:     "kubernetes",
					ResourceType: "kubernetes:core/v1:Service",
				},
			},
			{
				SourceId: "Old",
				Action:   pbc.ParseAction_PARSE_ACTION_DELETE,
				Resource: &pbc.ResourceDescriptor{
					Provider:     "azure",
					ResourceType: "azure:compute/linuxVirtualMachine:LinuxVirtualMachine",
				},
			},
			{
				SourceId: "Keep",
				Action:   pbc.ParseAction_PARSE_ACTION_NO_CHANGE,
				Resource: &pbc.ResourceDescriptor{
					Provider:     "aws",
					ResourceType: "aws:s3/bucket:Bucket",
				},
			},
			{
				SourceId: "Mod",
				Action:   pbc.ParseAction_PARSE_ACTION_UPDATE,
				Resource: &pbc.ResourceDescriptor{
					Provider:     "aws",
					ResourceType: "aws:ebs/volume:Volume",
				},
			},
		},
	}

	got := ingest.AdaptParseResponse(resp)
	require.Len(t, got, 6)

	assert.Equal(t, engine.OriginPlan, got[0].Origin)
	assert.Equal(t, "Web", got[0].ID)
	assert.Equal(t, "aws:ec2/instance:Instance", got[0].Type)
	assert.Equal(t, "aws", got[0].Provider)
	assert.Empty(t, got[0].Operation)
	assert.False(t, got[0].Replacement)
	assert.Equal(t, "t3.micro", got[0].Properties["instanceType"])
	assert.Equal(t, "us-east-1", got[0].Properties["region"])
	assert.Equal(t, "t3.micro", got[0].Properties["sku"])
	assert.Equal(t, map[string]any{"env": "prod"}, got[0].Properties["tags"])
	assert.Equal(t, []any{"availabilityZone"}, got[0].Properties[ingest.PropertyUnknownProperties])

	assert.Equal(t, "replace", got[1].Operation)
	assert.True(t, got[1].Replacement)
	assert.True(t, got[1].BaselineUnavailable)
	assert.True(t, got[5].BaselineUnavailable)
	assert.False(t, got[3].BaselineUnavailable)
	assert.Equal(t, engine.DiffOperationCreate, got[2].Operation)
	assert.Equal(t, engine.DiffOperationDelete, got[3].Operation)
	assert.Equal(t, engine.DiffOperationSame, got[4].Operation)
	assert.Equal(t, engine.DiffOperationUpdate, got[5].Operation)
}

func TestBuildParseOptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		entries     []string
		want        map[string]any
		wantErr     bool
		errContains string
	}{
		{
			name:    "empty",
			entries: nil,
			want:    nil,
		},
		{
			name:    "nested cloudformation parameters",
			entries: []string{"parameters.AWS::Region=us-east-1", "parameters.Env=prod"},
			want: map[string]any{
				"parameters": map[string]any{
					"AWS::Region": "us-east-1",
					"Env":         "prod",
				},
			},
		},
		{
			name:    "flat option for helm or bicep",
			entries: []string{"location=eastus", "release=web"},
			want: map[string]any{
				"location": "eastus",
				"release":  "web",
			},
		},
		{
			name:        "missing equals",
			entries:     []string{"bad"},
			wantErr:     true,
			errContains: "expected key=value",
		},
		{
			name:        "empty key",
			entries:     []string{"=val"},
			wantErr:     true,
			errContains: "expected key=value",
		},
		{
			name:        "empty segment",
			entries:     []string{"parameters..Env=prod"},
			wantErr:     true,
			errContains: "empty path segment",
		},
		{
			name:        "scalar then nested conflict",
			entries:     []string{"parameters=foo", "parameters.Env=prod"},
			wantErr:     true,
			errContains: "conflicting",
		},
		{
			name:        "nested then scalar conflict",
			entries:     []string{"parameters.Env=prod", "parameters=foo"},
			wantErr:     true,
			errContains: "conflicting",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ingest.BuildParseOptions(tt.entries)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errContains)
				return
			}
			require.NoError(t, err)
			if tt.want == nil {
				assert.Nil(t, got)
				return
			}
			assert.Equal(t, tt.want, got.AsMap())
		})
	}
}

func TestBuildParseOptionsErrorsNeverPrintTheValue(t *testing.T) {
	t.Parallel()

	for name, entries := range map[string][]string{
		"no equals sign": {"release=web", "hunter2"},
		"no key":         {"release=web", "=hunter2"},
		"not UTF-8":      {"release=web", "password=hunter2\xff"},
		"empty segment":  {"a..b=hunter2"},
		"conflict":       {"a=x", "a.b=hunter2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := ingest.BuildParseOptions(entries)
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "hunter2")
			assert.Contains(t, err.Error(), "--parse-option")
		})
	}
	_, err := ingest.BuildParseOptions([]string{"release=web", "hunter2"})
	require.ErrorContains(t, err, "entry 2")
}

func TestBuildParseFileRequest(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "stack.yaml")
	body := []byte("Resources: {}\n")
	require.NoError(t, os.WriteFile(path, body, 0o600))

	req, err := ingest.BuildParseFileRequest("cfn", path, 1024, nil)
	require.NoError(t, err)
	assert.Equal(t, "cfn", req.GetFormat())
	require.Len(t, req.GetFiles().GetFiles(), 1)
	assert.Equal(t, "stack.yaml", req.GetFiles().GetFiles()[0].GetPath())
	assert.Equal(t, body, req.GetFiles().GetFiles()[0].GetContent())

	_, err = ingest.BuildParseFileRequest("cfn", path, 4, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse_max_input_bytes")

	_, err = ingest.BuildParseFileRequest("cfn", filepath.Join(dir, "missing.yaml"), 1024, nil)
	require.Error(t, err)
}

func TestBuildParseRootPathRequest(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	req, err := ingest.BuildParseRootPathRequest("helm", dir, nil)
	require.NoError(t, err)
	assert.Equal(t, "helm", req.GetFormat())
	assert.Equal(t, dir, req.GetRootPath())
}

func TestBuildParseFileRequest_CFNGoldenFixture(t *testing.T) {
	t.Parallel()

	opts, err := ingest.BuildParseOptions([]string{
		"parameters.AWS::Region=us-east-1",
		"parameters.InstanceType=t3.large",
	})
	require.NoError(t, err)

	req, err := ingest.BuildParseFileRequest("cfn", filepath.Join("testdata", "cfn", "demo.yaml"), 1<<20, opts)
	require.NoError(t, err)
	assert.Equal(t, "cfn", req.GetFormat())
	require.Len(t, req.GetFiles().GetFiles(), 1)
	assert.Equal(t, "demo.yaml", req.GetFiles().GetFiles()[0].GetPath())
	assert.NotEmpty(t, req.GetFiles().GetFiles()[0].GetContent())
	assert.Equal(t, map[string]any{
		"parameters": map[string]any{
			"AWS::Region":  "us-east-1",
			"InstanceType": "t3.large",
		},
	}, req.GetOptions().AsMap())
}
