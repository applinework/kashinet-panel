# KashiNet Panel

A clean, modular web management panel for Xray-core multi-node proxy infrastructure, built on top of open-source [3x-ui](https://github.com/MHSanaei/3x-ui) and [Heimdall-Panel](https://github.com/HeimdallStudio/Heimdall-Panel).

## Key Features

- **Multi-Node & Multi-Admin RBAC:** Manage multiple server nodes, admin accounts, roles, client groups, and per-client bandwidth/connection quotas.
- **Unified Host & External Proxy Management:** Includes both the dedicated **Hosts** view in the sidebar and a streamlined **Simple Host** editor inside inbound settings (with an optional Advanced toggle), maintaining 100% database schema compatibility with `x-ui.db`.
- **Routing & Transport Controls:** Supports VLESS, VMess, Trojan, Shadowsocks, WireGuard, and Hysteria protocols, plus a one-click UDP/443 QUIC routing rule toggle for TCP deployments.
- **Safe In-Place Upgrades:** Includes `upgrade-inplace.sh` with automatic database/binary backup and rollback on startup failure.

## Building

Linux `amd64` binaries are built automatically via GitHub Actions (`.github/workflows/build-custom.yml`) using Node.js 22 and Go 1.26.

## Safe In-Place Upgrade

Upgrade an existing installation while preserving `x-ui.db`, admins, roles, clients, and inbounds (with automatic backup & rollback):

```bash
bash <(curl -fsSL https://raw.githubusercontent.com/applinework/kashinet-panel/main/upgrade-inplace.sh)
```

## License & Attribution

This project is licensed under the **GNU General Public License v3.0 (GPL-3.0)** — see the [LICENSE](LICENSE) file for details.
Based on open-source work by [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) and [HeimdallStudio/Heimdall-Panel](https://github.com/HeimdallStudio/Heimdall-Panel).
