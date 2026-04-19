package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	wkhtml "github.com/SebastiaanKlippert/go-wkhtmltopdf"
)

type wkhtmlRenderer struct {
	binaryPath string // optional override; empty = search PATH
}

func (r *wkhtmlRenderer) render(_ context.Context, cfg config, htmlContent, baseDir string) ([]byte, error) {
	if err := r.checkBinary(); err != nil {
		return nil, err
	}

	// Write HTML to a temp file next to the assets so relative CSS/image paths resolve.
	_, tempPath, err := writeTempHTML(htmlContent, baseDir)
	if err != nil {
		return nil, err
	}
	defer os.Remove(tempPath)

	w, h, err := resolveDimensions(cfg)
	if err != nil {
		return nil, err
	}

	// SetPath must be called before NewPDFGenerator, which searches for the binary.
	if r.binaryPath != "" {
		wkhtml.SetPath(r.binaryPath)
	}

	pdfg, err := wkhtml.NewPDFGenerator()
	if err != nil {
		return nil, fmt.Errorf("wkhtmltopdf init failed: %w", err)
	}

	pdfg.Orientation.Set(orientationString(cfg.landscape))
	pdfg.PageWidth.Set(uint(w * 25.4))   // inches → mm
	pdfg.PageHeight.Set(uint(h * 25.4))
	pdfg.MarginTop.Set(uint(cfg.marginTop * 25.4))
	pdfg.MarginBottom.Set(uint(cfg.marginBottom * 25.4))
	pdfg.MarginLeft.Set(uint(cfg.marginLeft * 25.4))
	pdfg.MarginRight.Set(uint(cfg.marginRight * 25.4))
	pdfg.NoCollate.Set(false)
	pdfg.ImageDpi.Set(300)

	page := wkhtml.NewPage("file:///" + filepath.ToSlash(tempPath))
	page.PrintMediaType.Set(true)
	page.EnableLocalFileAccess.Set(true)
	page.LoadErrorHandling.Set("ignore")
	if cfg.waitAfterLoad > 0 {
		page.JavascriptDelay.Set(uint(cfg.waitAfterLoad))
	}

	pdfg.AddPage(page)

	if err := pdfg.Create(); err != nil {
		return nil, fmt.Errorf("wkhtmltopdf generation failed: %w", err)
	}

	return pdfg.Bytes(), nil
}

// checkBinary ensures wkhtmltopdf is accessible.
// If an explicit path was provided, it validates that path.
// Otherwise it searches PATH; if not found it auto-downloads and caches the binary.
func (r *wkhtmlRenderer) checkBinary() error {
	if r.binaryPath != "" {
		if _, err := exec.LookPath(r.binaryPath); err != nil {
			return fmt.Errorf("wkhtmltopdf not found at --wkhtmltopdf-path %q: %w", r.binaryPath, err)
		}
		return nil
	}
	if _, err := exec.LookPath("wkhtmltopdf"); err == nil {
		return nil // found in PATH
	}
	// Not in PATH — download and cache it.
	binPath, err := downloadWkhtmltopdf()
	if err != nil {
		return fmt.Errorf("wkhtmltopdf not found and auto-download failed: %w", err)
	}
	r.binaryPath = binPath
	return nil
}

// orientationString maps the landscape bool to the wkhtmltopdf orientation string.
func orientationString(landscape bool) string {
	if landscape {
		return "Landscape"
	}
	return "Portrait"
}

