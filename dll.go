//go:build dll

package main

/*
#include <stdlib.h>
*/
import "C"
import (
	"encoding/json"
	"unsafe"
)

// dllParams is the JSON contract between the PowerShell module and the DLL.
// All fields are optional; zero values mean "use default".
type dllParams struct {
	HTMLFile        string   `json:"html_file"`
	HTMLString      string   `json:"html_string"`
	Output          string   `json:"output"`
	BaseDir         string   `json:"base_dir"`
	Renderer        string   `json:"renderer"`
	Replacements    []string `json:"replacements"`
	Landscape       bool     `json:"landscape"`
	PageSize        string   `json:"page_size"`
	PageWidth       float64  `json:"page_width"`
	PageHeight      float64  `json:"page_height"`
	MarginTop       float64  `json:"margin_top"`
	MarginBottom    float64  `json:"margin_bottom"`
	MarginLeft      float64  `json:"margin_left"`
	MarginRight     float64  `json:"margin_right"`
	Scale           float64  `json:"scale"`
	PrintBackground *bool    `json:"print_background"` // pointer so we can detect omission
	NoSandbox       bool     `json:"no_sandbox"`
	Timeout         int      `json:"timeout"`
	WaitAfterLoad   int      `json:"wait_after_load"`
	WkhtmltopdfPath string   `json:"wkhtmltopdf_path"`
}

// ConvertHtmlToPdf is the single exported entry point.
//
// Parameters:
//
//	paramsJSON – UTF-8 JSON string matching dllParams.
//
// Returns:
//
//	A C string that is empty on success or contains the error message on failure.
//	The caller must free it with FreeString.
//
//export ConvertHtmlToPdf
func ConvertHtmlToPdf(paramsJSON *C.char) *C.char {
	var p dllParams
	if err := json.Unmarshal([]byte(C.GoString(paramsJSON)), &p); err != nil {
		return C.CString("invalid params JSON: " + err.Error())
	}

	cfg := buildConfig(p)
	if err := run(cfg); err != nil {
		return C.CString(err.Error())
	}
	return C.CString("")
}

// FreeString releases a C string returned by ConvertHtmlToPdf.
//
//export FreeString
func FreeString(s *C.char) {
	C.free(unsafe.Pointer(s))
}

// buildConfig converts dllParams into the internal config struct.
func buildConfig(p dllParams) config {
	cfg := config{
		htmlFile:        p.HTMLFile,
		htmlString:      p.HTMLString,
		output:          p.Output,
		baseDir:         p.BaseDir,
		renderer:        p.Renderer,
		replacements:    kvList(p.Replacements),
		landscape:       p.Landscape,
		pageSizeName:    p.PageSize,
		customWidth:     p.PageWidth,
		customHeight:    p.PageHeight,
		marginTop:       p.MarginTop,
		marginBottom:    p.MarginBottom,
		marginLeft:      p.MarginLeft,
		marginRight:     p.MarginRight,
		scale:           p.Scale,
		printBackground: true,
		noSandbox:       p.NoSandbox,
		timeout:         p.Timeout,
		waitAfterLoad:   p.WaitAfterLoad,
		wkhtmltopdfPath: p.WkhtmltopdfPath,
	}
	// Apply defaults for zero values.
	if cfg.renderer == "" {
		cfg.renderer = rendererChrome
	}
	if cfg.pageSizeName == "" {
		cfg.pageSizeName = "A4"
	}
	if cfg.scale == 0 {
		cfg.scale = 1.0
	}
	if cfg.marginTop == 0 && cfg.marginBottom == 0 && cfg.marginLeft == 0 && cfg.marginRight == 0 {
		cfg.marginTop, cfg.marginBottom, cfg.marginLeft, cfg.marginRight = 0.4, 0.4, 0.4, 0.4
	}
	if cfg.timeout == 0 {
		cfg.timeout = 60
	}
	if p.PrintBackground != nil {
		cfg.printBackground = *p.PrintBackground
	}
	return cfg
}

// main is required for c-shared build mode; it is never called.
func main() {}
