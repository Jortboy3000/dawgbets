# dawgbets

An Australian horse racing value model, written in Go with only the standard library.

It looks for win bets where the model's chance for a horse is better than the
Betfair odds imply, and checks whether the edge is real before any money goes in.
See [PLAN.md](PLAN.md) for the full phased plan.

## Set up on your PC (one step)

**Windows:** open PowerShell and run these two commands. The first downloads the
setup script; the second runs it.

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/Jortboy3000/dawgbets/main/scripts/setup-windows.ps1 -OutFile setup-windows.ps1
```

```powershell
powershell -ExecutionPolicy Bypass -File .\setup-windows.ps1
```

It installs Git and Go with winget if they're missing, puts the project in
`dawgbets` in your home folder, runs the tests, builds `dawg.exe`, downloads
Betfair's free price files, loads them and scores the market. Run it again any
time to update. Add `-Kash` to also download the Kash ratings, or
`-Dir D:\somewhere\dawgbets` to put it elsewhere.

**macOS or Linux:** install Git and Go 1.24 or newer, then:

```bash
curl -fsSLO https://raw.githubusercontent.com/Jortboy3000/dawgbets/main/scripts/setup-unix.sh
```

```bash
bash setup-unix.sh
```

## Try it

You need Go 1.24 or newer.

```bash
go run ./cmd/dawg demo
```

`demo` walks one made-up race through every step: scores, win chances,
blending with the market, the value check and the stake.

With real data, download Betfair's Australian and NZ thoroughbred price files
into `data/raw/` and load them (the setup scripts do this for you):

```bash
go run ./cmd/dawg fetch
go run ./cmd/dawg load
go run ./cmd/dawg baseline
go run ./cmd/dawg baseline -states NSW,VIC
```

`load` saves every race to `data/races.gob` and reports anything odd.
`baseline` scores the market itself: the bar any model has to beat.

`go run ./cmd/dawg ratings` tests Betfair's free Kash model ratings against the
market. Download the ratings into `data/kash/` first with
`go run ./cmd/dawg fetch -kash`.

`go run ./cmd/dawg signals -source top5` (or `-source tipsters`) tests Betfair
Hub's free Top 5 model ranks, or its tipsters' tips, against the market in the
same way. Download them first with `go run ./cmd/dawg fetch -top5 -tipsters`.

`go run ./cmd/dawg train` builds each horse's form from its earlier runs in the
Betfair files, fits the form model and the blend with the market, tests them on
June 2025 to May 2026, and saves the model to `data/model.json`.

`go run ./cmd/dawg explain -date 2026-04-11 -track Randwick -race 7` shows one
race: each horse's price, BSP, result, and form, market and blend chances, then
what raised or lowered each horse's form chance. Run `train` first. It refuses
dates from June 2026 on, which stay unseen for the final test.

`go run ./cmd/dawg scope` counts the races in each group (NSW and VIC city and
country, the rest of Australia, NZ) and shows how much money is matched in
them, to size stakes to the market.

```bash
go test ./...
```

## Price movements before the jump (run on your PC)

Betfair blocks its historical data site from outside Australia, so this part
runs on your own computer.

1. Install Go 1.24 or newer from <https://go.dev/dl/>, and clone this repo.
2. Run the setup script above, or `go run ./cmd/dawg fetch` then
   `go run ./cmd/dawg load`.
3. Log in at <https://historicdata.betfair.com> with your Betfair account.
   Choose the free **Basic** plan, horse racing, Australia, win markets, and a
   month you also have in `data/raw/`. "Buy" it at $0 and download the
   `.tar` file into `data/stream/`. Start with one month: the files are large.
4. Run:

```bash
go run ./cmd/dawg moves
```

It writes `data/moves.csv`, with each horse's last traded price 60, 30, 10, 5
and 1 minutes before the scheduled start. Then it compares those prices with
BSP: how far they sit from BSP, and how well they predict winners.

## Collecting live data (run on your PC)

`dawg collect` saves Betfair's runner details (barrier, jockey, trainer,
weight, recent form) and prices for upcoming NSW and VIC city races, every day
it runs. It only reads; it never places bets. Betfair only allows logins from
Australia, NZ, the UK, Ireland and Finland, so it runs on your PC.

**1. Get a free app key (once).** Log in at <https://www.betfair.com.au> in
your browser, then, in the same browser, open the
[accounts visualiser](https://apps.betfair.com.au/visualisers/api-ng-account-operations/).
Choose `createDeveloperAppKeys`, type an app name (unique, and not your
username or email), and press Execute. Copy the key marked **1.0-Delay**. If it says you
already have a key, run `getDeveloperAppKeys` instead. Betfair's own guide:
<https://betfair-datascientists.github.io/api/apiappkey/>.
The delayed key is free; its prices lag by 1 to 180 seconds and it shows no
matched volume. That is fine for building a record; betting needs the live
key later.

**2. Save your details (once).** In PowerShell, with your own values:

```powershell
setx BF_USERNAME "your-betfair-username"
setx BF_PASSWORD "your-betfair-password"
setx BF_APP_KEY "your-delayed-app-key"
```

Then open a new PowerShell window. These stay on your PC and never go into
the repo. Don't paste them into chats or screenshots.

**3. Check what Betfair fills in:**

```powershell
.\dawg.exe collect -check
```

It lists today's Australian races, shows what share of runners have each
detail (barrier, jockey and so on), and prints one city race as an example.

**4. Collect:**

```powershell
.\dawg.exe collect
```

Leave the window open on race days; press Ctrl+C to stop. Every 5 minutes it
looks for races starting in the next 2 hours. For each city race it saves
the race and runner details once, the prices 60, 30, 10, 5 and 1 minutes
before the scheduled start, and the result and BSP afterwards. Everything goes
into `data/collect/<date>.jsonl`, one record per line. If the PC sleeps
through a mark it skips it and carries on. `-all` collects every Australian
race; `-marks 30,5` changes the times.

**5. Turn it into a spreadsheet:**

```powershell
.\dawg.exe collected
```

It writes `data/collected.csv`, one row per runner: date and start (Australian
time), track, race, horse, barrier, jockey, trainer, weight and the other
details, then for each time before the start the last traded price, best back
and lay prices and Betfair's projected SP, and finally the result and BSP. It
also prints how many races were caught at each time and how often each
detail is filled in. Unreadable lines (say, the PC shut down mid-write) are
counted and skipped.

## Punting Form results (run on your PC, once you've paid for a month)

`dawg pf` downloads Punting Form's race results (finishing position, margin,
barrier, weight, jockey, trainer, in-running positions, starting price, track
condition, distance, class) and links them to the Betfair runners. Punting
Form's API can't be reached from the cloud, so this runs on your PC.

**1. Save your API key** (from your Punting Form account page), then open a new
PowerShell window:

```powershell
setx PF_API_KEY "your-key"
```

**2. Check that past days work.** This is the day-one test: if Punting Form
only gives upcoming meetings, cancel the subscription and we stop here.

```powershell
.\dawg.exe pf check -date 2021-03-06
```

It prints the meetings it found, one meeting's results, and a RESULT line.

**3. Download everything** (thousands of requests, one a second, so it takes
hours; stop it with Ctrl+C and run it again to carry on where it left off):

```powershell
.\dawg.exe pf download -from 2020-01-01
```

2020 is only used to build up each horse's, jockey's and trainer's history;
fitting starts in 2021, as it does for the Betfair-only model.

Replies are saved unchanged in `data/pf/meetings/` and `data/pf/results/`.

**4. Check the match with Betfair:**

```powershell
.\dawg.exe pf match
```

It shows, by state, how many Betfair runners have a Punting Form result
(matched by date, race number and horse name), the tracks with the most misses
and some examples. The go/stop check is 97% or more. Paste the output back.

**5. Train with the Punting Form features:**

```powershell
.\dawg.exe train -pf data/pf
```

It fits two models on exactly the same races, one with only the Betfair
features and one with the Punting Form features added, and shows them side
by side, so you can see what Punting Form adds. Only races where every runner
has a Punting Form result are used. The features it adds: margin and finishing
place last start, average margin over the last 3, where the horse settled in
running, barrier (and barrier in sprints), weight against the race average,
apprentice claim, jockey and trainer win rates, step up or down in class, wet
track, how the horse goes on wet tracks, and first-up. Each is worked out only
from earlier days' results.

`dawg explain` then explains races with the Punting Form features too. Paste
the train output back: the go/stop line at the end of the log-loss table
says what counts as a pass.

## Layout

| Folder | What it does |
|---|---|
| `cmd/dawg/` | The `dawg` program and its commands |
| `internal/model/` | Scores, win chances, market chances, fitting weights, blending |
| `internal/stake/` | Value check, Kelly staking, commission |
| `internal/eval/` | Log-loss, beat-BSP check, profit with commission |
| `internal/betfair/` | Reads Betfair's monthly price files |
| `internal/form/` | Builds each horse's form from its earlier runs; rescales features |
| `internal/bfapi/` | Betfair API client: log in, keep the session alive, read markets (never bets) |
| `internal/pfform/` | Turns Punting Form results into features (barrier, margins, jockey, class, wet track) |
| `internal/pf/` | Punting Form API client: meetings lists and results (never prints the key) |
| `internal/logbook/` | The files `dawg collect` writes, and reading them back into races |
| `internal/stream/` | Reads Betfair's historical stream files (.tar, .bz2) |
| `internal/ratings/` | Reads outside model ratings (Betfair's Kash model) |
| `internal/store/` | Groups runners into races; saves and loads them; the locked test period |
