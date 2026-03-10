# ssh-man

SSH configuration and known_hosts management CLI: create local port forwards via a jump host and manage `~/.ssh/known_hosts`.

## Install

```bash
brew tap earlye/tap && brew install ssh-man
```

## Usage

### tunnel

Create an SSH local port forward through a jump host (`ssh -N -L listen:target`). All flags are required except `--refresh-keys`.

```bash
ssh-man tunnel --listen <host:port> --target <host:port> --jump <user@host:port> --id <path-to-key> [--refresh-keys]
```

- `--listen` — local listen address (host:port)
- `--target` — target address behind the jump host (host:port)
- `--jump` — jump host (user@host:port)
- `--id` — path to PEM private key (must be mode 0600)
- `--refresh-keys` — update known_hosts with the jump host’s current key before connecting

### known-hosts

Manage the SSH known_hosts file.

**Remove lines by 1-based line number** (e.g. after `ssh-keygen -F hostname` to find a line):

```bash
ssh-man known-hosts rm <line> [line...]
```

Example: remove lines 2 and 4:

```bash
ssh-man known-hosts rm 2 4
```

Line numbers are 1-based; duplicates are ignored; lines are removed in descending order so indices stay valid.

**Refresh keys for one or more hosts** — remove existing key(s) for each host:port from known_hosts, run `ssh-keyscan`, and append the current key(s). Each argument is `host:port` or `[host]:port` for IPv6. Use `--port` as the default when a host has no port in the argument.

```bash
ssh-man known-hosts refresh-keys <host:port> [host:port...] [--port 22]
```

Example:

```bash
ssh-man known-hosts refresh-keys github.com:22 git.thenewentity.com:2200
```
