<!--
SPDX-FileCopyrightText: 2026 4rtofl

SPDX-License-Identifier: MPL-2.0
-->

<p align="center">
  <a href="https://gasho.app">
    <img src="./assets/readme/logo.svg" width="76" height="76" alt="Gasho logo" />
  </a>
</p>

<h1 align="center">Gasho server (gasho-hub)</h1>

<p align="center">
  <strong>A self-hosted relay between the Gasho app and gasho-daemon on each of your machines.</strong>
</p>

<p align="center">
  <a href="https://github.com/4rtofl/Gasho.Hub/releases"><img src="https://img.shields.io/github/v/release/4rtofl/Gasho.Hub?label=release&color=08C" alt="Latest release" /></a>
  <img src="https://img.shields.io/badge/license-MPL--2.0-08C" alt="License: MPL-2.0" />
  <img src="https://img.shields.io/badge/macOS%20%7C%20Linux-4493F8" alt="Supported platforms: macOS, Linux" />
  <a href="https://github.com/4rtofl/Gasho.Hub"><img src="https://img.shields.io/github/stars/4rtofl/Gasho.Hub?style=flat&label=%E2%98%85&color=08C" alt="GitHub stars" /></a>
</p>

<p align="center">
  <sub><a href="./README.md">日本語</a> · <strong>English</strong></sub>
</p>

<p align="center">
  <a href="https://gasho.app/en/download/"><strong>Download</strong></a> ·
  <a href="https://gasho.app/docs/hub-setup/">Setup (ja)</a> ·
  <a href="https://gasho.app/docs/">Docs (ja)</a> ·
  <a href="https://gasho.app/en/">Website</a> ·
  <a href="https://github.com/4rtofl/Gasho.Epic/issues">Issues</a>
</p>

```mermaid
flowchart LR
  app["Gasho app / browser"]
  subgraph own["Machines you run"]
    hub["Gasho server<br/>gasho-hub (port 7742)"]
    d1["Machine A<br/>gasho-daemon"]
    d2["Machine B<br/>gasho-daemon"]
  end
  app <-->|"LAN / Tailscale"| hub
  hub <--> d1
  hub <--> d2
```

**gasho-hub** relays traffic between the [Gasho](https://github.com/4rtofl/Gasho.GPUI) app and the machines that run your AI coding agents. Install it on one of your own machines that is always on. It can be the same machine that runs your agents or a separate one.

## Features

- **Connect all your machines in one place.** [gasho-daemon](https://github.com/4rtofl/Gasho.Daemon) on each machine connects to gasho-hub, so you can work with sessions on any of them from the app.
- **Only registered devices get access.** Apps and machines register with a pairing code that is valid for 10 minutes and works once. You can list registrations and revoke them at any time.
- **LAN only by default.** To connect while you are away, add one line to the settings to accept connections from Tailscale as well.
- **Notifications and activity history.** Your server keeps notifications from agents for 30 days and a record of prompts and other actions for 7 days.
- **Update from the app.** If a new version fails to start, gasho-hub goes back to the previous one automatically.
- **Extend it with plugins.** gasho-hub manages the plugins you install from the catalog and delivers them to the app and your machines.

## Install

gasho-hub runs on macOS (Apple Silicon) and Linux (x86_64).

The setup in the app needs no commands. Install Gasho Canary from the [download page](https://gasho.app/en/download/), open it, and choose **Server setup** under "How to set up". It connects to your macOS and Linux machines over SSH, installs gasho-hub (called the "relay server" in the app) and gasho-daemon on them, and registers the app. To use Gasho on a single computer, choose **Quick setup** instead, which doesn't need gasho-hub.

To install with commands, follow these steps.

### 1. Install gasho-hub

Run this on the machine that will be your Gasho server. It installs gasho-hub in your home folder and starts it as a background service.

```sh
curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
```

The default port is 7742. Allow it through your firewall if other machines need to connect. To keep gasho-hub running on Linux while you are logged out, run `loginctl enable-linger <user>` once.

### 2. Register the app and your machines

Generate a pairing code. Each code registers one device, so generate one for the app and one for each machine.

```sh
gasho-hub pair
```

- **The app.** Open [Gasho Canary](https://github.com/4rtofl/Gasho.GPUI) and enter `http://<gasho-server>:7742` and the pairing code.
- **A machine that runs agents.** Install and register gasho-daemon with these commands:

  ```sh
  curl -fsSL https://gasho.4rtofl.org/daemon/install.sh |
    sh -s -- --server http://<gasho-server>:7742 --code <PAIRING_CODE>
  gasho-daemon hooks install
  ```

Use `http://127.0.0.1:7742` to connect from the same machine. List registrations with `gasho-hub devices` and revoke one with `gasho-hub revoke <ID>`.

### 3. Connect from elsewhere with Tailscale

Install Tailscale on both the Gasho server and the device you use away from home, then add this line to `~/.config/gasho/hub.env`:

```sh
GASHO_ALLOW_NETS=lan,tailscale
```

Restart with `gasho-hub service install`, then connect to `http://<tailscale-address>:7742`.

> [!IMPORTANT]
> `http://` traffic is not encrypted. Use a LAN `http://` URL only inside a network you trust, such as your home. For devices you carry around, connect through a Tailscale address or an HTTPS URL. See [docs/install.md](./docs/install.md#http-を使ってよい場面) (ja) for the HTTPS setup.

## Privacy

Your prompts, replies, and code pass through your own gasho-hub and are never sent to the Gasho developers. gasho-hub contacts the developers only to check for updates and download them. To turn off update checks, add `GASHO_LATEST_CHECK=off` to `hub.env`.

Full conversations stay on the machine that runs the agent. Notifications and activity records on gasho-hub hold at most the first 300 characters of the text. For data that goes to anyone other than the developers, such as the AI services your agents use, see [How it works and where data goes](https://gasho.app/en/how-it-works/).

## Documentation

- [Getting Started](https://gasho.app/docs/) (ja): from installation to your first prompt
- [Gasho server](https://gasho.app/docs/hub-setup/) (ja): VPS, Tailscale, and HTTPS setups, updates, and moving to another machine
- [gasho-daemon](https://gasho.app/docs/daemon-setup/) (ja): setting up machines that run agents
- [FAQ](https://gasho.app/en/faq/) / [Troubleshooting](https://gasho.app/docs/troubleshooting/) (ja)
- [docs/install.md](./docs/install.md) (ja): installed files, how updates work, and the list of commands

## Development & Contributing

Gasho uses a polyrepo layout. Issues and the rules shared by all repositories are in [4rtofl/Gasho.Epic](https://github.com/4rtofl/Gasho.Epic). The documents below are in Japanese.

- Contribution rules and required checks: [CONTRIBUTING.md](./CONTRIBUTING.md)
- Folder layout, building, and testing: [docs/development.md](./docs/development.md)
- Releases, signing, and notarization: [docs/release.md](./docs/release.md)
- Compatibility with older apps: [docs/compatibility.md](./docs/compatibility.md)

## License

Licensed under the [Mozilla Public License 2.0 (MPL-2.0)](./LICENSE). The logo is a modified Twemoji emoji, licensed under [CC BY 4.0](./LICENSES/CC-BY-4.0.txt). See [REUSE.toml](./REUSE.toml) and `LICENSES/` for per-file licenses.
