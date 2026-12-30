---
name: speckit-status
description: Show the current Spec Kit workflow status, artifact completeness, and recommended next action for the selected feature. Use when the user asks where a feature stands, what is left to do, or what to run next.
---

# Spec Kit Status

Read and follow
[the shared command](../../../.specify/extensions/status/commands/status.md).
That file is the maintained workflow; run its shell commands from the repository
root.

Treat any arguments in the user's invocation as the command's `$ARGUMENTS`. The
command names the next step with a token such as `__SPECKIT_COMMAND_PLAN__`.
Show the matching skill in this directory instead, such as `speckit-plan`.
