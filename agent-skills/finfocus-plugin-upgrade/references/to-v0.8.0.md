# Upgrade to finfocus-spec v0.8.0: Connect v2

v0.8.0 changes the Connect client and how a Connect handler is registered.
A plugin that only implements the provider interfaces and serves with
`pluginsdk.NewServer` or `pluginsdk.NewServerWithOptions` does not call those
APIs. For that plugin, bumping `go.mod` and rebuilding is the whole upgrade.
gRPC registration (`Register*Server` on a `grpc.Server`) is unchanged.

## What changed

- Generated `pbcconnect` clients take and return the protobuf message.
  `GetActualCost(ctx, *GetActualCostRequest) (*GetActualCostResponse, error)`
  replaces `*connect.Request` and `*connect.Response` wrappers. The same shape
  applies to the other RPCs.
- Services register with `pbcconnect.Register*Handler(server, handler)` on a
  `*connect.Server` from `connectrpc.com/connect/v2`. `New*Handler`, which
  returned a path and an `http.Handler` for a mux, is gone.
- `ClientConfig.ConnectOptions` is `[]connecthttp.Option`. Import
  `connectrpc.com/connect/v2/connecthttp`. The connect import is
  `connectrpc.com/connect/v2`.
- `pluginsdk.Client.Inner()` returns that client, so its methods take and
  return `*T` as well.
- Credential headers are isolated from the caller's `CallInfo` inside the SDK.
  Plugin code does not change for that fix.

## Plugins that call Connect directly

1. Replace `connectrpc.com/connect` with `connectrpc.com/connect/v2`.
2. Change `ConnectOptions` to `[]connecthttp.Option`.
3. Call `Inner()` with the plain request message and read the plain response.
4. Register handlers with `Register*Handler` on a `*connect.Server`.

## Optional

These are new and need opting in. None is needed to keep working:

| Feature | Interface |
| --- | --- |
| Support lifecycle | `SupportLifecycleSourceService`, `supported_lifecycle` |
| License entitlements | `LicenseEntitlementSourceService` |
| Vulnerabilities | `VulnerabilitySourceService`, `supported_vulnerabilities` |
| Anomaly recommendations | `Recommendation.anomaly` (`AnomalyAction`) |

Do not adopt these as part of an upgrade. Each is a feature with its own
review.
