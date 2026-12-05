# AgentV service profiles

AgentV reads the single Vector file specified by `vector.config` and supplies the Unix socket path and state directory. The standalone [Vector example](vector.yaml) collects Nginx, SSHD, sudo, and PostgreSQL. The files in `services/` are reusable templates for producing complete Vector configurations.

The [Compose example](compose.yaml) builds AgentV with `journalctl` and reaches a backend published on the Docker host at `http://host.docker.internal:4567`. Set `backend.url` in `agentv.yaml` for a backend at another address. The advertised Socket.IO URL must also be reachable from the container. Supply the installation token in `AGENT_TOKEN`. Set `DOCKER_SOCKET_GID` and `JOURNAL_GID` to the numeric groups that can read the socket and journal files. Set `HOST_JOURNAL_DIR` to the host's existing machine journal directory under `/var/log/journal` or `/run/log/journal`. Choose the directory that actually contains journal files.

Mount additional producer directories read-only at the paths below before enabling their profiles. Set `HOST_NGINX_LOG_DIR` and `HOST_POSTGRES_LOG_DIR` if their host paths differ from the Compose defaults. A mount target is interpreted inside AgentV. File sources read newly discovered files from the beginning and resume from saved checkpoints. Use the state volume and grant the AgentV user access to new files after rotation. The journal source starts at the current position on its first run. Where multiple profiles use the same journal or audit source, they share one reader.

Keep Nginx's host log mount pointed at a host instance and Docker output pointed at the Nginx container. If a deployment mirrors a stream into both paths, use one path in that deployment's copy of the profile. The Docker CLI profile collects diagnostics from containers labeled `org.assas.agentv.log-source=docker-cli`. The Docker socket provides daemon API access even when its bind mount is read-only.

## Profile inventory

| Profile | Source inside AgentV | Selection or parsing |
|---|---|---|
| `apache` | `/host/logs/apache/error.log` or `error_log` | Dedicated Apache error files. Preserve diagnostic text and extract the AH code. |
| `apparmor` | Host kernel journal | Kernel transport and `apparmor=`. Preserve the audit record and extract the decision and operation. |
| `apt` | `/host/logs/apt/diagnostics.log` | Dedicated APT command stderr. Preserve the full CLI diagnostic. |
| `bind9` | `/host/logs/bind9/security.log` and `update-security.log` | Dedicated BIND logging channels. Retain zone and update decisions in the message. |
| `caddy` | `/host/logs/caddy/runtime.jsonl` | Native runtime JSON, including admin API diagnostics. |
| `containerd` | Host journal | `containerd.service` or the containerd process. Decode JSON-formatted daemon messages. |
| `cron` | Host journal | Cron and crontab process identifiers. Route PAM records separately. |
| `dnf` | `/host/logs/dnf/dnf.log` | DNF 4 CLI log with signature diagnostics. |
| `docker` | Docker log API | Labeled management containers, stderr only. |
| `firewalld` | Host kernel journal | Kernel transport and the nftables deny prefixes. |
| `haproxy` | `/host/logs/haproxy/access.jsonl` | Named JSON export with numeric `status` and string `termination_state`. |
| `iptables` | `/host/logs/audit/audit.log` | `NETFILTER_CFG` records with legacy `op=xt_*`. |
| `kea-dhcp` | `/host/logs/kea-dhcp/kea-dhcp4.log` | DHCPv4 text with native Kea message IDs. |
| `kernel` | Host kernel journal | Kernel transport. Exclude the records claimed by AppArmor, UFW, firewalld, and WireGuard. |
| `logrotate` | Host journal | `logrotate.service` or the logrotate process. |
| `mariadb` | `/host/logs/mariadb/server_audit.log` | Server Audit file. Extract `operation` and integer `retcode`, retaining commas inside the query column. |
| `modsecurity` | `/host/logs/modsecurity/modsec-audit.log` and `interventions.log` | Forward ModSecurity 2 connector diagnostics and complete `Message:` lines. |
| `mongodb` | `/host/logs/mongodb/audit.json` | Native MongoDB Enterprise audit JSON records. |
| `mysql` | `/host/logs/mysql/audit.ndjson` | One record per line from an Enterprise Audit array reader or bookmark-based export. |
| `networkmanager` | Host journal | `NetworkManager.service` or the NetworkManager process. Extract native audit operation and result. |
| `nfs` | Host journal | `nfs-mountd.service` or the mountd process. Keep mount decisions in the original text. |
| `nftables` | `/host/logs/audit/audit.log` | `NETFILTER_CFG` with native `op=nft_*`. |
| `nginx` | `/host/logs/nginx/access.log`, `error.log`, optional `/log/var/logs/nginx/` equivalents, and Docker log API | Parse files by filename. Select the exact Docker container name `nginx` and parse by stdout or stderr. |
| `openvpn` | Host journal | OpenVPN process or OpenVPN instance unit. |
| `pam` | Host journal | PAM module prefix across calling applications. Retain the module, application, and phase. |
| `podman` | Host journal | Native `PODMAN_EVENT` and `PODMAN_TYPE` fields. |
| `polkit` | Host journal | Exact polkitd process identity. |
| `postgresql` | `/host/logs/postgresql/*.json` | PostgreSQL `jsonlog` with string `state_code`. |
| `redis` | `/host/logs/redis/acl.ndjson` | One object per Redis `ACL LOG` entry from a poller. Preserve the numeric count, including updates to grouped entries. |
| `samba` | `/host/logs/samba/auth-audit.log` | Decode `auth_json_audit` and forward authentication records. |
| `selinux` | `/host/logs/audit/audit.log` | AVC and MAC_STATUS records. Exclude AppArmor records. |
| `sshd` | Host journal | OpenSSH daemon and session/auth helper identifiers. Route PAM messages separately. |
| `su` | Host journal | Exact util-linux su process identity. Route PAM messages separately. |
| `sudo` | Host journal | Exact `_COMM=sudo`, or `SYSLOG_IDENTIFIER=sudo` on records without `_COMM`. A unit is optional. |
| `syslog` | Host journal | Exact rsyslogd process identity. |
| `systemd-logind` | Host journal | Logind daemon unit or process. Preserve native session message IDs. |
| `systemd-oomd` | Host journal | OOM daemon unit or process. Preserve `_SYSTEMD_UNIT` and `MESSAGE`. |
| `systemd-resolved` | Host journal | Resolver unit or process. Preserve native DNSSEC diagnostics. |
| `systemd-timers` | Host journal | systemd manager records with affected `UNIT` ending in `.timer`. |
| `traefik` | `/host/logs/traefik/access.jsonl` | JSON access log with numeric origin and downstream status. |
| `udev` | Host journal | udev daemon unit or process. Keep rule filenames in the message. |
| `ufw` | Host kernel journal | UFW packet-log markers on kernel transport. |
| `unbound` | `/host/logs/unbound/unbound.log` | Validator text with DNSSEC failure diagnostics. |
| `vsftpd` | `/host/logs/vsftpd/vsftpd.log` | Native FTP logs with login/upload outcome markers. |
| `wireguard` | Host kernel journal | WireGuard module markers or its documented invalid handshake message forms. Kernel debug output must be enabled to collect those messages. |
| `yum` | `/host/logs/yum/diagnostics.log` | Dedicated legacy Yum 3 stderr with package signature diagnostics. |

The MySQL and Redis exports are deployment prerequisites. Keep the exporter cursor and preserve the vendor field types. For text timestamps without an offset, configure the producer or exporter to use UTC where the profile specifies UTC. Records without a usable producer timestamp are marked with `metadata.timestamp_origin=collector`. Journal profiles retain the collected record as JSON in `rawEvent`. Source text and numeric or structured parser fields stay available separately in `metadata`. `success` represents the observed operation and can be null when the record has no outcome.

Run `vector validate --no-environment` against the complete configuration after setting the runtime socket path. Live collection requires the corresponding producers, readable mounts, and a reachable ASSAS backend.
