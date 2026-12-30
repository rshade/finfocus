# Quickstart: Check Automatic Saving

Use a scratch home, so your own history is not touched.

```bash
export FINFOCUS_HOME="$(mktemp -d)"
finfocus plugin install aws-ce
finfocus cost actual --from "$(date -u -d '14 days ago' +%F)"
ls "$FINFOCUS_HOME/history"        # <project>@<stack>.daily.db
```

1. Run `finfocus cost history collect-daily` for the same window in a second
   scratch home. The billed, settled days match.
2. Hold the file open in another process and run the command again. The output
   and exit code match, and stderr has one warning after about one second.
3. Repeat with a read-only file, a truncated file, and
   `FINFOCUS_HISTORY_ENABLED=false`.
4. Start `finfocus --web --stack dev,test`, open both stacks, and stop it. Each
   stack has its own file.
