# Dependencies

Everything Cornmeal uses that we did not write ourselves is listed here. This file is the single source of truth: the in-app **About > Licenses** screen is generated from it, and CI fails if the build uses anything that is missing from it or has a license that is not allowed.

## Rules

1. **Standard library first.** A dependency is a last resort, added only when writing the code ourselves would be riskier (for example SQLite or PDF parsing).
2. **The owner approves every new dependency.** Adding one means a pull request that adds an entry here, with the reason and why the standard library can't do it.
3. **Only well-known, vetted modules:** widely used, actively maintained, from a known author or organization, with few dependencies of their own.
4. **Allowed licenses:** MIT, Apache-2.0, BSD-2-Clause, BSD-3-Clause, ISC. SQLite's public-domain dedication (id `sqlite`, license `Public-Domain`) is the one named exception.
5. **Kinds:** `shipped` means it is inside the binary, the container image or the web app. `build` means it only runs in CI or while building and is never given to users. Both kinds must have an allowed license. The CI runner's operating system and the container engine are the environment, not dependencies, and are not listed.
6. After editing this file, run `go run ./tools/licensecheck -write` to refresh `licenses/` and the in-app notices, and commit the result.

Code that a module bundles inside itself gets its own entry with `- Part of: <module>`, and the module lists the files that credit it under `- Notice files:`. `- License file: <module> <file>` points an entry at a license file inside a module, and `- License file: <path>` at one in this repository.

Each entry is a `###` heading with the component's id (the Go module path for Go modules), then one line per field. Keep the field names exactly as they are; the license check reads them.

## Register

### go
- Name: Go standard library and runtime
- Version: 1.27.5
- License: BSD-3-Clause
- Kind: shipped
- Source: https://go.dev
- Why: The language the server is written in. Its standard library provides the web server, routing, cross-origin protection, JSON, logging and file embedding.
- Why not the standard library: It is the standard library.

### modernc.org/sqlite
- Name: SQLite driver for Go (modernc)
- Version: v1.64.0
- License: BSD-3-Clause
- Kind: shipped
- Source: https://gitlab.com/cznic/sqlite
- Why: The app's database. Runs SQLite inside our program, so there is no database server to install.
- Why not the standard library: Go has no built-in database engine. This is a pure-Go translation of SQLite, so CGO stays off and one binary still builds for x86 and ARM. Approved on Dec 17.

### sqlite
- Name: SQLite
- Version: 3.54.1
- License: Public-Domain
- Kind: shipped
- Source: https://sqlite.org
- License file: modernc.org/sqlite LICENSE-SQLITE
- Why: The database engine itself, translated to Go inside modernc.org/sqlite.
- Why not the standard library: See modernc.org/sqlite. Public domain is the one named license exception.

### modernc.org/libc
- Name: C library for Go (modernc)
- Version: v1.80.1
- License: BSD-3-Clause
- Kind: shipped
- Source: https://gitlab.com/cznic/libc
- Notice files: LICENSE-3RD-PARTY.md
- Why: The C runtime that translated SQLite runs on.
- Why not the standard library: Pulled in by modernc.org/sqlite; not used by our code directly.

### musl
- Name: musl libc
- Version: bundled
- License: MIT
- Kind: shipped
- Source: https://musl.libc.org
- Part of: modernc.org/libc
- Why: Parts of musl are translated into modernc.org/libc.
- Why not the standard library: Pulled in by modernc.org/sqlite; not used by our code directly.

### go-netdb
- Name: go-netdb
- Version: bundled
- License: MIT
- Kind: shipped
- Source: https://github.com/dominikh/go-netdb
- Part of: modernc.org/libc
- Why: Code bundled inside modernc.org/libc.
- Why not the standard library: Pulled in by modernc.org/sqlite; not used by our code directly.

### nixpkgs
- Name: NixOS nixpkgs (excerpt)
- Version: bundled
- License: MIT
- Kind: shipped
- Source: https://github.com/NixOS/nixpkgs
- Part of: modernc.org/libc
- Why: Code bundled inside modernc.org/libc.
- Why not the standard library: Pulled in by modernc.org/sqlite; not used by our code directly.

### modernc.org/mathutil
- Name: mathutil (modernc)
- Version: v1.7.1
- License: BSD-3-Clause
- Kind: shipped
- Source: https://gitlab.com/cznic/mathutil
- Why: Math helpers used by modernc.org/libc.
- Why not the standard library: Pulled in by modernc.org/sqlite; not used by our code directly.

### modernc.org/memory
- Name: memory allocator (modernc)
- Version: v1.12.1
- License: BSD-3-Clause
- Kind: shipped
- Source: https://gitlab.com/cznic/memory
- Notice files: LICENSE-GO LICENSE-MMAP-GO
- Why: Memory allocator used by modernc.org/libc.
- Why not the standard library: Pulled in by modernc.org/sqlite; not used by our code directly.

### mmap-go
- Name: mmap-go
- Version: bundled
- License: BSD-3-Clause
- Kind: shipped
- Source: https://github.com/edsrzf/mmap-go
- Part of: modernc.org/memory
- Why: Code bundled inside modernc.org/memory.
- Why not the standard library: Pulled in by modernc.org/sqlite; not used by our code directly.

### golang.org/x/crypto
- Name: Go cryptography (x/crypto)
- Version: v0.62.0
- License: BSD-3-Clause
- Kind: shipped
- Source: https://go.googlesource.com/crypto
- Notice files: PATENTS
- Why: Argon2id hashing for the household password, as the security rules require.
- Why not the standard library: The standard library has no memory-hard password hash (only PBKDF2), which is much weaker against cracking hardware. Maintained by the Go team. Approved on Dec 17.

### golang.org/x/sys
- Name: Go system calls (x/sys)
- Version: v0.51.0
- License: BSD-3-Clause
- Kind: shipped
- Source: https://go.googlesource.com/sys
- Notice files: PATENTS
- Why: Operating system calls used by modernc.org/libc, memory and x/crypto. The Windows installer also uses its registry package to start Cornmeal at sign-in and list it under Settings > Apps.
- Why not the standard library: Pulled in by modernc.org/sqlite already, so using it adds nothing new. The standard library cannot write the Windows registry. Maintained by the Go team.

### github.com/dustin/go-humanize
- Name: go-humanize
- Version: v1.1.0
- License: MIT
- Kind: shipped
- Source: https://github.com/dustin/go-humanize
- Why: Number formatting used by modernc.org/libc.
- Why not the standard library: Pulled in by modernc.org/sqlite; not used by our code directly.

### github.com/google/uuid
- Name: uuid (Google)
- Version: v1.6.0
- License: BSD-3-Clause
- Kind: shipped
- Source: https://github.com/google/uuid
- Why: Unique id generation used by modernc.org/libc.
- Why not the standard library: Pulled in by modernc.org/sqlite; not used by our code directly.

### github.com/remyoudompheng/bigfft
- Name: bigfft
- Version: v0.0.0-20230129092748-24d4a6f8daec
- License: BSD-3-Clause
- Kind: shipped
- Source: https://github.com/remyoudompheng/bigfft
- Why: Fast big-number multiplication used by modernc.org/mathutil.
- Why not the standard library: Pulled in by modernc.org/sqlite; not used by our code directly.

### github.com/ledongthuc/pdf
- Name: PDF reader for Go (ledongthuc/pdf)
- Version: v0.0.0-20261209143936-5d80f2d4399e
- License: BSD-3-Clause
- Kind: shipped
- Source: https://github.com/ledongthuc/pdf
- Why: Reads the text layer of digital PDFs (saved or printed from recipe sites), so those recipes are imported without AI, as the AI use rules require.
- Why not the standard library: Go has no PDF reader, and writing one (cross-reference tables, object streams, font encodings, Unicode maps) is riskier than using a proven one. This is a maintained fork of Russ Cox's (Go team lead) rsc.io/pdf, used by about 650 Go modules, with only golang.org/x/text as a dependency. It has no tagged releases, so it is pinned to a commit. It only sees files that already passed our checks, and a crash inside it is caught. Approved on Dec 17.

### golang.org/x/text
- Name: Go text processing (x/text)
- Version: v0.45.0
- License: BSD-3-Clause
- Kind: shipped
- Source: https://go.googlesource.com/text
- Notice files: PATENTS
- Why: Character encodings used by github.com/ledongthuc/pdf to decode text in PDFs.
- Why not the standard library: Pulled in by github.com/ledongthuc/pdf; not used by our code directly. Maintained by the Go team.

### luckiest-guy
- Name: Luckiest Guy (font)
- Version: 5.3.1
- License: Apache-2.0
- Kind: shipped
- Source: https://github.com/google/fonts/tree/main/apache/luckiestguy
- License file: web/static/fonts/luckiest-guy.LICENSE.txt
- Why: The big lettering of recipe names and headings. One 17 KB file inside the app, so nothing is loaded from the internet. Drawn by Astigmatic, published by Google Fonts, file from the npm package @fontsource/luckiest-guy.
- Why not the standard library: Phones and computers have no chunky display font in common. Picked on Dec 23.

### golang.org/x/vuln
- Name: govulncheck
- Version: v1.11.0
- License: BSD-3-Clause
- Kind: build
- Source: https://go.googlesource.com/vuln
- Why: CI checks the code and the Go version against the Go vulnerability database.
- Why not the standard library: The Go team publishes this check as a separate tool. It runs in CI only and is not compiled into the app.

### golang-image
- Name: Go container image (golang:1.27.5-alpine)
- Version: 1.27.5
- License: BSD-3-Clause
- Kind: build
- Source: https://hub.docker.com/_/golang
- Why: Provides the Go compiler inside the container build. The license shown is Go's.
- Why not the standard library: Only the compiler is used. The final image starts from an empty base (scratch) and holds just our binary, so nothing from this image ships.

### actions/checkout
- Name: GitHub Action: checkout
- Version: v7.0.1
- License: MIT
- Kind: build
- Source: https://github.com/actions/checkout
- Why: CI downloads the repository with it.
- Why not the standard library: GitHub's own action for this. CI only.

### actions/setup-go
- Name: GitHub Action: setup-go
- Version: v7.1.0
- License: MIT
- Kind: build
- Source: https://github.com/actions/setup-go
- Why: CI installs the Go version named in go.mod with it.
- Why not the standard library: GitHub's own action for this. CI only.

### docker/setup-buildx-action
- Name: GitHub Action: setup-buildx
- Version: v4.4.1
- License: Apache-2.0
- Kind: build
- Source: https://github.com/docker/setup-buildx-action
- Why: CI builds the x86 and ARM images in one step with Docker Buildx.
- Why not the standard library: Docker's own action for this. CI only.

### docker/login-action
- Name: GitHub Action: login
- Version: v4.8.0
- License: Apache-2.0
- Kind: build
- Source: https://github.com/docker/login-action
- Why: CI signs in to GitHub's container registry to publish images after a merge.
- Why not the standard library: Docker's own action for this. CI only.

### docker/metadata-action
- Name: GitHub Action: metadata
- Version: v6.2.0
- License: Apache-2.0
- Kind: build
- Source: https://github.com/docker/metadata-action
- Why: CI names image tags (latest, commit id) and labels with it.
- Why not the standard library: Docker's own action for this. CI only.

### docker/build-push-action
- Name: GitHub Action: build-push
- Version: v7.4.0
- License: Apache-2.0
- Kind: build
- Source: https://github.com/docker/build-push-action
- Why: CI builds and publishes the container images with it.
- Why not the standard library: Docker's own action for this. CI only.
