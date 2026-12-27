// Package docexamples keeps the command examples in the documentation in step
// with the binary. Each covered page has one testscript archive in ScriptsDir
// that holds the documented commands and output and runs them. The archive is
// the source: Render copies its files into the page. The package is used by
// tools/gendocexamples and is not part of the shipped binary.
package docexamples

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/tools/txtar"
)

const (
	// ScriptsDir holds the testscript archives, relative to the repository root.
	ScriptsDir = "testdata/docs"

	pageHeader  = "# page: "
	scriptExt   = ".sh"
	outputExt   = ".out"
	configExt   = ".yaml"
	pagePerm    = 0o644
	runCommand  = "exec bash -e "
	cmpCommand  = "cmp stdout "
	commentMark = "#"
)

// ErrInvalidExample is returned for a script or page that cannot be rendered.
var ErrInvalidExample = errors.New("invalid documentation example")

// Script is one testscript archive and the page it covers.
type Script struct {
	// Name is the archive's file name.
	Name string
	// Page is the documentation page, relative to the repository root.
	Page string

	body  string
	files map[string]string
}

// Load parses every archive in ScriptsDir under root, sorted by name.
func Load(root string) ([]Script, error) {
	paths, err := filepath.Glob(filepath.Join(root, ScriptsDir, "*.txtar"))
	if err != nil {
		return nil, fmt.Errorf("list scripts: %w", err)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("%w: no scripts in %s", ErrInvalidExample, ScriptsDir)
	}
	scripts := make([]Script, 0, len(paths))
	for _, path := range paths {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, fmt.Errorf("read script: %w", readErr)
		}
		script, parseErr := Parse(filepath.Base(path), data)
		if parseErr != nil {
			return nil, parseErr
		}
		scripts = append(scripts, script)
	}
	return scripts, nil
}

// Parse reads one archive. Its first line must name the page it covers.
func Parse(name string, data []byte) (Script, error) {
	archive := txtar.Parse(data)
	body := string(archive.Comment)
	first, _, _ := strings.Cut(body, "\n")
	page, ok := strings.CutPrefix(first, pageHeader)
	if !ok {
		return Script{}, fmt.Errorf("%w: %s must start with %q", ErrInvalidExample, name, pageHeader+"<path>")
	}
	script := Script{Name: name, Page: strings.TrimSpace(page), body: body, files: map[string]string{}}
	for _, file := range archive.Files {
		script.files[file.Name] = string(file.Data)
	}
	for _, command := range script.commands() {
		if verb := strings.Fields(command)[0]; verb == "stop" || verb == "skip" {
			return Script{}, fmt.Errorf("%w: %s always ends at %q", ErrInvalidExample, name, command)
		}
	}
	return script, nil
}

// Render returns page with the fenced block after each example marker replaced
// by the script file the marker names. A marker is a line of its own, directly
// above the opening fence:
//
//	<!-- example: overview.sh -->
//
// The script must run a rendered command and compare a rendered output, and the
// page must show every output and config file, so removing a marker cannot hide
// a block from the check.
func (s Script) Render(page string) (string, error) {
	marker := regexp.MustCompile(`^<!-- example: (\S+) -->$`)
	lines := strings.Split(page, "\n")
	rendered := make([]string, 0, len(lines))
	shown := map[string]bool{}
	for i := 0; i < len(lines); i++ {
		rendered = append(rendered, lines[i])
		match := marker.FindStringSubmatch(lines[i])
		if match == nil {
			continue
		}
		content, err := s.block(match[1])
		if err != nil {
			return "", err
		}
		open := i + 1
		var opener string
		if open < len(lines) {
			opener, _ = openFence(lines[open])
		}
		if opener == "" {
			return "", fmt.Errorf("%w: %s: no code block follows the %s marker", ErrInvalidExample, s.Page, match[1])
		}
		length := slices.IndexFunc(lines[open+1:], func(line string) bool { return closesFence(line, opener) })
		if length < 0 {
			return "", fmt.Errorf("%w: %s: the %s code block is not closed", ErrInvalidExample, s.Page, match[1])
		}
		rendered = append(rendered, lines[open], content, lines[open+1+length])
		shown[match[1]] = true
		i = open + 1 + length
	}
	for name := range s.files {
		if ext := filepath.Ext(name); (ext == outputExt || ext == configExt) && !shown[name] {
			return "", fmt.Errorf("%w: %s does not show %s", ErrInvalidExample, s.Page, name)
		}
	}
	return strings.Join(rendered, "\n"), nil
}

// openFence returns the backticks or tildes that open a code block and the
// block's language. The fence is empty when line opens no block.
func openFence(line string) (string, string) {
	match := regexp.MustCompile("^(`{3,}|~{3,})\\s*([^\\s`]*)").FindStringSubmatch(strings.TrimSpace(line))
	if match == nil {
		return "", ""
	}
	return match[1], match[2]
}

func closesFence(line, opener string) bool {
	line = strings.TrimSpace(line)
	return len(line) >= len(opener) && strings.Trim(line, opener[:1]) == ""
}

func (s Script) block(name string) (string, error) {
	content, ok := s.files[name]
	if !ok {
		return "", fmt.Errorf("%w: %s has no file %s", ErrInvalidExample, s.Name, name)
	}
	switch filepath.Ext(name) {
	case scriptExt:
		if !slices.Contains(s.executed(), name) {
			return "", fmt.Errorf("%w: %s never runs %s", ErrInvalidExample, s.Name, name)
		}
	case outputExt:
		if !slices.Contains(s.commands(), cmpCommand+name) {
			return "", fmt.Errorf("%w: %s never compares %s", ErrInvalidExample, s.Name, name)
		}
	default:
		if !s.uses(name) {
			return "", fmt.Errorf("%w: %s never uses %s", ErrInvalidExample, s.Name, name)
		}
	}
	return strings.TrimRight(content, "\n"), nil
}

// commands returns the script's own lines without comments.
func (s Script) commands() []string {
	var commands []string
	for line := range strings.Lines(s.body) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, commentMark) {
			commands = append(commands, line)
		}
	}
	return commands
}

func (s Script) executed() []string {
	var names []string
	for _, command := range s.commands() {
		if name, ok := strings.CutPrefix(strings.TrimPrefix(command, "! "), runCommand); ok {
			names = append(names, name)
		}
	}
	return names
}

func (s Script) uses(name string) bool {
	return slices.ContainsFunc(s.commands(), func(command string) bool {
		return slices.Contains(strings.Fields(command), name)
	})
}

// Uncovered returns the finfocus commands in page's code blocks that no
// executed file of the script holds.
func (s Script) Uncovered(page string) []string {
	covered := map[string]bool{}
	for _, name := range s.executed() {
		for line := range strings.Lines(joinContinued(s.files[name])) {
			covered[strings.TrimSpace(line)] = true
		}
	}
	var missing []string
	for _, command := range Commands(page) {
		if !covered[command] {
			missing = append(missing, command)
		}
	}
	return missing
}

// joinContinued puts a shell command that spans lines on one line, as bash does,
// and reduces the space between its words so that indentation does not matter.
func joinContinued(text string) string {
	joined := strings.ReplaceAll(text, "\\\n", "")
	return regexp.MustCompile(`[ \t]+`).ReplaceAllString(joined, " ")
}

// Commands returns the lines in page's code blocks that run finfocus. Text and
// JSON blocks show output, so they are skipped. A shell prompt and the "run:" key
// of a YAML step are dropped.
func Commands(page string) []string {
	invocation := regexp.MustCompile(`^(?:.*[|;&(]\s*)?(?:\w+=\S*\s+)*(?:\S*/)?finfocus(?:\s|$)`)
	prefix := regexp.MustCompile(`^(?:\$\s+|(?:- )?run:\s+)`)
	var commands []string
	var block strings.Builder
	opener, output := "", false
	for raw := range strings.Lines(page) {
		line := strings.TrimSpace(raw)
		if opener == "" {
			var language string
			opener, language = openFence(line)
			output = slices.Contains([]string{"text", "json", "jsonc"}, language)
			continue
		}
		if !closesFence(line, opener) {
			block.WriteString(raw)
			continue
		}
		opener = ""
		content := block.String()
		block.Reset()
		if output {
			continue
		}
		for command := range strings.Lines(joinContinued(content)) {
			command = prefix.ReplaceAllString(strings.TrimSpace(command), "")
			if !strings.HasPrefix(command, commentMark) && invocation.MatchString(command) {
				commands = append(commands, command)
			}
		}
	}
	return commands
}

// Sync rewrites every page whose examples differ from its script and returns
// the pages it changed.
func Sync(root string) ([]string, error) {
	scripts, err := Load(root)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, script := range scripts {
		path := filepath.Join(root, filepath.FromSlash(script.Page))
		current, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, fmt.Errorf("read page: %w", readErr)
		}
		rendered, renderErr := script.Render(string(current))
		if renderErr != nil {
			return nil, renderErr
		}
		if rendered == string(current) {
			continue
		}
		//nolint:gosec // G306: documentation pages are world-readable source files
		if writeErr := os.WriteFile(path, []byte(rendered), pagePerm); writeErr != nil {
			return nil, fmt.Errorf("write page: %w", writeErr)
		}
		changed = append(changed, script.Page)
	}
	return changed, nil
}
