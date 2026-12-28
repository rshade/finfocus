---
title: Security
---

FinFocus is designed to keep cost data and credentials local, with clear boundaries between
core workflows, plugins, and deployment environments. Use this guide to secure deployments for
developers, DevOps engineers, and platform teams.

## Credential Handling

FinFocus **doesn't** store cloud provider credentials. It relies on the environment configuration
(e.g., `AWS_PROFILE`, `AZURE_CREDENTIALS`) or credentials provided to the Pulumi engine.

- **OIDC in CI/CD**: Prefer short-lived credentials with OIDC.
  - GitHub Actions: use `permissions: { id-token: write, contents: read }` and
    `aws-actions/configure-aws-credentials`.
  - GitLab CI: use `id_tokens` and cloud provider OIDC federation.
- **Environment inheritance**: Plugins run as separate processes and inherit environment variables.
  Limit the environment to only required variables.
- **Hygiene**: Avoid printing secrets in logs, scrub debug output, and scope variables to steps.
- **Plugin isolation**: Treat plugin-specific credentials as scoped to a single provider.
- **Avoid exposure**: Don't pass credentials via CLI arguments or config files committed to repo.

## Data Privacy

FinFocus processes cost data locally or within your CI runner.

- **No SaaS Dependency**: The core engine doesn't send data externally unless you configure a
  plugin (for example, Vantage) to do so.
- **Local Specs**: Pricing data is read from public sources or local spec files.

## Plugin Security

Plugins are executable binaries that run as separate processes and communicate over gRPC on
`127.0.0.1`.

- **Execution model**: Plugins are trusted code and aren't sandboxed.
- **gRPC transport**: Uses insecure credentials but is restricted to localhost.
- **Plugin discovery**: Plugins are discovered under `~/.finfocus/plugins/`.
- **Strict compatibility**: `plugin_host.strict_compatibility` blocks plugin initialization when
  plugin spec versions don't match, preventing behavior changes that haven't been reviewed.
- **File permissions**: Use `0700` for `~/.finfocus` directories and `0600` for config files.
- **Atomic config writes**: Write config updates to a temp file and rename to avoid partial writes.
- **Source verification**: Only install plugins from trusted sources.
- **SHA256 checksum verification**: Plugin binaries are verified against SHA256 checksums
  stored in `checksums.txt` during installation. When `checksums.txt` is unavailable or
  can't be parsed, the installer emits a warning and continues. Only a confirmed hash
  mismatch aborts installation, unless secure plugin mode (below) is on. Use `--skip-checksum` to bypass verification explicitly.
  Checksums are published alongside release artifacts.
- **Secure plugin mode**: Set `FINFOCUS_SECURE_PLUGINS=true` to make verification
  mandatory. An install or update then fails when the release has no `checksums.txt`
  or it does not list the archive, `--skip-checksum` is refused with exit 2, and the
  dashboard refuses to plan a release with no `checksums.txt` instead of offering its
  accept-missing confirmation. `plugin install`, `plugin update`, `setup` (unless
  `--skip-plugins`), and `finfocus --web`, including the dashboard opened from `overview`,
  reject an invalid value with exit 2. `setup` keeps its collect-and-continue behavior: a
  default plugin that secure mode refuses is reported as a warning and not installed. The
  check proves the archive matches the `checksums.txt` of the same release, not who
  published it, and it does not re-check plugins already on disk. It is off by default,
  because not every plugin release publishes `checksums.txt` yet.

## Network Security

- **Localhost-only gRPC**: All core plugin traffic stays on `127.0.0.1`.
- **Browser dashboard**: `finfocus --web` binds `127.0.0.1` only, with no option to
  bind elsewhere, and requires a per-session token. See
  [Web UI design](../architecture/web-ui.md#security-model).
- **Dashboard behind an HTTPS proxy**: `--allowed-host` accepts exact public
  host names for a proxy on the same machine, such as `tailscale serve`. The
  listener stays on loopback and the token still applies. `--trusted-proxy`
  with `--allowed-user` replaces the token with the proxy's
  `Tailscale-User-Login` for listed users. Any local process can reach the
  loopback port and forge that header, so enable it only on a machine whose
  local users you trust. Tailscale Funnel traffic carries no identity header.
  See [Serve behind a proxy](../guides/web-ui.md#serve-behind-a-proxy).
- **No outbound requirement**: Core FinFocus functionality doesn't require external network
  access.
- **Plugin networking**: Plugins may call external APIs (for example, Vantage) when configured.
- **Container policies**: Apply egress allow-lists and network policies for container deployments.

## CI/CD Security Best Practices

- **Secret management**: Store credentials in platform-native secret stores.
- **Least privilege**: Use minimal workflow permissions (`contents: read`, `checks: write`).
- **OIDC adoption**: Prefer short-lived tokens over static credentials.
- **Vulnerability scanning**: Integrate `govulncheck` and Trivy into pipelines.
- **SARIF output**: Publish vulnerability findings to code scanning.
- **Environment scoping**: Pass credentials only to steps that run `finfocus`.

See [CI/CD Integration](cicd-integration.md) for platform examples.

## Container Security

Our Docker images are built using minimal base images (Alpine) and run as non-root users.

- **Multi-stage builds**: Reduce attack surface by copying only the final binary.
- **SBOM generation**: CI generates SPDX-JSON SBOMs with `anchore/sbom-action`.
- **Vulnerability scans**: Trivy scans images and publishes results for verification.
- **Inspecting SBOMs**: Review SBOM artifacts in CI to validate dependencies.
- **Supply chain**: Verify image digests and pin tags in production deployments.

See the [Docker Guide](docker.md) for operational details.

## Reporting Vulnerabilities

If you discover a security vulnerability, don't open a public issue. Use the
[GitHub Security Advisory](https://github.com/rshade/finfocus/security/advisories)
workflow or follow the repository security policy for coordinated disclosure.

## Related Documentation

- [Configuration Guide](configuration.md)
- [CI/CD Integration](cicd-integration.md)
- [Docker Deployment](docker.md)
- [Troubleshooting](troubleshooting.md)
