<#
.SYNOPSIS
    Smoke-tests allbctl.exe inside the Windows Vagrant VM.

.DESCRIPTION
    Runs read-only allbctl commands and checks each against the exit-code
    contract documented in README.md ("Exit Codes") and cmd/exit.go:

        0    success
        1    the command ran and failed, or a check did not pass
        2    usage error; nothing was attempted
        130  interrupted

    A test passes when the exit code is one the contract allows for that
    command and the command printed something. `bootstrap status` exits 1 on
    a machine that is not fully configured, which a fresh VM is, so both 0
    and 1 are a correct answer there; anything else is a failure.

    Nothing here changes the machine: `bootstrap install`, `bootstrap reset`
    and `update` (without --dry-run) are deliberately not run.

.PARAMETER Allbctl
    Path of the binary under test.
#>
[CmdletBinding()]
param(
    [string]$Allbctl = 'C:\allbctl-test\allbctl.exe'
)

# A native command writing to stderr must not abort the script: stderr is
# where a usage error is supposed to go.
$ErrorActionPreference = 'Continue'

$script:passed = 0
$script:failed = 0

function Invoke-SmokeTest {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory)][string]$Label,
        [Parameter(Mandatory)][string[]]$Arguments,
        # Exit codes the contract allows for this command.
        [int[]]$AllowedExitCodes = @(0),
        # Stream that must carry the output: results go to stdout, errors
        # and usage go to stderr.
        [ValidateSet('stdout', 'stderr')][string]$OutputOn = 'stdout',
        # When set, stdout must be one JSON document of this kind.
        [string]$JsonKind = ''
    )

    Write-Output ''
    Write-Output "=== ${Label}: allbctl $($Arguments -join ' ') ==="

    $all = & $Allbctl @Arguments 2>&1
    $code = $LASTEXITCODE

    # With 2>&1, lines a native command wrote to stderr arrive as ErrorRecords.
    $stderr = @($all | Where-Object { $_ -is [System.Management.Automation.ErrorRecord] } | ForEach-Object { "$_" })
    $stdout = @($all | Where-Object { $_ -isnot [System.Management.Automation.ErrorRecord] } | ForEach-Object { "$_" })
    $stdout | ForEach-Object { Write-Output $_ }
    $stderr | ForEach-Object { Write-Output "stderr: $_" }

    $problems = @()
    if ($AllowedExitCodes -notcontains $code) {
        $problems += "exit code $code, want one of: $($AllowedExitCodes -join ', ')"
    }

    $expected = if ($OutputOn -eq 'stderr') { $stderr } else { $stdout }
    if ([string]::IsNullOrWhiteSpace(($expected -join "`n"))) {
        $problems += "nothing on $OutputOn"
    }
    if ($OutputOn -eq 'stderr' -and -not [string]::IsNullOrWhiteSpace(($stdout -join "`n"))) {
        $problems += 'a failed command printed to stdout'
    }

    if ($JsonKind -ne '' -and $problems.Count -eq 0) {
        try {
            $document = ($stdout -join "`n") | ConvertFrom-Json
            if ($document.kind -ne $JsonKind) {
                $problems += "JSON kind '$($document.kind)', want '$JsonKind'"
            }
            if ($document.apiVersion -ne 'allbctl/v1') {
                $problems += "JSON apiVersion '$($document.apiVersion)', want 'allbctl/v1'"
            }
        } catch {
            $problems += "stdout is not one JSON document: $_"
        }
    }

    if ($problems.Count -eq 0) {
        Write-Output "PASS (exit $code)"
        $script:passed++
    } else {
        Write-Output "FAIL: $($problems -join '; ')"
        $script:failed++
    }
}

if (-not (Test-Path -LiteralPath $Allbctl)) {
    Write-Output "MISSING: $Allbctl - run 'task build-all' on the host, then 'vagrant provision windows10'"
    exit 1
}

# Commands that succeed on any machine: absent tools are reported, not failed on.
Invoke-SmokeTest -Label 'version'              -Arguments @('version')
Invoke-SmokeTest -Label 'help'                 -Arguments @('--help')
Invoke-SmokeTest -Label 'schema list'          -Arguments @('schema')
Invoke-SmokeTest -Label 'status (full)'        -Arguments @('status')
Invoke-SmokeTest -Label 'status projects'      -Arguments @('status', 'projects')
Invoke-SmokeTest -Label 'status runtimes'      -Arguments @('status', 'runtimes')
Invoke-SmokeTest -Label 'status network'       -Arguments @('status', 'network')
Invoke-SmokeTest -Label 'status ports'         -Arguments @('status', 'ports')
Invoke-SmokeTest -Label 'status security'      -Arguments @('status', 'security')
Invoke-SmokeTest -Label 'status git'           -Arguments @('status', 'git')
Invoke-SmokeTest -Label 'status containers'    -Arguments @('status', 'containers')
Invoke-SmokeTest -Label 'status db'            -Arguments @('status', 'db')
Invoke-SmokeTest -Label 'status list-packages' -Arguments @('status', 'list-packages')
Invoke-SmokeTest -Label 'status cloud-native'  -Arguments @('status', 'cloud-native')
# systemd does not exist on Windows; saying so is the answer, and it succeeds.
Invoke-SmokeTest -Label 'status systemctl'     -Arguments @('status', 'systemctl')

# Machine-readable output.
Invoke-SmokeTest -Label 'version (json)'       -Arguments @('version', '--output', 'json') -JsonKind 'Version'
Invoke-SmokeTest -Label 'status (json)'        -Arguments @('status', '--output', 'json') -JsonKind 'Status'
Invoke-SmokeTest -Label 'status ports (json)'  -Arguments @('status', 'ports', '--output', 'json') -JsonKind 'StatusPorts'

# Exit 1 means "this machine is not fully configured", which is a correct
# answer on a fresh VM; the report must be printed either way.
Invoke-SmokeTest -Label 'bootstrap status'        -Arguments @('bootstrap', 'status') -AllowedExitCodes @(0, 1)
Invoke-SmokeTest -Label 'bootstrap status (json)' -Arguments @('bootstrap', 'status', '--output', 'json') -AllowedExitCodes @(0, 1) -JsonKind 'BootstrapStatus'

# Usage errors exit 2 and explain themselves on stderr, leaving stdout empty.
Invoke-SmokeTest -Label 'unknown command'      -Arguments @('status', 'no-such-command') -AllowedExitCodes @(2) -OutputOn 'stderr'
Invoke-SmokeTest -Label 'unknown flag'         -Arguments @('status', '--no-such-flag') -AllowedExitCodes @(2) -OutputOn 'stderr'
Invoke-SmokeTest -Label 'invalid output'       -Arguments @('status', 'ports', '--output', 'yaml') -AllowedExitCodes @(2) -OutputOn 'stderr'

Write-Output ''
Write-Output '========================================'
Write-Output "Results: $script:passed passed, $script:failed failed"
if ($script:failed -gt 0) {
    Write-Output 'OVERALL: FAIL'
    exit 1
}
Write-Output 'OVERALL: PASS'
exit 0
