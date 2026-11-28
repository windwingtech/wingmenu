@echo off
setlocal
cd /d "%~dp0"

echo ========================================
echo  WingMenu - build wmenu.exe
echo ========================================

echo.
echo Build wmenu.exe (stripped with -s -w)...
go build -ldflags="-s -w" -o wmenu.exe .
if errorlevel 1 (
    echo [ERROR] go build failed.
    exit /b 1
)

echo.
echo ========================================
echo  [OK] Done: %~dp0wmenu.exe
echo ========================================
for %%I in ("%~dp0wmenu.exe") do echo  Size: %%~zI bytes
endlocal
