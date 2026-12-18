@echo off
setlocal DisableDelayedExpansion
"%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe" -NoLogo -NoProfile -NonInteractive -File "%~dp0Check.ps1"
set "rc=%errorlevel%"
if not "%rc%"=="0" echo Please review the report or follow the manual checklist in README.txt.
pause
exit /b %rc%
