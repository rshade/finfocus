# Implementation plan

Carry optional pricing facts through internal/proto and both engine pricing
paths. After overview pricing, query capable clients once per matching
identity with a deadline. Store answers only on transient overview rows.
Compute groups in the engine for both renderers.

## Constitution check

Use the pinned protocol and plugin credentials. No provider logic, new
dependency or persistent store. Write golden tests before implementation,
document the optional fields and verify the shared web hook.
