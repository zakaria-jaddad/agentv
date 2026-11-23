# AgentV

AgentV runs alongside the logs it forwards. Vector reads and transforms local sources, and AgentV supervises the Vector process and sends its JSON output to an ASSAS compatible backend over Socket.IO. Use it on a Linux or macOS host that can read the configured log sources and reach the backend.

## Install

1. Install Vector and confirm that `vector --version` works.
2. Download the archive for your OS and CPU and the matching `checksums.txt` from [GitHub Releases](https://github.com/zakaria-jaddad/agentv/releases). Releases contain the AgentV executable and license. They require a separate Vector installation and configuration.
3. In the download directory, verify the archive and extract it. For example, on an Apple silicon Mac:

   ```sh
   shasum -a 256 -c --ignore-missing checksums.txt
   tar -xzf agentv_0.0.1_darwin_arm64.tar.gz
   ./agentv -h
   ```

The GoReleaser matrix covers Linux and macOS on amd64 and arm64. On Linux, GNU `sha256sum -c --ignore-missing checksums.txt` can verify the selected archive.

### Run the Docker image

The private GHCR image includes AgentV and Vector for Linux on amd64 and arm64. Use a published Git tag as the image tag, including the `v` prefix. Container images start with `v0.0.2`.

Sign in with your GitHub username and a personal access token (classic) with `read:packages`. Your GitHub account also needs read access to the package. [GHCR authentication](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry#authenticating-to-the-container-registry)

```sh
VERSION=v0.0.2
IMAGE="ghcr.io/zakaria-jaddad/agentv:$VERSION"
printf 'GitHub username: '
IFS= read -r GH_USER
printf 'GitHub packages token: '
IFS= read -rs GHCR_TOKEN
printf '\n'
printf '%s' "$GHCR_TOKEN" | docker login ghcr.io --username "$GH_USER" --password-stdin
unset GHCR_TOKEN
docker pull "$IMAGE"
```

Save `agentv.yml` with your installation name and ASSAS backend URL. The backend URL and the Socket.IO URL it returns must both be reachable from the container. For an ASSAS backend on a Docker network, attach AgentV to that network with `--network` and use the backend's reachable service address.

```yaml
version: 1
backend:
  url: "https://backend.example"
agent:
  name: "agent-web-01"
vector:
  binary: "vector"
  config: "/etc/agentv/vector.yaml"
```

Save `vector.yaml` in the same directory. This example forwards `*.log` files from the mounted logs directory. For nginx logs, use the transforms from the [nginx pipeline](conf/nginx.vector.yaml) and adapt its sources to the container's mounts. Keep the `agentv` sink.

```yaml
sources:
  app_logs:
    type: file
    include: ["/logs/*.log"]
    read_from: beginning
sinks:
  agentv:
    type: socket
    mode: unix
    inputs: ["app_logs"]
    encoding:
      codec: json
    framing:
      method: newline_delimited
```

Run from the directory containing both config files. Put the logs to collect under `./logs` or replace that mount's source with your host log directory. Give container UID/GID `10001:10001` read access to the config and log files and access to traverse the log directories. The named volume preserves Vector checkpoints across restarts. Use a separate volume name for each installation.

```sh
mkdir -p logs
printf 'ASSAS installation token: '
IFS= read -rs AGENT_TOKEN
printf '\n'
export AGENT_TOKEN
docker run --rm --name agentv --hostname agent-web-01 --stop-timeout 45 \
  --env AGENT_TOKEN \
  --mount "type=bind,src=$PWD/agentv.yml,dst=/etc/agentv/agentv.yml,readonly" \
  --mount "type=bind,src=$PWD/vector.yaml,dst=/etc/agentv/vector.yaml,readonly" \
  --mount "type=bind,src=$PWD/logs,dst=/logs,readonly" \
  --mount "type=volume,src=agentv-state,dst=/var/lib/agentv" \
  "$IMAGE"
unset AGENT_TOKEN
```

The [container test stack](container-test/README.md) adds an nginx test service on port 8080 and demonstrates collecting Docker logs and host log files together.

### Manage GHCR access

After the first tagged image release, open **Packages → agentv → Package settings** under the repository owner's GitHub profile. Keep the repository and package **Private**. GHCR creates new packages with private visibility and the release workflow links the image to this repository. [GHCR publishing](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry#pushing-container-images)

- With **Inherit access from repository** selected, give teammates read access to the private AgentV repository. They inherit package access.
- For package-only access, turn off inheritance and grant each teammate's GitHub account the **Read** role under **Manage access**. Under **Manage Actions access**, ensure this repository has **Write** or **Admin** access so future tags can publish. [GitHub package access settings](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility)

### Backend compatibility

Ask your backend administrator to register the installation and provide its base URL and unique token. AgentV appends `/api/agents/auth` to the base URL. The backend must return HTTP 201 with `data.agentId` and a reachable `data.socketUrl` for its `/agents` Socket.IO namespace. Use HTTPS for remote connections and confirm that the advertised Socket.IO URL is reachable and uses the secured transport as well.

The `v0.0.1` binary includes the configured `agent.name` as `name` in REST authentication. ASSAS deployments that reject unknown JSON fields and omit `name` from the auth DTO reject this release. Use a compatible backend contract before deployment. The loopback protocol fixture described below accepts the tagged payload.

## Configure and run

Save this as `agentv.yaml`, substituting your backend URL and Vector source configuration:

```yaml
version: 1
backend:
  url: "https://backend.example"
agent:
  name: "agent-web-01"
vector:
  binary: "vector"
  config: "./nginx.vector.yaml"
```

Go resolves `vector.binary` by absolute path or through `PATH`. Resolve relative config paths from the working directory where you launch AgentV. The included [nginx pipeline](conf/nginx.vector.yaml) shows Docker and nginx file sources and VRL transforms. Adjust paths and container names for the host, and remove source and transform entries you do not use. Give the account running AgentV only the access required to read those sources.

The source Vector YAML needs a sink named `agentv`, in Unix socket mode, with newline delimited JSON output. AgentV fills in the socket path and Vector's `data_dir` in a generated copy. Keep the installation token in the environment:

```sh
printf 'Installation token: '
IFS= read -rs AGENT_TOKEN
printf '\n'
export AGENT_TOKEN
./agentv -config ./agentv.yaml
```

The default config path is `/etc/agentv/agentv.yml`. Run `./agentv -h` to see the flag. Stop the foreground process with Ctrl+C or SIGTERM. Confirm that startup reaches the Socket.IO namespace and that a benign log record appears in the backend. The application logs outgoing payloads, so restrict access to its logs.

### Local protocol smoke test

Use a scratch copy of the ASSAS backend with its npm dependencies and generated Prisma client. In `test/fixtures/agent-protocol-server.cjs`, check that `app.setGlobalPrefix('api')` appears immediately before `app.listen`. Add that line in the scratch copy if needed so the fixture serves the path expected by the agent. Run `node test/fixtures/agent-protocol-server.cjs` from the backend directory in a separate terminal and keep stdin open. The fixture listens on loopback, prints its URL, and uses an in-memory service with the fixture-only token `test-token`.

Set `backend.url` to the printed URL and `vector.config` to `./smoke.vector.yaml`. Save the following as `smoke.vector.yaml` in the working directory:

```yaml
sources:
  smoke:
    type: file
    include: ["./smoke.log"]
    read_from: beginning
sinks:
  agentv:
    type: socket
    mode: unix
    inputs: ["smoke"]
    encoding:
      codec: json
    framing:
      method: newline_delimited
```

```sh
printf 'agentv smoke check\n' > smoke.log
AGENT_TOKEN=test-token ./agentv -config ./agentv.yaml
```

From another terminal, substitute the printed URL for `FIXTURE_URL` and check for an event whose `message` is `agentv smoke check`:

```sh
curl --fail --silent --show-error "${FIXTURE_URL}/test/state"
```

The fixture demonstrates transport using a local file and makes the received event observable without Docker, PostgreSQL, Redis, or live infrastructure. Use a fresh runtime and state directory to repeat the demonstration independently of Vector's saved file checkpoints.

### Runtime files

| Purpose | Path selection |
| --- | --- |
| Unix socket and generated YAML | `RUNTIME_DIRECTORY`, then `$XDG_RUNTIME_DIR/agentv`, then `os.UserCacheDir()/agentv/run`. The files are `agentv.sock` and `vector.generated.yaml`. |
| Vector state | `STATE_DIRECTORY`, then `os.UserConfigDir()/agentv` on macOS. On Linux the fallback is `$XDG_STATE_HOME/agentv` or `~/.local/state/agentv`. Vector uses the `vector/` subdirectory. |

AgentV creates the runtime directory and Vector state subdirectory with mode `0700` and sets the socket to `0660`. The socket path comes from the runtime directory. Assign separate runtime and state directories to installations sharing a host.

## How it works

| Package | Responsibility |
| --- | --- |
| `cmd/agentv` and `internal/agentv` | Parse `-config`, discover host identity, wire dependencies, and own signal driven shutdown. |
| `internal/config` | Read local YAML and `AGENT_TOKEN`, resolve paths, and generate Vector's runtime YAML. |
| `internal/backend` | Authenticate with Go's HTTP client and open the Socket.IO namespace after handlers are ready. |
| `internal/bridge` | Read Vector's JSON lines over the Unix socket into a bounded channel of 20,000 records. |
| `internal/manager` | Forward records in order, publish status and heartbeats, and coordinate lifecycle commands and shutdown. |
| `internal/vector` | Validate Vector config, supervise the child process, and reap it after graceful or forced termination. |

AgentV and the backend use REST for installation authentication and Socket.IO for their persistent connection. Agents send `agent:data` as JSON text, `agent:heartbeat` as connection status, and `subagent:status` as Vector status. The backend sends `vector:start`, `vector:stop`, `vector:restart`, and `agent:stop`. Command replies report success or failure. The stop acknowledgement confirms that shutdown was accepted.

Temporary authentication failures back off from two seconds up to one minute. Decoded HTTP 401 and 403 responses stop retries. During Socket.IO outages, forwarding holds and retries the current event, which lets backpressure reach the Unix socket when the channel fills. AgentV requests a graceful Vector stop, drains pending records within a deadline, flushes its latest status snapshot, and disconnects. The in-memory buffer is lost if the process exits. Successful telemetry emits indicate local acceptance by Socket.IO without a backend receipt acknowledgement.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Missing token or 401/403 | Export the installation's token in the same shell and verify its registration with the backend. |
| HTTP 400 on authentication | Check the response for DTO validation errors and confirm the release's backend compatibility. |
| REST authenticates but Socket.IO does not connect | Check that the returned namespace URL is reachable from the monitored host and that the backend accepts the same installation ID and token. |
| Vector binary or config error | Check `command -v vector` and the generated config path in startup logs. Run `vector validate /path/to/vector.generated.yaml` when the local sink is available. |
| No telemetry | Check source paths and permissions, Vector's file checkpoints, the runtime socket, and the backend's received events. For Vector runtime diagnostics, run Vector directly against the generated config while a compatible socket listener is available. |

## Build, test, and release

From the AgentV checkout, use Go 1.26 or newer:

```sh
go build -o agentv ./cmd/agentv
go test ./...
go vet ./...
go test -race -tags=integration ./...
```

Package tests use Go's `testing` and `httptest`, injected send callbacks, and local Unix sockets. Tests tagged `integration` drive helper subprocesses through signal and drain scenarios. The NestJS protocol test also needs Node.js and the ASSAS backend checkout with npm dependencies installed, laid out as a sibling of the AgentV repository. It skips when those prerequisites are missing. The fixture also needs the API prefix shown in the smoke test. Without that prefix, the protocol test receives HTTP 404.

`make` builds a local race enabled binary. Use `make re` to force a rebuild after edits or run `go build` directly. To extend collection for a different source, update the Vector inputs and transforms while preserving the Unix socket sink and the backend's expected event shape.

The GitHub Actions Release workflow runs on pushed `v*` tags. It checks out full history, reads the Go version from `go.mod`, and runs GoReleaser, which builds with CGO disabled, archives the four target binaries, and publishes checksums and assets through GitHub Releases. After GoReleaser succeeds, the container job checks out the same commit and publishes `ghcr.io/zakaria-jaddad/agentv:<tag>` with `GITHUB_TOKEN`. For Git tags with SemVer build metadata, the image tag uses `_` in place of `+`. Run the checks above before tagging.
