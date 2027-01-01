# Cornmeal

**Your family's recipe box: a web app that runs on your own computer or NAS.** Open it in the browser on any computer, tablet or phone at home. Drop recipe PDFs into a folder, and Cornmeal turns them into recipes you can edit, scale, plan, shop for and cook from.

No accounts, no cloud, no AI inside, and free to use. Your recipes stay on your own machine.

**[Download the latest version](https://github.com/pianocode470/cornmeal/releases/latest)** · [Install guide](INSTALL.md)

![A recipe in a browser window on a computer, with the ingredients beside the steps](docs/screenshots/recipe.webp)

## What it does

- **Reads your recipe PDFs.** Save a recipe from a website as a PDF and put it in the folder, drag it onto the Recipes screen on a computer, or pick it with **Browse** in the app. You can add several at once. The title, photo, ingredients and steps are filled in for you. Your files are never changed, moved or deleted.
- **Keeps recipes your way.** Edit anything, change the photo, rate with stars, search by name or ingredient, and make half, double or triple. A deleted recipe waits in the trash for 30 days, in case you change your mind.
- **Plans the week, or a Prep Day.** Drag recipes onto days, or collect them for one big batch cook with no date.
- **Writes one grocery list.** Ingredients are added up across your recipes and shown the way a store sells them: "1 jar curry powder", with the 2 tbsp you need noted below.
- **Goes to the store with you.** Store mode saves the list on your phone, so ticking things off needs no signal. Keep the page open, or [set up HTTPS](INSTALL.md#use-it-over-https) to close and reopen it anywhere.
- **Cooks with you.** One big step at a time, then on to the next recipe.
- **Shares with your household.** One password for the home, on every phone, tablet and computer.

### Plan the week

![The week plan in a browser window on a computer, with recipes on every day](docs/screenshots/week-plan.webp)

### Shop from one list

![The week's grocery list in a browser window on a computer, sorted by store section](docs/screenshots/groceries.webp)

*The recipes and dishes in these pictures are made up.*

### Good to know

- **Printing from a website?** Choose "Save as PDF", not "Microsoft Print to PDF", which leaves no text to read.
- **Photos and scans** have no words to read, so the app tells you. [An AI of your own can turn them into a PDF Cornmeal reads](INSTALL.md#photos-scans-and-paper-recipes).
- **Deleted a recipe forever?** Pick its PDF again with **Browse** or **+** to [get it back](INSTALL.md#getting-back-a-recipe-you-deleted-forever). Import now skips it on purpose.
- **Forgot the password?** You can choose a new one with a code that only shows on the computer or NAS it runs on. [Nothing is lost](INSTALL.md#forgot-the-password).
- **It's new.** The Windows and Mac downloads aren't signed yet, so your computer warns you the first time. There is no phone app to install; phones open it in the browser.

## Install

**[INSTALL.md](INSTALL.md) has the full guide.** In short:

- **Unraid:** open the **Apps** tab, search for **Cornmeal** and click **Install**. See [Unraid](INSTALL.md#unraid).
- **Another NAS or home server, with Docker or Podman:** copy [`compose.yaml`](compose.yaml) into a folder with `data` and `recipes` folders, set `PUID`/`PGID` in `.env`, and run `docker compose up -d` (or `podman compose up -d`). See [Docker or Podman](INSTALL.md#docker-or-podman), with steps for [Podman](INSTALL.md#podman) and [Synology, QNAP and TrueNAS](INSTALL.md#synology-qnap-and-truenas).
- **A Windows, Mac or Linux computer, no Docker:** download it from the [Releases page](https://github.com/pianocode470/cornmeal/releases/latest) and open it. It installs itself for your user and starts when you sign in. See [Standalone install](INSTALL.md#standalone-install-no-docker).

Then open `http://<address>:8080` (`8484` on Unraid) right away and choose your household password, before the server can be reached from the internet ([First-time setup](INSTALL.md#first-time-setup)). The guide also has a fully commented compose file, [photos and scans](INSTALL.md#photos-scans-and-paper-recipes), HTTPS, updates, backups and every setting.

Cornmeal looks for new versions by itself and shows a notice at the top of the app; they're installed under **Settings > Updates**. On a computer one press installs them; in a container the app says how ([Updating](INSTALL.md#updating)).

## Develop

See [CLAUDE.md](CLAUDE.md) for the stack, rules and commands, and [DEPENDENCIES.md](DEPENDENCIES.md) for everything third-party the app uses.

## License

Cornmeal is free software under the [GNU Affero General Public License, version 3](LICENSE) (AGPL-3.0-only). You can use, change and share it. If you share a changed version, or let people use one over a network, you have to offer them its source code under the same license. The software it includes keeps its own licenses, listed in [DEPENDENCIES.md](DEPENDENCIES.md) and in the app under **Settings > Licenses**.

## Technical support

Have a question, an idea, or something that isn't working? [Open an issue on GitHub](https://github.com/pianocode470/cornmeal/issues) and say which version you use (it's in the app under **Settings > Updates**). Anyone can read issues, so leave out passwords and private details.

## Tip the cook

Cornmeal is free to use. If it helps in your kitchen, you can [buy me a coffee](https://buymeacoffee.com/pianocode).
