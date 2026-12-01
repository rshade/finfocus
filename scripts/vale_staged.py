"""Report Vale findings on added lines in the documentation.

With one argument (the Vale binary) it checks the staged changes and fails only
on an error, as CI does. With a second argument, a base ref, it checks the
lines the current branch adds since its merge base with that ref and fails on
any finding, so a branch is clean at every alert level before its pull request
opens (CI posts warnings and suggestions as review comments too).
"""

import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile


DOCS = "docs/src/content/docs"
HUNK = re.compile(rb"^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@", re.MULTILINE)


def git(*args):
    return subprocess.check_output(["git", *args])


def added_lines(old_blob, new_blob):
    patch = git(
        "diff", "--unified=0", "--inter-hunk-context=0", "--no-color",
        "--no-ext-diff", "--no-textconv", "--text", old_blob, new_blob, "--",
    )
    for hunk in HUNK.finditer(patch):
        start = int(hunk[1])
        yield range(start, start + int(hunk[2] or b"1"))


def staged_pages(base=None):
    # Include paths outside the docs tree so Git can detect cross-directory renames.
    if base:
        merge_base = git("merge-base", base, "HEAD").strip().decode()
        diff = git("diff", "--raw", "-z", "--no-abbrev", "--find-renames", merge_base, "HEAD", "--")
    else:
        diff = git("diff", "--cached", "--raw", "-z", "--no-abbrev", "--find-renames", "--")
    entries = iter(diff.split(b"\0")[:-1])
    for header in entries:
        old_mode, new_mode, old_blob, new_blob, status = header.split()
        path = os.fsdecode(next(entries))
        if status[:1] in (b"R", b"C"):
            path = os.fsdecode(next(entries))
        if not (
            new_mode.startswith(b"100")
            and path.startswith(DOCS + "/")
            and path.endswith((".md", ".mdx"))
        ):
            continue

        # A new regular file has no previous text. For an edited or renamed
        # file, compare its blobs so a rename alone contributes zero lines.
        ranges = None
        if old_mode.startswith(b":100"):
            ranges = tuple(added_lines(old_blob, new_blob))
            if not any(ranges):
                continue
        yield path, new_blob, ranges


def lint_pages(vale, pages):
    config = Path("docs/.vale.ini").resolve()
    with tempfile.TemporaryDirectory(prefix="finfocus-vale-") as snapshot:
        for path, (blob, _) in pages.items():
            copy = Path(snapshot, path)
            copy.parent.mkdir(parents=True, exist_ok=True)
            copy.write_bytes(git("cat-file", "blob", blob))
        run = subprocess.run(
            [vale, f"--config={config}", "--no-global", "--output=JSON", "--no-exit", DOCS],
            cwd=snapshot,
            stdout=subprocess.PIPE,
            check=True,
        )
        return json.loads(run.stdout)


def main(vale, base=None):
    if base is not None:
        if not base:
            print("Branch mode needs a base ref, such as origin/main.", file=sys.stderr)
            return 2
        # Branch mode reads committed blobs, so docs that are not committed yet
        # would pass unchecked. Commit them first, then run it before pushing.
        if git("status", "--porcelain", "--untracked-files=all", "--", DOCS).strip():
            print(f"Uncommitted changes under {DOCS}: commit them, then run this check.", file=sys.stderr)
            return 2
    pages = {path: (blob, ranges) for path, blob, ranges in staged_pages(base)}
    if not pages:
        return 0
    if not vale:
        print("Vale is unavailable. Install it with mise, then run make docs-vale-setup.", file=sys.stderr)
        return 2

    # Vale checks complete pages for markup context. Filter its findings to
    # the ranges Git reports on the new side of each hunk, as CI does.
    failed = False
    for path, findings in sorted(lint_pages(vale, pages).items()):
        path = Path(path).as_posix()
        _, ranges = pages[path]
        for finding in findings:
            line = finding["Line"]
            if ranges is not None and not any(line in added for added in ranges):
                continue
            severity = finding["Severity"]
            column = finding["Span"][0]
            print(f"{path}:{line}:{column}: {severity}: {finding['Message']} ({finding['Check']})")
            failed |= severity == "error" or base is not None
    return int(failed)


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1], sys.argv[2] if len(sys.argv) > 2 else None))
    except (OSError, subprocess.CalledProcessError, ValueError) as error:
        print(f"Vale check failed ({error}). Run make docs-vale-setup.", file=sys.stderr)
        sys.exit(2)
