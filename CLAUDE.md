# Cornmeal

A self-hosted recipe and meal prep app. Users drop recipe PDFs into a folder, the app reads the recipe from the PDF's text, and stores, scales, plans and turns recipes into grocery lists and a step-by-step cooking mode. It is free software under AGPL-3.0-only (`LICENSE`). The owner reviews every pull request, often from a phone.

The app was called Foods Day until Dec 23, 2026. The code moved here from a repository named `foods-day`. Installs from before the rename keep working: `FOODSDAY_*` settings, `foodsday.db`, old backups and the old computer folders are still read, and the installer removes the old program (`RemoveOld` in `internal/desktop`). The session cookie and the offline cache keep their old names on purpose. Don't remove any of this. Cornmeal is also an ingredient (`internal/grocery/packages.go`), so never search and replace the name without checking.

## Stack

- **Server:** Go, pure Go, standard library first. CGO is always off. One binary serves the web app, the API, the folder watcher and background jobs.
- **Database:** SQLite through `modernc.org/sqlite` (pure Go) in `internal/db`, file `cornmeal.db` in the data folder (`CORNMEAL_DATA_DIR`, `/data` in the container). WAL mode, foreign keys on. Migrations are our own embedded `internal/db/migrations/NNNN_description.sql` files, applied in order at startup; never edit a migration that has shipped, add a new one. Use `STRICT` tables. No ORM.
- **Client:** a placeholder vanilla JS page today (`web/static`), in the "Fruit stand" look (decided Dec 23): color blocks and big names in Luckiest Guy. The real client will be Preact built with esbuild and styled with the Tailwind standalone CLI, embedded into the binary. Each of those is a dependency that needs approval before it is added.
- **Container:** one multi-arch image (linux/amd64 and linux/arm64) built `FROM scratch` with only the binary, running as UID 65532, read-only filesystem, writable volumes `/data` and `/recipes`, port 8080.
- **Phones later:** Capacitor wraps the same web client (Android first, iOS via cloud builds).
- **Deliberately left out:** Postgres, Redis, MinIO, Caddy, web frameworks, ORMs, a separate job runner, Node.js for the server build.

## Layout

```
cmd/cornmeal/        main: serve, healthcheck, version, reset-password subcommands
internal/server/     HTTP handlers, middleware, config
internal/db/         SQLite open, pragmas, migrations
internal/auth/       household password, password reset codes, device sessions, rate limiter
internal/backup/     nightly VACUUM INTO backups in <data>/backups, keeps 14
internal/importer/   recipes folder watcher (PDFs only), app uploads (saved into the folder), file checks, SHA-256 fingerprints, copies in <data>/imports, Import now and progress (in memory)
internal/pdftext/    reads the text layer of digital PDFs (ledongthuc/pdf), two-column aware; drops browser print headers, spots "Microsoft Print to PDF" files; photos.go finds the dish photo (no clear winner means none; raise photoFinderVersion in internal/importer/photos.go when it gets better)
internal/photos/     recipe photos in <data>/photos: the person's own (always wins), or the one picked from the PDF; made smaller and saved again as JPEG
internal/recipeparse/ finds title, servings, source, ingredients and steps in text, no AI
internal/recipes/    recipe store (household-scoped): AI usage, star ratings, search (folded search_text, every word must match), edits
internal/grocery/    grocery lists: adds up ingredients across recipes, shows them as a store sells them ("1 jar fennel seeds", need ½ tsp; packages.go), store sections, shared ticks
internal/plan/       meal board: recipes on days or on "anytime" (no date, own grocery list; people see "Prep Day", PREP_NAME in board.js), order, scale (household-scoped)
internal/trash/      deleted recipes: 30 days in the trash, then gone for good; everything else leaves out recipes with deleted_at set. The import file stays on record as "deleted", so its PDF isn't imported again unless a person picks it
internal/quantity/   reads the amount and unit at the start of an ingredient line; scaling (fractions, plurals)
internal/recipepage/ recipe pages: the strict PDF layout that the recipe prompt asks people's own AI for; says exactly why a page doesn't match
internal/licenses/   embedded notices.json (generated, do not edit)
web/                 embedded browser app (web/static); folder.js is the recipes folder in Settings; reset.js is "Forgot the password?"; upload.js imports the PDFs picked with Browse or +, or dropped on the Recipes screen; signout.js asks before signing out; trash.js deletes recipes and always asks first; store.js + sw.js are store mode, which must keep working with the server unreachable; send.js moves a list from a computer to a phone; look.js + app.css are the look: six recipe colors, big names, photo.js shows and changes recipe photos, no stand-in dish pictures on recipes (art/ is only for empty screens); fonts/ holds Luckiest Guy
internal/update/     finds new versions in this repository's GitHub releases, checks the Ed25519 signature and SHA-256, downloads; computers update from Settings, containers are only told
internal/desktop/    installs on a Windows, Mac or Linux computer without Docker: per-user folders, start at login (registry Run key / launchd agent / systemd user service)
tools/licensecheck/  enforces DEPENDENCIES.md; generates licenses/ and notices
tools/icon/          makes every icon file (browser tab, phones, Windows .syso, Mac .icns, Unraid) from the scoop drawings; edit those, never the results
tools/updatetest/    real install, update and undone broken update on Windows, macOS and Linux (CI only: .github/workflows/update-test.yml)
tools/release/       builds the computer downloads (Windows .exe, Mac .app zip with a universal binary, Linux tar.gz); .github/workflows/release.yml runs it on v* tags
licenses/            license texts of shipped components (generated)
DEPENDENCIES.md      the dependency register
INSTALL.md           the install guide (Docker, Podman, Unraid, standalone, keys, settings); keep it current
docs/screenshots/     the pictures in README.md
deploy/unraid/        Unraid container template; after changing it, copy it unchanged to templates/cornmeal.xml in the public unraid-templates repository, which Unraid's Community Apps reads
Dockerfile, compose.yaml, .github/workflows/ci.yml
```

## Commands

```
go test ./...                        # all tests
go vet ./... && gofmt -l .           # must be clean
go run ./tools/licensecheck          # dependency and license check (CI runs this)
go run ./tools/licensecheck -write   # regenerate licenses/ and notices.json after editing DEPENDENCIES.md
node --test web/*.test.js             # store mode and Prep Day tests (Node built-ins only)
go run ./cmd/cornmeal                # run locally on :8080 (CORNMEAL_ADDR to change)
go run ./tools/release -version v0.1.0 -out dist   # build the Windows, Mac and Linux downloads
for f in web/static/*.js; do node --check "$f"; done   # web app scripts parse (CI runs this)
docker build -t cornmeal .           # build the image
```

The Go version lives in three places that must match: `go.mod`, `ARG GO_VERSION` in the Dockerfile, and the `go` entry in DEPENDENCIES.md (the license check enforces the last one).

## Dependency rules

1. Standard library first. Write it ourselves unless that is riskier than a dependency (SQLite, PDF parsing, password hashing).
2. **Never add a dependency without the owner's approval.** Propose it in a PR that adds a DEPENDENCIES.md entry with the reason and why the standard library can't do it. This includes Go modules, client packages, GitHub Actions, base images, fonts and icons.
3. **Only well-known, vetted modules** (decided Dec 17): widely used, actively maintained, from a known author or organization, with few dependencies of their own. Say in the PR how it meets this (who maintains it, how many projects use it).
4. Allowed licenses: MIT, Apache-2.0, BSD-2-Clause, BSD-3-Clause, ISC. The only exception is SQLite (public domain). Check transitive dependencies too.
5. Every dependency is listed in DEPENDENCIES.md and shows up in the in-app Licenses screen, which is generated from it. Run `go run ./tools/licensecheck -write` after any change and commit the output.
6. Pin GitHub Actions to a full commit SHA with the version in a comment.
7. CA certificates (decided Dec 17): the image ships none, because the usual bundle is MPL-2.0. HTTPS calls trust the host's certificates: the container mounts the host's `/etc/ssl/certs` read-only, and a binary run directly on a computer uses that system's own store.

## Security rules (apply to every change)

- **Tenant isolation:** every table carries a household id and every query goes through one data-access layer that requires it. Tests must try to read across households and fail.
- **Secrets:** the app needs no keys today. Any it ever gets live only on the server, are encrypted at rest when stored, and never appear in the client, the repo, logs or error messages.
- **Uploads and dropped files:** check magic bytes (not extensions), cap size and page count, reject encrypted or scripted PDFs, store under random names outside the web root.
- **Recipes folder is read-only to the app (decided Dec 22):** import only PDFs, and never change, move or delete a file there. The one write is a new file for a PDF added in the app.
- **Recipe text is untrusted**, whether a website or someone's AI wrote it: check it, escape it on display, never execute it.
- **Web:** keep the strict Content-Security-Policy (no inline scripts or styles, no `unsafe-*`). Insert server data with `textContent` or the framework's escaping, never `innerHTML`. Unsafe methods are protected by `http.CrossOriginProtection`. Validate input on every endpoint. Request bodies are capped (1 MB default; raise it per handler only where needed).
- **Sign-in (shared household login, decided Dec 17):** one shared household password per install, not per-person accounts; each device gets its own session listed under Settings and can be signed out. Argon2id (`internal/auth`), session tokens stored only as SHA-256 hashes, HttpOnly + SameSite=Lax cookies (Secure when TLS or `CORNMEAL_HTTPS=true`), rate-limited sign-in, sessions end after 90 idle days. No default password and no setup code (decided Dec 22): whoever opens a new install first chooses the password, so INSTALL.md must keep telling people to finish setup right away and before exposing it to the internet. Before setup, the recipes folder can only be seen or changed from the same computer. Every API except session, setup, sign-in, version, licenses and healthz requires a session. After setup, the folder can be changed in Settings, but only with a session and only from the same computer (`PUT /api/recipes-folder`). The one setup extra, `POST /api/setup/browse` (opens the computer's folder window to pick the recipes folder), works only before setup, only on computer installs, and only from the same computer (loopback `RemoteAddr` and a local `Host`).
- **Forgotten password (Dec 30):** a new password needs a one-time code (15 minutes, stored only as a hash) that shows only on the computer or NAS itself: in a window on a Windows or Mac computer, or printed by `cornmeal reset-password`. Never send the code in an API answer or log it, and never accept "the request looks local" as proof by itself, because a proxy on the same computer looks local too.
- **Updates:** never run a downloaded program unless its signed `update.json` checks out against the built-in key (`internal/update`). Never change how the key is worked out from the secret, `update.json`'s meaning, or the `version`, `install-update` and `apply-update` commands in a way older copies can't follow: installed copies would be stuck. The database must survive an update that is undone.
- **Outbound fetches** (import from web address): block private and local addresses, cap size and time, never run page scripts.
- **Logging:** structured JSON; never log query strings, bodies, headers, secrets or recipe contents.
- **Container:** nothing but the binary; non-root; read-only root filesystem.
- **Privacy:** recipes never leave the user's server. The only outside connection is the update check to GitHub, which sends nothing about the user. Checklist: OWASP ASVS Level 1.

## No AI in the app (decided Dec 23)

The app does not call Claude or any other AI, and nothing about a recipe leaves the server. This replaces the AI rules of Dec 17.

1. **PDFs are read in Go**, in this order: a recipe page (`recipepage`, strict), then any other PDF with a text layer (`pdftext` + `recipeparse`). A file that can't be read is `unread` with a plain reason, or `reprint` when "Microsoft Print to PDF" lost its text. Both are looked at again at startup or go away with the file.
   When `pdftext`, `recipepage` or `recipeparse` reads better, raise `readerVersion` in `internal/importer/read.go`: recipes are then read again from the app's copy, keeping anything a person changed.
2. **Each file is imported once.** Every dropped file is fingerprinted with SHA-256 per household, so a known file is never imported again, even if renamed.
3. **Photos and scans go through the person's own AI.** The recipe prompt has it make a PDF in the `recipepage` layout. The prompt is not part of this project's code: its text must never be in this repository, the app, the docs or a release. Changes to `recipepage` must keep reading pages made with prompts people already have.
4. **Never import half-right.** A recipe page that is cut off, skips a step or lost characters is refused with a reason that tells the person what to do.
5. **Say when AI was used, and only then.** Recipes from a recipe page (and ones Claude read in older versions) show the "✨ AI helped" badge. There is no "no AI" label.

## Working style

- Small pull requests, one idea each, that read well on a phone: short description in plain language, what changed, how it was tested.
- **Keep INSTALL.md current (decided Dec 18).** Any change that touches installing, configuring, updating or running Cornmeal (new software or dependency the user installs, new or changed setting or environment variable, folder, port, image, compose file, Unraid template, installer or download, key handling) updates INSTALL.md in the same PR, plus the README summary if it changes. `docs_test.go` fails if the compose file or Unraid template copied into INSTALL.md drift from the real files.
- **Keep the GitHub page current (decided Dec 30).** Before every finished release, check README.md, its pictures in `docs/screenshots` and the repository's About text against what that release does, and fix them in the release's PR. Describe only what is released. Pictures show made-up recipes only, each as a full, wide browser window on a computer, one below the other: it is a web app and must not look like a phone app. The About text is: "Self-hosted recipe box and meal planner for home. Drop in recipe PDFs, plan meals, get one grocery list, cook step by step. No cloud, no AI."
- Every PR has tests; CI must be green (gofmt, vet, tests with -race, license check, govulncheck, x86 + ARM image build with a smoke test).
- The owner reviews and merges. Never merge, force-push main, or push to main directly.
- Prefer clear, boring code over clever code. Comments explain why, not what.
- UI: phone first, thumb-friendly (44px touch targets), large readable text, light and dark mode, friendly plain-language copy.
