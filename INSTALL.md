# Installing Cornmeal

Cornmeal is one small program. You can run it in a container (Docker or Podman, on a NAS or any always-on computer) or install it straight onto a Windows, Mac or Linux computer. Both keep everything on your own machine.

**Which one should I pick?**

| You have | Use |
| --- | --- |
| A NAS (Synology, QNAP, TrueNAS, Unraid) or a home server | [Docker or Podman](#docker-or-podman) |
| A Windows, Mac or Linux computer that stays on, and no Docker | [Standalone install](#standalone-install-no-docker) |
| A Linux server without a desktop or systemd user session | [Run the program directly](#run-the-program-directly) |

Whichever you pick, finish with [First-time setup](#first-time-setup).

Contents:

- [Docker or Podman](#docker-or-podman)
  - [Docker Compose](#docker-compose)
  - [Podman](#podman)
  - [docker run (no Compose)](#docker-run-no-compose)
  - [Unraid](#unraid)
  - [Synology, QNAP and TrueNAS](#synology-qnap-and-truenas)
- [Standalone install (no Docker)](#standalone-install-no-docker)
  - [Windows](#windows) · [Mac](#mac) · [Linux](#linux)
  - [Run the program directly](#run-the-program-directly)
- [First-time setup](#first-time-setup)
- [Adding recipes](#adding-recipes)
- [Use it over HTTPS](#use-it-over-https)
- [Updating](#updating)
  - [Computers: update from Settings](#computers-update-from-settings)
  - [Docker, Podman and NAS](#docker-podman-and-nas)
  - [Updating from Foods Day](#updating-from-foods-day)
- [Backups and restoring](#backups-and-restoring)
- [Uninstalling](#uninstalling)
- [Settings reference](#settings-reference)
- [Troubleshooting](#troubleshooting)

## Docker or Podman

The image is `ghcr.io/pianocode470/cornmeal:latest`. It works on x86 (amd64) and ARM (arm64) machines, and `latest` is the newest finished release. `test` is the newest test build, and `edge` is rebuilt after every change to the code; use those only to try things out.

It is built for safety: the image holds nothing but the Cornmeal program (no shell, no operating system), runs as a regular user, and has a read-only file system. It needs two folders from your machine:

| Folder on your machine | Inside the container | What it holds |
| --- | --- | --- |
| `data` | `/data` | The database, copies of imported PDFs, recipe photos, nightly backups |
| `recipes` | `/recipes` | Drop recipe PDFs here |

It also borrows your machine's HTTPS certificates (`/etc/ssl/certs`, read-only), because the image ships none. They're used to check whether a new version is out.

### Docker Compose

1. Make a folder for Cornmeal with two folders inside it:
   ```sh
   mkdir -p cornmeal/data cornmeal/recipes
   cd cornmeal
   ```
2. Save the compose file below as `compose.yaml` in that folder. It's the same as [`compose.yaml`](compose.yaml) in the repository, and every line is explained in its comments.
3. Tell the container which user owns those folders, so it can write to them. Run `id` to see your numbers, then make a file named `.env` next to `compose.yaml`:
   ```sh
   PUID=1000        # the "uid" number from `id`
   PGID=1000        # the "gid" number from `id`
   TZ=America/Chicago
   ```
   On most Synology NASes this is something like `PUID=1026` and `PGID=100`. Any other setting from the [settings reference](#settings-reference) can go in `.env` too.
4. Start it:
   ```sh
   docker compose up -d
   ```
5. Open `http://<machine-address>:8080` and continue with [First-time setup](#first-time-setup).

If port 8080 is already taken, add `CORNMEAL_PORT=8484` (or any free port) to `.env` and use that port instead.

<details>
<summary><b>compose.yaml</b> (tap to show, then copy)</summary>

```yaml
# Cornmeal with Docker Compose or Podman Compose.
#
# Full guide: INSTALL.md. In short:
#   1. Put this file in a folder with two folders next to it:
#        mkdir -p data recipes
#   2. Make a file named .env next to this one (every setting below can go
#      there), at least:
#        PUID=1000            # your user number: run `id` and copy uid
#        PGID=1000            # your group number: gid from `id`
#        TZ=America/Chicago   # your time zone
#   3. Start it:
#        docker compose up -d        (or: podman compose up -d)
#   4. Open http://<this-machine>:8080 right away and choose your password.
#      Whoever opens it first gets to, so don't put it on the internet yet.
#
# Update later with: docker compose pull && docker compose up -d
# Forgot the password? docker compose exec cornmeal /cornmeal reset-password
#
# Rootless Podman: also uncomment "userns_mode: keep-id" below.
# Fedora, RHEL and other SELinux systems: use the ":Z" volume lines below.

services:
  cornmeal:
    image: ghcr.io/pianocode470/cornmeal:latest
    restart: unless-stopped

    # Rootless Podman only: makes your user the same number inside the
    # container, so the folders stay yours and PUID/PGID line up.
    # userns_mode: keep-id

    # Run as the user that owns the data and recipes folders, so the app
    # can write to them. Without PUID/PGID it runs as 65532, and
    # the folders must belong to that user. Unraid uses 99:100.
    user: "${PUID:-65532}:${PGID:-65532}"

    environment:
      # Your time zone (for example America/Chicago or Europe/London), so
      # the nightly backup runs at your local time.
      TZ: "${TZ:-UTC}"
      # Hour of the nightly backup, 0-23. Backups go in data/backups and
      # the newest 14 are kept.
      CORNMEAL_BACKUP_HOUR: "${CORNMEAL_BACKUP_HOUR:-3}"
      # Set to true when you open the app through HTTPS (a reverse proxy
      # or Tailscale), so sign-in cookies are only sent over HTTPS. Keep
      # false for plain http:// on your home network.
      CORNMEAL_HTTPS: "${CORNMEAL_HTTPS:-false}"

      # How often, in seconds, the recipes folder is checked for new PDFs
      # (5-3600).
      CORNMEAL_SCAN_SECONDS: "${CORNMEAL_SCAN_SECONDS:-30}"

      # The app asks GitHub about once an hour whether a new version is out
      # and says so at the top of the app. Nothing about you is sent. false turns
      # that off; the button in Settings still works.
      CORNMEAL_UPDATE_CHECK: "${CORNMEAL_UPDATE_CHECK:-true}"

    ports:
      # Left: the port you open in the browser. Set CORNMEAL_PORT=8484 (or
      # any free port) in .env if 8080 is taken. Right: leave at 8080.
      - "${CORNMEAL_PORT:-8080}:8080"

    volumes:
      # Database, copies of imported PDFs, photos and nightly backups. Back this
      # folder up.
      - ./data:/data
      # Drop recipe PDFs here. Other files are ignored.
      - ./recipes:/recipes
      # The image ships no certificate bundle. It borrows this machine's,
      # read-only, for secure connections. Nothing uses it yet; checking for
      # updates will.
      - /etc/ssl/certs:/etc/ssl/certs:ro

      # Fedora, RHEL and other SELinux systems: use these three lines
      # instead of the three above. (/etc/ssl/certs there holds only links,
      # so the bundle file is mounted directly. Never add :Z to it.)
      # - ./data:/data:Z
      # - ./recipes:/recipes:Z
      # - /etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem:/etc/ssl/certs/ca-certificates.crt:ro

    # Safety settings: the image holds nothing but the Cornmeal program,
    # never needs to write outside the folders above, and needs no special
    # Linux permissions. Leave these as they are.
    read_only: true
    cap_drop:
      - ALL
    security_opt:
      - no-new-privileges:true
```

</details>

### Podman

The same `compose.yaml` works with `podman compose up -d` (Podman 4.7 or newer, or `podman-compose`). Two things are different from Docker.

**Rootless Podman and folder owners.** When Podman runs as your own user (the default), user numbers inside the container are shifted, so `PUID`/`PGID` alone won't line up with your folders. In `compose.yaml`, uncomment this line, and set `PUID`/`PGID` in `.env` to your own `id` numbers as above:

```yaml
    userns_mode: keep-id
```

`keep-id` makes your user the same number inside the container, so the `data` and `recipes` folders stay yours and you can drop PDFs into `recipes` as normal. (Rootful Podman, run with `sudo`, behaves like Docker and needs neither change.)

**Fedora, RHEL, CentOS and other SELinux systems.** In `compose.yaml`, swap the three volume lines for the three commented ones under them. They add `:Z` to the Cornmeal folders so SELinux lets the container use them, and mount the system's certificate bundle file directly, since `/etc/ssl/certs` there is only a set of links. Don't add `:Z` to the certificate line: that would relabel a system file.

**Starting at boot.** Rootless containers don't come back after a reboot by themselves. Either enable Podman's restart service:

```sh
systemctl --user enable --now podman-restart.service
loginctl enable-linger "$USER"     # keep it running when you're logged out
```

or use a Quadlet file, which runs the container as a normal systemd service. Save this as `~/.config/containers/systemd/cornmeal.container`, changing the folder paths to yours:

```ini
[Unit]
Description=Cornmeal

[Container]
Image=ghcr.io/pianocode470/cornmeal:latest
ContainerName=cornmeal
PublishPort=8080:8080
UserNS=keep-id
# Your own `id -u`:`id -g`
User=1000:1000
ReadOnly=true
DropCapability=all
NoNewPrivileges=true
Environment=TZ=America/Chicago
Volume=%h/cornmeal/data:/data:Z
Volume=%h/cornmeal/recipes:/recipes:Z
# On Fedora/RHEL use the bundle file instead:
# Volume=/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem:/etc/ssl/certs/ca-certificates.crt:ro
Volume=/etc/ssl/certs:/etc/ssl/certs:ro
AutoUpdate=registry

[Service]
Restart=always

[Install]
WantedBy=default.target
```

Then:

```sh
systemctl --user daemon-reload
systemctl --user start cornmeal
loginctl enable-linger "$USER"
```

(`:Z` is harmless on systems without SELinux.)

### docker run (no Compose)

The same thing as one command. Run it from the folder that holds `data` and `recipes`. With Podman, change `docker` to `podman` and add `--userns keep-id`.

```sh
docker run -d --name cornmeal --restart unless-stopped \
  -p 8080:8080 \
  --user "$(id -u):$(id -g)" \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  -e TZ=America/Chicago \
  -v "$PWD/data:/data" \
  -v "$PWD/recipes:/recipes" \
  -v /etc/ssl/certs:/etc/ssl/certs:ro \
  ghcr.io/pianocode470/cornmeal:latest
```

### Unraid

Cornmeal is in Unraid's app store, the **Apps** tab (Community Applications).

1. Open **Apps**, search for **Cornmeal** and click **Install**. (The first time you open **Apps**, Unraid asks you to install Community Applications.)
2. Check the port (8484 by default, since Unraid's own web page often uses 8080), the recipes folder and your time zone, and click **Apply**. The fields are explained in the [table below](#unraid-fields). Unraid makes the folders for you.
3. Open `http://<unraid-address>:8484` right away and continue with [First-time setup](#first-time-setup).

To drop PDFs into the recipes folder from your PC or phone, open **Shares** > **recipes** and set **Export** to **Yes** under **SMB Security Settings**.

If you can't use the **Apps** tab, or Cornmeal doesn't show up there, [add it by hand](#unraid-by-hand).

#### Unraid by hand

1. **Create the folders** and give them to Unraid's `nobody:users` (99:100), which the container runs as. In the Unraid terminal (the `>_` icon at the top right of the web page):
   ```sh
   mkdir -p /mnt/user/appdata/cornmeal/data
   chown -R 99:100 /mnt/user/appdata/cornmeal
   ```
   For recipes, create a share called `recipes` under **Shares**.
2. **Add the template.** Copy the whole block below and paste it into the Unraid terminal. It saves the template where Unraid looks for it. (Or copy [`deploy/unraid/cornmeal.xml`](deploy/unraid/cornmeal.xml) into `config/plugins/dockerMan/templates-user/` on the `flash` share from your PC.)
3. **Docker > Add Container**, pick **cornmeal** under Template, and go on from step 2 above.

<details>
<summary><b>Unraid template</b> (tap to show, then copy into the terminal)</summary>

```sh
mkdir -p /boot/config/plugins/dockerMan/templates-user
cat > /boot/config/plugins/dockerMan/templates-user/my-cornmeal.xml <<'EOF'
<?xml version="1.0"?>
<!--
  Unraid template for Cornmeal.
  Install: copy this file to /boot/config/plugins/dockerMan/templates-user/my-cornmeal.xml
  on the Unraid server, then Docker > Add Container > Template: cornmeal.
-->
<Container version="2">
  <Name>cornmeal</Name>
  <Repository>ghcr.io/pianocode470/cornmeal:latest</Repository>
  <Registry>https://github.com/pianocode470/cornmeal/pkgs/container/cornmeal</Registry>
  <Network>bridge</Network>
  <Privileged>false</Privileged>
  <Support>https://github.com/pianocode470/cornmeal/issues</Support>
  <Project>https://github.com/pianocode470/cornmeal</Project>
  <Overview>Self-hosted recipe box and meal planner for home. Drop recipe PDFs into the recipes share and Cornmeal fills in the title, photo, ingredients and steps. Plan the week or a Prep Day, get one grocery list to take to the store, and cook step by step. No cloud, and your recipes stay on your server. After installing, open the app right away and choose your household password, before making it reachable from the internet.</Overview>
  <Category>Productivity: Tools:Utilities</Category>
  <WebUI>http://[IP]:[PORT:8080]/</WebUI>
  <Icon>https://raw.githubusercontent.com/pianocode470/cornmeal/main/deploy/unraid/icon.png</Icon>
  <Screenshot>https://raw.githubusercontent.com/pianocode470/cornmeal/main/docs/screenshots/recipe.webp</Screenshot>
  <Screenshot>https://raw.githubusercontent.com/pianocode470/cornmeal/main/docs/screenshots/week-plan.webp</Screenshot>
  <Screenshot>https://raw.githubusercontent.com/pianocode470/cornmeal/main/docs/screenshots/groceries.webp</Screenshot>
  <ExtraSearchTerms>recipes recipe cookbook cooking meal planner prep grocery shopping list food kitchen pdf</ExtraSearchTerms>
  <License>AGPL-3.0-only</License>
  <ExtraParams>--user 99:100 --read-only --cap-drop ALL --security-opt no-new-privileges</ExtraParams>
  <Config Name="Web port" Target="8080" Default="8484" Mode="tcp" Description="Port you open in the browser. Change it if 8484 is taken." Type="Port" Display="always" Required="true" Mask="false">8484</Config>
  <Config Name="Data" Target="/data" Default="/mnt/user/appdata/cornmeal/data" Mode="rw" Description="Database and nightly backups." Type="Path" Display="always" Required="true" Mask="false">/mnt/user/appdata/cornmeal/data</Config>
  <Config Name="Recipes" Target="/recipes" Default="/mnt/user/recipes" Mode="rw" Description="Drop recipe PDFs here (a share you can reach from your PC or phone)." Type="Path" Display="always" Required="true" Mask="false">/mnt/user/recipes</Config>
  <Config Name="Certificates" Target="/etc/ssl/certs" Default="/etc/ssl/certs" Mode="ro" Description="Unraid's own HTTPS certificates, for secure connections. Used to check for updates. No need to change." Type="Path" Display="advanced" Required="false" Mask="false">/etc/ssl/certs</Config>
  <Config Name="Time zone" Target="TZ" Default="America/Chicago" Mode="" Description="Your time zone, so the nightly backup runs at your local time." Type="Variable" Display="always" Required="false" Mask="false">America/Chicago</Config>
  <Config Name="Backup hour" Target="CORNMEAL_BACKUP_HOUR" Default="3" Mode="" Description="Hour (0-23) of the nightly backup." Type="Variable" Display="advanced" Required="false" Mask="false">3</Config>
  <Config Name="Reached over HTTPS" Target="CORNMEAL_HTTPS" Default="false" Mode="" Description="Set to true if you open the app through HTTPS (reverse proxy or Tailscale)." Type="Variable" Display="advanced" Required="false" Mask="false">false</Config>
  <Config Name="Check for updates" Target="CORNMEAL_UPDATE_CHECK" Default="true" Mode="" Description="The app asks GitHub about once an hour whether a new version is out and says so at the top of the app. Set to false to turn that off." Type="Variable" Display="advanced" Required="false" Mask="false">true</Config>
</Container>
EOF
```

</details>

#### Unraid fields

| Field | Default | What it's for |
| --- | --- | --- |
| Web port | `8484` | The port you open in the browser |
| Data | `/mnt/user/appdata/cornmeal/data` | Database, PDF copies, recipe photos and nightly backups. Back this up |
| Recipes | `/mnt/user/recipes` | Drop recipe PDFs here |
| Time zone | `America/Chicago` | So the nightly backup runs at your local time |
| *Advanced:* Backup hour | `3` | Hour (0-23) of the nightly backup |
| *Advanced:* Reached over HTTPS | `false` | `true` when you open it through HTTPS, see [Use it over HTTPS](#use-it-over-https) |
| *Advanced:* Check for updates | `true` | Whether the app looks for new versions by itself, see [Updating](#updating) |
| *Advanced:* Certificates | `/etc/ssl/certs` | Unraid's own certificates, for secure connections. No need to change |

The template also gives the container its icon, which Unraid downloads once from this project's GitHub page. If you added Cornmeal before the template had one, open Docker > cornmeal > **Edit**, turn on **Advanced View**, paste this into **Icon URL** and click **Apply**:

```
https://raw.githubusercontent.com/pianocode470/cornmeal/main/deploy/unraid/icon.png
```

The template runs the container as `99:100` with a read-only file system and no extra Linux permissions (the **Extra Parameters** field, under Advanced View). Leave those as they are.

### Synology, QNAP and TrueNAS

Synology **Container Manager** (Project > Create), QNAP **Container Station** (Applications > Create) and TrueNAS (Apps > Custom App, or install via YAML) can all import `compose.yaml` as a project. Create the `data` and `recipes` folders first, and set `PUID`/`PGID` to the NAS user that owns them (see [Docker Compose](#docker-compose), step 2).

Open the app as soon as the container is running and finish [First-time setup](#first-time-setup).

## Standalone install (no Docker)

Each version has downloads on the repository's **Releases** page. Versions with a dash in the name, such as `v0.1.0-test1`, are test builds marked **Pre-release**. The program installs itself for your user only: nothing asks for an administrator password, and Cornmeal starts by itself when you sign in to the computer.

The downloads aren't signed yet, so Windows and macOS warn about them the first time. The steps below say how to get past that.

### Windows

1. Download `Cornmeal-<version>-windows-x64.exe` (or `-windows-arm64.exe` for ARM laptops).
2. Double-click it. If Windows says "Windows protected your PC", click **More info > Run anyway**.
3. A message shows the address, and the app opens in your browser on the setup page. There you also choose the recipes folder: keep the suggested `Documents\Recipes`, or click **Browse…** to pick a folder you already keep recipes in.
4. Windows asks once whether to let Cornmeal through the firewall. Allow it on **private networks** so phones on your Wi-Fi can reach it.

Open it later from the Start menu (**Cornmeal**). Remove it from **Settings > Apps**.

After updating from a version without an icon, Windows may keep showing the old, plain one until you sign out and back in.

### Mac

1. Download `Cornmeal-<version>-mac.zip` (one download for both Intel and Apple chips) and open it.
2. Double-click **Cornmeal.app**. The first time, macOS blocks it: open **System Settings > Privacy & Security**, click **Open Anyway**, then open the app again.
3. It copies itself to the Applications folder in your home folder, shows the address, and opens in your browser on the setup page, where you can keep the suggested `Documents/Recipes` or click **Browse…** to pick another recipes folder.

Open it from Applications any time to bring the app up again.

### Linux

Needs systemd (almost every desktop Linux has it).

```sh
tar xzf Cornmeal-<version>-linux-x64.tar.gz      # or -linux-arm64
./cornmeal/cornmeal install
```

It copies itself to `~/.local/bin/cornmeal`, starts as a systemd user service, and prints the address. On that computer, the setup page in the app has a **Recipes folder** box; type another folder's full path there to use it instead of `~/Documents/Recipes`. Open the app later with `cornmeal open`.

To keep it running while you're logged out (a home server, for example), also run `loginctl enable-linger "$USER"`.

### Where things are

| | Windows | Mac | Linux |
| --- | --- | --- | --- |
| Drop recipe PDFs in (default) | `Documents\Recipes` | `Documents/Recipes` | `~/Documents/Recipes` |
| Database, backups, photos, log, settings | `%LOCALAPPDATA%\Cornmeal` | `~/Library/Application Support/Cornmeal` | `~/.local/share/cornmeal` |

The recipes folder is the one you chose on the setup page; the table shows the suggested one. Installing doesn't create or save a recipes folder: that happens when you finish setup, and **Settings** in the app then shows where it is. Updates keep your choice. To use another folder later, see [Changing the recipes folder](#changing-the-recipes-folder). The box only appears in a browser on the computer Cornmeal is installed on, not on your phone; finishing setup on a phone uses the suggested folder. On a NAS or Docker there is none: recipes come from the folder you mount at `/recipes`. On Windows, `Documents` is the Documents folder File Explorer shows, which is inside your OneDrive folder if OneDrive backs it up.

Phones on the same Wi-Fi open `http://<computer-address>:8080`. If 8080 is taken, the installer picks 8484 (or the next free port up to 8489) and remembers it, and shows you the address.

### Run the program directly

On a server where you'd rather not install a service, or on another system, the program can just run in the foreground. Use the binary from a Linux download (`cornmeal/cornmeal` in the tar.gz), or build it yourself with Go:

```sh
CGO_ENABLED=0 go build -o cornmeal ./cmd/cornmeal
```

Then:

```sh
mkdir -p ~/cornmeal/data ~/cornmeal/recipes
CORNMEAL_DATA_DIR=~/cornmeal/data \
CORNMEAL_RECIPES_DIR=~/cornmeal/recipes \
./cornmeal serve
```

Then open `http://<address>:8080` right away and finish [setup](#first-time-setup). Without the two folder settings it uses `data` and `recipes` in the current folder. All the [settings](#settings-reference) work the same as in the container.

## First-time setup

> **Do this right away.** The first person to open a new Cornmeal chooses its password. Finish setup as soon as it's running, and don't open it to the internet (port forwarding, a public tunnel or a public reverse proxy) until you have.

1. Open the app's address in a browser (`http://<address>:8080`, or the port you chose).
2. Name your household (kitchen) and choose the household password. You type it twice, and the eye button shows what you typed.

Everyone in your home signs in with that one password. Each phone or computer then stays signed in, and **Settings** lists every device so you can sign out a lost one. There is no default password. If you forget yours, see [Forgot the password](#forgot-the-password).

## Forgot the password

You can choose a new one without losing anything: recipes, plans, lists and photos all stay. It takes a one-time code that only shows on the computer or NAS Cornmeal runs on, so someone who is just on your Wi-Fi can't do it.

**Windows and Mac**

1. On the computer Cornmeal is installed on, open **Cornmeal** from the Start menu or Applications. If it's signed in there, press **Sign out** at the top, next to Settings.
2. On the sign-in page, press **Forgot the password?**, then **Show me a code**. A small window shows the code.
3. Type the code and your new password.

**Docker, Podman and Unraid**

1. Open a terminal on the machine (on Unraid, the **>_** button at the top; the container's own Console doesn't work, because the image has no shell) and run:

   ```sh
   docker exec cornmeal /cornmeal reset-password
   ```

   With Compose, run `docker compose exec cornmeal /cornmeal reset-password` in the folder with `compose.yaml`. With Podman, start with `podman` instead of `docker`. If your container has another name, use that instead of the first `cornmeal`.
2. On any device, press **Forgot the password?** on the sign-in page, then type the code and your new password.

**Linux without Docker**

Run `cornmeal reset-password` as the user who installed Cornmeal, then type the code on the **Forgot the password?** page. If you [run the program directly](#run-the-program-directly), give the command the same `CORNMEAL_DATA_DIR` as the server.

A code works once, for 15 minutes; getting a new one cancels the last. Devices that are signed in stay signed in, unless you tick **Sign out every other device too**.

Anyone who can use the computer's own account, or open a terminal on the NAS, can do this. Don't give a code to someone who asks you for it.

## Adding recipes

Drop recipe PDFs into the recipes folder, or pick one or more in the app with **Browse…** at the bottom of the Recipes screen (or the **+** button next to the search box). On a computer you can also drag PDFs from a folder onto the Recipes screen. Each way saves a copy of each PDF into that folder and leaves the originals where they are. The folder is checked every 30 seconds; tap **Import now** to check it right away. A progress bar shows what is being imported, and the top of the recipe list says how many recipes are in and how many PDFs need your attention. Only PDFs are imported; anything else in the folder is ignored. Cornmeal only reads the files there. It never changes, moves or deletes them.

### Changing the recipes folder

- **Windows, Mac and Linux:** open the app on the computer Cornmeal is installed on, go to **Settings > Recipes folder** and press **Change folder**. Pick one with **Browse…** (Windows and Mac) or type its full path. It takes effect right away, with no restart. From a phone or another computer, Settings shows the folder but can't change it.
- **Docker, Podman and Unraid:** the folder is part of the container's settings. Change the folder mounted at `/recipes` and start the container again.
- **Running the program directly:** set `CORNMEAL_RECIPES_DIR` and start it again.

Recipes you already imported stay in the app. Nothing in the old folder is moved or deleted, but new PDFs there are no longer imported. A PDF Cornmeal already knows isn't imported twice, so you can move your PDFs to the new folder yourself. PDFs that couldn't be read drop off the list unless they're in the new folder too.

### Deleting recipes

Open a recipe and press the trash can button at the top. Cornmeal asks first, then moves the recipe to **Trash**, at the bottom of the Recipes screen. It also leaves your meal plan and grocery lists. For 30 days you can put it back, with its photo, rating and place on the meal plan. After that it's deleted forever. You can do that sooner with **Delete forever** or **Empty the trash**, which also ask first.

Deleting never touches the PDF in your recipes folder. Nightly [backups](#backups-and-restoring) made before then still hold the recipe until they're replaced by newer ones.

#### Getting back a recipe you deleted forever

On the Recipes screen, press **Browse…** or the **+** button and pick the recipe's PDF again. It's still in your recipes folder, unless you removed it yourself. On a computer you can also drag it onto the Recipes screen.

You have to pick the PDF yourself. **Import now** and the regular folder check skip it, even under a new name, so a recipe you deleted on purpose doesn't come back by itself.

The recipe is read from the PDF as if it were new. Changes you made to it, its rating, a photo you added and its place on the meal plan are gone.

### Photos and original PDFs

A recipe shows the photo from its PDF when one clearly stands out. Otherwise it shows its name on a block of color. Tap **Change photo** (or **Add photo**) on a recipe to pick another photo from the PDF, take one with your phone, or show none.

To see the PDF a recipe came from, open the recipe and tap **Original PDF**. Cornmeal keeps its own copy in `imports` inside the data folder, so this works even after the file leaves the recipes folder.

> **Printing a recipe from a website? Choose "Save as PDF".** In Chrome or Edge, press Ctrl+P (Cmd+P on a Mac) and set **Destination** (or **Printer**) to **Save as PDF**.
>
> Don't choose **Microsoft Print to PDF**. It turns the words of a web page into pictures. The PDF looks the same to you, but there is no text left for Cornmeal to read. The app spots these files and tells you. Print the page again with **Save as PDF** and put the new file in the folder. When you delete or replace the old one, its message goes away.

If the recipe site has its own **Print** button, use it first. The page it opens has fewer ads and reads better.

### Photos, scans and paper recipes

Cornmeal reads PDFs that have real words in them, on your own machine, without AI. A scan or a photo saved as a PDF is only a picture, so there is nothing to read. The app lists those PDFs under **Recipe files** and says why each one couldn't be imported.

The Cornmeal recipe prompt is for these. You give it to an AI you already use, together with your photos, and it makes a PDF laid out the way Cornmeal expects. Add that PDF like any other. If something in it is missing or came out wrong, the app says what, and doesn't import half a recipe. Recipes made this way get an "✨ AI helped" badge, as a reminder to check the amounts before you cook. Your photos go to the AI you chose, never through Cornmeal.

When you delete or replace a PDF that couldn't be read, its message goes away.

## Use it over HTTPS

Everything works over plain `http://` at home. Three reasons to add HTTPS:

- **Keeping the screen awake while you cook** only works on secure (`https://`) pages; browsers don't allow it otherwise. Settings explains this when it can't.
- **Reopening store mode with no signal.** Your exported grocery list is always saved on your phone, but over plain `http://` it only works at the store while the page stays open. Over `https://` you can close Cornmeal and open it again anywhere. Open it through the `https://` address on your phone when you save or export the list: a phone keeps separate lists for the `http://` and `https://` addresses.
- Reaching the app from outside your home.

Tailscale (`tailscale serve --bg 8080`) or your NAS's reverse proxy with a certificate both give you an `https://` address. Then set `CORNMEAL_HTTPS=true` (in `.env`, or "Reached over HTTPS" on Unraid) so sign-in cookies are only ever sent over HTTPS.

Don't expose port 8080 straight to the internet; put it behind one of those instead.

## Updating

Cornmeal looks for a new version by itself: a few seconds after it starts, then about once an hour. When there is one, a notice at the top of the app says which version it is, and **See update** takes you to **Settings > Updates**. **Later** hides that notice on this device until the next version, and a red dot stays on the Settings button. Settings also says when Cornmeal last looked, and you can press **Check for updates** there at any time.

It asks GitHub, where the downloads are kept, and sends nothing about you or your recipes. Set `CORNMEAL_UPDATE_CHECK=false` if you'd rather it only looked when you press the button. Versions from before this feature don't look for updates: install the new version by hand once, as described below.

If you run a test build (a dash in the version, such as `v0.2.0-test1`), you're offered newer test builds too. Everyone else only hears about finished releases.

### Computers: update from Settings

Open **Settings > Updates** and press **Update**. You can do this from your phone too. Cornmeal downloads the new version, restarts, and reloads the page, usually in under a minute. Your recipes, plans, photos, settings, password and address all stay the same.

Before anything is replaced, it checks that the download was signed by the makers of Cornmeal and that it runs on your computer, and it makes a backup. If the new version doesn't start, the old version and your database are put back, and Settings says so. The details are in `logs/update.log`, next to the settings (see [Where things are](#where-things-are)).

**By hand**, if the button isn't there or doesn't work: download the new version and open it the same way as the first time. It updates in place and keeps everything too.

If you [run the program directly](#run-the-program-directly), Settings tells you about new versions, and you replace the program yourself.

### Docker, Podman and NAS

A container can't replace itself. Letting it would mean giving the app control over every container on your machine, which isn't worth the risk. So Settings tells you when a new version is out, and you update it the usual way:

- **Docker Compose:** `docker compose pull && docker compose up -d`
- **Podman Compose:** `podman compose pull && podman compose up -d`. With Quadlet and `AutoUpdate=registry`, run `podman auto-update` (or enable `podman-auto-update.timer`).
- **docker run:** `docker pull ghcr.io/pianocode470/cornmeal:latest`, then remove the container and run the same command again. Your data is in the folders, not the container.
- **Unraid:** Docker tab > **Check for Updates**, then **Apply Update**.

### Updating from Foods Day

Cornmeal was called Foods Day in its first versions. Update the same way as above: your recipes, password, plan and settings are all kept.

- **Windows, Mac and Linux:** download Cornmeal and open it. It takes the place of Foods Day: the old program and its Start menu, Applications and startup entries are removed once the new one is running. Your existing folders keep their names, so the recipes folder is still the one you had (such as `Foods Day Recipes`), and the settings and database stay in the `Foods Day` (on Linux, `foods-day`) folder. Windows asks again whether to let it through the firewall, because the program has a new name: allow it on **private networks**. On Linux the command is now `cornmeal` instead of `foodsday`.
- **Docker, Podman and Unraid:** the image has a new address, `ghcr.io/pianocode470/cornmeal:latest`. The old one, `ghcr.io/pianocode470/foods-day`, gets no new versions. Change the address where you set it (`image:` in `compose.yaml`, or **Repository** in the Unraid template under Docker > the container > Edit), then start the container again. Your folders and the old `FOODSDAY_...` settings keep working. If you want the new `compose.yaml`, rename the `FOODSDAY_...` lines in `.env` to `CORNMEAL_...`, then run `docker compose up -d --remove-orphans` once so the old `foodsday` container is replaced instead of holding on to the port.

The database updates itself on first start after an update. A backup is made every night, so there's always a recent copy if you need to go back.

**Coming from a version that used Claude?** Cornmeal no longer connects to Claude. Updating removes any import code or key you saved in Settings, and your recipes stay as they are. You can delete the `claude_key` and `cloud_token` files if you made them, the `secrets` folder, and `secret.key` in the data folder. Remove the `CORNMEAL_CLAUDE_...` and `CORNMEAL_CLOUD_...` settings and the `/run/secrets` folder from your setup when it's convenient; until then they're ignored. Backups made before the update still hold a saved code or key in encrypted form, so if you used your own Claude key only for Cornmeal, delete it at platform.claude.com.

After an update that reads PDFs better, Cornmeal reads your recipes again, from its own copies. Names you chose and recipes you edited are kept.

## Backups and restoring

Every night (3 AM in your `TZ` by default) Cornmeal writes a complete copy of its database to `backups` inside the data folder, keeping the newest 14. If the machine was off at that time, it makes one as soon as it starts. **Settings** shows when the last one was made. Backup file names use UTC time.

Change the hour with `CORNMEAL_BACKUP_HOUR` (0-23). Include the data folder in your NAS snapshots or computer backups to keep copies somewhere else too. The nightly backup holds your recipes but not their original PDFs or photos; those are in `imports` and `photos` in the data folder. If those folders are lost, recipes still work, without the **Original PDF** button and with a block of color where the photo was. Photos you took yourself exist only in `photos`, so include the whole data folder in your own backups.

To restore a backup:

1. Stop Cornmeal: `docker compose down`, or stop the Unraid container. For the standalone app, uninstall it (this keeps your data).
2. In the data folder, move `cornmeal.db`, `cornmeal.db-wal` and `cornmeal.db-shm` somewhere safe.
3. Copy the backup you want from `backups/` to `cornmeal.db` in the data folder. (Installs from when the app was called Foods Day have `foodsday.db` files instead: move those away the same way, then copy the backup to `cornmeal.db`.)
4. Start it again: `docker compose up -d`, start the container, or open the download again to reinstall.

## Uninstalling

- **Container:** `docker compose down` (or remove the container), then delete the Cornmeal folder if you don't want your recipes and data any more.
- **Windows:** Settings > Apps > Cornmeal > Uninstall. The program file (`cornmeal.exe`) is deleted a few seconds after you close the "Cornmeal is removed" window.
- **Mac and Linux:** `cornmeal uninstall` (on a Mac: `~/Applications/Cornmeal.app/Contents/MacOS/cornmeal uninstall`).

Uninstalling the standalone app keeps your recipes and data, so reinstalling picks up where you left off. Delete the folders from [Where things are](#where-things-are) to remove them too.

## Settings reference

Set these as environment variables (in `.env` for Compose, in the template on Unraid). The standalone install sets the folders and port itself, and you rarely need any of these.

| Setting | Default | What it does |
| --- | --- | --- |
| `TZ` | `UTC` | Your time zone, for the nightly backup |
| `CORNMEAL_BACKUP_HOUR` | `3` | Hour (0-23) of the nightly backup |
| `CORNMEAL_HTTPS` | `false` | `true` when the app is reached over HTTPS |
| `CORNMEAL_SCAN_SECONDS` | `30` | How often the recipes folder is checked (5-3600) |
| `CORNMEAL_UPDATE_CHECK` | `true` | `false` stops the app from looking for new versions by itself |
| `CORNMEAL_ADDR` | `:8080` | Address and port the program listens on, inside the container or on the computer |
| `CORNMEAL_DATA_DIR` | `/data` (container), `data` otherwise | Database and backups folder |
| `CORNMEAL_RECIPES_DIR` | `/recipes` (container), `recipes` otherwise | The watched recipes folder |

Compose-only, in `.env`:

| Setting | Default | What it does |
| --- | --- | --- |
| `CORNMEAL_PORT` | `8080` | Port on your machine that opens the app |
| `PUID` / `PGID` | `65532` | User and group the container runs as; set to the owner of your folders |

## Troubleshooting

**Checking for updates doesn't work.** The machine needs to reach `github.com` and `api.github.com`. In a container, also check the `/etc/ssl/certs` mount, or on Fedora/RHEL use the bundle-file line from [Podman](#podman).

**The container keeps restarting, or the log says "permission denied" or "readonly database".** The container's user can't write to `data`. Check `PUID`/`PGID` against the folder's owner (`ls -ln`), or on Unraid run `chown -R 99:100 /mnt/user/appdata/cornmeal`. With rootless Podman, add `userns_mode: keep-id` (see [Podman](#podman)).

**A PDF says it was saved with Microsoft Print to PDF.** Its words were saved as pictures. Print the recipe again with **Save as PDF** as the printer; see [Adding recipes](#adding-recipes).

**A PDF says it's a picture, or that no recipe was found.** See [Photos, scans and paper recipes](#photos-scans-and-paper-recipes).

**A PDF I dropped doesn't show up.** The folder is checked every 30 seconds; tap **Import now** on the Recipes screen to check it right away. Only real PDFs are imported (other files are ignored), and a file that was already imported once is never imported again, even renamed. Very large, encrypted or scripted PDFs are refused, and the log says why (look for "rejected a recipe file").

**Phones can't open the address.** Use the computer's local address (like `192.168.1.20`), not `localhost`. On Windows, allow Cornmeal through the firewall on private networks (Windows Security > Firewall > Allow an app).

**It asks me to sign in, but I never set it up.** Someone else on your network finished setup first. On a brand-new install, stop Cornmeal, delete the `cornmeal.db` files (`foodsday.db` on older installs) in its data folder, start it again and finish setup right away.

**I forgot the household password.** See [Forgot the password](#forgot-the-password).
