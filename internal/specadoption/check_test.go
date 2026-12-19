package specadoption_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/rshade/finfocus/internal/specadoption"
)

func fakeNames() specadoption.Names {
	return specadoption.Names{
		All: []string{
			"t.v1.Kind.KIND_A",
			"t.v1.Kind.KIND_B",
			"t.v1.Old.amount",
			"t.v1.Record.cost",
			"t.v1.Record.region",
			"t.v1.Svc",
			"t.v1.Svc.Get",
		},
		Containers: map[string]bool{"t.v1.Kind": true, "t.v1.Old": true, "t.v1.Record": true},
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()

	baseline := []string{"t.v1.Kind", "t.v1.Kind.KIND_A", "t.v1.Old", "t.v1.Old.amount", "t.v1.Svc", "t.v1.Svc.Get"}

	tests := []struct {
		name     string
		baseline []string
		adoption map[string]string
		want     specadoption.Report
	}{
		{
			name:     "EverythingClassified",
			baseline: baseline,
			adoption: map[string]string{
				"t.v1.Kind.KIND_B": "#2561",
				"t.v1.Record.*":    "n/a: FOCUS record core never reads",
			},
		},
		{
			name:     "NewNamesUnclassified",
			baseline: baseline,
			adoption: map[string]string{"t.v1.Kind.KIND_B": "#2561"},
			want:     specadoption.Report{Unclassified: []string{"t.v1.Record.cost", "t.v1.Record.region"}},
		},
		{
			name:     "StaleBaselineName",
			baseline: append([]string{"t.v1.Gone.field"}, baseline...),
			adoption: map[string]string{"t.v1.Kind.KIND_B": "#1", "t.v1.Record.*": "n/a: unused"},
			want:     specadoption.Report{StaleBaseline: []string{"t.v1.Gone.field"}},
		},
		{
			name:     "StaleAdoptionName",
			baseline: baseline,
			adoption: map[string]string{
				"t.v1.Kind.KIND_B":    "#1",
				"t.v1.Record.*":       "n/a: unused",
				"t.v1.Record.removed": "#3",
			},
			want: specadoption.Report{StaleAdoption: []string{"t.v1.Record.removed"}},
		},
		{
			name:     "PackageWildcardRejected",
			baseline: baseline,
			adoption: map[string]string{"t.v1.*": "n/a: everything"},
			want: specadoption.Report{
				Unclassified:  []string{"t.v1.Kind.KIND_B", "t.v1.Record.cost", "t.v1.Record.region"},
				StaleAdoption: []string{"t.v1.*"},
			},
		},
		{
			name: "WildcardOverServiceRejected",
			baseline: []string{
				"t.v1.Kind.KIND_A",
				"t.v1.Kind.KIND_B",
				"t.v1.Old.amount",
				"t.v1.Record.cost",
				"t.v1.Record.region",
			},
			adoption: map[string]string{"t.v1.Svc.*": "n/a: unused"},
			want: specadoption.Report{
				Unclassified:  []string{"t.v1.Svc", "t.v1.Svc.Get"},
				StaleAdoption: []string{"t.v1.Svc.*"},
			},
		},
		{
			name:     "WildcardCoveringOnlyBaselineIsStale",
			baseline: baseline,
			adoption: map[string]string{
				"t.v1.Kind.KIND_B": "#1",
				"t.v1.Record.*":    "n/a: unused",
				"t.v1.Old.*":       "n/a: unused",
			},
			want: specadoption.Report{StaleAdoption: []string{"t.v1.Old.*"}},
		},
		{
			name:     "WildcardOverMessageWithBaselineNamesIsStale",
			baseline: baseline,
			adoption: map[string]string{"t.v1.Kind.*": "n/a: unused", "t.v1.Record.*": "n/a: unused"},
			want: specadoption.Report{
				Unclassified:  []string{"t.v1.Kind.KIND_B"},
				StaleAdoption: []string{"t.v1.Kind.*"},
			},
		},
		{
			name:     "WildcardWithIssueIsMalformed",
			baseline: baseline,
			adoption: map[string]string{"t.v1.Kind.KIND_B": "#1", "t.v1.Record.*": "#2"},
			want: specadoption.Report{Malformed: []string{
				`t.v1.Record.*: a wildcard must be "n/a: <reason>"; list each name core adopts with its issue`,
			}},
		},
		{
			name:     "BaselineNameRepeatedInAdoption",
			baseline: baseline,
			adoption: map[string]string{"t.v1.Kind.KIND_B": "#1", "t.v1.Record.*": "n/a: unused", "t.v1.Svc.Get": "#3"},
			want:     specadoption.Report{Redundant: []string{"t.v1.Svc.Get"}},
		},
		{
			name:     "MalformedValuesStillCountAsListed",
			baseline: baseline,
			adoption: map[string]string{"t.v1.Kind.KIND_B": "TODO", "t.v1.Record.*": "n/a:"},
			want: specadoption.Report{Malformed: []string{
				`t.v1.Kind.KIND_B: "TODO" is neither "#NNNN" nor "n/a: <reason>"`,
				`t.v1.Record.*: "n/a:" is neither "#NNNN" nor "n/a: <reason>"`,
			}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := specadoption.Check(fakeNames(), tt.baseline, tt.adoption)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestCheckWildcardOverOldEmptyMessage covers a message that existed with no
// fields when the baseline was seeded: it has no member lines, so only its own
// baseline line shows it is not new.
func TestCheckWildcardOverOldEmptyMessage(t *testing.T) {
	t.Parallel()

	names := specadoption.Names{
		All:        []string{"t.v1.WasEmpty.added"},
		Containers: map[string]bool{"t.v1.WasEmpty": true},
	}
	got := specadoption.Check(names, []string{"t.v1.WasEmpty"}, map[string]string{"t.v1.WasEmpty.*": "n/a: unused"})
	assert.Equal(t, specadoption.Report{
		Unclassified:  []string{"t.v1.WasEmpty.added"},
		StaleAdoption: []string{"t.v1.WasEmpty.*"},
	}, got)
}

func TestBaselineNamesIncludeContainers(t *testing.T) {
	t.Parallel()

	names := specadoption.Names{
		All:        []string{"t.v1.Kind.KIND_A"},
		Containers: map[string]bool{"t.v1.Kind": true, "t.v1.WasEmpty": true},
	}
	assert.ElementsMatch(t, []string{"t.v1.Kind.KIND_A", "t.v1.Kind", "t.v1.WasEmpty"}, names.BaselineNames())
	assert.Empty(t, specadoption.Check(names, names.BaselineNames(), nil).StaleBaseline,
		"message and enum lines in the baseline are not stale")
}

func TestReportErrListsEveryProblem(t *testing.T) {
	t.Parallel()

	require.NoError(t, specadoption.Report{}.Err())

	err := specadoption.Report{
		Unclassified:  []string{"t.v1.Svc.New"},
		StaleBaseline: []string{"t.v1.Gone.field"},
		StaleAdoption: []string{"t.v1.*"},
		Redundant:     []string{"t.v1.Svc.Get"},
		Malformed:     []string{"t.v1.Kind.KIND_B: bad"},
	}.Err()
	require.Error(t, err)
	for _, want := range []string{
		"1 new finfocus-spec names have no decision",
		`name: "#NNNN"`,
		`name: "n/a: <reason>"`,
		"  t.v1.Svc.New\n",
		"Delete these lines:\n  t.v1.Gone.field\n",
		"  t.v1.*\n",
		"  t.v1.Svc.Get\n",
		"  t.v1.Kind.KIND_B: bad\n",
	} {
		assert.Contains(t, err.Error(), want)
	}
}

func TestValidClassification(t *testing.T) {
	t.Parallel()

	valid := []string{"#1", "#2571", "n/a: plugin-side validator", "n/a: zero value"}
	for _, value := range valid {
		require.NoError(t, specadoption.ValidClassification(value), value)
	}
	invalid := []string{"", "TODO", "#", "#0", "#12a", "2571", "n/a:", "n/a: ", "n/a:   ", "n/a:reason", "N/A: reason"}
	for _, value := range invalid {
		require.Error(t, specadoption.ValidClassification(value), value)
	}
	assert.ErrorContains(t, specadoption.ValidClassification(""), "quote it")
}

func TestParseAdoption(t *testing.T) {
	t.Parallel()

	t.Run("CommentsOnlyIsEmpty", func(t *testing.T) {
		t.Parallel()
		got, err := specadoption.ParseAdoption([]byte("# nothing yet\n"))
		require.NoError(t, err)
		assert.Empty(t, got)
	})
	t.Run("QuotedValues", func(t *testing.T) {
		t.Parallel()
		got, err := specadoption.ParseAdoption([]byte("t.v1.A.b: \"#12\"\nt.v1.C.*: \"n/a: unused\"\n"))
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"t.v1.A.b": "#12", "t.v1.C.*": "n/a: unused"}, got)
	})
	t.Run("UnquotedIssueIsAComment", func(t *testing.T) {
		t.Parallel()
		got, err := specadoption.ParseAdoption([]byte("t.v1.A.b: #12\n"))
		require.NoError(t, err)
		require.Contains(t, got, "t.v1.A.b")
		assert.ErrorContains(t, specadoption.ValidClassification(got["t.v1.A.b"]), "quote it")
	})
	t.Run("UnquotedNotApplicableFails", func(t *testing.T) {
		t.Parallel()
		_, err := specadoption.ParseAdoption([]byte("t.v1.A.b: n/a: unused\n"))
		assert.ErrorContains(t, err, "quote each value")
	})
	t.Run("DuplicateKeyFails", func(t *testing.T) {
		t.Parallel()
		_, err := specadoption.ParseAdoption([]byte("t.v1.A.b: \"#1\"\nt.v1.A.b: \"#2\"\n"))
		assert.Error(t, err)
	})
	t.Run("SecondDocumentFails", func(t *testing.T) {
		t.Parallel()
		_, err := specadoption.ParseAdoption([]byte("t.v1.A.b: \"#1\"\n---\nt.v1.A.b: TODO\n"))
		assert.ErrorContains(t, err, "one YAML document")
	})
}

func TestBaselineFormat(t *testing.T) {
	t.Parallel()

	data := specadoption.FormatBaseline("v0.8.2", []string{"t.v1.B.x", "t.v1.A.y", "t.v1.B.x"})
	assert.Equal(t, "# finfocus-spec v0.8.2\nt.v1.A.y\nt.v1.B.x\n", string(data))

	version, names, err := specadoption.ParseBaseline(data)
	require.NoError(t, err)
	assert.Equal(t, "v0.8.2", version)
	assert.Equal(t, []string{"t.v1.A.y", "t.v1.B.x"}, names)

	_, _, err = specadoption.ParseBaseline([]byte("t.v1.A.y\n"))
	require.Error(t, err)
	_, _, err = specadoption.ParseBaseline([]byte("# finfocus-spec \nt.v1.A.y\n"))
	assert.Error(t, err)
}

func TestCollect(t *testing.T) {
	t.Parallel()

	methodOption := func(name string, number int32) *descriptorpb.FieldDescriptorProto {
		return &descriptorpb.FieldDescriptorProto{
			Name: proto.String(name), Number: proto.Int32(number),
			Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
			Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
			Extendee: proto.String(".google.protobuf.MethodOptions"),
		}
	}
	file := &descriptorpb.FileDescriptorProto{
		Name:       proto.String("t/v1/t.proto"),
		Package:    proto.String("t.v1"),
		Syntax:     proto.String("proto3"),
		Dependency: []string{"google/protobuf/descriptor.proto"},
		Extension:  []*descriptorpb.FieldDescriptorProto{methodOption("gate", 50001)},
		MessageType: []*descriptorpb.DescriptorProto{{
			Name: proto.String("Record"),
			Field: []*descriptorpb.FieldDescriptorProto{
				{
					Name: proto.String("cost"), Number: proto.Int32(1), JsonName: proto.String("cost"),
					Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					Type:  descriptorpb.FieldDescriptorProto_TYPE_DOUBLE.Enum(),
				},
				{
					Name: proto.String("tags"), Number: proto.Int32(2), JsonName: proto.String("tags"),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".t.v1.Record.TagsEntry"),
				},
			},
			NestedType: []*descriptorpb.DescriptorProto{
				{
					Name:    proto.String("TagsEntry"),
					Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
					Field: []*descriptorpb.FieldDescriptorProto{
						{
							Name: proto.String("key"), Number: proto.Int32(1), JsonName: proto.String("key"),
							Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
							Type:  descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						},
						{
							Name: proto.String("value"), Number: proto.Int32(2), JsonName: proto.String("value"),
							Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
							Type:  descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						},
					},
				},
				{
					Name: proto.String("Line"),
					Field: []*descriptorpb.FieldDescriptorProto{{
						Name: proto.String("sku"), Number: proto.Int32(1), JsonName: proto.String("sku"),
						Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:  descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
					}},
				},
			},
			Extension: []*descriptorpb.FieldDescriptorProto{methodOption("nested_gate", 50002)},
			EnumType: []*descriptorpb.EnumDescriptorProto{
				{
					Name: proto.String("Status"),
					Value: []*descriptorpb.EnumValueDescriptorProto{
						{Name: proto.String("STATUS_UNSPECIFIED"), Number: proto.Int32(0)},
					},
				},
			},
		}},
		EnumType: []*descriptorpb.EnumDescriptorProto{
			{
				Name: proto.String("Kind"),
				Value: []*descriptorpb.EnumValueDescriptorProto{
					{Name: proto.String("KIND_UNSPECIFIED"), Number: proto.Int32(0)},
				},
			},
		},
		Service: []*descriptorpb.ServiceDescriptorProto{{
			Name: proto.String("Svc"),
			Method: []*descriptorpb.MethodDescriptorProto{{
				Name:       proto.String("Get"),
				InputType:  proto.String(".t.v1.Record"),
				OutputType: proto.String(".t.v1.Record"),
			}},
		}},
	}
	fd, err := protodesc.NewFile(file, protoregistry.GlobalFiles)
	require.NoError(t, err)
	files := new(protoregistry.Files)
	require.NoError(t, files.RegisterFile(fd))

	got := specadoption.Collect(files, "t.v1")
	assert.Equal(t, []string{
		"t.v1.Kind.KIND_UNSPECIFIED",
		"t.v1.Record.Line.sku",
		"t.v1.Record.Status.STATUS_UNSPECIFIED",
		"t.v1.Record.cost",
		"t.v1.Record.nested_gate",
		"t.v1.Record.tags",
		"t.v1.Svc",
		"t.v1.Svc.Get",
		"t.v1.gate",
	}, got.All)
	assert.Equal(t, map[string]bool{
		"t.v1.Kind":          true,
		"t.v1.Record":        true,
		"t.v1.Record.Line":   true,
		"t.v1.Record.Status": true,
	}, got.Containers)
}
