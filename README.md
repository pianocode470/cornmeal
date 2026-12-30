# Cornmeal

A self-hosted recipe and meal prep app: drop recipe PDFs in a folder, and they become editable recipes you can scale, plan into a week (or batch cook with Prep Day, no date needed), shop for with one combined grocery list (plan on your computer, then store mode keeps the list on your phone, even with no signal), and cook from step by step.

This is an early build: an app that runs as one small container on a NAS, with first-time setup, a shared household sign-in, and a recipes folder it watches. Files dropped there are checked and fingerprinted so each is imported only once. PDFs with real words in them become recipes on your own machine, without AI (when printing a recipe from a website, choose "Save as PDF", not "Microsoft Print to PDF"). Photos and scans have no words to read, so the app says so; [people can turn them into a readable PDF](INSTALL.md#photos-scans-and-paper-recipes) with an AI of their own and the Cornmeal recipe prompt.

## Install

**[INSTALL.md](INSTALL.md) has the full guide.** In short:

- **NAS or home server, with Docker or Podman:** copy [`compose.yaml`](compose.yaml) into a folder with `data` and `recipes` folders, set `PUID`/`PGID` in `.env`, and run `docker compose up -d` (or `podman compose up -d`). See [Docker or Podman](INSTALL.md#docker-or-podman), with steps for [Podman](INSTALL.md#podman), [Unraid](INSTALL.md#unraid) and [Synology, QNAP and TrueNAS](INSTALL.md#synology-qnap-and-truenas).
- **A Windows, Mac or Linux computer, no Docker:** download it from the **Releases** page and open it. It installs itself for your user and starts when you sign in. See [Standalone install](INSTALL.md#standalone-install-no-docker).

Then open `http://<address>:8080` right away and choose your household password, before the server can be reached from the internet ([First-time setup](INSTALL.md#first-time-setup)). The guide also has the [Unraid template](INSTALL.md#unraid) ready to paste, a fully commented compose file, [photos and scans](INSTALL.md#photos-scans-and-paper-recipes), HTTPS, updates, backups and every setting.

Cornmeal looks for new versions by itself and shows a notice at the top of the app; they're installed under **Settings > Updates**. On a computer one press installs them; in a container the app says how ([Updating](INSTALL.md#updating)).

## Develop

See [CLAUDE.md](CLAUDE.md) for the stack, rules and commands, and [DEPENDENCIES.md](DEPENDENCIES.md) for everything third-party the app uses.

## License

Cornmeal is free software under the [GNU Affero General Public License, version 3](LICENSE) (AGPL-3.0-only). You can use, change and share it. If you share a changed version, or let people use one over a network, you have to offer them its source code under the same license. The software it includes keeps its own licenses, listed in [DEPENDENCIES.md](DEPENDENCIES.md) and in the app under **Settings > Licenses**.
