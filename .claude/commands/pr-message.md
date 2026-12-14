---
description: Generate PR_MESSAGE.md from session context with validation
---

# PR Message Generation Protocol

Generate a `PR_MESSAGE.md` file based on the current session context.
Ensures it passes both commitlint and markdownlint validation.

## Requirements

The generated `PR_MESSAGE.md` must:

1. **Follow commitlint conventions** - First line is the commit subject (type(scope): description)
2. **Pass markdownlint** - Using `--disable MD041` since first line is commit subject, not a heading
3. **Include issue reference** - Use `Closes #<issue-number>` format
4. **Summarize session work** - Extract what was actually done in this session
5. **NO redundant sections** - Do NOT include a `## Commit Message` section

## PR_MESSAGE.md Format

```text
type(scope): brief description

## Summary

- Expand on the commit subject with additional context
- Do NOT simply restate the commit subject line
- Focus on user-visible functionality and purpose
- Wrap long lines at ~70 characters for readability

## Test plan

- [x] Completed validation steps
- [x] `make lint` passes with zero issues
- [x] `make test` passes
- [ ] Pending items if any

## Changes

### New files

- `path/to/file.go` - Brief description of purpose

### Modified files

- `path/to/existing.go` - What was changed

### Housekeeping (optional)

- Any cleanup, renames, or organizational changes

Closes #<issue-number>
```

## Commit Types

Use the appropriate type based on the work done:

- `feat` - New feature
- `fix` - Bug fix
- `docs` - Documentation only
- `style` - Formatting, no code change
- `refactor` - Code restructuring without behavior change
- `perf` - Performance improvement
- `test` - Adding/updating tests
- `chore` - Maintenance tasks, dependencies
- `ci` - CI/CD changes

## Generation Steps

1. **Analyze Session Context**: Review what was accomplished in this session
2. **Detect Issue Number**: Use the Issue Number Detection algorithm below (NEVER guess from branch digits)
3. **Determine Commit Type**: Based on the nature of changes
4. **Write PR_MESSAGE.md**: Create the file with proper format
5. **Update .gitignore**: Add `PR_MESSAGE.md` to `.gitignore` if not already present
6. **Validate**: Run both linters

## Issue Number Detection

The issue number MUST be determined by searching GitHub, NOT by extracting
numbers from branch names or spec folders.

### Detection Algorithm

```bash
# Step 1: Get branch name
BRANCH=$(git branch --show-current)

# Step 2: Extract keywords (strip leading numbers and hyphens)
# Example: "125-greenops-equivalencies" → "greenops equivalencies"
KEYWORDS=$(echo "$BRANCH" | sed 's/^[0-9]*-//' | tr '-' ' ')

# Step 3: Search GitHub issues
gh issue list --search "$KEYWORDS" --state all --json number,title --limit 5
```

### Evaluation Rules

1. **Exactly 1 result** with title containing most keywords → Use that issue number
2. **0 results** → ASK the user for the issue number
3. **2+ results** → Show the options and ASK the user to pick
4. **Ambiguous match** → ASK the user to confirm

### Critical Rule

**NEVER** extract issue numbers from:

- Branch name digits (e.g., `125-` is NOT issue #125)
- Spec folder names (e.g., `specs/125-xyz/` is NOT issue #125)
- Worktree folder names (e.g., `worktrees/greenops-eq`)

These numbers are internal spec/task identifiers, NOT GitHub issue numbers.

### Example

```text
Branch: 125-greenops-equivalencies
Keywords: "greenops equivalencies"
Search: gh issue list --search "greenops equivalencies" --state all
Result: [{"number":303,"title":"Feature: GreenOps Impact Equivalencies"}]
Issue: #303 (NOT #125)
```

## Validation Commands

```bash
# Validate markdownlint (MD041 disabled - first line is commit subject, not heading)
npx markdownlint --disable MD041 -- PR_MESSAGE.md

# Validate commitlint
cat PR_MESSAGE.md | npx commitlint
```

## Critical Rules

1. **NEVER modify .markdownlint.json** - Use CLI flags instead
2. **NEVER add Claude attribution** - No "Generated with Claude Code" or "Co-Authored-By"
3. **Keep it concise** - PR descriptions should be scannable
4. **Ensure trailing newline** - File must end with a single newline
5. **Search GitHub for issue number** - Use `gh issue list --search` with keywords from branch name
6. **NEVER guess issue from branch digits** - Numbers like `125-` are spec IDs, not GitHub issues
7. **Ask when ambiguous** - If search returns 0, 2+, or unclear results, ask the user
8. **NO redundancy** - Summary must add NEW information, not restate the commit subject

## Success Criteria

- [ ] PR_MESSAGE.md created in project root
- [ ] PR_MESSAGE.md added to .gitignore (if not already present)
- [ ] First line follows commitlint format: `type(scope): description`
- [ ] Includes `Closes #<issue-number>`
- [ ] `npx markdownlint --disable MD041 -- PR_MESSAGE.md` passes
- [ ] `cat PR_MESSAGE.md | npx commitlint` passes
- [ ] No `## Commit Message` section
- [ ] Summary adds context beyond the commit subject (no redundant restatement)
- [ ] File ends with single newline
