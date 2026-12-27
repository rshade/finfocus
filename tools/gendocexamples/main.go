// Command gendocexamples copies the tested command examples in testdata/docs
// into the documentation pages. Run it from the repository root through
// `make docs-examples`. It is not part of a release.
package main

import (
	"fmt"
	"os"

	"github.com/rshade/finfocus/internal/docexamples"
)

func main() {
	changed, err := docexamples.Sync(".")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gendocexamples:", err)
		os.Exit(1)
	}
	for _, page := range changed {
		fmt.Fprintln(os.Stdout, "updated", page)
	}
}
