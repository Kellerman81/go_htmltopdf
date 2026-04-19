package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/go-rod/rod/lib/launcher"
)

type chromeRenderer struct {
	autoDownload bool
}

func (r *chromeRenderer) render(ctx context.Context, cfg config, htmlContent, baseDir string) ([]byte, error) {
	url, tempPath, err := writeTempHTML(htmlContent, baseDir)
	if err != nil {
		return nil, err
	}
	if tempPath != "" {
		defer os.Remove(tempPath)
	}

	allocOpts := append(
		chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("headless", true),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("allow-file-access-from-files", true),
		chromedp.Flag("allow-file-access", true),
	)
	if cfg.noSandbox {
		allocOpts = append(allocOpts, chromedp.NoSandbox)
	}
	if r.autoDownload {
		browserPath, err := downloadBrowser()
		if err != nil {
			return nil, fmt.Errorf("failed to obtain Chromium: %w", err)
		}
		allocOpts = append(allocOpts, chromedp.ExecPath(browserPath))
	}

	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, allocOpts...)
	defer allocCancel()

	chromCtx, chromCancel := chromedp.NewContext(allocCtx)
	defer chromCancel()

	w, h, err := resolveDimensions(cfg)
	if err != nil {
		return nil, err
	}

	printParams := page.PrintToPDF().
		WithPaperWidth(w).
		WithPaperHeight(h).
		WithLandscape(cfg.landscape).
		WithPrintBackground(cfg.printBackground).
		WithScale(cfg.scale).
		WithMarginTop(cfg.marginTop).
		WithMarginBottom(cfg.marginBottom).
		WithMarginLeft(cfg.marginLeft).
		WithMarginRight(cfg.marginRight)

	actions := []chromedp.Action{
		chromedp.Navigate(url),
	}
	if cfg.waitAfterLoad > 0 {
		actions = append(actions, chromedp.Sleep(time.Duration(cfg.waitAfterLoad)*time.Millisecond))
	}

	var pdfData []byte
	actions = append(actions, chromedp.ActionFunc(func(ctx context.Context) error {
		var err error
		pdfData, _, err = printParams.Do(ctx)
		return err
	}))

	if err := chromedp.Run(chromCtx, actions...); err != nil {
		return nil, fmt.Errorf("PDF generation failed: %w", err)
	}
	return pdfData, nil
}

// writeTempHTML writes content to a temp HTML file inside dir (or os.TempDir if
// dir is empty) and returns its file:// URL and the path for cleanup.
func writeTempHTML(content, baseDir string) (url, tempPath string, err error) {
	dir := baseDir
	if dir == "" {
		dir = os.TempDir()
	}
	tmpFile, err := os.CreateTemp(dir, "html-to-pdf-*.html")
	if err != nil {
		return "", "", fmt.Errorf("cannot create temp HTML file in %q: %w", dir, err)
	}
	tempPath = tmpFile.Name()
	if _, err := tmpFile.WriteString(content); err != nil {
		tmpFile.Close()
		os.Remove(tempPath)
		return "", "", fmt.Errorf("cannot write temp HTML file: %w", err)
	}
	tmpFile.Close()
	return "file:///" + filepath.ToSlash(tempPath), tempPath, nil
}

// downloadBrowser uses go-rod's launcher to download Chromium automatically
// and returns the path to the executable.
func downloadBrowser() (string, error) {
	log.Println("Checking for Chromium (will download if not cached)...")
	path, err := launcher.NewBrowser().Get()
	if err != nil {
		return "", err
	}
	log.Printf("Chromium ready: %s", path)
	return path, nil
}
