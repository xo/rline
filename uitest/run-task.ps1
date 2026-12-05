# Run uitest.exe on Windows, from a scheduled task, in the desktop of the
# user who is logged on (backlog item 75).
#
# uitest must type into windows on a desktop. An SSH session on Windows runs
# in session 0, which has no desktop. A scheduled task that runs only when
# the user is logged on runs in the session of that user, which has one.
#
# Put this script, uitest.exe, rline-demo.exe and rline-bash.exe in one
# folder, such as C:\rline-uitest. Write the arguments of uitest, one to a
# line, in uitest.args in that folder. The task runs this script with the
# command in "Running on Windows" in uitest/README.md.
#
# The script runs uitest.exe in that folder, writes everything that it
# prints to uitest.out, and then writes its exit status to uitest.status. It
# removes both files first, so that uitest.status appears only when the run
# is done.
$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot
$out = Join-Path $PSScriptRoot 'uitest.out'
$status = Join-Path $PSScriptRoot 'uitest.status'
Remove-Item -LiteralPath $out, $status -ErrorAction SilentlyContinue
$argv = @(Get-Content -LiteralPath (Join-Path $PSScriptRoot 'uitest.args') | Where-Object { $_ -ne '' })
# A line that uitest writes to its standard error must not stop the script.
$ErrorActionPreference = 'Continue'
& (Join-Path $PSScriptRoot 'uitest.exe') @argv *> $out
Set-Content -LiteralPath $status -Value $LASTEXITCODE
