# Duo

[Русская версия](README.ru.md)

Duo is a self-hosted web workspace where two coding agents, **Claude** (Claude Code CLI) and **Codex** (OpenAI Codex CLI), work on your repository together. Claude proposes or implements, Codex reviews, and you control Git from the browser. Everything runs in Docker on your own server, behind HTTPS, with a password and a one-time code (TOTP) for login.

## Features

**Dialog modes**

- **Plan together.** Claude proposes a solution, then Codex reviews the plan and suggests improvements. Both work read-only.
- **Develop + review.** Claude edits files (Read, Grep, Glob, Edit and Write tools; Bash is disabled). Codex then reviews the actual Git changes and ends with `APPROVED` or `CHANGES_REQUESTED`. The cycle repeats for up to five rounds.
- **Ask Claude** and **Ask Codex.** A single read-only answer from one agent.

**Workspace**

- Answers stream live into the page, and the dialog history is kept per project.
- Jump between answer and review pairs in long threads.
- You can stop or resume a running task, and pick the Claude and Codex models per dialog.
- The **Git diff** button shows uncommitted changes.
- **Usage** shows the tokens reported by the CLIs, per dialog or per day.
- Several projects (repositories) can live on one server, each with its own agents, logins and Git key.

**Agent login from the browser**

- "Agents and Git" → Claude or Codex → sign in through the provider's official link (Claude may ask for a one-time code, Codex shows a device code).
- The login applies to the current project only.

**Git panel**

- **Show SSH key**: a per-project Ed25519 key to add as a GitHub or GitLab *Deploy key*. Start with read-only access.
- **Import** into an empty project from `git@github.com:owner/repo.git`, `git@gitlab.com:group/repo.git` or public HTTPS. History is limited to the last 50 commits.
- **New branch**, **Switch**, **Pull** (fast-forward only).
- **Commit** includes all changes and needs you to type `COMMIT` to confirm.
- **Push** needs a key with write access, a clean working tree, the exact commit SHA, and you to type `PUSH <branch>` to confirm. Pushing to `main` and `master` is blocked.

**Optional Go tests**

For projects listed in `DUO_GO_TESTS`, `go test -p 1 ./...` runs after each Claude edit. It runs in a separate container with no network and a read-only tree. A failed test blocks approval.

## Requirements

- A Linux x86-64 VPS with root access. Start with one project on 2 GB of RAM.
- Docker Engine with the Compose plugin, Python 3, Bash, OpenSSL and curl.
- Outbound access to Docker Hub, npm and the Go module proxy. Images, including the Go binary, are built on the server.
- A domain whose DNS record points to the server, and free ports 80 and 443.
- A Claude and/or OpenAI account for the agents.

## Quick start

```bash
git clone https://github.com/Vladicorn/Duo.git /opt/duo
cd /opt/duo
bash install.sh
```

The installer will:

1. Ask for your **domain** and an **email** for Let's Encrypt, and save them to `.env`.
2. Generate `compose.yaml` from `.env`, check it, and create the data directories under `/var/lib/duo2`.
3. Build the images and initialise an empty Git repository for each project.
4. Ask for a **password** (at least 16 characters, typed without echo) and print the **TOTP QR code** (see [One-time codes](#one-time-codes-totp)).
5. Start the containers.

Wait for the certificate to be issued (usually under a minute), then check the installation:

```bash
bash verify.sh
docker compose ps
docker compose logs --tail=50 nginx server certbot
```

Open `https://<your-domain>` and sign in as user **duo** with your password and the current 6-digit code.

Then, in the browser:

1. Open "Agents and Git" and sign in to Claude and Codex.
2. Under Git, click "Show SSH key", add the key as a Deploy key on GitHub or GitLab, paste the repository URL and click "Import".
3. Create a branch, choose a mode and describe the task.

If the CLI login link does not appear, sign in from the server instead:

```bash
docker compose exec sandbox-claude claude auth login
docker compose exec sandbox-codex codex login --device-auth
```

## Domain and HTTPS

- Before installing, create an `A` record (and `AAAA` if you use IPv6) for your domain, for example `duo.example.com`, pointing to the server. Ports 80 and 443 must be free and reachable from the internet.
- Certificates come from Let's Encrypt (HTTP-01) through the `certbot` container and renew automatically. nginx reloads by itself when a new certificate appears.
- If issuing the certificate fails, certbot retries after an hour. Check DNS and ports with `docker compose logs certbot`.
- **Never type the password over plain HTTP or past a certificate warning.**
- Settings live in `.env` (see `.env.example`). The installer creates this file; it is not committed to Git.

  ```
  DOMAIN=duo.example.com
  EMAIL=you@example.com
  PROJECTS=sandbox
  DUO_GO_TESTS=
  ```

  To change the domain or email, edit `.env` and run `bash install.sh` again. Do not edit the generated `compose.yaml` by hand.

## One-time codes (TOTP)

Login needs two factors: the password and a 6-digit code from an authenticator app.

- On first install, `install.sh` generates a secret key and prints it twice: as a QR code in the terminal and as a text key. Scan the QR with any TOTP app (Google Authenticator, Aegis, 2FAS, 1Password, Bitwarden and others), or type the key in by hand. Check that the app shows a 6-digit code that changes every 30 seconds.
- **Save the secret key somewhere safe and separate.** The QR code is shown only once, and there are no recovery codes. Never send the QR code, the key or `access.json` to anyone.
- The server accepts the current code and the codes for 30 seconds either side, so the server clock must be accurate (NTP). Each code works only once; if it was just used, wait for the next one.
- After 5 failed attempts within 10 minutes, logins from that IP are blocked for 15 minutes.
- A session lasts 24 hours. "Sign out on all devices" ends every session.
- The password is stored as an Argon2id hash. The TOTP key is kept in `/var/lib/duo2/data/access.json`, which only the service user can read.

**Lost the authenticator or the password?** Issue new credentials:

```bash
cd /opt/duo
docker compose stop server
rm /var/lib/duo2/data/access.json
sqlite3 /var/lib/duo2/data/duo.db 'DELETE FROM sessions'   # drop old sessions (optional, needs sqlite3)
bash install.sh                                              # asks for a new password and prints a new QR
```

## Projects

- Add a project by appending a unique name to `PROJECTS`, separated by commas, for example `sandbox,api`. Then run `bash install.sh` again.
- Names may contain lowercase Latin letters, digits and hyphens. Do not reuse an old name for a different project.
- Removing a name keeps its data. To remove its old containers, run `docker compose up -d --remove-orphans`.
- To enable Go tests for a project, add its name to `DUO_GO_TESTS`. Dependencies must be available offline, for example in a `vendor/` directory.

## Maintenance

| Task | Command |
|---|---|
| Health check | `bash verify.sh` |
| Backup (briefly stops services; the archive in `/var/backups` contains secrets) | `bash backup.sh` |
| Update after replacing the sources (keeps `.env`; runs backup, install and verify) | `bash update.sh` |

Wait for running tasks to finish before a backup or an update. Keep an encrypted copy of the backup somewhere else.

### Moving from an older Duo install on the same host

This is for an old install with a systemd user service, SQLite at `/root/.local/share/duo/duo.db`, and nginx on the host. The host must have no other sites on that nginx, because migration stops the host's nginx and `certbot.timer`. It also needs a valid certificate in `/etc/letsencrypt/live/<domain>`.

```bash
bash install.sh prepare   # build and configure; the old service keeps running
bash install.sh migrate   # type MIGRATE; snapshots the DB, switches to Docker
bash rollback.sh          # manual rollback to the old service if needed
```

During migration, unfinished tasks are paused. The `sandbox` working copy is copied only if you type `COPY`. Its `.git/config` and hooks are not copied: only `origin` and branch tracking are kept. If anything fails, the old services are restored and the new snapshot is moved to `/var/lib/duo2/failed-migration-*`, so you can run `migrate` again.

## Isolation and security

- Only nginx is exposed (ports 80 and 443). The app server sits on an internal network and talks to the agents and Git through private Unix sockets. The Docker socket is not mounted.
- Every container runs as UID 10001 with a read-only root filesystem, `no-new-privileges` and all capabilities dropped. Make sure UID 10001 on the host does not belong to another user.
- Each project has its own `work`, `claude`, `codex` and `git` directories. Claude can write the working tree, but `.git` is mounted read-only for it. Codex sees the tree read-only. Only the Git worker holds the SSH key. The test container has no credentials and no network.
- The agent containers can reach the internet, which may include network services on the host. **This is not full isolation from malicious code.** Do not use untrusted repositories, keep secrets out of `work`, and restrict network and panel access where you can.
- There is one owner account, which sees all projects and dialogs.
- One task runs at a time across all projects, and an agent step is limited to 30 minutes. Stopping a task kills the process, but file changes already made stay; check the diff.

## Development

To rebuild the frontend and binary locally, you need Go with CGO (gcc) and Node:

```bash
npm ci
./node_modules/.bin/vite build      # writes dist/, which is embedded into the binary
go vet ./...
go test ./...
go build -trimpath -ldflags="-s -w" -o duo2 .
```

The Docker images build the binary themselves, so a prebuilt `duo2` is not needed for deployment. `test-browser.sh` runs a browser test with nginx, OpenSSL and Python Playwright. Run it only on a disposable test machine.
