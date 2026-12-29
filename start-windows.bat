@echo off
setlocal
cd /d "%~dp0"
title Global Weather Forecasting Database
echo.
echo  GLOBAL WEATHER FORECASTING DATABASE
echo  Keep this window open while using the dashboard.
echo  Dashboard: http://localhost:8080
echo  Press Ctrl+C here to stop the application.
echo.
if exist "bin\weather-windows-amd64.exe" (
    "bin\weather-windows-amd64.exe" demo
) else (
    where go >nul 2>nul
    if errorlevel 1 (
        echo Go was not found. Install Go from https://go.dev/doc/install
        echo Then close this window and double-click start-windows.bat again.
        echo You can also use the supplied Windows executable when available.
        pause
        exit /b 1
    )
    if not exist "go.mod" (
        echo go.mod was not found. Extract the entire ZIP before starting.
        pause
        exit /b 1
    )
    go run . demo
)
set "weather_exit=%errorlevel%"
if not "%weather_exit%"=="0" (
    echo.
    echo The application stopped with an error. Read the message above.
    echo Setup help is in START_HERE.html and README.md.
    pause
)
exit /b %weather_exit%
