# Implementation plan

Use the existing registry platform resolver and semantic comparison.
Start a bounded worker at pricing entry and collect notices on return.
Keep list and setup reporting separate from pricing output. Gate automatic
lookups at the command boundary. Test with a local HTTP server.

## Constitution check

No provider logic or protocol changes. Use platform hints, optional
delete-safe cache, shared Plugins callback and tests before code.
Document persistence and HTTPS before enabling the worker.
