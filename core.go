package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ── page sizes ─────────────────────────────────────────────────────────────────

type pageSize struct {
	width  float64
	height float64
}

var namedPageSizes = map[string]pageSize{
	"A3":      {11.69, 16.54},
	"A4":      {8.27, 11.69},
	"A5":      {5.83, 8.27},
	"A6":      {4.13, 5.83},
	"LETTER":  {8.5, 11.0},
	"LEGAL":   {8.5, 14.0},
	"TABLOID": {11.0, 17.0},
}

// ── renderer constants ─────────────────────────────────────────────────────────

const (
	rendererChrome      = "chrome"
	rendererDownload    = "download"
	rendererGo          = "go"
	rendererWkhtmltopdf = "wkhtmltopdf"
)

// ── kvList (repeatable --replace flag) ────────────────────────────────────────

type kvList []string

func (k *kvList) String() string { return strings.Join(*k, ", ") }
func (k *kvList) Set(s string) error {
	if !strings.Contains(s, "=") {
		return fmt.Errorf("replacement %q must be in name=value format", s)
	}
	*k = append(*k, s)
	return nil
}

func applyReplacements(src string, replacements kvList) string {
	for _, r := range replacements {
		key, val, _ := strings.Cut(r, "=")
		src = strings.ReplaceAll(src, key, val)
	}
	return src
}

// ── config ────────────────────────────────────────────────────────────────────

type config struct {
	htmlFile        string
	htmlString      string
	output          string
	baseDir         string
	replacements    kvList
	renderer        string
	landscape       bool
	pageSizeName    string
	customWidth     float64
	customHeight    float64
	marginTop       float64
	marginBottom    float64
	marginLeft      float64
	marginRight     float64
	scale           float64
	printBackground bool
	noSandbox       bool
	timeout         int
	waitAfterLoad   int
	wkhtmltopdfPath string
}

// ── pdfRenderer interface ─────────────────────────────────────────────────────

type pdfRenderer interface {
	render(ctx context.Context, cfg config, htmlContent, baseDir string) ([]byte, error)
}

// ── run (shared by CLI and DLL) ───────────────────────────────────────────────

func run(cfg config) error {
	if cfg.htmlFile == "" && cfg.htmlString == "" {
		return fmt.Errorf("one of html-file or html-string is required")
	}
	if cfg.htmlFile != "" && cfg.htmlString != "" {
		return fmt.Errorf("html-file and html-string are mutually exclusive")
	}
	if cfg.scale < 0.1 || cfg.scale > 2.0 {
		return fmt.Errorf("scale must be between 0.1 and 2.0")
	}

	htmlContent, baseDir, err := loadHTML(cfg)
	if err != nil {
		return err
	}

	var r pdfRenderer
	switch cfg.renderer {
	case rendererChrome:
		r = &chromeRenderer{}
	case rendererDownload:
		r = &chromeRenderer{autoDownload: true}
	case rendererWkhtmltopdf:
		r = &wkhtmlRenderer{binaryPath: cfg.wkhtmltopdfPath}
	case rendererGo:
		log.Println("Warning: Go renderer has limited CSS support. Use renderer=chrome for full fidelity.")
		r = &goRenderer{}
	default:
		return fmt.Errorf("unknown renderer %q; choose chrome, download, wkhtmltopdf, or go", cfg.renderer)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.timeout)*time.Second)
	defer cancel()

	pdfData, err := r.render(ctx, cfg, htmlContent, baseDir)
	if err != nil {
		return err
	}

	if dir := filepath.Dir(cfg.output); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("cannot create output directory %q: %w", dir, err)
		}
	}
	if err := os.WriteFile(cfg.output, pdfData, 0644); err != nil {
		return fmt.Errorf("cannot write output file %q: %w", cfg.output, err)
	}

	absOut, _ := filepath.Abs(cfg.output)
	log.Printf("PDF saved: %s (%d bytes)", absOut, len(pdfData))
	return nil
}

// ── loadHTML ──────────────────────────────────────────────────────────────────

func loadHTML(cfg config) (content, baseDir string, err error) {
	if cfg.htmlFile != "" {
		abs, err := filepath.Abs(cfg.htmlFile)
		if err != nil {
			return "", "", fmt.Errorf("cannot resolve html-file path: %w", err)
		}
		if _, err := os.Stat(abs); err != nil {
			return "", "", fmt.Errorf("html-file not found: %w", err)
		}
		raw, err := os.ReadFile(abs)
		if err != nil {
			return "", "", fmt.Errorf("cannot read html-file: %w", err)
		}
		content = string(raw)
		baseDir = filepath.Dir(abs)
	} else {
		content = cfg.htmlString
		if cfg.baseDir != "" {
			baseDir, err = filepath.Abs(cfg.baseDir)
			if err != nil {
				return "", "", fmt.Errorf("cannot resolve base-dir: %w", err)
			}
			if _, err := os.Stat(baseDir); err != nil {
				return "", "", fmt.Errorf("base-dir not found: %w", err)
			}
		}
	}
	content = applyReplacements(content, cfg.replacements)
	return content, baseDir, nil
}

// ── resolveDimensions ─────────────────────────────────────────────────────────

func resolveDimensions(cfg config) (width, height float64, err error) {
	if cfg.customWidth > 0 && cfg.customHeight > 0 {
		width, height = cfg.customWidth, cfg.customHeight
	} else if cfg.customWidth > 0 || cfg.customHeight > 0 {
		return 0, 0, fmt.Errorf("both page-width and page-height must be provided together")
	} else {
		ps, ok := namedPageSizes[strings.ToUpper(cfg.pageSizeName)]
		if !ok {
			names := make([]string, 0, len(namedPageSizes))
			for k := range namedPageSizes {
				names = append(names, k)
			}
			return 0, 0, fmt.Errorf("unknown page size %q; supported: %s", cfg.pageSizeName, strings.Join(names, ", "))
		}
		width, height = ps.width, ps.height
	}
	if cfg.landscape && width < height {
		width, height = height, width
	}
	return width, height, nil
}
