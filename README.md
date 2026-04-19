# html-to-pdf

Converts HTML files or strings to PDF documents. Ships as a Windows EXE, a Windows in-process DLL, or a Linux binary. A PowerShell module (`HtmlToPdf.psm1`) wraps both the EXE and DLL with an identical API — no code changes required when switching between them.

## Renderers

| Renderer | Flag value | CSS fidelity | Requires |
|---|---|---|---|
| Chrome (system) | `chrome` *(default)* | Full | Chrome / Chromium in PATH |
| Chrome (auto-download) | `download` | Full | Internet access on first run |
| wkhtmltopdf | `wkhtmltopdf` | Good | Binary in PATH, or auto-downloaded |
| Pure Go | `go` | Basic | Nothing |

### `chrome` — system Chrome

Uses headless Chrome/Chromium already installed on the machine. No downloads. Fails if no browser is found.

### `download` — auto-download Chromium

Downloads a pinned Chromium build on first use via [go-rod](https://github.com/go-rod/rod). The binary is cached in the OS user-cache directory and reused on subsequent runs.

**Required network access:**

```
https://storage.googleapis.com/chromium-browser-snapshots/
```

go-rod selects the platform-appropriate sub-path automatically, e.g.:
- `Win_x64/{revision}/chrome-win.zip`
- `Linux_x64/{revision}/chrome-linux.zip`
- `Mac/{revision}/chrome-mac.zip`

If your environment blocks Google Storage, install Chromium manually and add it to PATH, then use `--renderer chrome` instead.

### `wkhtmltopdf` — wkhtmltopdf

Uses the `wkhtmltopdf` binary. Resolution order:

1. `--wkhtmltopdf-path` / `-WkhtmltopdfPath` if provided
2. `wkhtmltopdf` found in PATH
3. Auto-download and cache (see below)

**Auto-download URLs** (GitHub Releases):

| Platform | Version | URL |
|---|---|---|
| Windows x64 | 0.12.6-1 | `https://github.com/wkhtmltopdf/packaging/releases/download/0.12.6-1/wkhtmltox-0.12.6-1.mxe-cross-win64.7z` |
| Linux amd64 | 0.12.6.1-3 | `https://github.com/wkhtmltopdf/packaging/releases/download/0.12.6.1-3/wkhtmltox_0.12.6.1-3.jammy_amd64.deb` |
| Linux arm64 | 0.12.6.1-3 | `https://github.com/wkhtmltopdf/packaging/releases/download/0.12.6.1-3/wkhtmltox_0.12.6.1-3.bookworm_arm64.deb` |
| macOS | 0.12.6-2 | `https://github.com/wkhtmltopdf/packaging/releases/download/0.12.6-2/wkhtmltox-0.12.6-2.macos-cocoa.pkg` |

The binary is cached under the OS user-cache directory (`%LocalAppData%` on Windows, `~/.cache` on Linux) at:

```
html-to-pdf/wkhtmltopdf/<version-platform>/bin/wkhtmltopdf[.exe]
```

**Required network access:**

```
https://github.com
https://objects.githubusercontent.com   (GitHub release asset CDN)
```

### `go` — pure Go renderer

No external dependencies or downloads. CSS support is limited — suitable for simple documents only.

---

## Deployment modes

### EXE mode

Place both files in the same directory (or put the EXE on PATH):

```
html-to-pdf.exe
HtmlToPdf.psm1
```

### DLL mode (Windows only, in-process)

Place both files in the same directory:

```
html-to-pdf.dll
HtmlToPdf.psm1
```

The PowerShell module auto-detects which mode to use — DLL takes priority if `html-to-pdf.dll` is present in the same directory as the `.psm1`, otherwise it falls back to the EXE.

---

## PowerShell usage

```powershell
Import-Module .\HtmlToPdf.psm1

# Basic conversion
Convert-HtmlToPdf -HtmlFile .\page.html -Output .\result.pdf

# Full options
Convert-HtmlToPdf -HtmlFile .\template.html -Output .\r.pdf `
    -Renderer wkhtmltopdf -Landscape -PageSize Letter `
    -Replace @{'{{NAME}}'='Alice'; '{{DATE}}'='2026-04-09'}

# From an HTML string with a base directory for assets
Convert-HtmlToPdf -HtmlString '<h1>Hello</h1>' -Output .\hello.pdf -Renderer go

# Auto-download Chromium
Convert-HtmlToPdf -HtmlFile .\page.html -Output .\result.pdf -Renderer download

# Docker / CI (disable Chrome sandbox)
Convert-HtmlToPdf -HtmlFile .\page.html -Output .\result.pdf -NoSandbox
```

### PowerShell parameters

| Parameter | Type | Default | Description |
|---|---|---|---|
| `-HtmlFile` | string | — | Path to HTML input file |
| `-HtmlString` | string | — | HTML source as a string |
| `-Output` | string | `output.pdf` | Output PDF path |
| `-BaseDir` | string | | Base directory for CSS/image resolution (used with `-HtmlString`) |
| `-Renderer` | string | `chrome` | `chrome`, `download`, `wkhtmltopdf`, `go` |
| `-Replace` | hashtable | `@{}` | Token replacements, e.g. `@{'{{KEY}}'='value'}` |
| `-Landscape` | switch | | Use landscape orientation |
| `-PageSize` | string | `A4` | `A3`, `A4`, `A5`, `A6`, `Letter`, `Legal`, `Tabloid` |
| `-PageWidth` | double | | Custom page width in inches (pair with `-PageHeight`) |
| `-PageHeight` | double | | Custom page height in inches (pair with `-PageWidth`) |
| `-MarginTop` | double | `0.4` | Top margin in inches |
| `-MarginBottom` | double | `0.4` | Bottom margin in inches |
| `-MarginLeft` | double | `0.4` | Left margin in inches |
| `-MarginRight` | double | `0.4` | Right margin in inches |
| `-Scale` | double | `1.0` | Scale factor 0.1–2.0 (Chrome only) |
| `-NoPrintBackground` | switch | | Suppress CSS backgrounds (Chrome only) |
| `-NoSandbox` | switch | | Disable Chrome sandbox (Docker/CI) |
| `-Timeout` | int | `60` | Timeout in seconds |
| `-WaitAfterLoad` | int | `0` | Extra milliseconds to wait after page load (Chrome only) |
| `-WkhtmltopdfPath` | string | | Path to wkhtmltopdf binary when not in PATH |

---

## CLI usage (EXE)

```
html-to-pdf --html-file index.html --output result.pdf
html-to-pdf --html-file index.html --output result.pdf --landscape --page-size Letter
html-to-pdf --html-file index.html --output result.pdf --renderer download
html-to-pdf --html-file index.html --output result.pdf --renderer wkhtmltopdf
html-to-pdf --html-string '<h1>Hello</h1>' --base-dir ./assets --output result.pdf
html-to-pdf --html-file template.html --replace '{{name}}=Alice' --replace '{{title}}=Report' --output result.pdf
```

All flags mirror the PowerShell parameters 1-to-1. Run `html-to-pdf --help` for the full list.

---

## Building from source

Requires Go 1.21+.

```bash
# EXE (no CGO required)
go build -o html-to-pdf.exe .

# Linux binary
go build -o html-to-pdf-linux-amd64 .

# Windows DLL (requires MinGW gcc in PATH, or cross-compile with mingw-w64)
go build -buildmode=c-shared -tags dll -o html-to-pdf.dll .
```

Cross-compiling the DLL from Linux:

```bash
sudo apt-get install gcc-mingw-w64-x86-64

GOOS=windows GOARCH=amd64 CGO_ENABLED=1 \
  CC=x86_64-w64-mingw32-gcc \
  go build -buildmode=c-shared -tags dll -o html-to-pdf.dll .
```

The DLL build also produces `html-to-pdf.h` (C header) which can be ignored for PowerShell use.

---

## Pre-built releases

Download the latest release from the [Releases](../../releases) page. Each release includes three archives, all containing `HtmlToPdf.psm1`:

| Archive | Contents | Use case |
|---|---|---|
| `html-to-pdf-windows-exe.zip` | `html-to-pdf.exe` | Windows subprocess mode |
| `html-to-pdf-windows-dll.zip` | `html-to-pdf.dll` | Windows in-process mode |
| `html-to-pdf-linux-amd64.zip` | `html-to-pdf-linux-amd64` | Linux |
