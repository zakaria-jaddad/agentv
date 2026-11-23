# AgentV container test

This Compose stack runs nginx at `http://127.0.0.1:8080/` and sends its Docker logs to ASSAS through AgentV. It also tails SSH and host nginx access logs from the mounted host directories. Use a test installation and backend authorized to receive those logs. Plain-text SSH logs are read from `auth.log` or `secure`.

1. Set `backend.url` in `agentv.yaml` to a reachable ASSAS test backend. The Socket.IO URL returned during authentication must also be reachable from the AgentV container. On Docker Desktop, a backend exposed on the host is reachable using `host.docker.internal` if it advertises that address for Socket.IO.
2. [Sign in to private GHCR](../README.md#run-the-docker-image) with an account that can pull `ghcr.io/zakaria-jaddad/agentv:v0.0.2`.
3. From `container-test/` on the Linux Docker host, run the following in Bash or Zsh.

   ```sh
   export DOCKER_SOCKET="${DOCKER_SOCKET:-/var/run/docker.sock}"
   DOCKER_SOCKET_GID=$(stat -Lc '%g' "$DOCKER_SOCKET")
   export DOCKER_SOCKET_GID
   printf 'ASSAS test installation token: '
   IFS= read -rs AGENT_TOKEN
   printf '\n'
   export AGENT_TOKEN

   compose_files=(-f compose.yaml)
   if [ -d "${HOST_LOGS_DIR:-/var/logs}" ]; then
     compose_files+=(-f compose.var-logs.yaml)
   fi

   docker compose "${compose_files[@]}" pull
   docker compose "${compose_files[@]}" up -d
   docker compose "${compose_files[@]}" logs -f agentv
   ```

4. After AgentV connects, generate an access log from another terminal.

   ```sh
   curl -fsS 'http://127.0.0.1:8080/?agentv-container-test=1' >/dev/null
   ```

   Check the AgentV logs or the test backend for `/` with the `agentv-container-test=1` query and an nginx event with `source.type` set to `docker`. Host nginx access events have `source.type` set to `file`. SSH lines are forwarded as raw events. Vector starts host files at the end on first discovery and keeps checkpoints across restarts.

5. Stop the stack with `docker compose "${compose_files[@]}" down` and then `unset AGENT_TOKEN`.

Set `HOST_LOG_GID` before `up` if the mounted files are readable by a supplementary host group. The image runs as UID/GID `10001:10001`. It needs read access to the selected logs and traversal access to parent directories, including after log rotation. Use `HOST_LOG_DIR` and `HOST_LOGS_DIR` to mount fixture directories containing synthetic logs. Set `AGENTV_IMAGE` to a locally built image tag and skip `pull` when testing a local build.

The Docker socket mount is read-only at the filesystem level. Access through it still grants control of the Docker API, which has root-level authority on a rootful Docker host. [Docker Engine security](https://docs.docker.com/engine/security/)
