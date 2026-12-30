# finfocus Project Context & Boundaries

This document defines the technical guardrails and architectural scope of the `finfocus` project. It serves as the primary reference for maintaining system integrity and preventing scope creep or architectural hallucinations.

## Core Architectural Identity
**Stateless CLI Orchestrator for Pulumi Infrastructure Cost Estimation**

`finfocus` is a lightweight, agnostic engine designed to bridge Pulumi infrastructure definitions with pricing data. It functions as a **transformer and aggregator**, not a primary data source. Its primary roles are:
1.  **Ingestion**: Extracting resource metadata from multiple sources:
    *   Planned changes (`pulumi preview --json`).
    *   Current infrastructure state (`pulumi state export` or via `stdin`).
    *   Real-time analysis via the Pulumi Analyzer plugin interface.
2.  **Orchestration**: Routing resource descriptors to specialized gRPC plugins or local YAML pricing specifications.
3.  **Aggregation**: Normalizing and summing costs across providers, services, and time periods.
4.  **Presentation**: Displaying results via CLI, JSON, or interactive TUI.

## Technical Boundaries ("Hard No's")
To maintain its role as a lightweight orchestrator, the following are explicitly **out of scope**:
*   **Direct Cloud API Calls**: The core engine MUST NOT call cloud provider pricing APIs (e.g., AWS Price List API) or usage APIs directly. All provider-specific logic belongs in plugins.
*   **Required Persistent State**: The core execution model is stateless — every command MUST produce correct results without any prior local state. However, finfocus uses **optional local persistence** (BoltDB) as a performance and accuracy aid:
    *   **Cost cache** (`~/.finfocus/cache/cache.db`): Avoids redundant plugin queries. Safe to delete; results rebuild on next run.
    *   **Resource history** (`~/.finfocus/history/history.db`): Tracks resource identity across billing periods for accurate month-long actual cost queries. Safe to delete; accuracy degrades for past periods but current queries still function.
    *   **Pulumi Cloud import cache** (buckets `pulumi_cloud_updates` and
        `pulumi_cloud_snapshots` inside `history.db`): Caches update metadata
        (kind, result, times, git commit, branch, pull request number, and
        resource change counts) and extracted resource identity only; never raw
        exports or resource properties. Safe to delete; an enabled import rebuilds the cache.
    *   **Daily actuals** (`<project>@<stack>.daily.db` in the history directory): One actual-cost amount per URN, cloud resource (its cloud ID, else its ARN), UTC day, and currency, written by `cost history collect-daily`. `overview`, `cost actual`, and each open dashboard stack also save the settled billed days they fetch, unless `cost.history.enabled` or `FINFOCUS_HISTORY_ENABLED` is false. A day stored before v0.5.20 has no recorded cloud resource and is never shown as a resource's bill. Every command works without it, but a deleted bill that is older than the provider's window (14 days for AWS) can't be fetched again, so a file found to be damaged is left unchanged and nothing is saved to it. The next collect rebuilds only the days it can still price as bills. A stored bill, and a day with no provenance, stays when a later collect has only an estimate for that day. It is not the projected timeline.
    *   **Recommendation dismissals** (`dismissed.json`): Persists user dismissal decisions.
    *   **Configuration files** (`config.hujson`, legacy `config.yaml`): Optional user settings. Editing them does not modify cloud infrastructure.
    *   The distinction: finfocus **functions correctly** without any persisted state, just with **degraded performance** (no cache) or **reduced accuracy** (no history for replaced/destroyed resources). No persistent state is a hard prerequisite for any command to succeed.
*   **Infrastructure Management**: It is a "read-only" tool. While it may invoke `pulumi` CLI commands (like `state export`) to read infrastructure definitions, it MUST NOT perform `pulumi up`, `pulumi destroy`, or any operation that modifies cloud state.
    *   **Exception (Pulumi Cloud cost metadata)**: On explicit opt-in, finfocus may write its own cost metadata (`finfocus:*` tags and the `finfocus-cost` annotation) to Pulumi Cloud. It never changes infrastructure, deployment state or configuration.
    *   **Exception (public pricing plugin install)**: On explicit opt-in, finfocus may download a public catalog plugin and run it. The download is the same checksummed catalog install as `plugin install`. It never runs in the analyzer, never installs a credentialed plugin, and never sends stack contents. A failed download leaves the usual unpriced result.
*   **Baked-in Provider Logic**: The core engine MUST NOT contain hardcoded logic for specific cloud services (e.g., "how to calculate S3 pricing"). This logic is strictly delegated to plugins or YAML specs.
*   **Financial Accounting**: The tool handles cost *estimation* and *projection*. It is NOT a ledger, invoice matching system, or tax calculation engine.

## Data Source of Truth
Accuracy and data ownership are distributed as follows:
*   **Infrastructure Schema**: Multiple authorities define what resources exist and their configuration:
    *   **Planned**: `pulumi preview --json` output.
    *   **Deployed**: `pulumi state export` (JSON) or direct state inspection.
    *   **Active Analysis**: The Pulumi Analyzer plugin interface.
*   **Pricing Data**: 
    *   **External**: Responsibility lies with the gRPC plugins (e.g., `finfocus-provider-aws`).
    *   **Local**: Responsibility lies with the YAML files in the `specs/` directory (e.g., `aws-ec2-t3.medium.yaml`).
*   **Normalization**: The core engine defines the `proto` and `internal/engine` types which serve as the "Contract of Truth" for how cost data must be returned.

## Interaction Model
*   **Inbound**: 
    *   CLI Flags and Arguments.
    *   Filesystem (Reading Pulumi JSON plans, state files, and Local Specs).
    *   Standard Input (`stdin`) for piped Pulumi state or plans.
    *   Subprocess Execution (invoking `pulumi state export` on behalf of the user).
*   **Outbound**: 
    *   **gRPC**: Communication with provider plugins and as a Pulumi Analyzer service.
    *   **Standard Streams**: stdout (Results), stderr (Logs/Errors).
    *   **HTTPS (opt-in)**: finfocus's own cost metadata to Pulumi Cloud, and a download of a public catalog plugin, each limited to the exception under Technical Boundaries. Both stay off unless the user opts in.
*   **User Interface**: 
    *   Static text/table output.
    *   Interactive terminal UI (TUI) for data exploration.

### Plugin update checks

By default, FinFocus can read release metadata over HTTPS for installed
catalog plugins and consult configured custom registry indexes. These
requests send no stack, account or usage data. Set
`FINFOCUS_UPDATE_CHECK=false` or `updates.check: false` to disable checks.
The disposable files in `~/.finfocus/cache/updates/` store check times
and release versions for 24 hours. Deleting them forces a fresh check.

### Public pricing plugin install

Off unless `--auto-install`, `plugin_host.auto_install`, or
`FINFOCUS_AUTO_INSTALL` is set. A projected, actual, estimate, or overview
command may then download a public catalog pricing plugin and run it. The
download is the same catalog install as `finfocus plugin install`, including
checksum verification. It sends no stack contents. The Pulumi analyzer never
installs a plugin. A failed download leaves the usual unpriced result.
Credentialed plugins are never installed this way.

## Verification
Any proposed feature that introduces provider-specific API clients, persistent databases, or direct infrastructure modification should be rejected as a violation of this project's core boundaries. The Pulumi Cloud cost metadata exception and the public pricing plugin install exception above cover only what they name.
