GLOBAL WEATHER FORECASTING DATABASE — WORLDWIDE EDITION

1. Extract the entire ZIP.
2. Double-click start-windows.bat in the extracted folder.
3. Keep its terminal open and visit http://localhost:8080.
4. The first page is World weather. Choose a country/territory and search a city.
5. Select a result to view current weather and a seven-day forecast.
6. Click Save history to database to store recent model history.
7. Click View saved records for centralized database queries.
8. Press Ctrl+C in the terminal to stop the services.

An internet connection is required for worldwide discovery and live requests.
Stored records and the local database demonstrations remain available offline.
The country selector has 249 ISO entries plus a documented provider extension.
Coordinates let you request a location missing from name search.

To edit in VS Code: File > Open Folder > this extracted folder.
With Go installed, Terminal > New Terminal, then run: go run . demo

For SQLite + PostgreSQL + MySQL, start Docker Desktop and run:
  docker compose up --build
The simple launcher uses three independently stored SQLite databases.

START_HERE.html                 Setup guide
README.md                       Complete startup and feature instructions
docs/PROJECT_GUIDE.html          Offline report and diagrams
docs/WORLDWIDE.md                Worldwide weather and saving workflow
docs/VERIFICATION.md             Executed tests and limits

Provider weather and saved history are model output, not direct station readings.
Synthetic teaching records remain labeled and have separate station identifiers.
