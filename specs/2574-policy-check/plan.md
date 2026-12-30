# Implementation plan

Reuse the projected loader, live inventory and engine in internal/cli.
Use internal/engine for price joins and source-local rollups. Dispatch through
Client.Conn with a bounded context. Register the command in the Cobra tree and
expose the same report through the locked web session.

## Constitution check

No new storage, provider rules or protocol changes. Use testify and lint.
Keep credentials local. Web parity uses the shared builder and session inventory.
