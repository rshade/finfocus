---
title: Troubleshooting Guide
---
Common issues, solutions, and debugging techniques for FinFocus Core.

## Table of Contents

- [Installation Issues](#installation-issues)
- [Pulumi Integration](#pulumi-integration)
- [Plugin Problems](#plugin-problems)
- [Cost Calculation Issues](#cost-calculation-issues)
- [Performance Problems](#performance-problems)
- [Configuration Issues](#configuration-issues)
- [Network and Authentication](#network-and-authentication)
- [Debug Mode](#debug-mode)
- [Getting Help](#getting-help)

## Installation Issues

### Binary Not Found

**Problem**: Command `finfocus` not found after installation.

```bash
$ finfocus --help
bash: finfocus: command not found
```

**Solutions**:

1. **Check if binary is in PATH**:

   ```bash
   which finfocus
   echo $PATH
   ```

2. **Add to PATH temporarily**:

   ```bash
   export PATH=$PATH:/usr/local/bin
   ```

3. **Add to PATH permanently**:

   ```bash
   # For bash
   echo 'export PATH=$PATH:/usr/local/bin' >> ~/.bashrc
   source ~/.bashrc

   # For zsh
   echo 'export PATH=$PATH:/usr/local/bin' >> ~/.zshrc
   source ~/.zshrc
   ```

4. **Use full path**:

   ```bash
   /usr/local/bin/finfocus --help
   ```

### Permission Denied

**Problem**: Permission denied when running binary.

```bash
$ finfocus --help
bash: ./finfocus: Permission denied
```

**Solutions**:

1. **Make binary executable**:

   ```bash
   chmod +x /usr/local/bin/finfocus
   ```

2. **Check file permissions**:

   ```bash
   ls -la /usr/local/bin/finfocus
   # Should show: -rwxr-xr-x (executable permissions)
   ```

3. **For downloaded files**:

   ```bash
   chmod +x ./finfocus
   sudo mv ./finfocus /usr/local/bin/
   ```

### macOS Security Warning

**Problem**: macOS blocks unsigned binary.

```text
"finfocus" cannot be opened because the developer cannot be verified.
```

**Solutions**:

1. **Allow via System Preferences**:
   - Go to System Preferences > Security & Privacy
   - Click "Allow Anyway" for FinFocus

2. **Command line bypass**:

   ```bash
   sudo spctl --add /usr/local/bin/finfocus
   sudo xattr -dr com.apple.quarantine /usr/local/bin/finfocus
   ```

3. **Temporary bypass**:

   ```bash
   xattr -dr com.apple.quarantine ./finfocus
   ./finfocus --help
   ```

### Version Compatibility

**Problem**: Binary doesn't work on your system architecture.

**Solutions**:

1. **Check system architecture**:

   ```bash
   uname -m
   # x86_64 = amd64, aarch64 = arm64
   ```

2. **Download correct binary**: re-run the install script, which reads
   `uname` and picks the archive for your OS and architecture. For a manual
   download, use the `finfocus-<version>-<os>-<arch>` archive from the
   [release](https://github.com/rshade/finfocus/releases). On a Mac, Intel is
   `macos-amd64` and Apple Silicon is `macos-arm64`.

   ```bash
   curl -fsSL https://finfocus.dev/install.sh | sh
   ```

## Pulumi Integration

### Pulumi Plan JSON Issues

**Problem**: `pulumi preview --json` fails or produces invalid JSON.

**Diagnosis**:

```bash
# Test Pulumi JSON output
pulumi preview --json > plan.json
cat plan.json | jq '.' # Should parse without errors
```

**Solutions**:

1. **Fix malformed JSON**:

   ```bash
   # Check JSON validity
   python -m json.tool plan.json
   # or
   jq '.' plan.json
   ```

2. **Pulumi authentication issues**:

   ```bash
   pulumi login
   pulumi stack select your-stack-name
   ```

3. **Resource provider issues**:

   ```bash
   # Update providers
   pulumi plugin install

   # List available providers
   pulumi plugin ls
   ```

4. **Use stack export as alternative**:

   ```bash
   # If preview fails, try current state
   pulumi stack export > current-state.json
   finfocus cost projected --pulumi-json current-state.json
   ```

### Empty Pulumi Plan

**Problem**: Pulumi plan contains no resources.

```bash
$ finfocus cost projected --pulumi-json plan.json
No resources found in Pulumi plan
```

**Solutions**:

1. **Check plan contents**:

   ```bash
   jq '.steps | length' plan.json
   jq '.steps[0]' plan.json
   ```

2. **Verify Pulumi stack**:

   ```bash
   pulumi stack ls
   pulumi stack select correct-stack
   pulumi preview
   ```

3. **Check for pending changes**:

   ```bash
   pulumi up --diff
   ```

### Resource Type Recognition

**Problem**: Resources not recognized by FinFocus.

```text
Resource type 'custom:provider/resource:Type' not supported
```

**Solutions**:

1. **Check supported resource types**:

   ```bash
   # Common supported patterns:
   # aws:ec2/instance:Instance
   # aws:s3/bucket:Bucket
   # aws:rds/instance:Instance
   ```

2. **Plugin Compatibility**: Some plugins may require specific resource type
   formats (e.g., `aws:ec2:Instance` vs `aws:ec2/instance:Instance`).
   - Check plugin documentation for supported types.
   - Ensure your Pulumi provider versions are compatible with the plugin.

3. **Use resource filtering**:

   ```bash
   # Filter to supported resources only
   finfocus cost projected --pulumi-json plan.json --filter "type=aws:ec2"
   ```

4. **Create custom pricing spec**:

   ```bash
   mkdir -p ~/.finfocus/specs
   # Create YAML spec for custom resource type
   ```

## Plugin Problems

### Plugin Not Found

**Problem**: Plugins not discovered or loaded.

```bash
$ finfocus plugin list
No plugins found
```

**Solutions**:

1. **Check plugin directory structure**:

   ```bash
   ls -la ~/.finfocus/plugins/
   ls -la ~/.finfocus/plugins/*/*/
   ```

2. **Verify directory structure**:

   ```text
   ~/.finfocus/plugins/
   └── opencost/
       └── v0.1.2/
           └── finfocus-plugin-opencost
   ```

3. **Make plugin executable**:

   ```bash
   chmod +x ~/.finfocus/plugins/*/*/finfocus-*
   ```

4. **Check plugin names**:

   ```bash
   # Plugin binary must start with 'finfocus-'
   ls ~/.finfocus/plugins/*/*/finfocus-*
   ```

### Plugin Validation Failures

**Problem**: Plugin validation fails.

```bash
$ finfocus plugin validate
Validating opencost v0.1.2... FAILED: plugin binary is not executable
```

**Solutions**:

1. **Test plugin directly**:

   ```bash
   ~/.finfocus/plugins/opencost/v0.1.2/finfocus-plugin-opencost
   # Should start and print PORT=<number>
   ```

2. **Check plugin logs**: `plugin validate` checks only the binary and its
   manifest, while `plugin list` starts each plugin to read its metadata.
   Plugin processes inherit `FINFOCUS_LOG_LEVEL`, so a plugin that reads it
   logs at debug level too. `--debug` raises only FinFocus's own log level.

   ```bash
   FINFOCUS_LOG_LEVEL=debug finfocus plugin list --verbose
   ```

3. **Network connectivity**:

   ```bash
   # Test external API connectivity (the opencost plugin's health probe)
   curl -v "$KUBECOST_BASE_URL/healthz"
   ```

4. **Authentication setup**:

   ```bash
   # Verify required environment variables
   env | grep -E "(KUBECOST|OPENCOST|AWS|AZURE|GCP)"
   ```

### Plugin Communication Errors

**Problem**: gRPC communication failures between core and plugins.

```text
Error: failed to connect to plugin: context deadline exceeded
```

**Solutions**:

1. **Run the command again**: The plugin start limits are fixed, so there is
   no timeout to raise. A plugin that was slow on its first start usually
   answers on the next run (see
   [Plugin Is Slow to Start](#plugin-is-slow-to-start)). If the error repeats,
   run the command with `--debug` and read what the plugin logged:

   ```bash
   finfocus --debug cost actual --adapter opencost --from 2025-01-01
   finfocus logs --grep opencost
   ```

2. **Check port conflicts**:

   ```bash
   # List processes using common gRPC ports
   lsof -i :50051
   netstat -tulpn | grep :50051
   ```

3. **Firewall issues**:

   ```bash
   # Temporarily disable firewall for testing
   sudo ufw disable  # Ubuntu
   sudo systemctl stop firewalld  # CentOS/RHEL
   ```

4. **Plugin process issues**:

   FinFocus starts a plugin for each command and stops it when the command
   ends. `finfocus --web` also stops its plugins on Ctrl-C or SIGTERM. A
   plugin can outlive a FinFocus run that was killed, and keep its port. Find
   that process first, then stop it by its PID:

   ```bash
   # List plugin processes with their PIDs; narrow it to the affected
   # plugin, for example '[f]infocus-plugin-opencost'
   ps -eo pid,args | grep '[f]infocus-plugin-'
   # Stop only a PID that the list shows
   kill <pid>
   ```

   Don't run `pkill -f finfocus`. The `-f` flag matches the full command
   line of every process, so it can stop unrelated processes, including the
   shell you run it from.

### Plugin Exits at Startup

**Problem**: A plugin stops before it starts serving, usually because its
configuration is missing or invalid. FinFocus reports the exit status and the
last lines the plugin wrote to stderr, for example in the Notes column of
`finfocus plugin list`:

```text
Failed: plugin exited before binding to port (exit status 1): config: config: baseUrl must be an http(s) URL with a host
```

**Solutions**:

1. Fix the setting the message names, then run `finfocus plugin list` again.
2. The excerpt is short and comes only from the plugin's structured (JSON)
   log lines. A plugin that writes plain text instead gets
   `its stderr is not a structured log, see the FinFocus log file`. For the
   full plugin output, read the FinFocus log file or run the command with
   `--debug`.

FinFocus doesn't retry a plugin that exits on its own, unless the plugin
reports that its port was already in use. The `--port` and `pluginsdk` upgrade
hint in the log appears only when a plugin keeps running for the whole bind
wait without opening its port.

### Plugin Is Slow to Start

**Problem**: A large plugin, such as `aws-public` with its embedded pricing
data, can take several seconds to load the first time it runs after install
or reboot. When it doesn't open its port in time, FinFocus reports how long
it waited:

```text
Failed: plugin failed to bind to port within 20s: timeout waiting for plugin to bind: context deadline exceeded
```

**Solutions**:

1. Run the command again. Later starts read the binary from the disk cache and
   are much faster.
2. `finfocus plugin list` and the dashboard's plugin checks wait 20 seconds
   for a plugin to start and answer. Cost commands wait up to 65 seconds for
   the plugin to open its port (125 seconds when `CI=true`), then up to 10
   seconds to connect to it. These limits are fixed. Apart from the longer
   bind wait under `CI=true`, no environment variable changes them, and
   FinFocus doesn't read `PLUGIN_TIMEOUT`.
3. A plugin that never opens its port within those limits is stuck, not slow.
   FinFocus doesn't start it a second time. Run the command with `--debug`
   and read the FinFocus log file.

### Interrupted Plugin Install

**Problem**: A plugin install stopped part way, such as when you press Ctrl+C
at the terminal or stop `finfocus --web` during an install.

FinFocus builds each version in a hidden `.finfocus-staging-*` directory next
to the plugin's installed versions and moves it into place only when it's
complete. An interrupted install leaves the version either fully installed or
absent, and `plugin list` never shows a staging directory. The next install of
that plugin removes leftover staging directories, so running the same
`finfocus plugin install` again works without `--force`.

A failed `--force` reinstall keeps the version that was already installed. If
the reinstall was cut off while it swapped the two directories, the next
install of that plugin puts the earlier version back.

**Solutions**:

1. Run the install again.
2. A version directory left by an earlier FinFocus release can be incomplete
   and still read as installed. Reinstall that version with `--force`:

   ```bash
   finfocus plugin install <name>@<version> --force
   ```

## Cost Calculation Issues

### No Cost Data Available

**Problem**: All resources show `$0.00` or `No pricing information available`.

```text
aws:ec2/instance:Instance    none    $0.00    USD    No pricing information available
```

**Solutions**:

1. **Install pricing plugins**. With no plugin installed, cost commands print
   `No plugins are installed, so nothing can be priced` on stderr and exit 0.
   Structured output (`--output json` or `ndjson`) skips the message. Run setup
   to install the default public plugins:

   ```bash
   finfocus setup
   ```

2. **Create local pricing specs**:

   ```bash
   mkdir -p ~/.finfocus/specs
   cat > ~/.finfocus/specs/aws-ec2-t3-micro.yaml << 'EOF'
   provider: aws
   service: ec2
   sku: t3.micro
   currency: USD
   pricing:
     onDemandHourly: 0.0104
     monthlyEstimate: 7.59
   EOF
   ```

3. **Use specific adapter**:

   ```bash
   finfocus cost projected --pulumi-json plan.json --adapter aws-plugin
   ```

4. **Check resource properties**:

   ```bash
   # Verify resource has necessary properties
   jq '.steps[0].inputs' plan.json
   ```

### Missing Cost Data (Empty Inputs)

**Problem**: logs show "resource descriptor missing required fields (`sku`, region)"
or plugins return "not supported" because properties are missing.

**Diagnosis**: This often happens when `pulumi preview --json` structure changes
(e.g., nesting inputs under `newState`).

**Solution**: Ensure you are using a compatible version of `finfocus` that
handles the JSON structure of your Pulumi CLI version.

- Update `finfocus` to the newest release.
- Check `pulumi version` and ensure compatibility.

### Region Not Resolved

**Problem**: A resource shows `$0.00` with a note or `.finfocus.errors` entry
such as `plugin call failed: InvalidArgument: region is required for
GetProjectedCost`. This means no region could be resolved for the resource, so
the pricing plugin rejected the request.

**Solution**: Provide a region through one of the supported sources, in the
order core checks them:

1. A `region` input on the resource.
2. An `availabilityZone` input on the resource (e.g. `us-west-2a`).
3. An ARN property on the resource (the region segment is parsed from it).
4. The region of the resource's AWS provider: the `region` input of its
   `pulumi:providers:aws` resource, or that resource's `region` output when it
   has no `region` input. A secret or unknown `region` input gives no provider
   region. Core finds the provider through the resource's provider reference in
   the stack state or the preview. The price after a change uses the provider
   the preview assigns. The price before it, actual costs, and a delete use the
   deployed provider. A `--pulumi-json` run inside a Pulumi project also reads
   the stack state.
5. The stack's region config, read from the preview. Core uses it for any
   AWS resource whose provider doesn't set a region, including an explicit
   provider without a `region` input. An `aws` resource reads `aws:region`
   only. An `aws-native` resource reads `aws-native:region`, and reads
   `aws:region` only when the stack has no `aws-native:region` key.
6. The `AWS_REGION` or `AWS_DEFAULT_REGION` environment variable:

   ```bash
   AWS_REGION=us-west-2 finfocus cost projected --pulumi-json plan.json
   ```

Notes on these sources:

- Stack config wins over `AWS_REGION`, as it does when Pulumi builds the
  default provider. An explicit provider with no `region` input deploys to the
  `AWS_REGION` region, but core prices its resources in the stack config
  region when the preview has one.
- Core also prices the before side of a change, and a deleted resource, in
  the region from the stack config when the deployed provider doesn't record a
  region. If
  `AWS_REGION` differs from the config region, a resource that this affects can
  show a cost change that comes from the region difference alone. Set `region`
  on the explicit provider to avoid it.
- A run without a preview, such as `overview --state-only`, has no preview
  config and relies on the provider in state, which records the region a
  deployed default provider uses.
- Version 7 of the Pulumi AWS provider writes the region into each resource's
  inputs. Those stacks resolve at step 1.

An S3 bucket with no region is expected to price at `$0.00` without an error: the
plugin accepts it, and bucket contents can't be measured from a plan.

### Inaccurate Cost Estimates

**Problem**: Cost estimates seem too high or too low.

**Diagnosis**:

1. **Compare with manual calculations**:

   ```bash
   # For t3.micro: $0.0104/hour × 730 hours = $7.59/month
   ```

2. **Check pricing spec accuracy**:

   ```bash
   cat ~/.finfocus/specs/aws-ec2-t3-micro.yaml
   ```

3. **Verify resource configuration**:

   ```bash
   jq '.steps[] | select(.type == "aws:ec2/instance:Instance") | .inputs' plan.json
   ```

**Solutions**:

1. **Update pricing specifications**:

   ```bash
   # Get latest AWS pricing
   # Update local specs accordingly
   ```

2. **Use region-specific pricing**:

   ```bash
   # Different regions have different costs
   # Ensure specs match your deployment region
   ```

3. **Account for reserved instances**:

   ```bash
   # Pricing specs should reflect your actual pricing model
   # (on-demand vs reserved vs spot)
   ```

### Historical Cost Data Issues

**Problem**: Actual cost queries return no data or errors.

```bash
$ finfocus cost actual --pulumi-json plan.json --from 2025-01-01
Error: no cost data available for time range
```

**Solutions**:

1. **Check date range**:

   ```bash
   # Ensure date range is valid and not too recent
   finfocus cost actual --pulumi-json plan.json --from 2025-01-07 --to 2025-01-14
   ```

2. **Billing data lag**:

   ```bash
   # Most billing APIs have 24-48 hour delays
   # Try querying older date ranges
   finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --to 2025-01-02
   ```

3. **Resource matching**:

   ```bash
   # Resources might not exist in the historical time range
   # Check when resources were actually deployed
   ```

4. **Plugin configuration**:

   ```bash
   # Verify the plugin's endpoint answers, then that the plugin starts
   export KUBECOST_BASE_URL="https://kubecost.example.com"
   curl -v "$KUBECOST_BASE_URL/healthz"
   finfocus plugin list --verbose
   ```

## Performance Problems

### Slow Cost Calculations

**Problem**: Cost calculations take too long to complete.

**Solutions**:

1. **Use specific adapter**:

   ```bash
   # Avoid querying all plugins
   finfocus cost projected --pulumi-json plan.json --adapter opencost
   ```

2. **Filter resources**:

   ```bash
   # Process fewer resources
   finfocus cost projected --pulumi-json plan.json --filter "type=aws:ec2"
   ```

3. **Run it again**: The first run starts every plugin it needs, and a large
   plugin can take several seconds to load (see
   [Plugin Is Slow to Start](#plugin-is-slow-to-start)). Projected prices are
   cached for an hour by default, so a repeat run over the same resources asks
   the plugins less. FinFocus has no timeout setting to raise.

4. **Parallel processing**:

   ```bash
   # Split large plans into smaller chunks
   jq '.steps[:10]' plan.json > plan-chunk1.json
   jq '.steps[10:20]' plan.json > plan-chunk2.json
   ```

### Memory Usage

**Problem**: High memory usage with large Pulumi plans.

**Solutions**:

1. **Process in batches**:

   ```bash
   # Split large plans
   jq '.steps | .[0:100]' large-plan.json > batch1.json
   jq '.steps | .[100:200]' large-plan.json > batch2.json
   ```

2. **Use NDJSON output**:

   ```bash
   # More memory-efficient for large datasets
   finfocus cost projected --pulumi-json plan.json --output ndjson
   ```

3. **Filter early**:

   ```bash
   # Reduce processing load
   finfocus cost projected --pulumi-json plan.json --filter "provider=aws"
   ```

### Network Timeouts

**Problem**: Requests to external APIs timeout.

**Solutions**:

1. **Check network connectivity**:

   ```bash
   curl -v https://api.aws.com/
   curl -v "$KUBECOST_BASE_URL/healthz"
   ```

2. **Read what the plugin reported**: FinFocus has no setting for plugin or
   HTTP timeouts. A plugin that calls an external API applies its own limits,
   so check the plugin's documentation for the settings it reads, and read its
   log entries:

   ```bash
   finfocus logs --grep opencost
   ```

3. **Configure proxy**:

   ```bash
   export HTTP_PROXY=http://proxy.company.com:8080
   export HTTPS_PROXY=http://proxy.company.com:8080
   ```

4. **Retries**: FinFocus has no retry setting. A call that a plugin answers
   with a rate limit (`ResourceExhausted`) gets three attempts in all. Any
   other retry policy belongs to the plugin, so check the plugin's
   documentation.

## Configuration Issues

### Directory Permissions

**Problem**: Can't create or access configuration directories.

**Solutions**:

1. **Create directories manually**:

   ```bash
   mkdir -p ~/.finfocus/plugins
   mkdir -p ~/.finfocus/specs
   chmod 755 ~/.finfocus/
   ```

2. **Fix ownership**:

   ```bash
   chown -R $USER:$USER ~/.finfocus/
   ```

3. **Check disk space**:

   ```bash
   df -h ~
   ```

### Environment Variables

**Problem**: Environment variables not being recognized.

**Solutions**:

1. **Check variable names**:

   ```bash
   env | grep FINFOCUS
   env | grep -E "(AWS|KUBECOST|OPENCOST|AZURE)"
   ```

2. **Export variables properly**:

   ```bash
   export KUBECOST_BASE_URL="https://kubecost.example.com"
   export AWS_REGION="us-west-2"
   ```

3. **Persistent environment setup**:

   ```bash
   # Add to shell profile
   echo 'export KUBECOST_BASE_URL="https://kubecost.example.com"' >> ~/.bashrc
   source ~/.bashrc
   ```

### Configuration Files

**Problem**: Configuration files not being loaded.

**Solutions**:

1. **Check file locations**:

   ```bash
   ls -la ~/.finfocus/
   ls -la ~/.finfocus/plugins/*/*/config.*
   ```

2. **Validate the FinFocus configuration**:

   ```bash
   finfocus config validate
   ```

3. **Check file permissions**:

   ```bash
   ls -la ~/.finfocus/specs/*.yaml
   chmod 644 ~/.finfocus/specs/*.yaml
   ```

## Network and Authentication

### API Authentication Failures

**Problem**: Plugin can't authenticate with external APIs.

```text
Error: authentication failed: invalid API key
```

**Solutions**:

1. **Verify credentials**:

   ```bash
   # Test API credentials manually
   curl -H "Authorization: Bearer $API_TOKEN" https://api.provider.com/test
   ```

2. **Check credential format**:

   ```bash
   # Ensure no extra whitespace or newlines
   echo -n "$API_KEY" | hexdump -C
   ```

3. **Rotate credentials**: Generate new API keys if current ones are invalid.

4. **Check credential permissions**: Ensure API key has required permissions
   for cost data access.

### SSL Certificate Issues

**Problem**: SSL certificate verification failures.

```text
Error: x509: certificate signed by unknown authority
```

**Solutions**:

1. **Update CA certificates**:

   ```bash
   # Ubuntu/Debian
   sudo apt-get update && sudo apt-get install ca-certificates

   # CentOS/RHEL
   sudo yum update ca-certificates
   ```

2. **Don't look for a switch to skip verification**: FinFocus has none. A
   plugin that calls an external API may offer its own option, so check the
   plugin's documentation, but trusting the CA certificate (next step) is the
   fix.

3. **Add custom CA certificate**:

   ```bash
   # Add your organization's CA certificate
   sudo cp custom-ca.crt /usr/local/share/ca-certificates/
   sudo update-ca-certificates
   ```

### Proxy Configuration

**Problem**: Network requests fail behind corporate proxy.

**Solutions**:

1. **Configure HTTP proxy**:

   ```bash
   export HTTP_PROXY=http://proxy.company.com:8080
   export HTTPS_PROXY=http://proxy.company.com:8080
   export NO_PROXY=localhost,127.0.0.1,.internal.domain
   ```

2. **Authenticated proxy**:

   ```bash
   export HTTP_PROXY=http://username:password@proxy.company.com:8080
   ```

3. **Plugin-specific proxy**: Plugin processes inherit these variables. The
   `opencost` plugin uses `HTTP_PROXY`, `HTTPS_PROXY`, and `NO_PROXY` and has
   no proxy setting of its own. For any other plugin, check its documentation.

## Debug Mode

### Enable Debug Logging

```bash
# Global debug mode
finfocus --debug cost projected --pulumi-json plan.json

# Debug logging for FinFocus and for plugins that read FINFOCUS_LOG_LEVEL
# (plugin processes inherit it; --debug does not reach them)
export FINFOCUS_LOG_LEVEL=debug
finfocus cost actual --adapter opencost --from 2025-01-01
```

### Verbose Output

There is no `-v` verbosity flag: `finfocus -v` prints the version. `--debug`
is the only switch that raises log detail:

```bash
finfocus --debug cost actual --adapter opencost --from 2025-01-01
```

### Log Analysis

```bash
# Save logs to file
finfocus --debug cost projected --pulumi-json plan.json > debug.log 2>&1

# Search for specific errors
grep -i "error\|failed\|timeout" debug.log

# Check plugin communication
grep -i "grpc\|plugin\|connect" debug.log
```

### Plugin Debugging

```bash
# Test plugin directly on a fixed port
~/.finfocus/plugins/opencost/v0.1.2/finfocus-plugin-opencost --port 50051 &
PLUGIN_PID=$!

# Test gRPC connection
grpcurl -plaintext localhost:50051 finfocus.v1.CostSourceService/Name

# Clean up
kill $PLUGIN_PID
```

## Common Error Messages

### "No such file or directory"

```bash
Error: exec: "finfocus-plugin-opencost": executable file not found in $PATH
```

**Solution**: Plugin binary missing or not executable.

```bash
ls -la ~/.finfocus/plugins/opencost/v0.1.2/
chmod +x ~/.finfocus/plugins/opencost/v0.1.2/finfocus-plugin-opencost
```

### "Connection refused"

```bash
Error: connection refused: dial tcp 127.0.0.1:50051: connect: connection refused
```

**Solution**: Plugin process not running or wrong port.

```bash
# Restart plugin validation
finfocus plugin validate
# Check for port conflicts
lsof -i :50051
```

### "Context deadline exceeded"

```bash
Error: context deadline exceeded
```

**Solution**: A plugin didn't answer in time. If it was starting, see
[Plugin Is Slow to Start](#plugin-is-slow-to-start). Those limits are fixed.
Otherwise, check network connectivity to the plugin's external API, then run
the command with `--debug` and find the call that timed out:

```bash
finfocus --debug cost projected --pulumi-json plan.json
finfocus logs --level warn --grep deadline
```

### "Invalid JSON"

```bash
Error: invalid character 'N' looking for beginning of value
```

**Solution**: Pulumi plan JSON is malformed.

```bash
# Re-generate plan
pulumi preview --json > plan.json
# Validate JSON
jq '.' plan.json
```

## Getting Help

### Community Support

1. **GitHub Issues**: https://github.com/rshade/finfocus/issues
2. **Discussions**: https://github.com/rshade/finfocus/discussions
3. **Documentation**: Check all docs in this repository

### Bug Reports

When reporting bugs, include:

1. **Version information**:

   ```bash
   finfocus --version
   ```

2. **System information**:

   ```bash
   uname -a
   go version  # if building from source
   ```

3. **Debug logs**:

   ```bash
   finfocus --debug [command] > debug.log 2>&1
   ```

4. **Configuration details**:

   ```bash
   ls -la ~/.finfocus/
   env | grep -E "(PULUMI|AWS|KUBECOST|OPENCOST)"
   ```

5. **Minimal reproduction**:
   - Steps to reproduce the issue
   - Expected vs actual behavior
   - Sample Pulumi plan (sanitized)

### Feature Requests

1. Check existing issues/discussions first
2. Describe the use case clearly
3. Provide examples of desired behavior
4. Consider contributing implementation

### Self-Help Checklist

Before seeking help:

- [ ] Check this troubleshooting guide
- [ ] Try with `--debug` flag
- [ ] Verify installation with `finfocus --version`
- [ ] Test with provided examples
- [ ] Check plugin status with `finfocus plugin validate`
- [ ] Review environment variables and configuration
- [ ] Test network connectivity to external APIs
- [ ] Search existing GitHub issues

### Professional Support

For enterprise support or custom plugin development:

- Contact the maintainers through GitHub
- Consider sponsoring the project
- Explore commercial support options

## Related Documentation

- [Installation Guide](installation.md) - Setup and installation help
- [User Guide](user-guide.md) - Usage instructions and examples
- [Plugin System](plugin-system.md) - Plugin development and management
- [Cost Calculations](cost-calculations.md) - Understanding cost methodologies
