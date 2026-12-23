# Tailnet cost dashboard

Run `finfocus --web` in a container and share it with your team over
[Tailscale](https://tailscale.com/). The container joins your tailnet, checks
out a Pulumi project, and serves the dashboard as a Tailscale Service. People
sign in with their tailnet identity. There is no public port and no token to
share, and the container needs neither root nor a tunnel device.

It covers every stack of one Pulumi project. Run one container per project.

> **Anyone you admit can change things.** The dashboard can edit FinFocus
> configuration, install plugins, and run `pulumi preview`. Give the container
> read-only cloud credentials and list only people you trust.
>
> **The branch you name runs as code.** FinFocus can run `pulumi preview`, which
> executes the program with the container's credentials, including the Pulumi
> token. Anyone who can push to `REPO_REF` can use them, so name a protected
> branch.

## 1. Set up the tailnet

Only a tagged device can host a Service. In the tailnet policy file, create a tag
for the dashboard and let it host its Service without manual approval:

```json
"tagOwners": {
  "tag:finfocus": ["autogroup:admin"]
},
"autoApprovers": {
  "services": { "svc:finfocus": ["tag:finfocus"] }
},
"grants": [
  { "src": ["group:finops"], "dst": ["svc:finfocus"], "ip": ["tcp:443"] }
],
"tests": [
  {
    "src": "group:finops",
    "deny": ["tag:finfocus:8765", "tag:finfocus:40000"]
  }
]
```

**Grant the Service, never the tag.** The container runs Tailscale without a
tunnel device, and in that mode a connection to the container's own address
reaches every port inside it, including the cost plugins', which have no
sign-in. The script closes the dashboard's own port there, because a request
that skips Tailscale Serve can claim to be anyone. Your policy closes the rest.
The test above fails if a broader grant ever opens them, such as one to `*`.

Don't use the tag as a grant source either: the container holds cloud
credentials and doesn't need to reach your other devices.

Then, in the admin console, define the Service `finfocus` with port `tcp:443`,
turn on HTTPS certificates, and create an auth key tagged `tag:finfocus`.

### One dashboard per department

Give each department its own tag, Service, and grant, so that each team opens
only its own costs:

| Team | Tag | Service | Who can open it |
| --- | --- | --- | --- |
| Billing | `tag:finfocus-billing` | `svc:finfocus-billing` | `group:billing` |
| Data | `tag:finfocus-data` | `svc:finfocus-data` | `group:data` |

Set `TS_SERVICE` and `ALLOWED_USERS` to match in each container. A person needs
both the grant and a place in `ALLOWED_USERS`.

## 2. Run it

Put the secrets in `dash.env`, and keep that file out of Git:

```bash
TS_AUTHKEY=tskey-auth-...
PULUMI_ACCESS_TOKEN=pul-...
```

With Docker:

```bash
docker build -t finfocus-dashboard .
docker run -d --name finfocus-dashboard --restart unless-stopped \
  --env-file dash.env \
  -e REPO_URL=https://github.com/example/infra \
  -e ALLOWED_USERS=alice@example.com,bob@example.com \
  -e ESC_ENV=billing/aws-readonly \
  -v finfocus-dashboard:/data finfocus-dashboard
```

With Kubernetes, push the image to your registry, set its name in
`kubernetes/kustomization.yaml` and your values in `kubernetes/dashboard.yaml`:

```bash
kubectl create namespace finfocus
kubectl -n finfocus create secret generic finfocus-dashboard \
  --from-env-file=dash.env
kubectl apply -k kubernetes
```

Open `https://finfocus.<your-tailnet>.ts.net/`. The first visit can take up to a
minute while Tailscale gets the certificate.

## Settings

| Variable | Purpose |
| --- | --- |
| `TS_AUTHKEY` | Tagged auth key, needed on the first run only |
| `PULUMI_ACCESS_TOKEN` | Reads state from Pulumi Cloud |
| `REPO_URL` | Git URL of the Pulumi project |
| `REPO_REF` | Branch, default `main` |
| `PROJECT_DIR` | Project folder in the repo, default the root |
| `STACK` | Comma-separated stacks. Unset: every stack. |
| `PULUMI_ORG` | Organization that owns the stacks, if not your default |
| `ALLOWED_USERS` | Comma-separated tailnet logins |
| `ESC_ENV` | ESC environment. Its `environmentVariables` are used. |
| `DASH_AWS_REGION` | Replaces the `AWS_REGION` that ESC supplies |
| `TS_SERVICE` | Service name, default `finfocus` |
| `REFRESH_SECONDS` | Default 86400. Cost Explorer requests are billed. |
| `POLL_SECONDS` | Default 300. How often to check for changes. |
| `PULUMI_STATE_FILE` | Exported state file, instead of a token |

## How it stays current

FinFocus loads costs once, at launch, so the container relaunches it once a day
and when the branch gets a commit or a stack is deployed. If a refresh can't
reach Git, Pulumi Cloud, or ESC, the old costs stay up, the log says so, and it
tries again at the next check.

Keep `/data` on a volume. It holds the tailnet identity, the TLS certificate,
the cost history, and Pulumi's provider plugins.

## Limits

- Allow 3 GB of memory. The `aws-public` plugin keeps its prices in memory and
  uses about 1.2 GB, and `pulumi preview` needs the rest while it runs. Our test
  project stalled at 2.5 GB, and larger ones can need more. Stacks load one at a
  time to keep the peak down.
- The image includes the `aws-public` and `aws-ce` plugins, with prices for one
  region. Change `AWS_PRICE_REGION` or the plugin list in the `Dockerfile`.
- `pulumi preview` needs the project's language and its dependencies. The image
  has neither, so it suits YAML projects as it is. For others, extend it.
- ESC credentials are renewed only at a refresh. If they expire sooner, later
  queries can fail until the next one.
- Each refresh starts from a clean checkout. Change the project's FinFocus
  settings in the repo, because edits made in the dashboard are replaced.
- With `PULUMI_STATE_FILE`, only a commit or the daily refresh picks up a new
  export. Replacing a mounted file doesn't trigger one.
- `REPO_URL` must be readable without a prompt. The script doesn't set up Git
  credentials for private repositories.
- Under Docker on WSL, set `TS_DEBUG_MTU=1200`, or HTTPS connections time out.

`./test.sh <image>` checks the refresh behavior, with stand-ins for Tailscale,
Pulumi, and FinFocus.
