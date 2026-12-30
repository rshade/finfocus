# Data model: Opt-in install of public pricing plugins

## RegistryEntry.AutoInstall

- Field: `AutoInstall bool`, JSON `auto_install`, omitempty.
- Set only on `aws-public` and `azure-public` in `internal/registry/registry.json`.
- A deprecated entry is not a candidate even if the field is true.
- Custom index schema accepts the field as an optional boolean. Selection
  never reads custom-index entries.

## InstalledCoverage

- Built from installed plugins plus the embedded catalog.
- A catalogued install covers a provider when the entry lists that provider
  by name (not `*`, not empty) and capabilities include `cost_projection` or
  `cost_retrieval`.
- An install with no catalog entry covers `Manifest.Providers` from
  `plugin.manifest.json`, and only those names. It is treated as pricing
  coverage because the manifest has no capability list.
- Ignored provider tokens: empty, `unknown`, `pulumi`, `*`.

## PublicInstallChoice

- `Provider string`
- `Plugin string` when `Action` is install
- `Plugins []string` when `Action` is ambiguous, sorted
- `Action` is `install` or `ambiguous`
- `SelectPublicPlugins` returns only those two actions, sorted by provider.
- One plugin name that serves two uncovered providers appears once per
  provider. The installer downloads that name once.

## Switch resolution

- Inputs: flag changed, flag value, environment value, configured bool.
- Flag changed returns the flag value and does not read the environment.
- Empty environment falls through to the configured value.
- Environment `1` / `true` / `0` / `false`, case-insensitive.
- Any other environment value is an error. Callers that price map it to
  exit 2 through `toValidationError`.

## Install request

- Specifier: the catalog plugin name.
- Options: `CatalogOnly`, `RequireChecksumFile`, `FallbackToLatest`.
  `SkipChecksum` and `AcceptMissingChecksum` stay false.
- Result used for the line: `InstallResult.Name` and `InstallResult.Version`.
  A version that does not start with `v` is printed with one `v` prefix.

## Provider extraction

- Use the descriptor or row provider when it is set and is not an ignored
  token. Otherwise `resourcetype.ExtractProvider` on the type.
- Compare providers in lower case.
- `pulumi:providers:aws` extracts to `pulumi` and is ignored.
- `aws-native` extracts to `aws`. Terraform `aws_instance` extracts to `aws`.
  Terraform `azurerm_*` extracts to `azure`.
