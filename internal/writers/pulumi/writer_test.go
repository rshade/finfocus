package pulumi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/pulumicloud"
	"github.com/rshade/finfocus/internal/writers"
	"github.com/rshade/finfocus/internal/writers/pulumi"
	"github.com/rshade/finfocus/pkg/version"
)

type fakeMetadataClient struct {
	getStackFn    func(ctx context.Context, stack pulumicloud.StackRef) (pulumicloud.StackMetadata, error)
	setTagFn      func(ctx context.Context, stack pulumicloud.StackRef, name, value string, exists bool) error
	deleteTagFn   func(ctx context.Context, stack pulumicloud.StackRef, name string) (bool, error)
	upsertAnnotFn func(ctx context.Context, stack pulumicloud.StackRef, kind, source string, version int, body any) error
	calls         []string
}

func (f *fakeMetadataClient) GetStack(
	ctx context.Context,
	stack pulumicloud.StackRef,
) (pulumicloud.StackMetadata, error) {
	f.calls = append(f.calls, "GetStack")
	return f.getStackFn(ctx, stack)
}

func (f *fakeMetadataClient) SetStackTag(
	ctx context.Context,
	stack pulumicloud.StackRef,
	name, value string,
	exists bool,
) error {
	f.calls = append(f.calls, "SetStackTag:"+name)
	return f.setTagFn(ctx, stack, name, value, exists)
}

func (f *fakeMetadataClient) DeleteStackTag(
	ctx context.Context,
	stack pulumicloud.StackRef,
	name string,
) (bool, error) {
	f.calls = append(f.calls, "DeleteStackTag:"+name)
	return f.deleteTagFn(ctx, stack, name)
}

func (f *fakeMetadataClient) UpsertStackAnnotation(
	ctx context.Context,
	stack pulumicloud.StackRef,
	kind, source string,
	ver int,
	body any,
) error {
	f.calls = append(f.calls, "UpsertStackAnnotation:"+kind)
	return f.upsertAnnotFn(ctx, stack, kind, source, ver, body)
}

func samplePublication(t *testing.T, withTotals bool) writers.Publication {
	t.Helper()
	period := engine.DateRange{
		Start: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC),
	}
	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:dev::app::aws:s3/bucket:Bucket::b",
			Type:   "aws:s3/bucket:Bucket",
			Status: engine.StatusActive,
		},
	}
	if withTotals {
		rows = append(rows, engine.OverviewRow{
			URN:           "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			Type:          "aws:ec2/instance:Instance",
			Status:        engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 173.61, Currency: "USD"},
			ActualCost:    &engine.ActualCostData{MTDCost: 1.65, Currency: "USD", Period: period},
		})
	}
	pub, err := writers.BuildPublication(writers.PublicationInput{
		Org:             "myorg",
		Project:         "myproj",
		Stack:           "dev",
		StackVersion:    42,
		GeneratedAt:     time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC),
		FinFocusVersion: version.Version("0.5.11"),
		UsageProfile:    "default",
		Period:          period,
		Overview:        engine.ComputeOverviewResult(rows, 1),
	})
	require.NoError(t, err)
	return pub
}

func TestPulumiWriterDryRunZeroWrites(t *testing.T) {
	t.Parallel()
	pub := samplePublication(t, true)
	fake := &fakeMetadataClient{
		getStackFn: func(context.Context, pulumicloud.StackRef) (pulumicloud.StackMetadata, error) {
			return pulumicloud.StackMetadata{}, errors.New("should not be called during dry-run")
		},
		setTagFn: func(context.Context, pulumicloud.StackRef, string, string, bool) error {
			return errors.New("should not be called")
		},
		deleteTagFn: func(context.Context, pulumicloud.StackRef, string) (bool, error) {
			return false, errors.New("should not be called")
		},
		upsertAnnotFn: func(context.Context, pulumicloud.StackRef, string, string, int, any) error {
			return errors.New("should not be called")
		},
	}

	w := pulumi.NewWriter(fake)
	res, err := w.Write(context.Background(), pub, writers.WriteOptions{DryRun: true})
	require.NoError(t, err)
	assert.Empty(t, fake.calls)
	assert.True(t, res.DryRun)
	assert.Equal(t, "myorg/myproj/dev", res.Stack)
	assert.Equal(t, 42, res.StackVersion)
	assert.Equal(t, map[string]string{
		"finfocus:projected": "173.61 USD",
		"finfocus:mtd":       "1.65 USD as of 2026-12-01",
		"finfocus:unpriced":  "1",
	}, res.Tags)
	assert.Positive(t, res.AnnotationBytes)
	require.Len(t, res.Outcomes, 4)
	for _, o := range res.Outcomes {
		assert.Equal(t, writers.OutcomeSkipped, o.Status)
	}
}

func TestPulumiWriterFreshnessGatesZeroWrites(t *testing.T) {
	t.Parallel()

	t.Run("version drift aborts before any write", func(t *testing.T) {
		t.Parallel()
		pub := samplePublication(t, true)
		fake := &fakeMetadataClient{
			getStackFn: func(context.Context, pulumicloud.StackRef) (pulumicloud.StackMetadata, error) {
				return pulumicloud.StackMetadata{Version: 43}, nil
			},
			setTagFn: func(context.Context, pulumicloud.StackRef, string, string, bool) error {
				assert.Fail(t, "SetStackTag must not be called")
				return nil
			},
		}
		_, err := pulumi.NewWriter(fake).Write(context.Background(), pub, writers.WriteOptions{})
		require.ErrorIs(t, err, writers.ErrStackVersionChanged)
		assert.Equal(t, []string{"GetStack"}, fake.calls)
	})

	t.Run("operation in progress aborts before any write", func(t *testing.T) {
		t.Parallel()
		pub := samplePublication(t, true)
		fake := &fakeMetadataClient{
			getStackFn: func(context.Context, pulumicloud.StackRef) (pulumicloud.StackMetadata, error) {
				return pulumicloud.StackMetadata{Version: 42, OperationInProgress: true}, nil
			},
			setTagFn: func(context.Context, pulumicloud.StackRef, string, string, bool) error {
				assert.Fail(t, "SetStackTag must not be called")
				return nil
			},
		}
		_, err := pulumi.NewWriter(fake).Write(context.Background(), pub, writers.WriteOptions{})
		require.ErrorIs(t, err, writers.ErrDeploymentInProgress)
		assert.Equal(t, []string{"GetStack"}, fake.calls)
	})
}

func TestPulumiWriterUnavailableTotalsAndAbsentDelete(t *testing.T) {
	t.Parallel()
	pub := samplePublication(t, false)
	fake := &fakeMetadataClient{
		getStackFn: func(context.Context, pulumicloud.StackRef) (pulumicloud.StackMetadata, error) {
			// finfocus:projected is present; finfocus:mtd is already absent.
			return pulumicloud.StackMetadata{
				Version: 42,
				Tags:    map[string]string{"finfocus:projected": "10.00 USD", "team": "platform"},
			}, nil
		},
		setTagFn: func(_ context.Context, _ pulumicloud.StackRef, name, value string, exists bool) error {
			assert.Equal(t, "finfocus:unpriced", name)
			assert.Equal(t, "1", value)
			assert.False(t, exists)
			return nil
		},
		deleteTagFn: func(_ context.Context, _ pulumicloud.StackRef, name string) (bool, error) {
			assert.Equal(t, "finfocus:projected", name)
			return false, nil // simulate 404 concurrent removal
		},
		upsertAnnotFn: func(context.Context, pulumicloud.StackRef, string, string, int, any) error {
			return nil
		},
	}

	res, err := pulumi.NewWriter(fake).Write(context.Background(), pub, writers.WriteOptions{})
	require.NoError(t, err)
	assert.False(t, res.HasFailures())
	assert.Equal(t, map[string]string{"finfocus:unpriced": "1"}, res.Tags)
	require.Len(t, res.Outcomes, 4)
	assert.Equal(t, writers.OutcomeAlreadyAbsent, res.Outcomes[0].Status)
	assert.Equal(t, writers.OutcomeAlreadyAbsent, res.Outcomes[1].Status)
	assert.Equal(t, writers.OutcomeWritten, res.Outcomes[2].Status)
	assert.Equal(t, writers.OutcomeWritten, res.Outcomes[3].Status)
}

func TestPulumiWriterPartialFailureAttemptsAllWrites(t *testing.T) {
	t.Parallel()
	pub := samplePublication(t, true)
	fake := &fakeMetadataClient{
		getStackFn: func(context.Context, pulumicloud.StackRef) (pulumicloud.StackMetadata, error) {
			return pulumicloud.StackMetadata{Version: 42}, nil
		},
		setTagFn: func(_ context.Context, _ pulumicloud.StackRef, name, _ string, _ bool) error {
			if name == "finfocus:mtd" {
				return errors.New("boom")
			}
			return nil
		},
		upsertAnnotFn: func(context.Context, pulumicloud.StackRef, string, string, int, any) error {
			return pulumicloud.ErrPayloadTooLarge
		},
	}

	res, err := pulumi.NewWriter(fake).Write(context.Background(), pub, writers.WriteOptions{})
	require.Error(t, err)
	require.ErrorIs(t, err, writers.ErrPayloadTooLarge)
	assert.True(t, res.HasFailures())
	require.Len(t, res.Outcomes, 4)
	assert.Equal(t, writers.OutcomeWritten, res.Outcomes[0].Status)
	assert.Equal(t, writers.OutcomeFailed, res.Outcomes[1].Status)
	assert.Equal(t, writers.OutcomeWritten, res.Outcomes[2].Status)
	assert.Equal(t, writers.OutcomeFailed, res.Outcomes[3].Status)
}

func TestPulumiWriterForbiddenMapsDeterministicallyWithoutLeaks(t *testing.T) {
	t.Parallel()
	pub := samplePublication(t, true)
	fake := &fakeMetadataClient{
		getStackFn: func(context.Context, pulumicloud.StackRef) (pulumicloud.StackMetadata, error) {
			return pulumicloud.StackMetadata{Version: 42}, nil
		},
		setTagFn: func(context.Context, pulumicloud.StackRef, string, string, bool) error {
			return pulumicloud.ErrForbidden
		},
		upsertAnnotFn: func(context.Context, pulumicloud.StackRef, string, string, int, any) error {
			return pulumicloud.ErrForbidden
		},
	}

	res, err := pulumi.NewWriter(fake).Write(context.Background(), pub, writers.WriteOptions{})
	require.ErrorIs(t, err, writers.ErrPermissionDenied)
	assert.Contains(t, err.Error(), "stack write permission")
	assert.Contains(t, err.Error(), "myorg/myproj/dev")
	assert.True(t, res.HasFailures())
}

func TestPulumiWriterHTTPTestRoundTripSchemaAndTagPreservation(t *testing.T) {
	t.Parallel()
	tags := map[string]string{"owner": "platform", "finfocus:projected": "99.00 USD"}
	var savedAnnotation map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/stacks/myorg/myproj/dev":
			resp := map[string]any{
				"orgName":     "myorg",
				"projectName": "myproj",
				"stackName":   "dev",
				"version":     42,
				"tags":        maps.Clone(tags),
			}
			_ = json.NewEncoder(w).Encode(resp)
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/api/stacks/myorg/myproj/dev/tags/"):
			var body struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			tags[body.Name] = body.Value
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/stacks/myorg/myproj/dev/tags":
			var body struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			tags[body.Name] = body.Value
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPatch && r.URL.Path == "/api/stacks/myorg/myproj/dev/annotations/finfocus-cost":
			assert.Equal(t, "finfocus", r.URL.Query().Get("source"))
			assert.Equal(t, "1", r.URL.Query().Get("version"))
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if uerr := json.Unmarshal(raw, &savedAnnotation); uerr != nil {
				http.Error(w, uerr.Error(), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	pub := samplePublication(t, true)
	client := pulumicloud.NewMetadataClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
	res, err := pulumi.NewWriter(client).Write(context.Background(), pub, writers.WriteOptions{})
	require.NoError(t, err)
	assert.False(t, res.HasFailures())

	assert.Equal(t, "platform", tags["owner"], "non-finfocus tags must remain intact")
	assert.Equal(t, "173.61 USD", tags["finfocus:projected"])
	assert.Equal(t, "1.65 USD as of 2026-12-01", tags["finfocus:mtd"])
	assert.Equal(t, "1", tags["finfocus:unpriced"])

	require.NotNil(t, savedAnnotation)
	assert.InDelta(t, 1.0, savedAnnotation["schemaVersion"], 1e-9)
	assert.Equal(t, "2026-12-01T18:30:00Z", savedAnnotation["generatedAt"])
	assert.Equal(t, "0.5.11", savedAnnotation["finfocusVersion"])
	assert.InDelta(t, 42.0, savedAnnotation["stackUpdateVersion"], 1e-9)
	assert.Equal(t, "default", savedAnnotation["usageProfile"])
	assert.InDelta(t, 730.0, savedAnnotation["hoursPerMonth"], 1e-9)
	assert.Equal(t, "USD", savedAnnotation["currency"])
	resources, ok := savedAnnotation["resources"].([]any)
	require.True(t, ok)
	assert.Len(t, resources, 2)
}
