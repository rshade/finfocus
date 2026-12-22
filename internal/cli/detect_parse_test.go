package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/cli"
)

func TestDetectProjectSource_ParseFormats(t *testing.T) {
	t.Run("detects cloudformation yaml", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(
			filepath.Join(dir, "template.yaml"),
			[]byte("AWSTemplateFormatVersion: '2010-09-09'\nResources: {}\n"),
			0o600,
		))
		t.Chdir(dir)
		got, err := cli.DetectProjectOrParseSource(".")
		require.NoError(t, err)
		assert.Equal(t, cli.ProjectKindParse, got.Kind)
		assert.Equal(t, "cfn", got.Format)
	})

	t.Run("detects sam template", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(
			filepath.Join(dir, "sam.yml"),
			[]byte("Transform: AWS::Serverless-2016-10-31\nResources: {}\n"),
			0o600,
		))
		t.Chdir(dir)
		got, err := cli.DetectProjectOrParseSource(".")
		require.NoError(t, err)
		assert.Equal(t, cli.ProjectKindParse, got.Kind)
		assert.Equal(t, "cfn", got.Format)
	})

	t.Run("detects helm chart", func(t *testing.T) {
		dir := t.TempDir()
		writeMarker(t, dir, "Chart.yaml")
		t.Chdir(dir)
		got, err := cli.DetectProjectOrParseSource(".")
		require.NoError(t, err)
		assert.Equal(t, cli.ProjectKindParse, got.Kind)
		assert.Equal(t, "helm", got.Format)
	})

	t.Run("detects kustomize", func(t *testing.T) {
		dir := t.TempDir()
		writeMarker(t, dir, "kustomization.yaml")
		t.Chdir(dir)
		got, err := cli.DetectProjectOrParseSource(".")
		require.NoError(t, err)
		assert.Equal(t, cli.ProjectKindParse, got.Kind)
		assert.Equal(t, "kustomize", got.Format)
	})

	t.Run("detects bicep", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "main.bicep"), []byte("param loc string\n"), 0o600))
		t.Chdir(dir)
		got, err := cli.DetectProjectOrParseSource(".")
		require.NoError(t, err)
		assert.Equal(t, cli.ProjectKindParse, got.Kind)
		assert.Equal(t, "bicep", got.Format)
	})

	t.Run("ignores plain yaml without cfn marker", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("foo: bar\n"), 0o600))
		t.Chdir(dir)
		_, err := cli.DetectProjectOrParseSource(".")
		require.ErrorIs(t, err, cli.ErrNoProjectMarker)
	})

	t.Run("native detection ignores parser markers", func(t *testing.T) {
		dir := t.TempDir()
		writeMarker(t, dir, "Chart.yaml")
		t.Chdir(dir)
		_, err := cli.DetectProjectSource(".")
		require.ErrorIs(t, err, cli.ErrNoProjectMarker)
	})

	t.Run("pulumi and terraform take precedence", func(t *testing.T) {
		dir := t.TempDir()
		writeMarker(t, dir, "Chart.yaml")
		writeMarker(t, dir, "main.tf")
		t.Chdir(dir)
		got, err := cli.DetectProjectOrParseSource(".")
		require.NoError(t, err)
		assert.Equal(t, cli.ProjectKindTerraform, got.Kind)
	})

	t.Run("parent pulumi wins over child plain cfn yaml", func(t *testing.T) {
		parent := t.TempDir()
		writeMarker(t, parent, "Pulumi.yaml")
		child := filepath.Join(parent, "sub")
		require.NoError(t, os.Mkdir(child, 0o700))
		require.NoError(t, os.WriteFile(
			filepath.Join(child, "template.yaml"),
			[]byte("AWSTemplateFormatVersion: '2010-09-09'\n"),
			0o600,
		))
		t.Chdir(child)
		got, err := cli.DetectProjectOrParseSource(".")
		require.NoError(t, err)
		assert.Equal(t, cli.ProjectKindPulumi, got.Kind)
	})
}
