# HtmlToPdf.psm1
# PowerShell module for html-to-pdf.
#
# Supports two modes (auto-detected):
#   DLL mode : html-to-pdf.dll sits next to this .psm1  →  in-process via P/Invoke
#   EXE mode : html-to-pdf.exe sits next to this .psm1  →  subprocess call
#
# Usage:
#   Import-Module .\HtmlToPdf.psm1
#   Convert-HtmlToPdf -HtmlFile .\page.html -Output .\result.pdf
#   Convert-HtmlToPdf -HtmlFile .\tpl.html  -Output .\r.pdf -Replace @{'{{NAME}}'='Alice';'{{DATE}}'='2026-04-09'}

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

# ── locate the DLL or EXE ─────────────────────────────────────────────────────
$script:ModuleRoot = $PSScriptRoot
$script:DllPath    = Join-Path $script:ModuleRoot 'html-to-pdf.dll'
$script:ExePath    = Join-Path $script:ModuleRoot 'html-to-pdf.exe'
$script:UseDll     = Test-Path $script:DllPath

# ── load native DLL (once per session) ───────────────────────────────────────
if ($script:UseDll -and -not ([System.Management.Automation.PSTypeName]'HtmlToPdfNative').Type) {
    # Tell Windows where to find html-to-pdf.dll before Add-Type JIT-compiles.
    $kernel32Src = @'
using System;
using System.Runtime.InteropServices;
public class Win32SetDllDir {
    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    public static extern bool SetDllDirectory(string lpPathName);
}
'@
    Add-Type -TypeDefinition $kernel32Src -Language CSharp
    [Win32SetDllDir]::SetDllDirectory($script:ModuleRoot) | Out-Null

    $nativeSrc = @'
using System;
using System.Runtime.InteropServices;
public class HtmlToPdfNative {
    [DllImport("html-to-pdf", EntryPoint = "ConvertHtmlToPdf", CharSet = CharSet.Ansi)]
    private static extern IntPtr _Convert(string paramsJson);

    [DllImport("html-to-pdf", EntryPoint = "FreeString")]
    private static extern void _Free(IntPtr ptr);

    /// <summary>Converts HTML to PDF. Returns an empty string on success or the error message.</summary>
    public static string Convert(string paramsJson) {
        IntPtr ptr = _Convert(paramsJson);
        string result = System.Runtime.InteropServices.Marshal.PtrToStringAnsi(ptr) ?? "";
        _Free(ptr);
        return result;
    }
}
'@
    Add-Type -TypeDefinition $nativeSrc -Language CSharp
}

# ── public function ───────────────────────────────────────────────────────────
function Convert-HtmlToPdf {
    <#
    .SYNOPSIS
        Converts an HTML file or string to a PDF document.

    .DESCRIPTION
        Wraps html-to-pdf (DLL or EXE). All parameters map 1-to-1 to the CLI flags.

    .PARAMETER HtmlFile
        Path to the HTML input file.

    .PARAMETER HtmlString
        HTML source code as a string.

    .PARAMETER Output
        Output PDF file path. Default: output.pdf

    .PARAMETER BaseDir
        Base directory for resolving relative CSS/image paths (used with -HtmlString).

    .PARAMETER Renderer
        chrome | download | wkhtmltopdf | go. Default: chrome.

    .PARAMETER Replace
        Hashtable of token replacements, e.g. @{'{{NAME}}'='Alice'; '{{DATE}}'='2026-04-09'}.

    .PARAMETER Landscape
        Switch — use landscape orientation.

    .PARAMETER PageSize
        Named page size: A3, A4, A5, A6, Letter, Legal, Tabloid. Default: A4.

    .PARAMETER PageWidth
        Custom page width in inches (use with -PageHeight).

    .PARAMETER PageHeight
        Custom page height in inches (use with -PageWidth).

    .PARAMETER MarginTop
        Top margin in inches. Default: 0.4

    .PARAMETER MarginBottom
        Bottom margin in inches. Default: 0.4

    .PARAMETER MarginLeft
        Left margin in inches. Default: 0.4

    .PARAMETER MarginRight
        Right margin in inches. Default: 0.4

    .PARAMETER Scale
        Page scale factor 0.1–2.0. Default: 1.0. Chrome renderer only.

    .PARAMETER NoPrintBackground
        Switch — suppress CSS background printing. Chrome renderer only.

    .PARAMETER NoSandbox
        Switch — disable Chrome sandbox (Docker/CI environments).

    .PARAMETER Timeout
        Timeout in seconds. Default: 60.

    .PARAMETER WaitAfterLoad
        Extra milliseconds to wait after page load. Chrome renderer only.

    .PARAMETER WkhtmltopdfPath
        Path to wkhtmltopdf binary when it is not in PATH.

    .EXAMPLE
        Convert-HtmlToPdf -HtmlFile .\page.html -Output .\result.pdf

    .EXAMPLE
        Convert-HtmlToPdf -HtmlFile .\template.html -Output .\r.pdf `
            -Renderer chrome -Landscape -PageSize Letter `
            -Replace @{'{{CUSTOMER}}'='Acme'; '{{DATE}}'='2026-04-09'}

    .EXAMPLE
        Convert-HtmlToPdf -HtmlString '<h1>Hello</h1>' -Output .\hello.pdf -Renderer go
    #>
    [CmdletBinding(DefaultParameterSetName = 'File')]
    param(
        [Parameter(ParameterSetName = 'File',   Mandatory)][string]$HtmlFile,
        [Parameter(ParameterSetName = 'String', Mandatory)][string]$HtmlString,

        [string]$Output           = 'output.pdf',
        [string]$BaseDir          = '',
        [ValidateSet('chrome','download','wkhtmltopdf','go')]
        [string]$Renderer         = 'chrome',
        [hashtable]$Replace       = @{},
        [switch]$Landscape,
        [string]$PageSize         = 'A4',
        [double]$PageWidth        = 0,
        [double]$PageHeight       = 0,
        [double]$MarginTop        = 0.4,
        [double]$MarginBottom     = 0.4,
        [double]$MarginLeft       = 0.4,
        [double]$MarginRight      = 0.4,
        [double]$Scale            = 1.0,
        [switch]$NoPrintBackground,
        [switch]$NoSandbox,
        [int]$Timeout             = 60,
        [int]$WaitAfterLoad       = 0,
        [string]$WkhtmltopdfPath  = ''
    )

    # Build replacements list: hashtable → "key=value" strings
    $replacementList = @()
    foreach ($kv in $Replace.GetEnumerator()) {
        $replacementList += "$($kv.Key)=$($kv.Value)"
    }

    if ($script:UseDll) {
        # ── DLL path ──────────────────────────────────────────────────────────
        $printBg = -not $NoPrintBackground.IsPresent

        $params = [ordered]@{
            html_file         = if ($PSCmdlet.ParameterSetName -eq 'File')   { $HtmlFile }   else { '' }
            html_string       = if ($PSCmdlet.ParameterSetName -eq 'String') { $HtmlString } else { '' }
            output            = $Output
            base_dir          = $BaseDir
            renderer          = $Renderer
            replacements      = $replacementList
            landscape         = $Landscape.IsPresent
            page_size         = $PageSize
            page_width        = $PageWidth
            page_height       = $PageHeight
            margin_top        = $MarginTop
            margin_bottom     = $MarginBottom
            margin_left       = $MarginLeft
            margin_right      = $MarginRight
            scale             = $Scale
            print_background  = $printBg
            no_sandbox        = $NoSandbox.IsPresent
            timeout           = $Timeout
            wait_after_load   = $WaitAfterLoad
            wkhtmltopdf_path  = $WkhtmltopdfPath
        }

        $json  = $params | ConvertTo-Json -Compress
        $errMsg = [HtmlToPdfNative]::Convert($json)
        if ($errMsg -ne '') {
            throw "html-to-pdf DLL error: $errMsg"
        }
    }
    else {
        # ── EXE path ──────────────────────────────────────────────────────────
        if (-not (Test-Path $script:ExePath)) {
            throw "Neither html-to-pdf.dll nor html-to-pdf.exe found in $script:ModuleRoot"
        }

        $args = [System.Collections.Generic.List[string]]::new()

        if ($PSCmdlet.ParameterSetName -eq 'File') {
            $args.Add('--html-file'); $args.Add($HtmlFile)
        } else {
            $args.Add('--html-string'); $args.Add($HtmlString)
        }

        $args.Add('--output');   $args.Add($Output)
        $args.Add('--renderer'); $args.Add($Renderer)
        $args.Add('--page-size'); $args.Add($PageSize)
        $args.Add('--margin-top');    $args.Add($MarginTop)
        $args.Add('--margin-bottom'); $args.Add($MarginBottom)
        $args.Add('--margin-left');   $args.Add($MarginLeft)
        $args.Add('--margin-right');  $args.Add($MarginRight)
        $args.Add('--scale');   $args.Add($Scale)
        $args.Add('--timeout'); $args.Add($Timeout)

        if ($BaseDir)          { $args.Add('--base-dir');          $args.Add($BaseDir) }
        if ($Landscape)        { $args.Add('--landscape') }
        if ($PageWidth  -gt 0) { $args.Add('--page-width');        $args.Add($PageWidth) }
        if ($PageHeight -gt 0) { $args.Add('--page-height');       $args.Add($PageHeight) }
        if ($WaitAfterLoad -gt 0) { $args.Add('--wait');           $args.Add($WaitAfterLoad) }
        if ($NoPrintBackground)   { $args.Add('--print-background=false') }
        if ($NoSandbox)           { $args.Add('--no-sandbox') }
        if ($WkhtmltopdfPath)     { $args.Add('--wkhtmltopdf-path'); $args.Add($WkhtmltopdfPath) }

        foreach ($r in $replacementList) {
            $args.Add('--replace'); $args.Add($r)
        }

        $proc = & $script:ExePath @args 2>&1
        if ($LASTEXITCODE -ne 0) {
            throw "html-to-pdf.exe failed (exit $LASTEXITCODE): $proc"
        }
        Write-Verbose ($proc | Out-String)
    }

    Write-Host "PDF saved: $Output"
}

Export-ModuleMember -Function Convert-HtmlToPdf
