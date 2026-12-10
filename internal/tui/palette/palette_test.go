package palette_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"image/color"
	"io/fs"
	"math"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/tui/palette"
)

func relativeLuminance(c color.Color) float64 {
	r16, g16, b16, _ := c.RGBA()
	lin := func(v uint32) float64 {
		s := float64(v) / 65535.0
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r16) + 0.7152*lin(g16) + 0.0722*lin(b16)
}

func contrastRatio(fg, bg color.Color) float64 {
	l1 := relativeLuminance(fg)
	l2 := relativeLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestPaletteContrast(t *testing.T) {
	t.Parallel()

	backgrounds := []struct {
		name string
		col  color.Color
	}{
		{"FinFocusCanvas", lipgloss.Color("#0B0F14")},
		{"DarkTerminal", lipgloss.Color("#1E1E1E")},
		{"Black", lipgloss.Color("#000000")},
	}

	textRoles := []struct {
		name string
		col  color.Color
	}{
		{"OK", palette.OK},
		{"Warning", palette.Warning},
		{"BudgetCritical", palette.BudgetCritical},
		{"Critical", palette.Critical},
		{"Info", palette.Info},
		{"Spot", palette.Spot},
		{"Header", palette.Header},
		{"Label", palette.Label},
		{"Value", palette.Value},
		{"Highlight", palette.Highlight},
		{"Muted", palette.Muted},
		{"Spinner", palette.Spinner},
		{"Subtle", palette.Subtle},
		{"PriorityMedium", palette.PriorityMedium},
		{"SeriesPurple", palette.SeriesPurple},
		{"SeriesPink", palette.SeriesPink},
	}

	for _, role := range textRoles {
		for _, bg := range backgrounds {
			t.Run(role.name+"_on_"+bg.name, func(t *testing.T) {
				t.Parallel()
				require.NotNil(t, role.col)
				ratio := contrastRatio(role.col, bg.col)
				assert.GreaterOrEqual(t, ratio, 4.5, "contrast ratio for %s on %s was %.2f", role.name, bg.name, ratio)
			})
		}
	}

	uiRoles := []struct {
		name string
		col  color.Color
	}{
		{"Border", palette.Border},
		{"SelectedBg", palette.SelectedBg},
	}

	for _, role := range uiRoles {
		for _, bg := range backgrounds {
			t.Run(role.name+"_on_"+bg.name, func(t *testing.T) {
				t.Parallel()
				require.NotNil(t, role.col)
				ratio := contrastRatio(role.col, bg.col)
				assert.GreaterOrEqual(t, ratio, 3.0, "contrast ratio for %s on %s was %.2f", role.name, bg.name, ratio)
			})
		}
	}

	t.Run("Highlight_on_SelectedBg", func(t *testing.T) {
		t.Parallel()
		ratio := contrastRatio(palette.Highlight, palette.SelectedBg)
		assert.GreaterOrEqual(t, ratio, 4.5, "contrast ratio for Highlight on SelectedBg was %.2f", ratio)
	})
}

func TestPaletteDownsampling(t *testing.T) {
	t.Parallel()

	t.Run("status colors stay distinct on 256-color terminals", func(t *testing.T) {
		t.Parallel()
		statusRoles := []struct {
			name string
			col  color.Color
		}{
			{"OK", palette.OK},
			{"Warning", palette.Warning},
			{"BudgetCritical", palette.BudgetCritical},
			{"Critical", palette.Critical},
			{"PriorityMedium", palette.PriorityMedium},
		}
		seen := map[string]string{}
		for _, role := range statusRoles {
			index := fmt.Sprint(colorprofile.ANSI256.Convert(role.col))
			assert.NotContains(t, seen, index,
				"%s downsamples to the same ANSI-256 color as %s", role.name, seen[index])
			seen[index] = role.name
		}
	})

	t.Run("medium priority stays yellow apart from warning on 16-color terminals", func(t *testing.T) {
		t.Parallel()
		assert.NotEqual(t,
			colorprofile.ANSI.Convert(palette.Warning),
			colorprofile.ANSI.Convert(palette.PriorityMedium))
	})

	t.Run("muted text stays gray on 16-color terminals", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, ansi.BrightBlack, colorprofile.ANSI.Convert(palette.Muted))
	})
}

func lipglossPackageIdents(fileAST *ast.File) map[string]bool {
	idents := map[string]bool{}
	for _, imp := range fileAST.Imports {
		impPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil || impPath != "charm.land/lipgloss/v2" {
			continue
		}
		name := "lipgloss"
		if imp.Name != nil {
			name = imp.Name.Name
		}
		idents[name] = true
	}
	return idents
}

func findLipglossColorViolations(fset *token.FileSet, path, repoRoot string) ([]string, error) {
	fileAST, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return nil, err
	}
	idents := lipglossPackageIdents(fileAST)
	if len(idents) == 0 {
		return nil, nil
	}

	var violations []string
	ast.Inspect(fileAST, func(n ast.Node) bool {
		call, isCall := n.(*ast.CallExpr)
		if !isCall {
			return true
		}
		sel, isSel := call.Fun.(*ast.SelectorExpr)
		if !isSel || sel.Sel.Name != "Color" {
			return true
		}
		ident, isIdent := sel.X.(*ast.Ident)
		if !isIdent || !idents[ident.Name] {
			return true
		}
		pos := fset.Position(call.Pos())
		rel, relErr := filepath.Rel(repoRoot, pos.Filename)
		if relErr != nil {
			rel = pos.Filename
		}
		violations = append(violations, rel+":"+strconv.Itoa(pos.Line))
		return true
	})
	return violations, nil
}

func TestSingleColorSourceOfTruth(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok, "runtime.Caller failed")
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", ".."))
	allowedFile := filepath.Join(repoRoot, "internal", "tui", "palette", "palette.go")

	fset := token.NewFileSet()
	var violations []string

	for _, dir := range []string{"internal", "cmd"} {
		root := filepath.Join(repoRoot, dir)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") ||
				strings.HasSuffix(path, "_test.go") || path == allowedFile {
				return nil
			}
			fileViolations, findErr := findLipglossColorViolations(fset, path, repoRoot)
			if findErr != nil {
				return findErr
			}
			violations = append(violations, fileViolations...)
			return nil
		})
		require.NoError(t, err)
	}

	assert.Empty(t, violations, "lipgloss.Color() literals found outside internal/tui/palette/palette.go")
}
