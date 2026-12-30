---
title: Quick Install
description: Install the FinFocus CLI in minutes with the install script, from source, or with Docker.
---

The short version: three ways to install the FinFocus CLI. For every platform, plugin installation and
troubleshooting, see the full [Installation Guide](../installation.md).

## Prerequisites

- Pulumi CLI installed
- Go 1.27.1+ (if building from source)
- Git (if building from source)
- 5-10 minutes

## Installation Methods

### Option 1: Build from Source (For Contributors)

#### Step 1: Clone the repository

```bash
git clone https://github.com/rshade/finfocus
cd finfocus
```

#### Step 2: Build

```bash
make build
```

Binary will be created at: `bin/finfocus`

#### Step 3: Add to PATH (optional)

```bash
# macOS/Linux
export PATH="$PWD/bin:$PATH"

# Or copy to system path
sudo cp bin/finfocus /usr/local/bin/
```

#### Step 4: Verify

```bash
finfocus --version
finfocus --help
```

### Option 2: Install Script (Recommended)

The install script automatically detects your platform, downloads the correct
binary, verifies its checksum, and installs it.

```bash
curl -fsSL https://finfocus.dev/install.sh | sh
```

Or with `wget`:

```bash
wget -qO- https://finfocus.dev/install.sh | sh
```

`https://finfocus.dev/install.sh` serves this repository's `scripts/install.sh`
unchanged. If `finfocus.dev` is unreachable, run the same script from GitHub:

```bash
curl -fsSL https://raw.githubusercontent.com/rshade/finfocus/main/scripts/install.sh | sh
```

#### Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `FINFOCUS_VERSION` | Install a specific version | Newest release |
| `FINFOCUS_INSTALL_DIR` | Custom install directory | `/usr/local/bin` or `~/bin` |
| `FINFOCUS_NO_VERIFY` | Skip checksum verification | Unset (verify enabled) |

#### Examples

```bash
# Install a specific version (export so the piped shell inherits the variable)
export FINFOCUS_VERSION=v0.2.0
curl -fsSL https://finfocus.dev/install.sh | sh

# Or pass the variable inline to the shell that runs the script
curl -fsSL https://finfocus.dev/install.sh | FINFOCUS_VERSION=v0.2.0 sh

# Install to a custom directory
export FINFOCUS_INSTALL_DIR=$HOME/bin
curl -fsSL https://finfocus.dev/install.sh | sh
```

### Option 3: Docker

```bash
docker run ghcr.io/rshade/finfocus:latest cost projected --help
```

## Verification

```bash
# Check version
finfocus --version

# Test with example plan
finfocus cost projected --pulumi-json examples/plans/aws-simple-plan.json
```

## Next Steps

- [Quick Start Guide](quickstart.md)
- [Pricing plugins](quickstart.md#pricing-plugins)
- [User Guide](../guides/user-guide.md)
- [Plugin Setup](../plugins/vantage/setup.md)
