package docexamples_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/docexamples"
)

const sampleScript = `# page: docs/page.md
# exec bash -e commented.sh
exec bash -e run.sh
cmp stdout run.out
! exec bash -e fail.sh

-- run.sh --
# Show the version
finfocus --version
-- run.out --
finfocus version 1.2.3

-- fail.sh --
finfocus nope
-- commented.sh --
finfocus overview
-- unused.txt --
key: value
`

func parseSample(t *testing.T) docexamples.Script {
	t.Helper()
	script, err := docexamples.Parse("page.txtar", []byte(sampleScript))
	require.NoError(t, err)
	return script
}

func TestParse(t *testing.T) {
	t.Parallel()
	script := parseSample(t)
	assert.Equal(t, "page.txtar", script.Name)
	assert.Equal(t, "docs/page.md", script.Page)

	_, err := docexamples.Parse("page.txtar", []byte("exec bash -e run.sh\n"))
	require.ErrorIs(t, err, docexamples.ErrInvalidExample)
	assert.Contains(t, err.Error(), "page.txtar must start with")

	_, err = docexamples.Parse("page.txtar", []byte("# page: docs/page.md\n[!jq] skip\n"))
	require.NoError(t, err)
	for _, command := range []string{"stop", "skip 'later'"} {
		_, err = docexamples.Parse("page.txtar", []byte("# page: docs/page.md\n"+command+"\n"))
		require.ErrorIs(t, err, docexamples.ErrInvalidExample, command)
	}
}

func TestRender(t *testing.T) {
	t.Parallel()
	page := "Intro\n\n<!-- example: run.sh -->\n```bash\nstale\nlines\n```\n\n" +
		"<!-- example: run.out -->\n```text\n```\n\n```text\nuntouched\n```\n"
	want := "Intro\n\n<!-- example: run.sh -->\n```bash\n# Show the version\nfinfocus --version\n```\n\n" +
		"<!-- example: run.out -->\n```text\nfinfocus version 1.2.3\n```\n\n```text\nuntouched\n```\n"

	script := parseSample(t)
	got, err := script.Render(page)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	again, err := script.Render(got)
	require.NoError(t, err)
	assert.Equal(t, got, again)
}

func TestRenderKeepsLongerFence(t *testing.T) {
	t.Parallel()
	page := "<!-- example: run.out -->\n````text\nold\n```\nold\n````\nafter\n```text\nkept\n```\n"
	got, err := parseSample(t).Render(page)
	require.NoError(t, err)
	want := "<!-- example: run.out -->\n````text\nfinfocus version 1.2.3\n````\nafter\n```text\nkept\n```\n"
	assert.Equal(t, want, got)
}

func TestRenderErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		page        string
		errContains string
	}{
		{"unknown file", "<!-- example: other.sh -->\n```bash\n```\n", "has no file other.sh"},
		{
			"command that only a comment runs",
			"<!-- example: commented.sh -->\n```bash\n```\n",
			"never runs commented.sh",
		},
		{"unused config", "<!-- example: unused.txt -->\n```yaml\n```\n", "never uses unused.txt"},
		{"output that the page does not show", "```text\nfinfocus version\n```\n", "does not show run.out"},
		{"no code block", "<!-- example: run.sh -->\ntext\n", "no code block follows"},
		{"marker on the last line", "<!-- example: run.sh -->", "no code block follows"},
		{"open code block", "<!-- example: run.sh -->\n```bash\nfinfocus\n", "is not closed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseSample(t).Render(tt.page)
			require.ErrorIs(t, err, docexamples.ErrInvalidExample)
			assert.Contains(t, err.Error(), tt.errContains)
		})
	}
}

func TestRenderRejectsOutputThatIsNotCompared(t *testing.T) {
	t.Parallel()
	script, err := docexamples.Parse("page.txtar", []byte("# page: docs/page.md\nexists run.out\n-- run.out --\nold\n"))
	require.NoError(t, err)
	_, err = script.Render("<!-- example: run.out -->\n```text\nold\n```\n")
	require.ErrorIs(t, err, docexamples.ErrInvalidExample)
	assert.Contains(t, err.Error(), "never compares run.out")
}

func TestCommands(t *testing.T) {
	t.Parallel()
	page := "finfocus in prose\n" +
		"```bash\n# finfocus in a comment\ncd finfocus\ngit clone https://github.com/rshade/finfocus\n" +
		"ls ~/.finfocus/plugins\nfinfocus\n  finfocus overview\nA=1 B=2 finfocus cost actual\n" +
		"cat x | finfocus overview\n```\n" +
		"```yaml\nsteps:\n  - run: finfocus cost projected\n```\n" +
		"```text\nfinfocus version 1.2.3\n```\n" +
		"```json\nfinfocus\n```\n" +
		"```\n$ finfocus plugin list\n./bin/finfocus logs\n```\n" +
		"~~~bash\n```\nfinfocus updates\n~~~\n" +
		"A hard line break\\\n```bash\nfinfocus version\n```\n"
	assert.Equal(t, []string{
		"finfocus",
		"finfocus overview",
		"A=1 B=2 finfocus cost actual",
		"cat x | finfocus overview",
		"finfocus cost projected",
		"finfocus plugin list",
		"./bin/finfocus logs",
		"finfocus updates",
		"finfocus version",
	}, docexamples.Commands(page))
}

func TestUncovered(t *testing.T) {
	t.Parallel()
	page := "```bash\nfinfocus --version\nfinfocus nope\nfinfocus overview\n```\n"
	assert.Equal(t, []string{"finfocus overview"}, parseSample(t).Uncovered(page),
		"a file that only a comment runs does not cover its commands")

	continued, err := docexamples.Parse("page.txtar", []byte(
		"# page: docs/page.md\nexec bash -e run.sh\n-- run.sh --\nfinfocus cost \\\n  --stack dev\n"))
	require.NoError(t, err)
	assert.Empty(t, continued.Uncovered("```bash\nfinfocus cost \\\n  --stack dev\n```\n"))
	assert.Equal(t, []string{"finfocus cost --stack prod"},
		continued.Uncovered("```bash\nfinfocus cost \\\n  --stack prod\n```\n"))
	assert.Equal(t, []string{"finfocus cost--stack dev"},
		continued.Uncovered("```bash\nfinfocus cost\\\n--stack dev\n```\n"), "bash joins the words")
}

func TestSync(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	scripts := filepath.Join(root, docexamples.ScriptsDir)
	require.NoError(t, os.MkdirAll(scripts, 0o750))
	_, err := docexamples.Sync(root)
	require.ErrorIs(t, err, docexamples.ErrInvalidExample, "an empty directory must not pass as covered")

	require.NoError(t, os.WriteFile(filepath.Join(scripts, "page.txtar"), []byte(sampleScript), 0o600))
	_, err = docexamples.Sync(root)
	require.ErrorIs(t, err, os.ErrNotExist)

	page := filepath.Join(root, "docs", "page.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(page), 0o750))
	require.NoError(t, os.WriteFile(page, []byte("<!-- example: run.out -->\n```text\nold\n```\n"), 0o600))
	changed, err := docexamples.Sync(root)
	require.NoError(t, err)
	assert.Equal(t, []string{"docs/page.md"}, changed)
	data, err := os.ReadFile(page)
	require.NoError(t, err)
	assert.Contains(t, string(data), "finfocus version 1.2.3")

	changed, err = docexamples.Sync(root)
	require.NoError(t, err)
	assert.Empty(t, changed)
}
