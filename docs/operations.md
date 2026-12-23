# Operations (production with Docker)

How to run GoEasyERP in production with `docker-compose.prod.yml` (pre-built images from
`ghcr.io`), upgrade it, back it up and restore it.

## Files on the server

The server has a git checkout of this repository (e.g. `~/openerp`). Besides the tracked files it
holds:

| File | Tracked | What |
|---|---|---|
| `prod.env` | no (`.gitignore`) | Server settings and secrets: `APP_VERSION`, `JWT_SECRET`, `OPENERP_ENCRYPTION_KEY` (optional), `POSTGRES_PASSWORD`, `PUBLISH_HOST`, `NAV_PROXY_URL`. Template: `prod.env.example` |
| `certs/` | no | TLS certificate and key for nginx (`selfsigned.crt`, `selfsigned.key`) |

Always use the wrapper `scripts/prod.sh` instead of plain `docker compose`. It passes
`prod.env` and `docker-compose.prod.yml` and runs from the checkout folder:

```bash
scripts/prod.sh ps
scripts/prod.sh logs backend --since 10m
scripts/prod.sh pull && scripts/prod.sh up -d
```

> **Never run `docker compose down -v` or `docker volume prune`.** They delete the database
> volume (`<folder>_postgres_data`, e.g. `openerp_postgres_data`). The volume name comes from the
> checkout folder's name, so do not rename or move the folder either: compose would create a new,
> empty volume.

## First installation

```bash
git clone https://github.com/hansjlachmann/goeasyerp.git ~/openerp && cd ~/openerp
cp prod.env.example prod.env && chmod 600 prod.env
# edit prod.env: APP_VERSION, JWT_SECRET (openssl rand -hex 32), POSTGRES_PASSWORD (openssl rand -hex 24),
#                BUILDER_DB_PASSWORD (openssl rand -hex 24)
./generate-cert.sh            # or put your own certificate into certs/
scripts/prod.sh pull && scripts/prod.sh up -d
```

On a fresh database `POSTGRES_PASSWORD` becomes the password of the database role the server
works as, `goeasyerp` (see Database roles).

**The first user** (the administrator, SUPER in every company) is made on the login page with the
installation's setup token, so nobody else who reaches a new installation can claim it.
`SETUP_TOKEN` in prod.env sets it. If it is empty, the backend makes a random token and writes it
to its log at every start while there is no user yet:

```bash
scripts/prod.sh logs backend | grep "setup token"
```

Ten wrong tokens from one address lock that address for 15 minutes, like failed logins.

## Switching an existing installation to prod.env

Installations set up before `prod.env` existed run `docker compose -f docker-compose.prod.yml`
with `APP_VERSION` edited in the tracked `.env`. Move to `prod.env` once:

```bash
cd ~/openerp
mkdir -p ~/backups
docker compose -f docker-compose.prod.yml exec -T db pg_dump -U openerp -d openerp -Fc > ~/backups/openerp-$(date +%Y%m%d-%H%M)-pre-prod-env.dump
ls -lh ~/backups | tail -3                     # the dump must not be empty

git checkout -- .env                           # drop the local APP_VERSION edit
git pull                                       # new compose file, scripts, docs

cp prod.env.example prod.env && chmod 600 prod.env
# edit prod.env:
#   APP_VERSION=<release to run>
#   JWT_SECRET=<output of: openssl rand -hex 32>
#   POSTGRES_PASSWORD=openerp                  # the current one for now; change it afterwards (below)
#   PUBLISH_HOST=127.0.0.1                     # see "Ports" below before closing the ports

scripts/prod.sh pull && scripts/prod.sh up -d
scripts/prod.sh ps                             # all four services "Up"
scripts/prod.sh logs backend --since 5m | grep -iE "migration|SIFT|error|WARNING"
```

With `JWT_SECRET` set, the log no longer shows "WARNING: No JWT_SECRET set". Everyone has to log
in once more after this restart; later restarts keep the sessions.

## Upgrading to a new release

```bash
cd ~/openerp
scripts/backup.sh                              # or a manual pg_dump as above
sed -i 's/^APP_VERSION=.*/APP_VERSION=0.1.82/' prod.env
scripts/prod.sh pull && scripts/prod.sh up -d
scripts/prod.sh logs backend --since 5m | grep -iE "migration|SIFT|error"
```

Migrations run automatically at startup. `git pull` is only needed when the compose file,
nginx config or scripts changed (the release notes say so); it no longer conflicts, because
nothing tracked is edited on the server.

**nginx version:** the compose file pins nginx to a fixed version (`nginx:1.31.9-alpine`); a
release that raises it (an nginx security fix) says so in its notes. After `git pull`,
`scripts/prod.sh pull && scripts/prod.sh up -d` starts the new nginx; check it with
`scripts/prod.sh exec nginx nginx -v`.

**Certificate files (from 0.1.188):** nginx's master process runs without the capability that lets
root read other users' files, so `certs/` must be readable by root as owner. A key owned by your
user with mode 600 stops nginx with "cannot load certificate key … Permission denied". Before the
first upgrade to 0.1.188 or later, and after every certificate renewal:

```bash
sudo chown root:root certs/*
scripts/prod.sh up -d
```

**Rollback:** set the previous `APP_VERSION` and `pull` + `up -d`. If a migration changed data in a
way the old version cannot read, restore the backup taken before the upgrade (see below).

## Extension apps

An app's code is compiled into the server program, so installing an app takes a build. **App
Build Setup** (Installed Apps → Build → App Build Setup) chooses who builds. It is one or the
other, never both: a pipeline building an older list would drop an app uploaded in the UI.

**The app audit:** every app's code is checked before it is built into the server — by the local
builder before it merges anything, by Upload App before the package is recorded, and in the CI
pipeline before the image build (`cmd/app-audit`). An app that fails is not built; the report is
in the build's log (App Builds → Show Log) or the upload's error, and Installed Apps → Build →
Audit Report gives an app's latest report. Once the apps are merged into the base, the builder
and the CI pipeline also type-check each app's code (`app-audit -typecheck`): it may use only
what the base lists for apps (the app API). Existing apps built again after an upgrade are
checked the same way, so an app that uses something not on the list stops the build until a
new version of it, or an approved exception, is there. An app that requires modules besides the base is also
checked for known vulnerabilities its code calls there (`govulncheck` in the builder image and
the CI pipeline; it reads the Go vulnerability database, `vuln.go.dev`). It refuses what would give an
app the server's powers: the environment (`JWT_SECRET` and the other secrets), files, processes,
the network, SQL behind the base's checks, other companies, other users' rights (EXTENSIONS.md,
"What an app's Go code may use"). A user who is SUPER in all companies can approve a finding for one app's exact source
(Installed Apps → App Audit Exceptions); App Build Setup's *Allowed Go Modules* lists third-party
modules apps may require (built in unaudited: only modules you trust). It does not make an app
harmless: an app can still change the data of the companies where it runs.

**Which route?**

| | Local builder | CI pipeline |
|---|---|---|
| Needs | the builder service, about 2.5 GB of memory while it builds, and 2 GB of disk for its volume | an installation repository on GitHub (and its registry) |
| A change of the apps | Build Apps in the UI; the server switches by itself | Build List, commit `apps.yaml`, then pull and restart |
| Build time on a Raspberry Pi (one app) | about 1½ min after an upgrade or an app change, under 20 s for the same apps again | none on the server: GitHub builds, the server only pulls |
| Choose it for | one-computer installations and small teams that install apps themselves | small servers with many apps or little memory, and production that tests a build in a test environment first (the same image runs in both) |

The first build after an upgrade or an app change compiles most of the server again: an app
adds fields to the base tables, and the server's table code is one package, so everything that
uses it changes. That time grows with the number of apps and the base; builds of the same apps
again come from the build cache.

The builder uses every CPU it gets: **give it no CPU limit** (Docker `cpus:`, a Kubernetes CPU
limit) — a limit slows the build directly. Set `GOFLAGS=-p=1` in its environment only when a
small server runs short of memory (fewer packages at a time, a longer build).

### Local builder (no repository needed)

The installation builds its apps itself. The build list and the build history are in the
database, so `scripts/backup.sh` covers them.

1. Start the builder: put `COMPOSE_PROFILES=apps` in `prod.env` (the one-computer trial: in the
   `.env` next to the compose file), then `scripts/prod.sh pull && scripts/prod.sh up -d`.
   The builder image is large (the Go toolchain), so it is downloaded only with this profile.
   A build needs about **2 GB of memory** while it compiles (the first build, with an empty
   cache; a later build that changes an app's tables about 1.2 GB). The builder compiles two
   packages at a time with `GOGC=25` to stay there; a server with less memory should use the
   CI pipeline route below.
   `GOFLAGS` (`-p=`) and `GOGC` in the builder's environment replace these settings.
2. In App Build Setup, set **Builds By** to *Local Builder*, **Allow Upload** if apps may
   come as packages, and **Allowed Repositories**: the GitHub owners (`acme`) or repositories
   (`acme/loyalty`) apps may be installed from, separated by commas. Blank allows none. Name only
   sources you trust: an app's code runs inside the server.
3. Choose the apps in Installed Apps (a user who is SUPER in all companies, as for App Build
   Setup: an app's code runs in every company):
   - **Install App** takes a repository and a tag, and pins the app to the commit the tag points
     to (Repository Commit). Every build takes exactly that commit, and refuses to build when the
     tag points elsewhere. An app installed before commits were recorded has none: Build Apps and
     Build List refuse it, and Install App with the same version pins it (the automatic build
     after an upgrade still takes the tag, with a warning in the log);
   - **Upload App** takes an app package (`.zip`, `EXTENSIONS.md` §10);
   - **Uninstall App** removes one.
4. Run **Build → Build Apps**. The builder builds the program with the apps into the `app_builds`
   volume. Follow it under **Build → App Builds**, where Show Log gives the builder's output.
   When the build is done the server restarts by itself on the new program (users are logged
   out briefly) and the apps show as Installed. The port stays open while it restarts: the old
   program hands its socket to the new one, and until that one is ready the page shows
   "GoEasyERP is starting" and opens again by itself, instead of an error 502.

**Upgrading** works as above (`APP_VERSION`, `pull`, `up -d`), and the builder follows the same
version. A server of a new version finds no build of its apps for that version. It requests one
and waits in **maintenance** until it is built: the login page says so, and `/health` answers.
- If that build fails, the maintenance message says so without the reason (anyone who reaches
  the server reads it); `scripts/prod.sh logs builder` and `logs backend` show the error.
- To recover, go back to the previous `APP_VERSION`, or restart the backend to try again. When
  one app's build fails, `APP_BUILD_LEAVE_OUT=<app ID or name>` in `prod.env` (several:
  commas) and `scripts/prod.sh up -d` build the apps without it: it stays in Installed Apps as
  Pending Install (not built in), and a SUPER user can uninstall it or build it again — another
  version — once the server runs. Remove the setting afterwards.
- Before a build counts as successful the builder starts its program once (a check without the
  database): a program that stops while it starts fails the build. A built program that does not
  start on the server three times in a row is marked Failed in App Builds and the server starts
  the previous build instead (or waits in maintenance when there is none for this version). A
  program that has not got past its apps' start code within two minutes is ended and counts as
  such a start ("did not register its extension apps" in `scripts/prod.sh logs backend`). So does
  a program that crashes within five minutes of starting: a start counts as good only after five
  minutes of running or a clean stop (a restart or an upgrade).
- The last three builds stay in the volume.
- The volume also holds the builder's Go build cache (`.cache/`, about 1–1.5 GB), so allow
  about 2 GB plus 100 MB per kept build. With the cache, building the same apps again takes
  seconds; the first build after an upgrade compiles the parts of the server the apps change.
  Go removes cache entries no build has used for five days. Deleting the folder is safe: the
  next build is slower.
- Each build's log (App Builds → Show Log) ends with the time of each step: copy, fetch, merge,
  generate, compile, bundle.

**Kubernetes:** the same images.
- A builder Deployment (`ghcr.io/hansjlachmann/goeasyerp/builder:<version>`, the backend's
  `DB_*` environment, `APP_BUILDS_DIR=/builds`).
- A PersistentVolumeClaim mounted at `/builds`: read-write by the builder, read-only by the
  backend, which gets `APP_BUILDS_DIR=/builds` too.
- With more than one backend replica the claim must be ReadWriteMany.
- Keep the builder's image tag equal to the backend's.
- The builder runs as user 65532. Started as root (no `runAsUser`), it gives the claim to 65532
  itself and then drops root — a pod that drops capabilities must keep `CHOWN`, `SETUID` and
  `SETGID`. With `runAsUser: 65532` it starts as 65532 directly; the claim must then be writable
  by that user (`fsGroup: 65532`, or a claim given to 65532 once).
- Give the builder a memory limit of at least 2.5 GiB and no CPU limit (see "Which route?"
  above). A build killed for memory shows in the node's kernel log (`dmesg`) as an
  out-of-memory kill of `compile`.

### CI pipeline (installation repository)

The installation runs its own backend image, built by its installation repository (template
and steps: `deploy/installation-template/README.md`):
- In `prod.env`, `BACKEND_IMAGE` names that image. The frontend image stays the base release's
  (`APP_VERSION`).
- The image is private, so log in to the registry once with `docker login ghcr.io`.
- Installing, updating and removing apps: Installed Apps → Install App / Uninstall App, then
  Build → Build List, then commit `apps.yaml` to the installation repository. After that run
  `scripts/backup.sh` and `scripts/prod.sh pull && scripts/prod.sh up -d` as for an upgrade.
- Without `BACKEND_IMAGE` the base release's backend image runs.

## After a host reboot

All services have `restart: unless-stopped`, so they start again with Docker. Check with
`scripts/prod.sh ps`. A service you stopped on purpose (`scripts/prod.sh stop <service>`) stays
stopped.

## The server itself (host checklist)

GoEasyERP is only as safe as the server it runs on. Go through this list once when the server is
set up, after every change to it (a new user, a new service, an OS upgrade), and once a quarter.
Each point has a check you can run on the server, what it should show, and how to fix it. The
commands are for Ubuntu/Debian; run them as the user who runs GoEasyERP (with `sudo` where shown).

**1. Security updates are installed by themselves.**

```bash
systemctl is-enabled unattended-upgrades
cat /etc/apt/apt.conf.d/20auto-upgrades
```

Expected: `enabled`, and both `APT::Periodic::Update-Package-Lists` and
`APT::Periodic::Unattended-Upgrade` set to `"1"`. Fix: `sudo apt install unattended-upgrades`,
then `sudo dpkg-reconfigure -plow unattended-upgrades` (answer Yes). Some updates (the kernel) only
take effect after a reboot: when `/var/run/reboot-required` exists, reboot at a quiet time — every
container starts again by itself (After a host reboot, above).

**2. SSH takes keys only, and never root.**

```bash
sudo sshd -T | grep -E '^(permitrootlogin|passwordauthentication|kbdinteractiveauthentication|pubkeyauthentication) '
```

Expected: `permitrootlogin no`, `passwordauthentication no`, `kbdinteractiveauthentication no`,
`pubkeyauthentication yes`. Fix: make sure your own key works first (log in with it), then put
these four lines into `/etc/ssh/sshd_config.d/10-hardening.conf`, check the file with `sudo sshd -t`
and run `sudo systemctl reload ssh`. Keep the SSH session you are in open and log in again from a
second window before you close it — if the new settings lock you out, the open session can still
undo them.

```
PermitRootLogin no
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
```

**3. A firewall lets in only SSH and the web.**

```bash
sudo ufw status verbose
sudo ss -tlnp
```

Expected: `Status: active`, `Default: deny (incoming)`, and allowed only `22/tcp` (or your SSH
port), `80/tcp` and `443/tcp`. Fix: `sudo ufw default deny incoming`, `sudo ufw allow OpenSSH`,
`sudo ufw allow 80/tcp`, `sudo ufw allow 443/tcp`, then `sudo ufw enable` — allow SSH before
enabling, or the session is cut.

**Docker passes by the firewall.** A port a container publishes is opened by Docker's own rules,
ahead of `ufw`: a published port is reachable even when `ufw` says it is closed. That is why only
nginx is published on all interfaces and the database, backend and frontend listen on `127.0.0.1`
(Ports, above). The real check is `ss`: in its `Local Address` column only the SSH port, `80` and
`443` may show `0.0.0.0`, `*` or `[::]`; everything else must be `127.0.0.1` or `[::1]`. A
`0.0.0.0:3000`, `:8080` or `:5432` means `PUBLISH_HOST` (or the compose file) was changed: put it
back unless a proxy on another machine needs it.

**4. fail2ban slows down SSH password guessing.**

```bash
sudo fail2ban-client status sshd
```

Expected: the jail `sshd` exists (it shows the failed and banned counts). Fix:
`sudo apt install fail2ban` — on Ubuntu/Debian the `sshd` jail is on by default; check again. With
keys only (point 2) guessing cannot succeed, but fail2ban keeps the noise and the load down.

**5. The Docker daemon is not reachable from the network.**

```bash
sudo ss -tlnp | grep -E ':(2375|2376)\b'
getent group docker
```

Expected: no output from the first command (Docker listens on its local socket only); the
`docker` group holds only the people who run the server. Anyone in the `docker` group can become
root on the server — treat membership like `sudo`. Fix: remove a `-H tcp://…` from the Docker
service or a `"hosts"` entry from `/etc/docker/daemon.json` and restart Docker;
`sudo gpasswd -d <user> docker` for someone who should not be in the group.

**6. You know everyone who can log in.**

```bash
awk -F: '$7 !~ /(nologin|false)$/ {print $1, $7}' /etc/passwd
getent group sudo
sudo sh -c 'for f in /root/.ssh/authorized_keys /home/*/.ssh/authorized_keys; do [ -f "$f" ] && echo "== $f" && cut -c1-60 "$f"; done'
last -n 20
```

Expected: only accounts you know have a login shell, only the administrators are in `sudo`, every
key in an `authorized_keys` file belongs to someone who still needs it (the comment at the end of
a key usually names its owner), and the recent logins are yours. Fix: `sudo usermod -L <user>` and
`sudo usermod -s /usr/sbin/nologin <user>` for an account that is no longer needed, delete the
lines of keys nobody needs, `sudo gpasswd -d <user> sudo`.

**7. The secret files are readable only by the server's user.**

```bash
ls -l prod.env
ls -ld certs certs/* ~/backups
```

Expected: `prod.env`, the certificate's key and the backups owned by the server's user and not
readable by others (`-rw-------` for files, `drwx------` for the folders). Fix: `chmod 600 prod.env`,
`chmod 600 certs/*`, `chmod 700 certs ~/backups`. `prod.env` holds the JWT secret, the database
passwords and the key that encrypts stored secrets.

**8. The clock is right and the disk is not full.**

```bash
timedatectl
df -h
```

Expected: `System clock synchronized: yes` — sessions, certificates and the logs depend on the
time; and room left on the disk that holds Docker's data (`/var/lib/docker`) and the backups — a
full disk stops the database. Fix: `sudo timedatectl set-ntp true`; for the disk, old backups
(`scripts/backup.sh` prunes its own) and unused images (`docker image prune`).

Write down the date you went through the list. Anything that does not match and that you keep on
purpose (a second SSH port, a proxy on another machine) should be written down with its reason, so
the next check does not have to find out again.

## Ports

| Service | Published | Notes |
|---|---|---|
| nginx | `80`, `443` on all interfaces | The way in for users (HTTPS; 80 redirects to 443) |
| backend | `PUBLISH_HOST:8080` | Default `127.0.0.1`: only this host |
| frontend | `PUBLISH_HOST:3000` | Default `127.0.0.1`: only this host |
| db | `127.0.0.1:5432` | Admin tools through an SSH tunnel: `ssh -L 5432:127.0.0.1:5432 <server>` |

Users should only use nginx. Keep `PUBLISH_HOST=127.0.0.1` when nothing outside the host connects
to 3000/8080 — or when only a tunnel/proxy **on the same host** does (e.g. `cloudflared` or a host
nginx pointing at `localhost:3000`). Set `PUBLISH_HOST=0.0.0.0` only if a proxy **on another
machine** connects to them. To see what connects, check the tunnel/proxy configuration and
`sudo ss -tnp | grep -E ':(3000|8080)'` while the system is in use.

**Sessions and passwords:** a session ends after 2 hours without requests, and always 24 hours
after the login. Set the idle limit with `SESSION_IDLE_TIMEOUT` in prod.env, e.g. `30m` or `8h`;
`0` leaves only the 24 hours. While the user works, the browser's token is renewed every few
minutes. A password has at least 10 characters, is not one of the commonly used passwords and does
not contain the user ID. Users change their own password from the user menu (Change Password).
That needs the current password and logs the user out everywhere else. On the User card, users
cannot change their own password, Kind, API Only or Active, unless they are SUPER wherever they
have roles. An administrator setting a
user's password on the User card also logs that user out everywhere. Existing passwords keep
working; the rules apply when a password is set.

**Client addresses and logins:** every user may send 300 requests a minute from each client
address, and so may every client address for requests without a session — so an office behind one address does not share
one budget. A client address may make 10 failed logins a minute (successful logins do not count).
An IPv6 address counts by its /64 network, the block one connection is given, so a client cannot
take a new address for every request. The backend also limits login attempts per user
ID: 10 failed logins of a user ID from one address within 15 minutes lock that address for that
user ID for 15 minutes; after 10 failed logins of a user ID from anywhere, each further attempt
waits a little longer (1, 2, 4 … up to 60 seconds) — except from an address the user has logged in
within the last 90 days, so others' guessing never locks a user out of their usual place (after a
restart the backend reads these addresses from the security events). Changing the password while
logged in has limits of its own, which failed logins do not touch. The backend takes the client's
address from `X-Forwarded-For` only on connections from a trusted proxy — `TRUSTED_PROXIES` in
prod.env (addresses or CIDR ranges; empty: loopback and the private ranges, where the compose
file's nginx runs). nginx overwrites the header with the address it sees in every location that
reaches the backend (`/api` and exactly `/health`), so a client cannot send its own; nginx passes a
client's header on unchanged in a location that does not set it, so an nginx.conf of your own needs
`proxy_set_header X-Forwarded-For $remote_addr;` in each such location (an nginx.conf from before
0.1.249 did not set it for `/health` and `/ws`: take the new one). A proxy on another machine with a
public address must be listed in `TRUSTED_PROXIES`, and must overwrite the header too.

The frontend's own `/api` pass-through (used when a proxy sends everything to the frontend, e.g. a
Kubernetes ingress) drops the client's `X-Forwarded-For` and sends the address it sees itself. When
a proxy stands in front of the frontend, tell the frontend to read the address from that proxy's
header: `ADDRESS_HEADER=X-Forwarded-For` with `XFF_DEPTH=1` (the number of proxies in front of it),
else every user shares the proxy's address.

**Security events:** the backend records logins and failed logins, lockouts, logins refused while
an address is locked, log outs, refused companies, every request refused for want of permission
(403), changes refused because another web site sent them, password changes, the first user and
wrong setup tokens, app installs and removals, enabling and disabling apps, build requests,
new, renamed or deleted companies, and every list exported to Excel or CSV (Data Exported: the
table, page, format, number of rows, and the first keys of a selection or the list's filters) —
with the time, the user, the client's address and the company. A refused write to a protected
table (SUPER-only setup, users, roles) is answered 403 and recorded like a missing permission.
Administration → Security Events lists them (SUPER users, or a role with read permission on the
table Security Event). A flood of one kind is cut short: at most five events of a kind per user and
address a minute (an IPv6 address counts by its /64 network), at most 100 of a kind a minute in
all, then one event saying how many more there were — its No. of Events column holds that number.
Each event is also written to the backend's log (`security: …`). `/health` and paths outside
`/api` are answered before the rate limit and the login, so monitors and scanners neither use up
an address's requests nor fill the log.

To be told about them, schedule routine 909 Security Event Alerts in the Job Queue (e.g. every
hour) with a notification e-mail on errors. Each run looks at the events since the last run and
fails — so the job's e-mail goes out — when it finds a lockout, a wrong setup token, a change sent
from another site, a user with 20 or more refused requests, or 50 or more failed logins in all
(an event that stands for several — No. of Events — counts as that many). It
also deletes events older than a year. The Parameter changes the limits: `REFUSALS=20`,
`FAILED_LOGINS=50`, `KEEP_DAYS=365` (0: keep every event). Check Events on the page shows the same
findings without marking anything. The events hold personal data (user IDs, addresses): keep
`KEEP_DAYS` as short as your rules allow.

**Change log:** every change of a record in the tables that matter for security and money is
recorded field by field — who, when, in which company, the record's key, the value before and
after: users and their roles, roles and permissions, companies, installed apps, App Build Setup,
SMTP Setup, bank accounts and the customers' and vendors' bank accounts, the general and tax
posting setups, the posting groups, and the change log's own setup. Administration → Change Log
Entries lists them. A secret (a password, the SMTP password) and a picture are recorded only as
"(changed)", never their value. The entries are written in the change's own transaction (a change
that is undone leaves none), and nobody can delete them through the app. Administration → Change Log
Setup switches it off (Change Log Activated) or, under Tables, sets up other tables: per table,
insertions, modifications and deletions with all fields or some fields (Fields). A table with a
line there follows the line instead of the built-in list. Only users who are SUPER in all
companies may change the setup.
Changes made by code that writes many records at once (bulk inserts of demo data and imports) are
not recorded.

**Browser security headers:** the frontend sends a Content Security Policy (scripts only from the
app), `X-Frame-Options: SAMEORIGIN` (other sites cannot frame it), `nosniff`, `Referrer-Policy` and
`Permissions-Policy`; the backend sends `no-store` (answers hold company data and are not kept in
the browser's cache), `nosniff` and `DENY` for framing, and refuses changes sent from another web
site (cross-site request forgery: a request whose `Sec-Fetch-Site` is `cross-site`/`same-site`, or
whose `Origin` names another host). nginx adds HSTS (`Strict-Transport-Security`, a year): once a
browser has seen it, it opens the site with https only — make sure the certificate is renewed in
time. `CORS_ORIGINS` (commas) lists other origins whose pages may call the API with the user's
session; empty (the default) allows none, which is right when the app is served from the same
address as the API.

## Containers and limits

The compose files run every container with only the rights it needs:

- **Users:** the backend runs as user 65532 and the frontend as `node`, not as root. postgres and
  nginx start as root and change to their own users (`postgres`, `nginx`). The app builder starts
  as root only to give its builds volume to user 65532 when something in it belongs to another
  user (a volume an older builder filled), then runs as 65532.
- **Capabilities:** every container drops all Linux capabilities. postgres gets back the five it
  needs to change to its user (`CHOWN`, `DAC_OVERRIDE`, `FOWNER`, `SETUID`, `SETGID`). nginx gets
  back `CHOWN`, `SETUID`, `SETGID` and `NET_BIND_SERVICE` (ports 80/443), the app builder
  `CHOWN`, `SETUID` and `SETGID`.
- **No new privileges:** no container can gain rights through a setuid program
  (`no-new-privileges`).
- **Read-only file systems:** the backend, the frontend and (on the server) nginx have read-only
  file systems, with `/tmp` and nginx's cache and pid directories in memory. The database keeps a
  writable one, because the trial install script copies its backups out of `/tmp`.
  nginx's master has no capability to read files of other users: the files in `certs/` must
  belong to root (see "Certificate files" under Upgrading).

**Logs:** Docker keeps at most 5 files of 10 MB per container (`json-file`, rotated). Older lines
are gone, so copy what you need with `docker compose logs <service> > file` in time.

**Requests:** nginx and the backend refuse a request body over 8 MB (answer 413), and the backend
a compressed one (415). The backend
gives a client 2 minutes to send a request, and closes an idle connection after 2 minutes. Answers
have no time limit, so long jobs and their progress streams are not cut off. nginx waits up to an
hour for `/api` answers.

## Database roles

The database image makes `openerp` (`POSTGRES_USER`) the database server's superuser: it could
drop every database, read the server's files and run programs there. The backend does not work
as it. On the first start that finds `openerp` a superuser (a new installation, or the first
start of a release with this change) the backend:

- makes the role `goeasyerp` with the password it was given (`POSTGRES_PASSWORD`) — the owner of
  the database and its tables, without superuser rights, and unable to create databases or roles;
- makes the role `goeasyerp_builder` for the app builder when `BUILDER_DB_PASSWORD` is set — it
  may read and change the build tables only (App Build; reads App Package, Installed App and App
  Build Setup);
- hands `goeasyerp` everything `openerp` owns in the database, and takes `openerp`'s password away.

The log says so (`database: … handed over to goeasyerp`). From then on the backend's settings
(`DB_USER: openerp` and the password) open only `goeasyerp`: the backend tries it first. The
superuser `openerp` is reached only inside the database container, which trusts local
connections — `scripts/prod.sh exec db psql -U openerp`, as the backups do.

Set `BUILDER_DB_PASSWORD` in `prod.env` before the first start of that release: afterwards the
backend no longer has the right to make the builder's role (it logs how to make it by hand, as
`openerp` inside the container). Without it the builder works as `goeasyerp`.

`DB_KEEP_SUPERUSER=true` in the backend's environment leaves `DB_USER` as it is (development
databases whose superuser password tests need).

**Connections.** The backend opens at most 40 database connections at once (`DB_MAX_CONNS` in
`prod.env`; PostgreSQL allows 100 by default). A burst of requests or long reports then waits
for a free connection instead of using up PostgreSQL's connections, which would refuse
everybody — the scheduler, the app builder, backups and psql included. Raise it together with
PostgreSQL's `max_connections` only for many users at once. The same goes for routines and
reports: a user runs at most 4 at once (a fifth is refused with a message), the server at most 16
(more wait for a free one).

**Lock timeout.** A statement that waits for records another transaction holds (a posting, a
long report) gives up after 60 seconds (`DB_LOCK_TIMEOUT` in `prod.env`, in seconds; 0: no
limit). The user sees "Another user's work holds the same records" and nothing of the request
is saved, so one long transaction cannot make every request wait until all connections are
taken. An upgrade's migrations wait as long too: upgrade when no long report or posting runs.

## Backups

`scripts/backup.sh` dumps the database through the `db` container (`pg_dump -Fc`) into
`~/backups/openerp-auto-YYYYMMDD-HHMM.dump` and deletes automatic backups older than 14 days
(`BACKUP_DIR`, `KEEP_DAYS` override this). Manual dumps with other names are never deleted.

Daily at 02:15 (`crontab -e`):

```
15 2 * * * $HOME/openerp/scripts/backup.sh >> $HOME/backups/backup.log 2>&1
```

Backups on the same disk do not survive a disk failure — nor a break-in, which can delete them:
copy them to another machine that fetches them on its own schedule (e.g. `rsync` or `scp` from
that machine), so the server cannot delete or overwrite the copies.

## Restore

Restoring replaces the data of the running database. Take a fresh backup first if the current
state might still be needed.

```bash
cd ~/openerp
scripts/prod.sh stop backend                   # no writes during the restore
scripts/prod.sh exec -T db pg_restore -U goeasyerp -d openerp --clean --if-exists --no-owner < ~/backups/<file>.dump
scripts/prod.sh start backend
```

Restore as `goeasyerp` (`-U goeasyerp`), so the restored tables belong to the backend's role; a
dump made before the database roles existed restores the same way.

To look at a backup without touching production, restore it into a scratch database:

```bash
scripts/prod.sh exec -T db createdb -U openerp -O goeasyerp restore_test
scripts/prod.sh exec -T db pg_restore -U goeasyerp -d restore_test --no-owner < ~/backups/<file>.dump
scripts/prod.sh exec -T db psql -U openerp -d restore_test     # look around, then:
scripts/prod.sh exec -T db dropdb -U openerp restore_test
```

## A production copy for development

A problem in production is best investigated on a copy of its database in a development
container — with Code Coverage or the debugger — so production keeps its speed and nobody is
paused (a breakpoint or a recording holds the whole server). The copy holds real data: names,
addresses, e-mails. Keep it on a machine only the developer uses and delete it when done.

1. On the production server, take a backup (`scripts/backup.sh`) and copy the dump to the
   developer's machine (scp, an encrypted disk — never a shared folder or a ticket).
2. On the developer's machine, set up the development container for **production's version**
   (the VS Code extension's Download Base, or the compose files of that release). Start it once.
3. Load the copy, in the folder with the development container's compose files:

   ```bash
   scripts/load-prod-copy.sh ~/prod-2026-12-14.dump
   ```

   It stops the backend and the app builder, replaces the development database with the dump,
   runs the safety step and starts the containers again. On Windows the VS Code extension's
   GoEasyERP: Load Production Copy will do the same (in a coming release of the extension).
4. Log in with a production user who has SUPER, with that user's production password.
   Debug in VS Code as on any development container (EXTENSIONS.md §12, "Debugging"): the
   debugger exists only there — production's images have none.

The safety step (`api-server prepare-dev-copy`, run by the script) makes sure the copy cannot act
like production, in one transaction:

- every Job Queue entry of every company is put On Hold — nothing runs by itself;
- every user without a SUPER role is deactivated, and so are the API-only and AI agent users;
- the API tokens are revoked, the AI agents switched off (they would read the real mailbox);
- e-mail (SMTP Setup) is switched off;
- App Build Setup is set to the local builder: the container builds the installed extension
  apps again at their pinned versions, so the code is production's (maintenance until done);
- the database is marked a development copy (table 2000000169), with who loaded it and when.

It refuses a copy of another base version than the container runs (`--allow-version-mismatch`
goes on anyway: the code and its line numbers then differ from production's), and it runs only
in a container started for development (`GOEASYERP_DEV_ENDPOINT=true`). The development endpoint
and Code Coverage accept the copy while its rules hold: a user switched on again, an AI agent or
an API token makes them refuse it again.

**Never copy `prod.env`** to the development machine. The copy's stored secrets (the SMTP
password, AI provider keys, mailbox passwords) are encrypted with production's key and stay
unreadable there — on purpose. Every page shows a strip saying the database is a development
copy; after 30 days it asks for the copy to be deleted, and the server warns at every start.
Delete it with `docker compose -f docker-compose.local.yml -f docker-compose.dev.yml down -v` (the
database volume goes with it), and the dump file too.

## Changing the database password

`POSTGRES_PASSWORD` is required (the compose file refuses to start without it) and is only
applied when the database volume is created. Installations made before it was required run
with `openerp`, which everyone can read in this repository. Since 0.1.191 the backend refuses to
start with it (or with `postgres`, `password`, `changeme`, or none): "Refusing to start: the
database password (DB_PASSWORD) is "openerp" …". Change it before upgrading — the database first,
then `prod.env`, then restart:

```bash
cd ~/openerp
NEWPW=$(openssl rand -hex 24)
scripts/prod.sh exec -T db psql -U openerp -d openerp -v ON_ERROR_STOP=1 -c "ALTER ROLE goeasyerp PASSWORD '$NEWPW';"
sed -i "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$NEWPW/" prod.env
unset NEWPW
scripts/prod.sh up -d                          # backend and builder reconnect with the new password
scripts/prod.sh logs backend --since 5m | grep -iE "password|error"
```

`psql -U openerp` works inside the database container only (it trusts local connections); the
server's role is `goeasyerp` (Database roles). Without `ON_ERROR_STOP` a failed `ALTER ROLE`
would go unnoticed and the new `prod.env` would lock the backend out.

The app builder's password the same way: `ALTER ROLE goeasyerp_builder PASSWORD '…'`, then
`BUILDER_DB_PASSWORD` in `prod.env`.

If the backend logs a password error afterwards, the two do not match: put the password the
database has into `prod.env` and run `up -d` again.

The one-computer trial does this by itself: its install script (`scripts/goeasyerp.sh` /
`.ps1`) gives an installation that has no `POSTGRES_PASSWORD` in its `.env` a random one — set in
the database first (after its backup), then written to `.env`.

## JWT secret

`JWT_SECRET` signs the session cookies — whoever knows it can make a session for any user. The
backend refuses to start with a database server (`DB_HOST`) and no `JWT_SECRET`, with one
shorter than 16 characters, or with an example text from the repository (it warns below 32);
only a development start without a database server uses a random key (sessions then end at
every restart). Set it once (`openssl rand -hex 32`); changing it logs everyone out once. Set
`OPENERP_ENCRYPTION_KEY` too (next section), so `JWT_SECRET` can be changed without touching
the stored secrets — Rotating the secrets below has the steps.

## Integration users and API tokens

Outside programs (an n8n workflow, later an MCP server) call the API without the login page.
They send an API token in the header `Authorization: Bearer gee_…`. A token belongs to one user
and one company. It can do exactly what that user's roles allow in that company, nothing more.

Set one up through the existing pages (Administration):

1. **Role** (User Roles): create the role `INTEGRATION` (role codes are at most 20 characters
   and stored in capitals), description "Outside tools: n8n and Claude (MCP)".
2. **Permissions**: give the role only what the integration needs. For a workflow that enters
   purchase invoices: read on `Vendor` and `G_L_Account`, read and insert on `Purchase_Header`
   and `Purchase_Line`.
3. **User** (Users → User Card): create the user `N8N` and set **Kind** to **API Only**. An API-only user
   cannot log in on the login page (it gets the wrong-password answer, and a Login Failed
   security event says "API-only user"); a browser session it had before it became API Only ends.
4. **Membership** (User Members): user `N8N`, role `INTEGRATION`, company `<company>`.
5. **Token** (API Tokens → Create API Token, SUPER users of the token's company — or of all
   companies — only): pick the user and the company,
   give a description and the expiry (a year by default). The token is shown **once**; copy it
   into the program's credential store (in n8n: HTTP Header Auth, name `Authorization`, value
   `Bearer gee_…`). Only the SHA-256 of its secret is stored, so it cannot be shown again.
6. **Try it**:
   ```bash
   curl -H "Authorization: Bearer gee_…" https://erp.example.com/api/tables/Vendor/list
   ```

Rules:
- A token works only in its company. A request whose `X-Company` header names another company
  is refused (409). A token cannot switch company, log out, change a password or change the
  language (403).
- No token for a user with the role SUPER in any company, and a token whose user has become SUPER
  in any company is refused: tokens are for integrations, not for administration. A token (and an
  AI agent) never uses its user's roles in another company, also not inside a routine that reads
  another company.
- A refused token (unknown, wrong secret, revoked, expired, user not active, user removed from
  the company) answers 401 and is a **Token Refused** security event with the reason. Ten failed
  tokens from one address within 15 minutes lock that address for API tokens for 15 minutes
  (429); a correct token still works from a locked address. Creating and revoking tokens are **Token Created** / **Token Revoked** events. The
  token itself is never logged.
- Tokens are never changed. To replace one, create a new token, put it into the program, then
  **Revoke API Token** on the old one. A token stops working the day after its expiry date.
- **Last Used At** shows when the token was last used (written at most once a minute).
- The answers have the table API's format (`{"success": …, "data": …}`). A trigger that asks a question answers
  409 with the question in `X-App-Question`; send the request again with the answers in
  `X-App-Answers` (`1` yes, `0` no, comma-separated). Notes come in the `X-App-Notes` header.
- A token request does not use cookies and is counted by the rate limit per address
  (300 requests a minute).

The API itself — addresses, values, filters, answers, and the OpenAPI description a tool can load
(`GET /api/openapi.json`) — is described in [api.md](api.md).

**API Endpoints** (Administration, or the action on API Tokens) lists the addresses a token can
call: the table API of every table (list, card, insert, modify, delete — a posted table without
insert and delete, a setup table without key) and the document attachments, with the method,
the permission needed and what each does. **Base URL** starts as the address your browser uses;
type the address the program reaches the server by instead (an internal one, for a program in
the same network), and every URL starts with it — copy a URL with Ctrl+C. **Table ID** (a
number or a name, Alt+↓ picks one) shows one table's addresses, with the table also in the
attachment addresses (`/api/attachments?table=Vendor&key=<key>`).

Reading data (`GET /api/tables/<table>/list` and `GET /api/tables/<table>/card/<key>`):
- `compact=true` leaves out the `captions` block (captions, field types, options, lookups — what
  the pages need) and, with `fields`, cuts each record down to those fields plus its primary key.
  A field the table does not have is refused (400, naming it). Without `compact` the answer is
  the pages' one: every field, whatever `fields` says.
- `fields` = a JSON list of field names, e.g. `["no","name","balance_lcy"]`: only the calculated
  totals named are worked out (faster).
- `filters` = a JSON list of `{"field", "expression"}` in the filter syntax of the filter pane
  (`V1*`, `1000..1999`, `<>0`, `false`); `sort_by` / `sort_order` (`asc`, `desc`); `search`.
- `page_size` and `page` (at most 1000 a page; `data.total` is the number of all matching
  records); without them at most 10,000 records come back (`data.truncated` says when more
  matched).

```bash
curl -G -H "Authorization: Bearer gee_…" https://erp.example.com/api/tables/Vendor/list \
  --data-urlencode compact=true \
  --data-urlencode 'fields=["no","name","balance_lcy"]' \
  --data-urlencode 'filters=[{"field":"blocked","expression":"false"}]'
# {"success":true,"data":{"records":[{"no":"V00010","name":"…","balance_lcy":"149140.49"},…],"total":8,…}}
```

## AI agents

AI agents read a mailbox and make draft sales orders and purchase invoices (setup and use:
[ai-agents.md](ai-agents.md)). For the server this means:

- the backend connects out to `api.anthropic.com` (HTTPS, 443) and to the agents' mail servers
  (IMAP with TLS, e.g. `imap.gmail.com`, 993). Both addresses are checked like the SMTP server's:
  never loopback, link-local or metadata addresses (private ranges only with
  `SMTP_BLOCK_PRIVATE=true` refused). No proxy is used for them.
- The API key and the app passwords are stored encrypted with the stored secrets key (see
  [Encrypted secrets](#encrypted-secrets-smtp-password)).
- Two Job Queue entries per installation: routine 911 AI Agent Run per agent (every 5 minutes) and
  routine 912 AI Agent Run Cleanup (nightly, `KEEP_DAYS=90`).

## Where the server sends mail (SMTP Setup)

Only users who are SUPER in all companies may change SMTP Setup. Its SMTP server is never an address that reaches the
server itself (loopback, `0.0.0.0`) or the link-local network — the cloud metadata service
`169.254.169.254` included — nor a multicast address: such an address is refused when it is
entered, and a name that resolves to one is refused when the server connects (it connects to the
address it checked). Otherwise a user who may change the setup could use "Send Test E-mail" to
find out what listens on the server's network. Private addresses (`10.x`, `172.16–31.x`,
`192.168.x`, `fd…`) are allowed, for an office's own mail relay; set `SMTP_BLOCK_PRIVATE=true` in
prod.env when the mail server is outside your network, and they are refused too.

## Encrypted secrets (SMTP password)

The SMTP password in SMTP Setup is stored encrypted (AES-256-GCM), so a database dump or
backup does not reveal it. The key is `OPENERP_ENCRYPTION_KEY` in `prod.env`: set it once
(`openssl rand -hex 32`). When it is empty, a key derived from `JWT_SECRET` is used — which ties
the two together: `JWT_SECRET` could not be changed without the stored password becoming
unreadable. At startup the backend logs `✓ Stored secrets encrypted (key from …)` and encrypts
what is stored with another key or as typed (`✓ N stored secret(s) encrypted`). Without either
key (development) the password is stored as typed and the backend warns.

Adding `OPENERP_ENCRYPTION_KEY` to an installation that ran without it is safe: the key derived
from `JWT_SECRET` still reads the stored password, and the first start with the new key encrypts
it again with that key. The one-computer trial's install script adds one to `.env` by itself.

A value that no key reads (the key was changed without the steps below, or `JWT_SECRET` changed
while it was the key) can no longer be read: job e-mails stop (the log says "enter the SMTP
password again") and "Send Test E-mail" says so. Enter the password again in SMTP Setup.

## Rotating the secrets

Change a secret at once when it may have been seen by someone else (a leaked `prod.env`, a
backup or screenshot that holds it, someone who had it leaves), and otherwise on a schedule of
your own. After each step check the backend's log (`scripts/prod.sh logs backend --since 5m`).
The one-computer trial keeps the same settings in `.env` next to its `docker-compose.yml`; use
`docker compose up -d` there instead of `scripts/prod.sh up -d`.

- **`JWT_SECRET`** (signs the sessions; everyone is logged out): first make sure
  `OPENERP_ENCRYPTION_KEY` is set and the backend has started with it once — the log says
  `key from OPENERP_ENCRYPTION_KEY`. Then a new value in `prod.env`
  (`openssl rand -hex 32`) and `scripts/prod.sh up -d`.
- **`OPENERP_ENCRYPTION_KEY`** (encrypts the stored secrets): move the old value to
  `OPENERP_ENCRYPTION_KEY_OLD`, put a new one into `OPENERP_ENCRYPTION_KEY`,
  `scripts/prod.sh up -d`; the log says `✓ N stored secret(s) encrypted`. Then empty
  `OPENERP_ENCRYPTION_KEY_OLD` and `up -d` again. The key protects the secrets in dumps and
  backups only: when it leaked together with a backup, change the secrets themselves (the SMTP
  password at the mail provider, then in SMTP Setup).
- **`POSTGRES_PASSWORD`, `BUILDER_DB_PASSWORD`**: Changing the database password above.
- **The SMTP password**: change it at the mail provider, then enter it in SMTP Setup.
- **`SETUP_TOKEN`**: only used while no user exists. Once the first user is made it opens
  nothing — check under Users that no administrator you do not know was made with it (Security
  Events: First User).
- **GitHub tokens** (`GITHUB_TOKEN`, `THEME_GITHUB_TOKEN`, `APPS_TOKEN` in `prod.env`, and for whoever runs the
  repository the `RELEASE_TOKEN` secret of its Actions): revoke the token in GitHub
  (Settings → Developer settings → tokens), make a new one with the same rights, and replace it.
- **A user's password**: a SUPER user sets a new one on the User card — the user's sessions end
  (S22); the user changes it again with Change Password.

## When something goes wrong (incidents)

Keep what shows what happened: do not delete logs or the database first. The records are the
Security Events (Administration; logins, refusals, app and company changes — Security events
above), the Change Log Entries (who changed which record in the security and money tables), Bulk
Deletes, Refused Postings, and the logs (`scripts/prod.sh logs backend`, `… logs nginx`; Docker
keeps 50 MB per container). Write down the times as you go. Security Events, Change Log Entries
and Bulk Deletes show a user the rows of the company they work in; all companies' rows only to a
user who is SUPER, or may read the table, through a role for all companies.

**A secret leaked** (in a chat, a commit, a screenshot, a lost laptop): rotate it (above). A
secret in a public repository must be treated as known even after it is deleted there.

**A user account is misused** (logins from unknown addresses, changes the user did not make):
untick Active on the User card — every session of the user ends within 30 seconds, and the user
can no longer log in. Then look at what the account did: Security Events and Change Log Entries
filtered on the user, Bulk Deletes, the documents posted (G/L Registers, User ID). Give the user
a new password and their rights back only when the cause is known.

**Data was changed or deleted that should not have been**: the Change Log Entries show the
values before and after; Bulk Deletes lists the keys deleted. To read the data as it was, restore
the last backup before the change into a scratch database (Restore above) and compare — never
over the production database while it is in use.

**The server may be taken over** (unknown processes or users, files changed, the security alerts
show what nobody did):

1. Cut it off the network (or stop nginx: `scripts/prod.sh stop nginx`) — keep it running, so
   it can still be looked at.
2. Set up a new server from scratch — not from a copy of the old one.
3. Restore the database there from a backup made before the break-in, from a copy outside the
   old server (Backups above: copies on the same server are no longer to be trusted).
4. Make every secret new (Rotating the secrets: all of them, `JWT_SECRET` and the GitHub tokens
   included) and give every user a new password.
5. Check the users and roles: no SUPER user or role permission you do not know.
6. Only then point the address at the new server.

**A vulnerability in GoEasyERP itself**: report it as `SECURITY.md` says (privately, not in a
public issue).

## NAV report proxy

The NAV Report Runner codeunit (Job Queue) calls a NAV report proxy at `NAV_PROXY_URL` in
`prod.env` (e.g. `http://<proxy-host>:5009`). Empty means `http://localhost:5009` — inside the
backend container that is the container itself, so set the proxy's real address. Releases up to
0.1.84 had the address built in; when upgrading from one of them, add `NAV_PROXY_URL` to
`prod.env` before `scripts/prod.sh up -d`.

### Sending a file with a job (upload fields)

A Job Queue entry for routine 903 can ask the user for a file and hand it to the NAV side,
e.g. a price file to import. The Parameter's `fields` take a field of type `upload`:

```json
{"reportId": 50123, "format": "NONE",
 "fields": [{"name": "file", "label": "Price file", "type": "upload",
             "accept": ".csv,.txt", "max_size": 41943040, "required": true}]}
```

- `accept`: the file types the picker offers; `max_size`: the largest file in bytes (default
  20 MB, at most 100 MB). Run (F9) shows the picker; the browser uploads the file to the running
  job in pieces of 4 MB (below the 8 MB request limit, so nginx needs no change) and OK waits
  until it has arrived. The file is kept in the backend's `/tmp` while the job runs and deleted
  when it ends.
- Before `startjob`, 903 sends the file to the proxy: `POST <NAV_PROXY_URL>/api/nav/upload`,
  `multipart/form-data` with the text fields `JobId`, `CompanyName` (UTF-8), `FileName` (the
  name on the user's computer, without its path) and the file part `file`. The proxy saves it
  and answers `200 {"Path": "<where it saved the file>"}`; on a refusal a status of 400 or more
  with `{"error": "...", "details": "..."}` — the job stops before `startjob` and the user sees
  `details`.
- The `filter` of `InputJson` then has, for a field named `file`: `file_path` (the proxy's
  `Path`), `file_name` and `file_size` (bytes) — not the contents. The NAV report or routine opens
  `file_path` and imports it; the file's bytes are unchanged (a CSV from Excel is often
  Windows-1252).
- On the proxy: save under a name the proxy makes itself (e.g. `<JobId>` plus the file's
  extension) in an import folder NAV's service account can read — never use `FileName` as a
  path —, allow request bodies larger than the largest file (the multipart overhead is small),
  and remove imported files (NAV after the import, or the proxy after a day).
- A field of type `file` (the contents as base64 in `filter`, for small files) still works;
  the backend log shows its size instead of its contents.
