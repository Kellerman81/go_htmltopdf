//go:build !dll

package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	cfg := config{}

	flag.StringVar(&cfg.htmlFile, "html-file", "", "Path to the HTML input file")
	flag.StringVar(&cfg.htmlString, "html-string", "", "HTML source code as a string")
	flag.StringVar(&cfg.output, "output", "output.pdf", "Output PDF file path")
	flag.StringVar(&cfg.baseDir, "base-dir", "", "Base directory for resolving relative CSS/image paths (used with --html-string)")
	flag.StringVar(&cfg.renderer, "renderer", rendererChrome,
		"Rendering backend: chrome (system Chrome), download (auto-download Chromium), wkhtmltopdf, go (pure Go, limited CSS)")
	flag.StringVar(&cfg.wkhtmltopdfPath, "wkhtmltopdf-path", "", "Path to wkhtmltopdf binary (only needed when not in PATH)")
	flag.BoolVar(&cfg.landscape, "landscape", false, "Use landscape page orientation")
	flag.StringVar(&cfg.pageSizeName, "page-size", "A4", "Named page size: A3, A4, A5, A6, Letter, Legal, Tabloid")
	flag.Float64Var(&cfg.customWidth, "page-width", 0, "Custom page width in inches (overrides --page-size)")
	flag.Float64Var(&cfg.customHeight, "page-height", 0, "Custom page height in inches (overrides --page-size)")
	flag.Float64Var(&cfg.marginTop, "margin-top", 0.4, "Top margin in inches")
	flag.Float64Var(&cfg.marginBottom, "margin-bottom", 0.4, "Bottom margin in inches")
	flag.Float64Var(&cfg.marginLeft, "margin-left", 0.4, "Left margin in inches")
	flag.Float64Var(&cfg.marginRight, "margin-right", 0.4, "Right margin in inches")
	flag.Float64Var(&cfg.scale, "scale", 1.0, "Page scale factor (0.1–2.0, Chrome renderer only)")
	flag.BoolVar(&cfg.printBackground, "print-background", true, "Print CSS backgrounds (Chrome renderer only)")
	flag.BoolVar(&cfg.noSandbox, "no-sandbox", false, "Disable Chrome sandbox (required in some Docker environments)")
	flag.IntVar(&cfg.timeout, "timeout", 60, "Timeout in seconds for page load and PDF generation")
	flag.IntVar(&cfg.waitAfterLoad, "wait", 0, "Extra milliseconds to wait after page load before printing (Chrome renderer only)")
	flag.Var(&cfg.replacements, "replace", "Replace a token in the HTML with a value (name=value); may be repeated")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: html-to-pdf [flags]\n\nFlags:\n")
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nExamples:\n")
		fmt.Fprintf(os.Stderr, "  html-to-pdf --html-file index.html --output result.pdf\n")
		fmt.Fprintf(os.Stderr, "  html-to-pdf --html-file index.html --output result.pdf --landscape --page-size Letter\n")
		fmt.Fprintf(os.Stderr, "  html-to-pdf --html-file index.html --output result.pdf --renderer download\n")
		fmt.Fprintf(os.Stderr, "  html-to-pdf --html-file index.html --output result.pdf --renderer wkhtmltopdf\n")
		fmt.Fprintf(os.Stderr, "  html-to-pdf --html-file index.html --output result.pdf --renderer wkhtmltopdf --wkhtmltopdf-path /usr/local/bin/wkhtmltopdf\n")
		fmt.Fprintf(os.Stderr, "  html-to-pdf --html-file index.html --output result.pdf --renderer go\n")
		fmt.Fprintf(os.Stderr, "  html-to-pdf --html-string '<h1>Hello</h1>' --base-dir ./assets --output result.pdf\n")
		fmt.Fprintf(os.Stderr, "  html-to-pdf --html-file template.html --replace '{{name}}=Alice' --replace '{{title}}=Report' --output result.pdf\n")
	}

	flag.Parse()

	if err := run(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
