// Stand-in for the pulumi CLI in the documentation examples. It answers the
// read-only commands finfocus runs from the files in the current directory and
// never contacts a backend.
package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// deployedAgo keeps the stack too new for a drift estimate, which would
// otherwise change with the day of the month.
const deployedAgo = 36 * time.Hour

func main() {
	output, err := answer(strings.Join(os.Args[1:], " "))
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake pulumi:", err)
		os.Exit(1)
	}
	fmt.Print(output)
}

func answer(command string) (string, error) {
	deployed := time.Now().Add(-deployedAgo).UTC().Format(time.RFC3339)
	switch {
	case strings.HasPrefix(command, "version"):
		return "v3.283.0\n", nil
	case strings.HasPrefix(command, "stack ls"):
		return `[{"name":"dev","current":true}]`, nil
	case strings.HasPrefix(command, "stack history"):
		return fmt.Sprintf(`[{"kind":"update","startTime":%q,"endTime":%q,"message":"","environment":{},`+
			`"config":{},"result":"succeeded","version":1}]`, deployed, deployed), nil
	case strings.HasPrefix(command, "stack export"):
		state, err := os.ReadFile("state.json")
		return strings.ReplaceAll(string(state), "DEPLOYED_AT", deployed), err
	case strings.HasPrefix(command, "preview"):
		plan, err := os.ReadFile("plan.json")
		return string(plan), err
	}
	return "", fmt.Errorf("unexpected command %q", command)
}
