# CLI and HTTP contract

policy check and POST /api/policy/check call buildPolicyReport with live resources.
JSON returns rules and errors. NDJSON emits one report per invocation.
Only mandatory failures set the gate. Missing sources return CLI status 2.

The endpoint calls cli.(*webData).policyCheck, cli.buildPolicyReport and
engine.(*Engine).CheckPolicies. The web response adds display strings
from engine.PolicyRule.Display. The session provides the active inventory
and holds the engine lock. Clients cannot supply paths or credentials.

A failure is `502 policy_unavailable` with a generic message. With no policy
source, the message is the CLI's, naming any plugin that failed to start.
